package scheduler

import (
	"context"
	"fmt"
	"time"

	"sublink/constants"
	"sublink/internal/probewire"
	"sublink/models"
	"sublink/services/probe"
)

type probeRun struct {
	*probe.Session
	latency, downloads map[int]probewire.Result
	localOnly          map[int]bool
}

// remoteChecks dispatches only lines the remote worker can actually execute.
// Lines with a dialer/chain fail on the worker; they are routed to the local
// controller instead of aborting the whole batch or bypassing their chain.
func remoteChecks(ctx context.Context, s *probe.Session, nodes []models.Node, fronts map[int]int, download bool) (*probeRun, error) {
	jobs := make([]probewire.Job, 0, len(nodes))
	localOnly := make(map[int]bool)
	for _, n := range nodes {
		d, err := resolveTestDialer(n, fronts[n.SourceID])
		if err != nil || d.Link != "" || n.DialerProxyName != "" {
			localOnly[n.ID] = true
			continue
		}
		jobs = append(jobs, probewire.Job{ID: n.ID, Link: n.Link})
	}
	if len(jobs) == 0 {
		return &probeRun{Session: s, localOnly: localOnly}, nil
	}
	if download && (!s.Download || time.Now().Unix()-s.LastDownload < 48*3600) {
		return nil, fmt.Errorf("远程下载未启用或仍在 48 小时冷却期")
	}
	latency, err := s.Run(ctx, jobs)
	if err != nil {
		return nil, err
	}
	var passed []probewire.Job
	for _, j := range jobs {
		if latency[j.ID].Status == "success" {
			j.Download = true
			passed = append(passed, j)
		}
	}
	if len(passed) == 0 || len(jobs) >= 6 && len(passed)*2 < len(jobs) {
		return nil, fmt.Errorf("检测端有效样本不足，保留上次结果")
	}
	r := &probeRun{Session: s, latency: latency, localOnly: localOnly}
	if download {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if !models.ReserveProbeDownload(time.Now().Unix()) {
			return nil, fmt.Errorf("无法预留下载额度")
		}
		r.downloads, err = s.Run(ctx, passed)
		if err != nil {
			return nil, err
		}
		if !sufficientDownloads(r.downloads) {
			return nil, fmt.Errorf("检测端下载样本不足，保留上次结果")
		}
	}
	return r, nil
}

func (r *probeRun) usesRemote(id int) bool {
	return r != nil && !r.localOnly[id]
}

func (r *probeRun) failureStatus(id int, invalidDialer bool) string {
	if r.usesRemote(id) {
		return r.delayFailure(id, invalidDialer)
	}
	if invalidDialer {
		return constants.StatusError
	}
	return constants.StatusTimeout
}

func sufficientDownloads(results map[int]probewire.Result) bool {
	successes := 0
	for _, r := range results {
		if r.Status == "success" {
			successes++
		}
	}
	return successes > 0 && (len(results) < 6 || successes*2 >= len(results))
}

func (r *probeRun) delayFailure(id int, invalidDialer bool) string {
	if invalidDialer || r != nil && r.latency[id].Status != "timeout" {
		return constants.StatusError
	}
	return constants.StatusTimeout
}

func providerNeedsSupplement(status string) bool {
	switch models.NormalizeUnlockStatus(status) {
	case models.UnlockStatusAvailable, models.UnlockStatusRestricted, models.UnlockStatusUnsupported:
		return false
	default:
		return true
	}
}

// missingProviders reports each provider without a terminal result. Missing
// entries, errors, timeouts and unknown/partial answers are retried
// independently; explicit refusals stay final.
func missingProviders(summary models.UnlockSummary, expected []string) []string {
	known := make(map[string]models.UnlockProviderResult, len(summary.Providers))
	order := make([]string, 0, len(summary.Providers))
	for _, item := range summary.Providers {
		key := models.NormalizeUnlockProvider(item.Provider)
		if key == "" {
			continue
		}
		if _, exists := known[key]; !exists {
			order = append(order, key)
		}
		known[key] = item
	}
	candidates := models.NormalizeUnlockProviders(expected)
	if len(candidates) == 0 {
		candidates = order
	}
	providers := make([]string, 0, len(candidates))
	for _, provider := range candidates {
		item, ok := known[provider]
		if !ok || providerNeedsSupplement(item.Status) {
			providers = append(providers, provider)
		}
	}
	return providers
}

func (r *probeRun) finish(ctx context.Context, nodes []models.Node, results []models.SpeedTestResult, unlock bool, unlockProviders []string) error {
	links := map[int]string{}
	for _, n := range nodes {
		links[n.ID] = n.Link
	}
	var jobs []probewire.Job
	requested := map[int][]string{}
	for _, v := range results {
		if r.usesRemote(v.NodeID) && r.Supplement && unlock && v.DelayStatus == constants.StatusSuccess {
			providers := missingProviders(models.ParseUnlockSummary(v.UnlockSummary), unlockProviders)
			if len(providers) > 0 {
				jobs = append(jobs, probewire.Job{ID: v.NodeID, Link: links[v.NodeID], Providers: providers})
				requested[v.NodeID] = providers
			}
		}
	}
	if len(jobs) == 0 {
		return ctx.Err()
	}
	extra, err := r.Run(ctx, jobs)
	if err != nil {
		return err
	}
	for _, v := range results {
		current, found := models.GetNodeByID(v.NodeID)
		if !found || current.Link != links[v.NodeID] {
			return fmt.Errorf("节点已变更，忽略本批结果")
		}
	}
	applySupplementReceipts(results, extra, requested)
	return ctx.Err()
}

// applySupplementReceipts replaces only the providers requested for each line
// and preserves every other recorded service result.
func applySupplementReceipts(results []models.SpeedTestResult, extra map[int]probewire.Result, requested map[int][]string) {
	for i := range results {
		v := results[i]
		report, ok := extra[v.NodeID]
		if !ok {
			continue
		}
		summary := models.ParseUnlockSummary(v.UnlockSummary)
		positions := make(map[string]int, len(summary.Providers))
		for idx, item := range summary.Providers {
			positions[models.NormalizeUnlockProvider(item.Provider)] = idx
		}
		for _, provider := range requested[v.NodeID] {
			observed, ok := report.Services[provider]
			if !ok {
				continue
			}
			status := models.NormalizeUnlockStatus(observed[0])
			if status == "" {
				continue
			}
			updated := models.UnlockProviderResult{Provider: provider, Status: status, Region: observed[1]}
			if idx, exists := positions[provider]; exists {
				summary.Providers[idx] = updated
				continue
			}
			summary.Providers = append(summary.Providers, updated)
			positions[provider] = len(summary.Providers) - 1
		}
		results[i].UnlockSummary = models.BuildUnlockSummaryJSON(summary)
	}
}

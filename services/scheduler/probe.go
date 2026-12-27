package scheduler

import (
	"context"
	"fmt"
	"time"

	"sublink/constants"
	"sublink/internal/probewire"
	"sublink/models"
	"sublink/services/mihomo"
	"sublink/services/probe"
)

type probeRun struct {
	*probe.Session
	latency, downloads map[int]probewire.Result
}

func remoteChecks(ctx context.Context, s *probe.Session, nodes []models.Node, fronts map[int]int, download bool) (*probeRun, error) {
	if download && (!s.Download || time.Now().Unix()-s.LastDownload < 48*3600) {
		return nil, fmt.Errorf("远程下载未启用或仍在 48 小时冷却期")
	}
	jobs := make([]probewire.Job, 0, len(nodes))
	for _, n := range nodes {
		d, err := resolveTestDialer(n, fronts[n.SourceID])
		if err != nil || d.Link != "" || n.DialerProxyName != "" {
			return nil, fmt.Errorf("节点 %d 使用前置代理，请单独在主控检测", n.ID)
		}
		jobs = append(jobs, probewire.Job{ID: n.ID, Link: n.Link})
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
	r := &probeRun{Session: s, latency: latency}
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

func metadata(n models.Node, d mihomo.CheckDialer, country, quality bool, ipURL, qualityURL string) (string, *mihomo.QualityCheckResult) {
	if !country && !quality {
		return "", nil
	}
	p, err := mihomo.GetMihomoAdapterForCheck(n.Link, d)
	if err != nil {
		return "", nil
	}
	defer func() { _ = p.Close() }()
	var ip string
	var q *mihomo.QualityCheckResult
	if country {
		ip = mihomo.FetchLandingIPWithAdapter(p, ipURL)
	}
	if quality {
		q = mihomo.FetchQualityWithAdapter(p, qualityURL)
	}
	return ip, q
}

func missingProviders(summary models.UnlockSummary) []string {
	var providers []string
	for _, v := range summary.Providers {
		if v.Status != models.UnlockStatusError {
			return nil
		}
		providers = append(providers, v.Provider)
	}
	return providers
}

func (r *probeRun) finish(ctx context.Context, nodes []models.Node, results []models.SpeedTestResult, unlock bool) error {
	links := map[int]string{}
	for _, n := range nodes {
		links[n.ID] = n.Link
	}
	var jobs []probewire.Job
	for _, v := range results {
		if r.Supplement && unlock && v.DelayStatus == constants.StatusSuccess {
			providers := missingProviders(models.ParseUnlockSummary(v.UnlockSummary))
			if len(providers) > 0 {
				jobs = append(jobs, probewire.Job{ID: v.NodeID, Link: links[v.NodeID], Providers: providers})
			}
		}
	}
	extra, err := r.Run(ctx, jobs)
	if err != nil {
		return err
	}
	for i, v := range results {
		current, found := models.GetNodeByID(v.NodeID)
		if !found || current.Link != links[v.NodeID] {
			return fmt.Errorf("节点已变更，忽略本批结果")
		}
		if report, ok := extra[v.NodeID]; ok {
			summary := models.ParseUnlockSummary(v.UnlockSummary)
			for idx, item := range summary.Providers {
				observed := report.Services[item.Provider]
				summary.Providers[idx] = models.UnlockProviderResult{Provider: item.Provider, Status: observed[0], Region: observed[1]}
			}
			results[i].UnlockSummary = models.BuildUnlockSummaryJSON(summary)
		}
	}
	return ctx.Err()
}

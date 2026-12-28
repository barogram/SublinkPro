package models

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"sublink/constants"

	"gorm.io/gorm"
)

const nodeCheckTimeLayout = "2006-01-02 15:04:05"

// ServiceCatalogData is the deterministic result of one catalog build.
type ServiceCatalogData struct {
	Policy      ServiceCatalogPolicy  `json:"policy"`
	GeneratedAt time.Time             `json:"generatedAt"`
	Summary     ServiceCatalogSummary `json:"summary"`
	Entries     []ServiceCatalogEntry `json:"entries"`
}

type catalogLine struct {
	node     Node
	id       int
	region   string
	exitType string
	locked   bool
	indexed  bool
}

func parseNodeCheckTime(value string) (time.Time, bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return time.Time{}, false
	}
	parsed, err := time.ParseInLocation(nodeCheckTimeLayout, value, time.Local)
	if err != nil {
		return time.Time{}, false
	}
	return parsed, true
}

func checkFresh(checkedAt string, maxAgeHours int, now time.Time) bool {
	parsed, ok := parseNodeCheckTime(checkedAt)
	if !ok {
		return false
	}
	if parsed.After(now.Add(5 * time.Minute)) {
		return false
	}
	return now.Sub(parsed) <= time.Duration(maxAgeHours)*time.Hour
}

// NodeCatalogFingerprint identifies a line's connection identity so a catalog
// entry cannot be applied after the underlying line is replaced.
func NodeCatalogFingerprint(node Node) string {
	if value := strings.TrimSpace(node.ContentHash); value != "" {
		return value
	}
	if value := strings.TrimSpace(node.LinkHash); value != "" {
		return value
	}
	if node.Link == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(node.Link))
	return hex.EncodeToString(sum[:])
}

func normalizeCatalogRegion(result UnlockProviderResult, fallback string) string {
	for _, value := range []string{result.Region, fallback} {
		code := strings.ToUpper(strings.TrimSpace(value))
		if len(code) == 2 && code[0] >= 'A' && code[0] <= 'Z' && code[1] >= 'A' && code[1] <= 'Z' {
			return code
		}
	}
	return ""
}

func catalogExitType(node Node) string {
	if node.QualityStatus != QualityStatusSuccess {
		return ""
	}
	switch node.QualityExitType {
	case QualityExitResidential, QualityExitBusiness, QualityExitDatacenter:
		return node.QualityExitType
	}
	if node.IsResidential {
		return QualityExitResidential
	}
	return QualityExitDatacenter
}

func catalogExitLabel(exitType string) string {
	switch exitType {
	case QualityExitResidential:
		return "家宽"
	case QualityExitBusiness:
		return "商业"
	case QualityExitDatacenter:
		return "机房"
	default:
		return ""
	}
}

func catalogLocked(node Node, policy ServiceCatalogPolicy) bool {
	for _, value := range policy.LockedSources {
		if strings.EqualFold(strings.TrimSpace(node.Source), strings.TrimSpace(value)) {
			return true
		}
	}
	for _, value := range policy.LockedGroups {
		if strings.EqualFold(strings.TrimSpace(node.Group), strings.TrimSpace(value)) {
			return true
		}
	}
	if len(policy.LockedTags) > 0 {
		locked := make(map[string]bool, len(policy.LockedTags))
		for _, value := range policy.LockedTags {
			locked[strings.TrimSpace(value)] = true
		}
		for _, tag := range node.GetTagNames() {
			if locked[strings.TrimSpace(tag)] {
				return true
			}
		}
	}
	return false
}

func unlockSummaryFresh(node Node, summary UnlockSummary, policy ServiceCatalogPolicy, now time.Time) bool {
	checkedAt := node.UnlockCheckAt
	if strings.TrimSpace(checkedAt) == "" {
		checkedAt = summary.UpdatedAt
	}
	return checkFresh(checkedAt, policy.MaxUnlockAgeHours, now)
}

func providerResult(summary UnlockSummary, provider string) (UnlockProviderResult, bool) {
	key := NormalizeUnlockProvider(provider)
	for _, result := range summary.Providers {
		if NormalizeUnlockProvider(result.Provider) == key {
			return result, true
		}
	}
	return UnlockProviderResult{}, false
}

func catalogProviderAvailable(summary UnlockSummary, provider, nodeRegion string) (UnlockProviderResult, string, bool) {
	result, ok := providerResult(summary, provider)
	if !ok || NormalizeUnlockStatus(result.Status) != UnlockStatusAvailable {
		return result, "", false
	}
	region := normalizeCatalogRegion(result, nodeRegion)
	if region == "" {
		return result, "", false
	}
	return result, region, true
}

type catalogServiceMatch struct {
	eligible   bool
	region     string
	manualOnly bool
	evidence   map[string]string
}

func matchCatalogService(node Node, summary UnlockSummary, service CatalogService, summaryFresh bool, policy ServiceCatalogPolicy, nodeRegion string) catalogServiceMatch {
	match := catalogServiceMatch{}
	primary, ok := providerResult(summary, service.Provider)
	if !ok {
		return match
	}
	if status := NormalizeUnlockStatus(primary.Status); status == UnlockStatusPartial || status == UnlockStatusReachable {
		match.manualOnly = true
	}
	if !summaryFresh {
		return match
	}
	primaryResult, region, ok := catalogProviderAvailable(summary, service.Provider, nodeRegion)
	if !ok {
		return match
	}
	evidence := map[string]string{service.Provider: primaryResult.Status + ":" + region}
	for _, required := range service.SupportProviders {
		result, requiredRegion, ok := catalogProviderAvailable(summary, required, nodeRegion)
		if !ok {
			return match
		}
		evidence[required] = result.Status + ":" + requiredRegion
	}
	for _, required := range service.NonCNProviders {
		result, requiredRegion, ok := catalogProviderAvailable(summary, required, nodeRegion)
		if !ok {
			return match
		}
		if requiredRegion == "CN" {
			return match
		}
		evidence[required] = result.Status + ":" + requiredRegion
	}
	if region == "CN" {
		return match
	}
	_ = policy
	match.eligible = true
	match.region = region
	match.evidence = evidence
	return match
}

func renderCatalogName(pattern, lockMarker string, locked bool, regionName, serviceLabel, exitLabel string, index int) string {
	lock := ""
	if locked {
		lock = lockMarker + " "
	}
	service := ""
	if serviceLabel != "" {
		service = serviceLabel + " "
	}
	exit := ""
	if exitLabel != "" {
		exit = exitLabel + " "
	}
	replacer := strings.NewReplacer(
		"{lock}", lock,
		"{region}", regionName,
		"{service}", service,
		"{exit}", exit,
		"{index}", fmt.Sprintf("%02d", index),
	)
	return strings.Join(strings.Fields(replacer.Replace(pattern)), " ")
}

func catalogRegionRank(region string, order []string) int {
	for i, code := range order {
		if code == region {
			return i
		}
	}
	return len(order)
}

func catalogExitRank(exitType string) int {
	switch exitType {
	case QualityExitResidential:
		return 0
	case QualityExitBusiness:
		return 1
	case QualityExitDatacenter:
		return 2
	default:
		return 3
	}
}

func sortCatalogLines(lines []catalogLine) {
	sort.SliceStable(lines, func(i, j int) bool {
		a, b := lines[i], lines[j]
		if a.locked != b.locked {
			return a.locked
		}
		if ra, rb := catalogExitRank(a.exitType), catalogExitRank(b.exitType); ra != rb {
			return ra < rb
		}
		if a.node.Speed != b.node.Speed {
			return a.node.Speed > b.node.Speed
		}
		if a.node.DelayTime != b.node.DelayTime {
			return a.node.DelayTime < b.node.DelayTime
		}
		return a.id < b.id
	})
}

func catalogRegionName(policy ServiceCatalogPolicy, region string) string {
	if name := strings.TrimSpace(policy.RegionNames[region]); name != "" {
		return name
	}
	return region
}

func makeCatalogEntry(line catalogLine, policy ServiceCatalogPolicy, service CatalogService, index int, evidence map[string]string) ServiceCatalogEntry {
	regionName := catalogRegionName(policy, line.region)
	exitLabel := catalogExitLabel(line.exitType)
	pattern := policy.GenericNamePattern
	label := ""
	if service.Key != "" {
		pattern = policy.ServiceNamePattern
		label = service.Label
	}
	return ServiceCatalogEntry{
		LineID:      line.id,
		Fingerprint: NodeCatalogFingerprint(line.node),
		Name:        renderCatalogName(pattern, policy.LockMarker, line.locked, regionName, label, exitLabel, index),
		Service:     service.Key,
		Region:      line.region,
		ExitType:    line.exitType,
		Locked:      line.locked,
		Index:       index,
		Source:      line.node.Source,
		Protocol:    line.node.Protocol,
		Group:       line.node.Group,
		Evidence:    evidence,
	}
}

func groupCatalogLines(lines []catalogLine, order []string) [][]catalogLine {
	byRegion := map[string][]catalogLine{}
	for _, line := range lines {
		byRegion[line.region] = append(byRegion[line.region], line)
	}
	regions := make([]string, 0, len(byRegion))
	for region := range byRegion {
		regions = append(regions, region)
	}
	sort.Slice(regions, func(i, j int) bool {
		ri, rj := catalogRegionRank(regions[i], order), catalogRegionRank(regions[j], order)
		if ri != rj {
			return ri < rj
		}
		return regions[i] < regions[j]
	})
	groups := make([][]catalogLine, 0, len(regions))
	for _, region := range regions {
		group := byRegion[region]
		sortCatalogLines(group)
		groups = append(groups, group)
	}
	return groups
}

// BuildServiceCatalog evaluates all registered lines against the policy and
// returns a deterministic generic list plus per-service lists.
func BuildServiceCatalog(nodes []Node, input ServiceCatalogPolicy, now time.Time) (ServiceCatalogData, error) {
	policy, err := NormalizeServiceCatalogPolicy(input)
	if err != nil {
		return ServiceCatalogData{}, err
	}
	data := ServiceCatalogData{
		Policy:      policy,
		GeneratedAt: now,
		Entries:     make([]ServiceCatalogEntry, 0),
		Summary: ServiceCatalogSummary{
			TotalLines: len(nodes),
			Services:   make([]ServiceCatalogServiceSummary, 0, len(policy.Services)),
		},
	}
	qualified := make([]catalogLine, 0, len(nodes))
	for _, node := range nodes {
		if strings.TrimSpace(node.Link) == "" || strings.TrimSpace(node.Protocol) == "" {
			data.Summary.Isolated++
			continue
		}
		if node.DelayStatus != constants.StatusSuccess {
			data.Summary.Unreachable++
			continue
		}
		if node.SpeedStatus != constants.StatusSuccess {
			data.Summary.NotMeasured++
			continue
		}
		if !checkFresh(node.SpeedCheckAt, policy.MaxSpeedAgeHours, now) {
			data.Summary.StaleSpeed++
			continue
		}
		thresholdKiBps := float64(policy.MinSpeedKiBps)
		if policy.MinSpeedKiBps > 0 && node.Speed*1024 < thresholdKiBps {
			data.Summary.LowSpeed++
			continue
		}
		region := strings.ToUpper(strings.TrimSpace(node.LinkCountry))
		if len(region) != 2 {
			region = ""
		}
		qualified = append(qualified, catalogLine{
			node:     node,
			id:       node.ID,
			region:   region,
			exitType: catalogExitType(node),
			locked:   catalogLocked(node, policy),
		})
	}
	data.Summary.Qualified = len(qualified)

	for _, group := range groupCatalogLines(qualified, policy.RegionOrder) {
		for index, line := range group {
			data.Entries = append(data.Entries, makeCatalogEntry(line, policy, CatalogService{}, index+1, nil))
		}
	}
	data.Summary.GenericEntries = len(data.Entries)

	for _, service := range policy.Services {
		summary := ServiceCatalogServiceSummary{Key: service.Key, Label: service.Label, Enabled: service.Enabled}
		entries := make([]ServiceCatalogEntry, 0)
		if service.Enabled {
			summary.ActualLines = len(qualified)
			matchedByRegion := map[string][]catalogLine{}
			evidenceByID := map[int]map[string]string{}
			for _, line := range qualified {
				summaryData := ParseUnlockSummary(line.node.UnlockSummary)
				fresh := unlockSummaryFresh(line.node, summaryData, policy, now)
				match := matchCatalogService(line.node, summaryData, service, fresh, policy, line.region)
				if match.manualOnly {
					summary.ManualOnly++
				}
				if !match.eligible {
					continue
				}
				item := line
				if match.region != "" {
					item.region = match.region
				}
				matchedByRegion[item.region] = append(matchedByRegion[item.region], item)
				evidenceByID[item.id] = match.evidence
			}
			regions := make([]string, 0, len(matchedByRegion))
			for region := range matchedByRegion {
				regions = append(regions, region)
			}
			sort.Slice(regions, func(i, j int) bool {
				ri, rj := catalogRegionRank(regions[i], policy.RegionOrder), catalogRegionRank(regions[j], policy.RegionOrder)
				if ri != rj {
					return ri < rj
				}
				return regions[i] < regions[j]
			})
			for _, region := range regions {
				group := matchedByRegion[region]
				sortCatalogLines(group)
				for index, line := range group {
					entries = append(entries, makeCatalogEntry(line, policy, service, index+1, evidenceByID[line.id]))
				}
			}
			summary.EntryCount = len(entries)
			summary.Missing = summary.ActualLines - summary.EntryCount
			if summary.Missing < 0 {
				summary.Missing = 0
			}
		}
		data.Summary.ServiceEntries += len(entries)
		data.Summary.Services = append(data.Summary.Services, summary)
		data.Entries = append(data.Entries, entries...)
	}
	data.Summary.TotalEntries = data.Summary.GenericEntries + data.Summary.ServiceEntries
	return data, nil
}

// ParseServiceCatalogSnapshot decodes a stored snapshot.
func ParseServiceCatalogSnapshot(row ServiceCatalogSnapshot) (ServiceCatalogPolicy, ServiceCatalogSummary, []ServiceCatalogEntry, error) {
	var policy ServiceCatalogPolicy
	var summary ServiceCatalogSummary
	var entries []ServiceCatalogEntry
	if err := json.Unmarshal([]byte(row.PolicyJSON), &policy); err != nil {
		return policy, summary, nil, err
	}
	if err := json.Unmarshal([]byte(row.SummaryJSON), &summary); err != nil {
		return policy, summary, nil, err
	}
	if err := json.Unmarshal([]byte(row.EntriesJSON), &entries); err != nil {
		return policy, summary, nil, err
	}
	if entries == nil {
		entries = []ServiceCatalogEntry{}
	}
	return policy, summary, entries, nil
}

// ExpandServiceCatalogNodes expands an opt-in subscription's filtered nodes
// into the active catalog's generic and service aliases. Lines whose identity
// changed after publication are skipped instead of carrying over a stale name.
func ExpandServiceCatalogNodes(nodes []Node) ([]Node, bool, error) {
	row, err := ActiveServiceCatalogSnapshot()
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, false, nil
		}
		return nil, false, err
	}
	_, _, entries, err := ParseServiceCatalogSnapshot(row)
	if err != nil {
		return nil, false, errors.New("服务名单快照损坏")
	}
	byID := make(map[int]Node, len(nodes))
	for _, node := range nodes {
		byID[node.ID] = node
	}
	expanded := make([]Node, 0, len(entries))
	for _, entry := range entries {
		node, ok := byID[entry.LineID]
		if !ok || NodeCatalogFingerprint(node) != entry.Fingerprint {
			continue
		}
		node.CatalogName = entry.Name
		expanded = append(expanded, node)
	}
	return expanded, true, nil
}

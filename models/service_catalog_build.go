package models

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"sublink/constants"
	"sublink/node/protocol"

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
// entry cannot be applied after the underlying line or its dialer chain changes.
func NodeCatalogFingerprint(node Node) string {
	base := strings.TrimSpace(node.ContentHash)
	if base == "" {
		base = strings.TrimSpace(node.LinkHash)
	}
	if base == "" {
		if node.Link == "" {
			return ""
		}
		sum := sha256.Sum256([]byte(node.Link))
		base = hex.EncodeToString(sum[:])
	}
	chain := strings.TrimSpace(node.DialerProxyName) + "|" + strings.TrimSpace(node.DialerProxyMode) + "|" + strconv.Itoa(node.DialerProxyNodeID)
	sum := sha256.Sum256([]byte(base + "|" + chain))
	return hex.EncodeToString(sum[:])
}

func normalizeRegionCode(value string) string {
	code := strings.ToUpper(strings.TrimSpace(value))
	if len(code) == 2 && code[0] >= 'A' && code[0] <= 'Z' && code[1] >= 'A' && code[1] <= 'Z' {
		return code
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

// providerResult returns the evidence for one provider. When the policy
// pins an executor, evidence from another location is never substituted.
func providerResult(summary UnlockSummary, provider, executor string) (UnlockProviderResult, bool) {
	key := NormalizeUnlockProvider(provider)
	executor = strings.TrimSpace(executor)
	var first UnlockProviderResult
	found := false
	for _, result := range summary.Providers {
		if NormalizeUnlockProvider(result.Provider) != key {
			continue
		}
		if executor != "" {
			if strings.EqualFold(strings.TrimSpace(result.Executor), executor) {
				return result, true
			}
			continue
		}
		if !found {
			first, found = result, true
		}
	}
	if executor == "" && found {
		return first, true
	}
	return UnlockProviderResult{}, false
}

func providerCheckedAt(node Node, summary UnlockSummary, result UnlockProviderResult) string {
	if value := strings.TrimSpace(result.CheckedAt); value != "" {
		return value
	}
	if value := strings.TrimSpace(node.UnlockCheckAt); value != "" {
		return value
	}
	return strings.TrimSpace(summary.UpdatedAt)
}

// providerEvidenceFresh validates one provider record independently so a fresh
// home receipt can stand on its own timestamps even when node-level metadata
// came from another executor.
func providerEvidenceFresh(node Node, summary UnlockSummary, result UnlockProviderResult, policy ServiceCatalogPolicy, now time.Time) bool {
	checkedAt, ok := parseNodeCheckTime(providerCheckedAt(node, summary, result))
	if !ok || checkedAt.After(now.Add(5*time.Minute)) {
		return false
	}
	if now.Sub(checkedAt) > time.Duration(policy.MaxUnlockAgeHours)*time.Hour {
		return false
	}
	if value := strings.TrimSpace(result.ExpiresAt); value != "" {
		expiresAt, ok := parseNodeCheckTime(value)
		if !ok || now.After(expiresAt) {
			return false
		}
	}
	return true
}

func providerExpiry(node Node, summary UnlockSummary, result UnlockProviderResult, policy ServiceCatalogPolicy) time.Time {
	checkedAt, ok := parseNodeCheckTime(providerCheckedAt(node, summary, result))
	if !ok {
		return time.Time{}
	}
	expiry := checkedAt.Add(time.Duration(policy.MaxUnlockAgeHours) * time.Hour)
	if value := strings.TrimSpace(result.ExpiresAt); value != "" {
		declared, ok := parseNodeCheckTime(value)
		if !ok || declared.Before(expiry) {
			return declared
		}
	}
	return expiry
}

func earlierExpiry(current, candidate time.Time) time.Time {
	if candidate.IsZero() {
		return current
	}
	if current.IsZero() || candidate.Before(current) {
		return candidate
	}
	return current
}

type catalogServiceMatch struct {
	eligible   bool
	region     string
	manualOnly bool
	evidence   map[string]string
	expiresAt  time.Time
}

func matchCatalogService(node Node, summary UnlockSummary, service CatalogService, policy ServiceCatalogPolicy, now time.Time) catalogServiceMatch {
	match := catalogServiceMatch{}
	primary, ok := providerResult(summary, service.Provider, policy.EvidenceExecutor)
	if !ok {
		return match
	}
	if !providerEvidenceFresh(node, summary, primary, policy, now) {
		return match
	}
	primaryStatus := NormalizeUnlockStatus(primary.Status)
	primaryRegion := normalizeRegionCode(primary.Region)
	if primaryStatus == UnlockStatusPartial || primaryStatus == UnlockStatusReachable {
		match.manualOnly = true
		match.region = primaryRegion
		match.evidence = map[string]string{service.Provider: primaryStatus + ":" + primaryRegion}
		match.expiresAt = providerExpiry(node, summary, primary, policy)
		return match
	}
	if primaryStatus != UnlockStatusAvailable {
		return match
	}
	if primaryRegion == "" || primaryRegion == "CN" {
		return match
	}
	evidence := map[string]string{service.Provider: primaryStatus + ":" + primaryRegion}
	expiry := providerExpiry(node, summary, primary, policy)
	checkRequired := func(provider string, requireRegion, requireNonCN bool) bool {
		result, ok := providerResult(summary, provider, policy.EvidenceExecutor)
		if !ok || NormalizeUnlockStatus(result.Status) != UnlockStatusAvailable {
			return false
		}
		if !providerEvidenceFresh(node, summary, result, policy, now) {
			return false
		}
		region := normalizeRegionCode(result.Region)
		if (requireRegion || requireNonCN) && region == "" {
			return false
		}
		if requireNonCN && region == "CN" {
			return false
		}
		evidence[provider] = NormalizeUnlockStatus(result.Status) + ":" + region
		expiry = earlierExpiry(expiry, providerExpiry(node, summary, result, policy))
		return true
	}
	for _, required := range service.SupportProviders {
		if !checkRequired(required, false, false) {
			return match
		}
	}
	for _, required := range service.NonCNProviders {
		if !checkRequired(required, false, true) {
			return match
		}
	}
	match.eligible = true
	match.region = primaryRegion
	match.evidence = evidence
	match.expiresAt = expiry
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

func catalogServiceByKey(policy ServiceCatalogPolicy, key string) (CatalogService, bool) {
	for _, service := range policy.Services {
		if service.Key == key {
			return service, true
		}
	}
	return CatalogService{}, false
}

func lineExpiresAt(line catalogLine, policy ServiceCatalogPolicy) string {
	var expiry time.Time
	if checkedAt, ok := parseNodeCheckTime(line.node.LatencyCheckAt); ok {
		expiry = earlierExpiry(expiry, checkedAt.Add(time.Duration(policy.MaxConnectivityAgeHours)*time.Hour))
	}
	if checkedAt, ok := parseNodeCheckTime(line.node.SpeedCheckAt); ok {
		expiry = earlierExpiry(expiry, checkedAt.Add(time.Duration(policy.MaxSpeedAgeHours)*time.Hour))
	}
	if expiry.IsZero() {
		return ""
	}
	return expiry.Format(nodeCheckTimeLayout)
}

func makeCatalogEntry(line catalogLine, policy ServiceCatalogPolicy, service CatalogService, index int, evidence map[string]string, expiresAt string) ServiceCatalogEntry {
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
		ExpiresAt:   expiresAt,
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

func qualifyCatalogLine(node Node, policy ServiceCatalogPolicy, now time.Time) (catalogLine, string) {
	// A bundled node has more than one link under one identity; it cannot be
	// named as one line without dropping or duplicating references.
	if strings.TrimSpace(node.Link) == "" || strings.TrimSpace(node.Protocol) == "" || len(SplitNodeOutputLinks(node.Link)) != 1 {
		return catalogLine{}, "isolated"
	}
	if node.DelayStatus != constants.StatusSuccess {
		return catalogLine{}, "unreachable"
	}
	if !checkFresh(node.LatencyCheckAt, policy.MaxConnectivityAgeHours, now) {
		return catalogLine{}, "staleConnectivity"
	}
	if node.SpeedStatus != constants.StatusSuccess {
		return catalogLine{}, "notMeasured"
	}
	if !checkFresh(node.SpeedCheckAt, policy.MaxSpeedAgeHours, now) {
		return catalogLine{}, "staleSpeed"
	}
	if policy.MinSpeedKiBps > 0 && node.Speed*1024 < float64(policy.MinSpeedKiBps) {
		return catalogLine{}, "lowSpeed"
	}
	region := normalizeRegionCode(node.LinkCountry)
	if region == "" {
		return catalogLine{}, "isolated"
	}
	return catalogLine{
		node:     node,
		id:       node.ID,
		region:   region,
		exitType: catalogExitType(node),
		locked:   catalogLocked(node, policy),
	}, "qualified"
}

func catalogReceiptUsable(status string) bool {
	switch NormalizeUnlockStatus(status) {
	case UnlockStatusAvailable, UnlockStatusPartial, UnlockStatusReachable, UnlockStatusRestricted, UnlockStatusUnsupported:
		return true
	}
	return false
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
		line, state := qualifyCatalogLine(node, policy, now)
		switch state {
		case "isolated":
			data.Summary.Isolated++
		case "unreachable":
			data.Summary.Unreachable++
		case "staleConnectivity":
			data.Summary.StaleConnectivity++
		case "notMeasured":
			data.Summary.NotMeasured++
		case "staleSpeed":
			data.Summary.StaleSpeed++
		case "lowSpeed":
			data.Summary.LowSpeed++
		case "qualified":
			qualified = append(qualified, line)
		}
	}
	data.Summary.Qualified = len(qualified)

	for _, group := range groupCatalogLines(qualified, policy.RegionOrder) {
		for index, line := range group {
			data.Entries = append(data.Entries, makeCatalogEntry(line, policy, CatalogService{}, index+1, nil, lineExpiresAt(line, policy)))
		}
	}
	data.Summary.GenericEntries = len(data.Entries)

	for _, service := range policy.Services {
		summary := ServiceCatalogServiceSummary{Key: service.Key, Label: service.Label, Enabled: service.Enabled}
		entries := make([]ServiceCatalogEntry, 0)
		if service.Enabled {
			summary.PlannedLines = len(qualified)
			matchedByRegion := map[string][]catalogLine{}
			evidenceByID := map[int]map[string]string{}
			expiryByID := map[int]string{}
			manualIDs := make([]int, 0)
			for _, line := range qualified {
				summaryData := ParseUnlockSummary(line.node.UnlockSummary)
				if result, ok := providerResult(summaryData, service.Provider, policy.EvidenceExecutor); ok {
					summary.ActualLines++
					if catalogReceiptUsable(result.Status) && providerEvidenceFresh(line.node, summaryData, result, policy, now) {
						summary.ValidReceipts++
					}
				}
				match := matchCatalogService(line.node, summaryData, service, policy, now)
				if match.manualOnly {
					manualIDs = append(manualIDs, line.id)
					continue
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
				if match.expiresAt.IsZero() {
					expiryByID[item.id] = ""
				} else {
					expiryByID[item.id] = match.expiresAt.Format(nodeCheckTimeLayout)
				}
			}
			sort.Ints(manualIDs)
			summary.ManualOnly = len(manualIDs)
			if len(manualIDs) > 0 {
				summary.ManualLineIDs = manualIDs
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
					entries = append(entries, makeCatalogEntry(line, policy, service, index+1, evidenceByID[line.id], expiryByID[line.id]))
				}
			}
			summary.EntryCount = len(entries)
			summary.Missing = summary.PlannedLines - summary.EntryCount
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

type expandedCatalogEntry struct {
	entry ServiceCatalogEntry
	line  catalogLine
}

// ExpandServiceCatalogNodes delivers the active catalog to one already
// filtered subscription. Eligibility is revalidated at delivery time, removed
// lines are revoked, and each (service, region) group is renumbered from 01
// after subscription and client filtering.
func ExpandServiceCatalogNodes(nodes []Node, client string) ([]Node, bool, error) {
	row, err := ActiveServiceCatalogSnapshot()
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, false, nil
		}
		return nil, false, err
	}
	policy, _, entries, err := ParseServiceCatalogSnapshot(row)
	if err != nil {
		return nil, false, errors.New("服务名单快照损坏")
	}
	policy, err = NormalizeServiceCatalogPolicy(policy)
	if err != nil {
		return nil, false, err
	}
	now := time.Now()
	byID := make(map[int]Node, len(nodes))
	for _, node := range nodes {
		byID[node.ID] = node
	}
	type groupKey struct {
		service string
		region  string
	}
	groups := map[groupKey][]expandedCatalogEntry{}
	order := make([]groupKey, 0)
	seenLine := map[groupKey]map[int]bool{}
	for _, entry := range entries {
		node, ok := byID[entry.LineID]
		if !ok || NodeCatalogFingerprint(node) != entry.Fingerprint {
			continue
		}
		if client != "" && !protocol.SupportsClientForLink(node.Link, client) {
			continue
		}
		line, state := qualifyCatalogLine(node, policy, now)
		if state != "qualified" {
			continue
		}
		if entry.ExitType != line.exitType || entry.Locked != line.locked {
			continue
		}
		if entry.Service == "" {
			if entry.Region != line.region {
				continue
			}
		} else {
			service, ok := catalogServiceByKey(policy, entry.Service)
			if !ok || !service.Enabled {
				continue
			}
			summaryData := ParseUnlockSummary(node.UnlockSummary)
			match := matchCatalogService(node, summaryData, service, policy, now)
			if !match.eligible || match.region != entry.Region {
				continue
			}
			line.region = match.region
		}
		if value := strings.TrimSpace(entry.ExpiresAt); value != "" {
			expiresAt, ok := parseNodeCheckTime(value)
			if !ok || now.After(expiresAt) {
				continue
			}
		}
		key := groupKey{service: entry.Service, region: line.region}
		if seenLine[key] == nil {
			seenLine[key] = map[int]bool{}
		}
		if seenLine[key][line.id] {
			continue
		}
		seenLine[key][line.id] = true
		if _, exists := groups[key]; !exists {
			order = append(order, key)
		}
		groups[key] = append(groups[key], expandedCatalogEntry{entry: entry, line: line})
	}

	expanded := make([]Node, 0)
	for _, key := range order {
		service, _ := catalogServiceByKey(policy, key.service)
		for index, item := range groups[key] {
			line := item.line
			pattern := policy.GenericNamePattern
			label := ""
			if key.service != "" {
				pattern = policy.ServiceNamePattern
				label = service.Label
			}
			node := byID[line.id]
			node.CatalogName = renderCatalogName(pattern, policy.LockMarker, line.locked, catalogRegionName(policy, line.region), label, catalogExitLabel(line.exitType), index+1)
			expanded = append(expanded, node)
		}
	}
	return expanded, true, nil
}

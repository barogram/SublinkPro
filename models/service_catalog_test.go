package models

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"sublink/database"
	"sublink/internal/testutil"
)

func catalogTestSummary(nowStr string, providers map[string][2]string) string {
	results := make([]UnlockProviderResult, 0, len(providers))
	for provider, value := range providers {
		results = append(results, UnlockProviderResult{Provider: provider, Status: value[0], Region: value[1]})
	}
	data, _ := json.Marshal(UnlockSummary{Providers: results, UpdatedAt: nowStr})
	return string(data)
}

func baseCatalogNode(id int, region string, now time.Time, providers map[string][2]string) Node {
	stamp := now.Format(nodeCheckTimeLayout)
	return Node{
		ID:             id,
		Link:           fmt.Sprintf("vless://fixture-%d@example.invalid:443", id),
		Protocol:       "vless",
		LinkCountry:    region,
		Source:         "fixture",
		DelayStatus:    "success",
		SpeedStatus:    "success",
		Speed:          0.5,
		DelayTime:      80,
		SpeedCheckAt:   stamp,
		LatencyCheckAt: stamp,
		UnlockCheckAt:  stamp,
		UnlockSummary:  catalogTestSummary(stamp, providers),
		QualityStatus:  QualityStatusUntested,
	}
}

func TestServiceCatalogBuild180To800Aliases(t *testing.T) {
	now := time.Date(2026, 12, 28, 17, 0, 0, 0, time.Local)
	regions := []string{"US", "JP", "SG"}
	nodes := make([]Node, 0, 180)
	for i := 1; i <= 180; i++ {
		region := regions[(i-1)%len(regions)]
		providers := map[string][2]string{
			"youtube_premium": {"available", region},
			"google_region":   {"available", region},
			"google_search":   {"available", region},
			"openai":          {"available", region},
			"gemini":          {"available", region},
		}
		if i <= 80 {
			providers["claude"] = [2]string{"available", region}
		}
		node := baseCatalogNode(i, region, now, providers)
		if i == 1 {
			node.Source = "self"
			node.QualityStatus = QualityStatusSuccess
			node.IsResidential = true
		}
		nodes = append(nodes, node)
	}
	policy := DefaultServiceCatalogPolicy()
	policy.MinSpeedKiBps = 256
	policy.LockedSources = []string{"self"}
	policy.Services = []CatalogService{
		{Key: "youtube", Label: "YouTube", Provider: "youtube_premium", NonCNProviders: []string{"google_region"}, Enabled: true},
		{Key: "google", Label: "Google", Provider: "google_region", SupportProviders: []string{"google_search"}, NonCNProviders: []string{"google_region"}, Enabled: true},
		{Key: "openai", Label: "OpenAI", Provider: "openai", Enabled: true},
		{Key: "gemini", Label: "Gemini", Provider: "gemini", Enabled: true},
		{Key: "claude", Label: "Claude", Provider: "claude", Enabled: true},
	}
	data, err := BuildServiceCatalog(nodes, policy, now)
	if err != nil {
		t.Fatalf("BuildServiceCatalog failed: %v", err)
	}
	if data.Summary.TotalLines != 180 || data.Summary.Qualified != 180 {
		t.Fatalf("summary = %+v", data.Summary)
	}
	if data.Summary.GenericEntries != 180 || data.Summary.ServiceEntries != 800 || data.Summary.TotalEntries != 980 {
		t.Fatalf("entry counts generic=%d service=%d total=%d, want 180/800/980", data.Summary.GenericEntries, data.Summary.ServiceEntries, data.Summary.TotalEntries)
	}
	serviceCounts := map[string]int{}
	for _, s := range data.Summary.Services {
		serviceCounts[s.Key] = s.EntryCount
		if s.Key == "claude" && (s.EntryCount != 80 || s.Missing != 100) {
			t.Fatalf("claude summary = %+v", s)
		}
	}
	for _, key := range []string{"youtube", "google", "openai", "gemini"} {
		if serviceCounts[key] != 180 {
			t.Fatalf("%s entries = %d, want 180", key, serviceCounts[key])
		}
	}
	byName := map[string]ServiceCatalogEntry{}
	for _, entry := range data.Entries {
		if entry.Fingerprint == "" || entry.Name == "" {
			t.Fatalf("incomplete entry: %+v", entry)
		}
		if _, dup := byName[entry.Name]; dup {
			t.Fatalf("duplicate name %q", entry.Name)
		}
		byName[entry.Name] = entry
	}
	locked, ok := byName["🔒 美国 YouTube 家宽 01"]
	if !ok {
		t.Fatalf("missing locked YouTube entry; sample names: %v", sampleCatalogNames(data.Entries))
	}
	if locked.LineID != 1 || locked.Index != 1 || locked.ExitType != QualityExitResidential || !locked.Locked {
		t.Fatalf("locked entry = %+v", locked)
	}
	if _, ok := byName["🔒 美国 家宽 01"]; !ok {
		t.Fatal("missing locked generic entry")
	}
	if _, ok := byName["美国 YouTube 家宽 01"]; ok {
		t.Fatal("locked entry should not also produce an unlocked name")
	}
	// Locked line occupies 01; the next unlocked US line is 02.
	if _, ok := byName["美国 YouTube 02"]; !ok {
		t.Fatalf("missing unlocked US YouTube 02; got %v", sampleCatalogNames(data.Entries))
	}
	for _, entry := range data.Entries {
		if entry.Service == "youtube" {
			if entry.Evidence["youtube_premium"] == "" || entry.Evidence["google_region"] == "" {
				t.Fatalf("youtube evidence incomplete: %+v", entry)
			}
		}
	}
}

func sampleCatalogNames(entries []ServiceCatalogEntry) []string {
	out := make([]string, 0, 12)
	for i, entry := range entries {
		if i >= 12 {
			break
		}
		out = append(out, entry.Name)
	}
	return out
}

func TestServiceCatalogSpeedBoundaryAndStates(t *testing.T) {
	now := time.Date(2026, 12, 28, 17, 0, 0, 0, time.Local)
	stamp := now.Format(nodeCheckTimeLayout)
	providers := map[string][2]string{"openai": {"available", "US"}}
	nodes := []Node{
		baseCatalogNode(1, "US", now, providers),
		baseCatalogNode(2, "US", now, providers),
		baseCatalogNode(3, "US", now, providers),
		baseCatalogNode(4, "US", now, providers),
		baseCatalogNode(5, "US", now, providers),
		baseCatalogNode(6, "US", now, providers),
	}
	nodes[0].Speed = 0.25        // exactly 256 KiB/s
	nodes[1].Speed = 0.249953125 // just below 256 KiB/s
	nodes[2].SpeedStatus = "error"
	nodes[3].SpeedCheckAt = now.Add(-49 * time.Hour).Format(nodeCheckTimeLayout)
	nodes[4].DelayStatus = "timeout"
	nodes[5].Link = ""
	policy := DefaultServiceCatalogPolicy()
	policy.MinSpeedKiBps = 256
	policy.Services = []CatalogService{{Key: "openai", Label: "OpenAI", Provider: "openai", Enabled: true}}
	data, err := BuildServiceCatalog(nodes, policy, now)
	if err != nil {
		t.Fatalf("BuildServiceCatalog failed: %v", err)
	}
	got := data.Summary
	if got.Qualified != 1 || got.LowSpeed != 1 || got.NotMeasured != 1 || got.StaleSpeed != 1 || got.Unreachable != 1 || got.Isolated != 1 {
		t.Fatalf("summary = %+v", got)
	}
	if got.GenericEntries != 1 || got.ServiceEntries != 1 {
		t.Fatalf("entries generic=%d service=%d, want 1/1", got.GenericEntries, got.ServiceEntries)
	}
	if data.Entries[0].LineID != 1 && data.Entries[len(data.Entries)-1].LineID != 1 {
		t.Fatalf("equal threshold line should qualify: %+v", data.Entries)
	}
	_ = stamp
}

func TestServiceCatalogRequiresCompleteEvidence(t *testing.T) {
	now := time.Date(2026, 12, 28, 17, 0, 0, 0, time.Local)
	stale := now.Add(-49 * time.Hour).Format(nodeCheckTimeLayout)
	policy := DefaultServiceCatalogPolicy()
	policy.Services = []CatalogService{
		{Key: "youtube", Label: "YouTube", Provider: "youtube_premium", NonCNProviders: []string{"google_region"}, Enabled: true},
		{Key: "google", Label: "Google", Provider: "google_region", SupportProviders: []string{"google_search"}, NonCNProviders: []string{"google_region"}, Enabled: true},
		{Key: "gemini", Label: "Gemini", Provider: "gemini", Enabled: true},
		{Key: "openai", Label: "OpenAI", Provider: "openai", Enabled: true},
	}
	nodes := []Node{
		baseCatalogNode(1, "US", now, map[string][2]string{
			"youtube_premium": {"available", "US"},
			"google_region":   {"restricted", "CN"},
		}),
		baseCatalogNode(2, "JP", now, map[string][2]string{
			"youtube_premium": {"available", "JP"},
			"google_region":   {"available", "JP"},
			"google_search":   {"unknown", "JP"},
		}),
		baseCatalogNode(3, "US", now, map[string][2]string{
			"google_region": {"available", "US"},
			"google_search": {"available", "US"},
		}),
		baseCatalogNode(4, "US", now, map[string][2]string{
			"gemini": {"partial", "US"},
		}),
		baseCatalogNode(5, "US", now, map[string][2]string{
			"openai": {"available", "US"},
		}),
	}
	nodes[4].UnlockCheckAt = stale
	// Region used for naming comes from the service result, not the link's
	// default country.
	nodes[1].LinkCountry = "US"
	data, err := BuildServiceCatalog(nodes, policy, now)
	if err != nil {
		t.Fatalf("BuildServiceCatalog failed: %v", err)
	}
	names := map[string]ServiceCatalogEntry{}
	for _, entry := range data.Entries {
		names[entry.Name] = entry
	}
	if _, ok := names["美国 YouTube 01"]; ok {
		t.Fatal("YouTube must not pass when Google region is CN")
	}
	if _, ok := names["日本 YouTube 01"]; !ok {
		t.Fatalf("expected 日本 YouTube 01; got %v", sampleCatalogNames(data.Entries))
	}
	if _, ok := names["美国 Google 01"]; !ok {
		t.Fatalf("expected 美国 Google 01; got %v", sampleCatalogNames(data.Entries))
	}
	if _, ok := names["美国 OpenAI 01"]; ok {
		t.Fatal("stale unlock evidence must not produce a name")
	}
	byService := map[string]ServiceCatalogServiceSummary{}
	for _, item := range data.Summary.Services {
		byService[item.Key] = item
	}
	if byService["openai"].EntryCount != 0 {
		t.Fatalf("openai summary = %+v", byService["openai"])
	}
	if byService["gemini"].ManualOnly != 1 || byService["gemini"].EntryCount != 0 {
		t.Fatalf("gemini summary = %+v, want manualOnly=1 entry=0", byService["gemini"])
	}
	if byService["google"].EntryCount != 1 {
		t.Fatalf("google summary = %+v, want 1 entry", byService["google"])
	}
}

func TestServiceCatalogSnapshotPersistenceAndExpansion(t *testing.T) {
	db := testutil.OpenMemoryDB(t, "service_catalog")
	oldDB, oldDialect := database.DB, database.Dialect
	database.DB, database.Dialect = db, database.DialectSQLite
	t.Cleanup(func() {
		database.DB, database.Dialect = oldDB, oldDialect
		testutil.CloseDB(t, db)
	})
	if err := db.AutoMigrate(&ServiceCatalogSnapshot{}); err != nil {
		t.Fatalf("migrate snapshot: %v", err)
	}

	now := time.Date(2026, 12, 28, 17, 0, 0, 0, time.Local)
	nodes := []Node{
		baseCatalogNode(7, "US", now, map[string][2]string{"openai": {"available", "US"}}),
		baseCatalogNode(8, "JP", now, map[string][2]string{"openai": {"available", "JP"}}),
	}
	policy := DefaultServiceCatalogPolicy()
	policy.Services = []CatalogService{{Key: "openai", Label: "OpenAI", Provider: "openai", Enabled: true}}
	data, err := BuildServiceCatalog(nodes, policy, now)
	if err != nil {
		t.Fatal(err)
	}
	snap, err := SaveServiceCatalogSnapshot(data.Policy, data.Summary, data.Entries, "tester")
	if err != nil {
		t.Fatalf("save snapshot: %v", err)
	}
	if snap.Version != 1 || !snap.Active {
		t.Fatalf("snapshot = %+v", snap)
	}
	if _, err := SaveServiceCatalogSnapshot(data.Policy, data.Summary, data.Entries, "tester"); err != nil {
		t.Fatalf("save second snapshot: %v", err)
	}
	rows, err := ListServiceCatalogSnapshots()
	if err != nil || len(rows) != 2 || rows[0].Version != 2 || !rows[0].Active || rows[1].Active {
		t.Fatalf("versions = %+v, err=%v", rows, err)
	}
	expanded, found, err := ExpandServiceCatalogNodes(nodes, "")
	if err != nil || !found {
		t.Fatalf("expand found=%v err=%v", found, err)
	}
	if len(expanded) != 4 {
		t.Fatalf("expanded entries = %d, want 4", len(expanded))
	}
	names := map[string]int{}
	for _, node := range expanded {
		if node.CatalogName == "" {
			t.Fatalf("missing catalog name: %+v", node)
		}
		names[node.CatalogName]++
	}
	if names["美国 OpenAI 01"] != 1 || names["日本 OpenAI 01"] != 1 || names["美国 01"] != 1 || names["日本 01"] != 1 {
		t.Fatalf("unexpected names: %v", names)
	}
	changed := append([]Node{}, nodes...)
	changed[0].Link = "vless://changed@example.invalid:443"
	expanded, found, err = ExpandServiceCatalogNodes(changed, "")
	if err != nil || !found {
		t.Fatalf("expand changed found=%v err=%v", found, err)
	}
	for _, node := range expanded {
		if node.ID == 7 {
			t.Fatalf("changed line must not keep a catalog alias: %+v", node)
		}
	}
	changed[1].DialerProxyNodeID = 9
	expanded, found, err = ExpandServiceCatalogNodes(changed, "")
	if err != nil || !found {
		t.Fatalf("expand chain found=%v err=%v", found, err)
	}
	for _, node := range expanded {
		if node.ID == 8 {
			t.Fatalf("chain change must not keep a catalog alias: %+v", node)
		}
	}
}

func TestCatalogNameOverridesNamingRule(t *testing.T) {
	nodes := []Node{{ID: 1, Name: "original", Link: "vless://fixture@example.invalid:443", CatalogName: "美国 YouTube 01"}}
	plan := BuildNodeNamePlan(nodes, "", "$Name", func(string) string { return "vless" })
	if got := plan.NodeNames[0]; got != "美国 YouTube 01" {
		t.Fatalf("planned name = %q", got)
	}
	if got := BuildNodeExportName(nodes[0], "original", "$Name", "vless", 1, 0); got != "美国 YouTube 01" {
		t.Fatalf("export name = %q", got)
	}
}

func setupServiceCatalogTestDB(t *testing.T) {
	t.Helper()
	db := testutil.OpenMemoryDB(t, "service_catalog_round2")
	oldDB, oldDialect := database.DB, database.Dialect
	database.DB, database.Dialect = db, database.DialectSQLite
	t.Cleanup(func() {
		database.DB, database.Dialect = oldDB, oldDialect
		testutil.CloseDB(t, db)
	})
	if err := db.AutoMigrate(&ServiceCatalogSnapshot{}); err != nil {
		t.Fatalf("migrate snapshot: %v", err)
	}
}

func publishCatalogFixture(t *testing.T, nodes []Node, policy ServiceCatalogPolicy, now time.Time) {
	t.Helper()
	data, err := BuildServiceCatalog(nodes, policy, now)
	if err != nil {
		t.Fatalf("build catalog: %v", err)
	}
	if _, err := SaveServiceCatalogSnapshot(data.Policy, data.Summary, data.Entries, "tester"); err != nil {
		t.Fatalf("save snapshot: %v", err)
	}
}

func expandedCatalogNames(expanded []Node) map[string]int {
	names := map[string]int{}
	for _, node := range expanded {
		names[node.CatalogName]++
	}
	return names
}

func TestServiceCatalogRenumbersAfterFinalFiltering(t *testing.T) {
	setupServiceCatalogTestDB(t)
	now := time.Date(2026, 12, 28, 18, 0, 0, 0, time.Local)
	policy := DefaultServiceCatalogPolicy()
	policy.Services = []CatalogService{{Key: "openai", Label: "OpenAI", Provider: "openai", Enabled: true}}
	nodes := []Node{
		baseCatalogNode(10, "US", now, map[string][2]string{"openai": {"available", "US"}}),
		baseCatalogNode(11, "US", now, map[string][2]string{"openai": {"available", "US"}}),
	}
	nodes[0].Link = "mieru://fixture-10@example.invalid:443"
	nodes[1].Link = "vless://fixture-11@example.invalid:443"
	publishCatalogFixture(t, nodes, policy, now)

	// Subscription filtering leaves only the second published line.
	onlySecond, found, err := ExpandServiceCatalogNodes(nodes[1:], "")
	if err != nil || !found {
		t.Fatalf("expand subscription filter found=%v err=%v", found, err)
	}
	names := expandedCatalogNames(onlySecond)
	if names["美国 01"] != 1 || names["美国 OpenAI 01"] != 1 || names["美国 OpenAI 02"] != 0 || names["美国 02"] != 0 {
		t.Fatalf("subscription-filtered names = %v", names)
	}
	for _, node := range onlySecond {
		if node.ID != 11 {
			t.Fatalf("unexpected line %d survived subscription filter", node.ID)
		}
	}

	// The client filter drops mieru for Surge, so the vless line takes 01.
	clashExpanded, _, err := ExpandServiceCatalogNodes(nodes, "clash")
	if err != nil {
		t.Fatalf("expand clash: %v", err)
	}
	if names := expandedCatalogNames(clashExpanded); names["美国 OpenAI 01"] != 1 || names["美国 OpenAI 02"] != 1 {
		t.Fatalf("clash names = %v", names)
	}
	surgeExpanded, _, err := ExpandServiceCatalogNodes(nodes, "surge")
	if err != nil {
		t.Fatalf("expand surge: %v", err)
	}
	surgeNames := expandedCatalogNames(surgeExpanded)
	if surgeNames["美国 OpenAI 01"] != 1 || surgeNames["美国 OpenAI 02"] != 0 || surgeNames["美国 01"] != 1 || surgeNames["美国 02"] != 0 {
		t.Fatalf("surge client filter names = %v", surgeNames)
	}
	for _, node := range surgeExpanded {
		if node.ID != 11 {
			t.Fatalf("surge should drop mieru line, got %d", node.ID)
		}
	}
}

func TestServiceCatalogExpansionRevokesInvalidatedQualification(t *testing.T) {
	setupServiceCatalogTestDB(t)
	now := time.Now()
	policy := DefaultServiceCatalogPolicy()
	policy.Services = []CatalogService{
		{Key: "youtube", Label: "YouTube", Provider: "youtube_premium", NonCNProviders: []string{"google_region"}, Enabled: true},
		{Key: "openai", Label: "OpenAI", Provider: "openai", Enabled: true},
	}
	nodes := []Node{baseCatalogNode(20, "US", now, map[string][2]string{
		"youtube_premium": {"available", "US"},
		"google_region":   {"available", "US"},
		"openai":          {"available", "US"},
	})}
	publishCatalogFixture(t, nodes, policy, now)

	good, _, err := ExpandServiceCatalogNodes(nodes, "")
	if err != nil {
		t.Fatal(err)
	}
	if names := expandedCatalogNames(good); names["美国 01"] != 1 || names["美国 YouTube 01"] != 1 || names["美国 OpenAI 01"] != 1 {
		t.Fatalf("baseline names = %v", names)
	}

	speedFailed := append([]Node{}, nodes...)
	speedFailed[0].SpeedStatus = "error"
	if expanded, _, err := ExpandServiceCatalogNodes(speedFailed, ""); err != nil || len(expanded) != 0 {
		t.Fatalf("speed failure must revoke every alias: %d %v", len(expanded), err)
	}
	connectivityFailed := append([]Node{}, nodes...)
	connectivityFailed[0].DelayStatus = "timeout"
	if expanded, _, err := ExpandServiceCatalogNodes(connectivityFailed, ""); err != nil || len(expanded) != 0 {
		t.Fatalf("connectivity timeout must revoke every alias: %d %v", len(expanded), err)
	}
	cleared := append([]Node{}, nodes...)
	cleared[0].UnlockSummary = ""
	clearedExpanded, _, err := ExpandServiceCatalogNodes(cleared, "")
	if err != nil {
		t.Fatal(err)
	}
	if names := expandedCatalogNames(clearedExpanded); names["美国 01"] != 1 || len(clearedExpanded) != 1 {
		t.Fatalf("cleared unlock summary must revoke service aliases: %v", names)
	}
	expired := append([]Node{}, nodes...)
	expired[0].UnlockCheckAt = now.Add(-49 * time.Hour).Format(nodeCheckTimeLayout)
	expiredExpanded, _, err := ExpandServiceCatalogNodes(expired, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(expiredExpanded) != 1 {
		t.Fatalf("expired service evidence must revoke service aliases: %v", expandedCatalogNames(expiredExpanded))
	}
	restricted := append([]Node{}, nodes...)
	restricted[0].UnlockSummary = catalogTestSummary(now.Format(nodeCheckTimeLayout), map[string][2]string{
		"youtube_premium": {"restricted", "US"},
		"google_region":   {"restricted", "US"},
		"openai":          {"restricted", "US"},
	})
	restrictedExpanded, _, err := ExpandServiceCatalogNodes(restricted, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(restrictedExpanded) != 1 {
		t.Fatalf("explicit restrictions must revoke service aliases: %v", expandedCatalogNames(restrictedExpanded))
	}

	// Re-activating an old snapshot copy with the original good entries must
	// not revive revoked evidence.
	oldPolicy, _, oldEntries, err := ParseServiceCatalogSnapshot(func() ServiceCatalogSnapshot {
		data, _ := BuildServiceCatalog(nodes, policy, now)
		row, _ := SaveServiceCatalogSnapshot(data.Policy, data.Summary, data.Entries, "tester")
		return row
	}())
	if err != nil {
		t.Fatal(err)
	}
	oldSummary := ServiceCatalogSummary{}
	if _, err := SaveServiceCatalogSnapshot(oldPolicy, oldSummary, oldEntries, "rollback"); err != nil {
		t.Fatal(err)
	}
	revoked, _, err := ExpandServiceCatalogNodes(restricted, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(revoked) != 1 || revoked[0].CatalogName != "美国 01" {
		t.Fatalf("old snapshot revived revoked aliases: %v", expandedCatalogNames(revoked))
	}
}

func TestServiceCatalogConnectivityAndRegionRequirements(t *testing.T) {
	now := time.Date(2026, 12, 28, 18, 0, 0, 0, time.Local)
	policy := DefaultServiceCatalogPolicy()
	policy.Services = []CatalogService{
		{Key: "youtube", Label: "YouTube", Provider: "youtube_premium", NonCNProviders: []string{"google_region"}, Enabled: true},
		{Key: "google", Label: "Google", Provider: "google_region", SupportProviders: []string{"google_search"}, NonCNProviders: []string{"google_region"}, Enabled: true},
	}
	staleConnectivity := baseCatalogNode(30, "US", now, map[string][2]string{
		"youtube_premium": {"available", "US"},
		"google_region":   {"available", "US"},
		"google_search":   {"available", "US"},
	})
	staleConnectivity.LatencyCheckAt = now.Add(-300 * time.Hour).Format(nodeCheckTimeLayout)
	missingRegions := baseCatalogNode(31, "US", now, map[string][2]string{
		"youtube_premium": {"available", ""},
		"google_region":   {"available", ""},
		"google_search":   {"available", ""},
	})
	googleWithoutSearchRegion := baseCatalogNode(32, "JP", now, map[string][2]string{
		"youtube_premium": {"available", "US"},
		"google_region":   {"available", "JP"},
		"google_search":   {"available", ""},
	})
	primaryMissingRegion := baseCatalogNode(33, "US", now, map[string][2]string{
		"youtube_premium": {"available", ""},
		"google_region":   {"available", "US"},
	})
	data, err := BuildServiceCatalog([]Node{staleConnectivity, missingRegions, googleWithoutSearchRegion, primaryMissingRegion}, policy, now)
	if err != nil {
		t.Fatal(err)
	}
	if data.Summary.StaleConnectivity != 1 || data.Summary.Qualified != 3 {
		t.Fatalf("summary = %+v", data.Summary)
	}
	names := map[string]ServiceCatalogEntry{}
	for _, entry := range data.Entries {
		names[entry.Name] = entry
		if entry.LineID == 30 {
			t.Fatal("300h stale connectivity must not qualify")
		}
		if entry.LineID == 31 && entry.Service != "" {
			t.Fatalf("empty service regions must not create formal service name: %+v", entry)
		}
		if entry.LineID == 33 && (entry.Service == "youtube" || entry.Service == "google") {
			t.Fatalf("missing primary region must not create service name: %+v", entry)
		}
	}
	// Google search has no region requirement of its own; the Google region
	// still comes from Maps+Play, while YouTube keeps its independent region.
	if _, ok := names["日本 Google 01"]; !ok {
		t.Fatalf("missing 日本 Google 01: %v", sampleCatalogNames(data.Entries))
	}
	if _, ok := names["美国 YouTube 01"]; !ok {
		t.Fatalf("missing 美国 YouTube 01: %v", sampleCatalogNames(data.Entries))
	}
	if _, ok := names["日本 YouTube 01"]; ok {
		t.Fatal("YouTube region must come from YouTube, not Google")
	}
	if _, ok := names["美国 Google 01"]; ok {
		t.Fatal("Google region must come from Google region evidence")
	}
}

func TestServiceCatalogStatsSeparatePlannedActualReceiptsManual(t *testing.T) {
	now := time.Date(2026, 12, 28, 18, 0, 0, 0, time.Local)
	policy := DefaultServiceCatalogPolicy()
	policy.Services = []CatalogService{
		{Key: "openai", Label: "OpenAI", Provider: "openai", Enabled: true},
		{Key: "gemini", Label: "Gemini", Provider: "gemini", Enabled: true},
	}
	available := baseCatalogNode(41, "US", now, map[string][2]string{"openai": {"available", "US"}})
	partial := baseCatalogNode(42, "US", now, map[string][2]string{"openai": {"partial", "US"}})
	noReceipt := baseCatalogNode(43, "US", now, nil)
	stalePartial := baseCatalogNode(44, "US", now, map[string][2]string{"gemini": {"partial", "US"}})
	stalePartial.UnlockCheckAt = now.Add(-49 * time.Hour).Format(nodeCheckTimeLayout)
	errorReceipt := baseCatalogNode(45, "US", now, map[string][2]string{"gemini": {"error", "US"}})
	data, err := BuildServiceCatalog([]Node{available, partial, noReceipt, stalePartial, errorReceipt}, policy, now)
	if err != nil {
		t.Fatal(err)
	}
	byKey := map[string]ServiceCatalogServiceSummary{}
	for _, item := range data.Summary.Services {
		byKey[item.Key] = item
	}
	openai := byKey["openai"]
	if openai.PlannedLines != 5 || openai.ActualLines != 2 || openai.ValidReceipts != 2 ||
		openai.EntryCount != 1 || openai.Missing != 4 || openai.ManualOnly != 1 ||
		len(openai.ManualLineIDs) != 1 || openai.ManualLineIDs[0] != 42 {
		t.Fatalf("openai summary = %+v", openai)
	}
	gemini := byKey["gemini"]
	if gemini.PlannedLines != 5 || gemini.ActualLines != 2 || gemini.ValidReceipts != 0 ||
		gemini.EntryCount != 0 || gemini.Missing != 5 || gemini.ManualOnly != 0 || len(gemini.ManualLineIDs) != 0 {
		t.Fatalf("gemini summary = %+v", gemini)
	}
}

func TestServiceCatalogSelectsEvidenceByExecutor(t *testing.T) {
	now := time.Date(2026, 12, 28, 18, 0, 0, 0, time.Local)
	stamp := now.Format(nodeCheckTimeLayout)
	withExecutor := func(id int, providers ...UnlockProviderResult) Node {
		node := baseCatalogNode(id, "US", now, nil)
		for i := range providers {
			providers[i].CheckedAt = stamp
			providers[i].ExpiresAt = now.Add(48 * time.Hour).Format(nodeCheckTimeLayout)
		}
		node.UnlockSummary = BuildUnlockSummaryJSON(UnlockSummary{Providers: providers, UpdatedAt: stamp})
		return node
	}
	nodes := []Node{
		withExecutor(51,
			UnlockProviderResult{Provider: "openai", Status: "available", Region: "US", Executor: "local"},
			UnlockProviderResult{Provider: "openai", Status: "restricted", Region: "US", Executor: "home"}),
		withExecutor(52,
			UnlockProviderResult{Provider: "openai", Status: "restricted", Region: "US", Executor: "local"},
			UnlockProviderResult{Provider: "openai", Status: "available", Region: "JP", Executor: "home"}),
	}
	policy := DefaultServiceCatalogPolicy()
	policy.Services = []CatalogService{{Key: "openai", Label: "OpenAI", Provider: "openai", Enabled: true}}
	serviceNames := func(executor string) []string {
		policy.EvidenceExecutor = executor
		data, err := BuildServiceCatalog(nodes, policy, now)
		if err != nil {
			t.Fatal(err)
		}
		names := make([]string, 0)
		for _, entry := range data.Entries {
			if entry.Service == "openai" {
				names = append(names, entry.Name)
			}
		}
		return names
	}
	if got := serviceNames("home"); len(got) != 1 || got[0] != "日本 OpenAI 01" {
		t.Fatalf("home evidence = %v, want [日本 OpenAI 01]", got)
	}
	if got := serviceNames("local"); len(got) != 1 || got[0] != "美国 OpenAI 01" {
		t.Fatalf("local evidence = %v, want [美国 OpenAI 01]", got)
	}
	if got := serviceNames("offline-executor"); len(got) != 0 {
		t.Fatalf("missing executor must not fall back to another location: %v", got)
	}
}

func TestServiceCatalogHandlesLargeNumberingAndBundledNodes(t *testing.T) {
	now := time.Date(2026, 12, 28, 18, 0, 0, 0, time.Local)
	nodes := make([]Node, 0, 106)
	for i := 1; i <= 105; i++ {
		node := baseCatalogNode(i, "US", now, map[string][2]string{"openai": {"available", "US"}})
		nodes = append(nodes, node)
	}
	bundled := baseCatalogNode(106, "US", now, map[string][2]string{"openai": {"available", "US"}})
	bundled.Link = "vless://one@example.invalid:443,vless://two@example.invalid:443"
	nodes = append(nodes, bundled)
	policy := DefaultServiceCatalogPolicy()
	policy.Services = []CatalogService{{Key: "openai", Label: "OpenAI", Provider: "openai", Enabled: true}}
	data, err := BuildServiceCatalog(nodes, policy, now)
	if err != nil {
		t.Fatal(err)
	}
	if data.Summary.Isolated != 1 || data.Summary.Qualified != 105 {
		t.Fatalf("summary = %+v", data.Summary)
	}
	got := map[string]bool{}
	for _, entry := range data.Entries {
		if entry.LineID == 106 {
			t.Fatal("bundled multi-link node must stay isolated")
		}
		got[entry.Name] = true
	}
	if !got["美国 OpenAI 105"] || !got["美国 105"] {
		t.Fatalf("three-digit numbering missing; sample=%v", sampleCatalogNames(data.Entries[len(data.Entries)-3:]))
	}
}

package scheduler

import (
	"context"
	"sublink/internal/probewire"
	"sublink/models"
	"sublink/services/probe"
	"testing"
	"time"
)

func TestAgentNativeResult(t *testing.T) {
	setupNodeCheckJobTest(t)
	t.Setenv("SUBLINK_API_ENCRYPTION_KEY", "controller-test-key-0123456789abcdef")
	key, err := probe.Register("Home", "https://controller.example")
	if err != nil {
		t.Fatal(err)
	}
	id := probe.Authenticate(key)
	if _, err = probe.Exchange(id, probewire.Message{}); err != nil {
		t.Fatal(err)
	}
	if err = probe.Configure(models.ProbePolicy{Agent: id, Timeout: 7, Parallel: 4, Download: true, Supplement: true}, 0); err != nil {
		t.Fatal(err)
	}
	n := models.Node{Name: "Fixture", Link: "ss://fixture.invalid"}
	if err = n.Add(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	manager := &completingSubscriptionTaskManager{ctx: ctx, cancel: cancel}
	oldGetter, oldTags := taskManagerGetter, autoTagRulesApplier
	defer func() { taskManagerGetter = oldGetter; autoTagRulesApplier = oldTags }()
	taskManagerGetter = func() TaskManagerInterface { return manager }
	applied := make(chan models.Node, 1)
	autoTagRulesApplier = func(nodes []models.Node, _ string) { applied <- nodes[0] }
	done := make(chan error, 1)
	go func() {
		done <- RunSpeedTestWithConfig([]models.Node{n}, models.TaskTriggerManual, "Home", &SpeedTestConfig{Mode: "mihomo", LatencyConcurrency: 1, SpeedConcurrency: 1})
	}()
	for _, speed := range []bool{false, true} {
		var batch probewire.Batch
		for batch.Ticket == "" && ctx.Err() == nil {
			time.Sleep(time.Millisecond)
			batch, err = probe.Exchange(id, probewire.Message{})
			if err != nil {
				t.Fatal(err)
			}
		}
		if len(batch.Jobs) != 1 || batch.Jobs[0].Download != speed {
			t.Fatal("missing batch")
		}
		v := probewire.Result{ID: n.ID, Status: "success", Code: 204, Delay: 89}
		if speed {
			v = probewire.Result{ID: n.ID, Status: "success", Bytes: 524288, Mbps: 8.388608}
		}
		if _, err = probe.Exchange(id, probewire.Message{Ticket: batch.Ticket, Results: []probewire.Result{v}}); err != nil {
			t.Fatal(err)
		}
	}
	if err = <-done; err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-applied:
		if got.DelayTime != 89 || got.Speed != 1 || !manager.completed {
			t.Fatalf("wrong result %v %v", got.DelayTime, got.Speed)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no tag update")
	}
}

func TestSupplementMissingProvidersPerService(t *testing.T) {
	expected := []string{"openai", "claude", "gemini", "muse"}
	summary := models.UnlockSummary{Providers: []models.UnlockProviderResult{
		{Provider: "openai", Status: "available"},
		{Provider: "claude", Status: "restricted"},
		{Provider: "gemini", Status: "error"},
	}}
	if got := missingProviders(summary, expected); len(got) != 2 || got[0] != "gemini" || got[1] != "muse" {
		t.Fatalf("missing = %v, want [gemini muse]", got)
	}
	for _, status := range []string{"error", "unknown", "partial", "reachable", "untested", "timeout", ""} {
		summary.Providers[2].Status = status
		got := missingProviders(summary, []string{"gemini"})
		if len(got) != 1 || got[0] != "gemini" {
			t.Fatalf("status %q should be supplemented, got %v", status, got)
		}
	}
	for _, status := range []string{"available", "restricted", "unsupported"} {
		summary.Providers[2].Status = status
		if got := missingProviders(summary, []string{"gemini"}); len(got) != 0 {
			t.Fatalf("terminal status %q must not be retried, got %v", status, got)
		}
	}
	// One explicit refusal does not suppress supplementing another service.
	summary.Providers = []models.UnlockProviderResult{
		{Provider: "openai", Status: "restricted"},
		{Provider: "claude", Status: "unknown"},
	}
	if got := missingProviders(summary, []string{"openai", "claude"}); len(got) != 1 || got[0] != "claude" {
		t.Fatalf("refusal affected other service, got %v", got)
	}
}

func TestRemoteFailureClassification(t *testing.T) {
	var local *probeRun
	if local.delayFailure(1, false) != "timeout" || local.delayFailure(1, true) != "error" {
		t.Fatal("changed controller results")
	}
	r := &probeRun{latency: map[int]probewire.Result{1: {Status: "timeout"}, 2: {Status: "dns"}, 3: {Status: "connection"}, 4: {Status: "http"}}}
	if r.delayFailure(1, false) != "timeout" {
		t.Fatal("lost timeout")
	}
	for i := 2; i <= 4; i++ {
		if r.delayFailure(i, false) != "error" {
			t.Fatal("reported a false timeout")
		}
	}
	if sufficientDownloads(r.latency) {
		t.Fatal("accepted a failed download batch")
	}
}

func TestRemoteChecksIsolatesChainLinesInsteadOfAbortingBatch(t *testing.T) {
	nodes := []models.Node{
		{ID: 1, Link: "ss://fixture", DialerProxyMode: models.NodeDialerTestOnly},
		{ID: 2, Link: "ss://fixture-2", DialerProxyNodeID: 999},
	}
	run, err := remoteChecks(t.Context(), &probe.Session{}, nodes, map[int]int{}, false)
	if err != nil {
		t.Fatalf("remoteChecks returned error: %v", err)
	}
	for _, node := range nodes {
		if !run.localOnly[node.ID] || run.usesRemote(node.ID) {
			t.Fatalf("node %d should be routed locally", node.ID)
		}
		if got := run.failureStatus(node.ID, true); got != "error" {
			t.Fatalf("local invalid dialer status = %q, want error", got)
		}
		if got := run.failureStatus(node.ID, false); got != "timeout" {
			t.Fatalf("local failure status = %q, want timeout", got)
		}
	}
}

func TestApplySupplementReceiptsOnlyUpdatesRequestedServices(t *testing.T) {
	original := models.BuildUnlockSummaryJSON(models.UnlockSummary{Providers: []models.UnlockProviderResult{
		{Provider: "openai", Status: "available", Region: "US", Reason: "kept"},
		{Provider: "gemini", Status: "error", Reason: "timeout"},
	}})
	results := []models.SpeedTestResult{{NodeID: 7, UnlockSummary: original}}
	extra := map[int]probewire.Result{7: {
		ID:     7,
		Status: "checked",
		Services: map[string][2]string{
			"gemini": {"available", "JP"},
			"claude": {"available", "JP"},
		},
	}}
	requested := map[int][]string{7: {"gemini", "claude"}}
	applySupplementReceipts(results, extra, requested)
	summary := models.ParseUnlockSummary(results[0].UnlockSummary)
	got := map[string]models.UnlockProviderResult{}
	for _, item := range summary.Providers {
		got[item.Provider] = item
	}
	if got["openai"].Status != "available" || got["openai"].Reason != "kept" {
		t.Fatalf("unrequested service changed: %+v", got["openai"])
	}
	if got["gemini"].Status != "available" || got["gemini"].Region != "JP" {
		t.Fatalf("requested service not updated: %+v", got["gemini"])
	}
	if got["claude"].Status != "available" || got["claude"].Region != "JP" {
		t.Fatalf("missing service not appended: %+v", got["claude"])
	}
	if len(summary.Providers) != 3 {
		t.Fatalf("unexpected providers: %+v", summary.Providers)
	}
}

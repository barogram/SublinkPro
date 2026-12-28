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

func TestSupplementOnlyCompleteFailure(t *testing.T) {
	summary := models.UnlockSummary{Providers: []models.UnlockProviderResult{{Provider: "openai", Status: "error"}, {Provider: "claude", Status: "error"}}}
	if len(missingProviders(summary)) != 2 {
		t.Fatal("missing failed services")
	}
	for _, status := range []string{"restricted", "unsupported", "available", "unknown"} {
		summary.Providers[0].Status = status
		if len(missingProviders(summary)) != 0 {
			t.Fatalf("duplicated %s", status)
		}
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

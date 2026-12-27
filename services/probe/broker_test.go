package probe

import (
	"context"
	"encoding/json"
	"strings"
	"sublink/database"
	"sublink/internal/probewire"
	"sublink/internal/testutil"
	"sublink/models"
	"testing"
	"time"
)

func TestAgentHandoff(t *testing.T) {
	t.Setenv("SUBLINK_API_ENCRYPTION_KEY", strings.Repeat("a", 32))
	old := database.DB
	db := testutil.OpenMemoryDB(t, "probes")
	database.DB = db
	defer func() { database.DB = old; testutil.CloseDB(t, db); seen = map[int]Device{}; active = nil }()
	if err := db.AutoMigrate(&models.ProbeAgent{}, &models.ProbePolicy{}); err != nil {
		t.Fatal(err)
	}
	a, e := Register("NAS", "https://controller.example")
	if e != nil {
		t.Fatal(e)
	}
	b, e := Register("Mac mini", "https://controller.example")
	if e != nil {
		t.Fatal(e)
	}
	x, y := Authenticate(a), Authenticate(b)
	if x == 0 || y == 0 || x == y {
		t.Fatal("identity")
	}
	if key, err := Reveal(x); err != nil || key != a {
		t.Fatal("could not retrieve saved token")
	}
	if err := SetURL(x, "http://controller.example"); err != ErrURL {
		t.Fatal("accepted an insecure remote URL")
	}
	if err := SetURL(x, "https://new.example:8443/"); err != nil {
		t.Fatal(err)
	}
	device, err := models.ProbeByDigest(digest(a))
	if err != nil || device.URL != "https://new.example:8443" || device.EncryptedToken == "" || strings.Contains(device.EncryptedToken, a) {
		t.Fatal("incorrect stored connection settings")
	}
	p := models.ProbePolicy{Agent: x, Timeout: 7, Parallel: 4}
	if Configure(p, 0) != ErrOffline {
		t.Fatal("accepted offline agent")
	}
	for _, id := range []int{x, y} {
		if _, err := Exchange(id, probewire.Message{}); err != nil {
			t.Fatal(err)
		}
	}
	if err := Configure(p, 0); err != nil {
		t.Fatal(err)
	}
	if !models.ReserveProbeDownload(time.Now().Unix()) {
		t.Fatal("reserve")
	}
	p.Agent = y
	if err := Configure(p, 0); err != nil {
		t.Fatal(err)
	}
	if models.ReserveProbeDownload(time.Now().Unix()) {
		t.Fatal("lost budget")
	}
	snap, err := Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(snap)
	if strings.Contains(string(body), a) || strings.Contains(string(body), digest(b)) || strings.Contains(string(body), device.EncryptedToken) {
		t.Fatal("leak")
	}
	s, err := Begin()
	if err != nil {
		t.Fatal(err)
	}
	if Configure(p, 0) != ErrBusy {
		t.Fatal("switched mid-task")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { _, e := s.Run(ctx, []probewire.Job{{ID: 23, Link: "fixture"}}); done <- e }()
	var batch probewire.Batch
	for batch.Ticket == "" && ctx.Err() == nil {
		time.Sleep(time.Millisecond)
		if oldBatch, _ := Exchange(x, probewire.Message{}); oldBatch.Ticket != "" {
			t.Fatal("old worker got job")
		}
		batch, _ = Exchange(y, probewire.Message{})
	}
	if batch.Ticket == "" {
		t.Fatal("delivery timeout")
	}
	if again, _ := Exchange(y, probewire.Message{}); again.Ticket != "" {
		t.Fatal("duplicate")
	}
	reply := probewire.Message{Ticket: batch.Ticket, Results: []probewire.Result{{ID: 23, Status: "success", Code: 204, Delay: 90}}}
	if _, e := Exchange(x, reply); e == nil {
		t.Fatal("wrong device")
	}
	if _, e := Exchange(y, reply); e != nil {
		t.Fatal(e)
	}
	if _, e := Exchange(y, reply); e == nil {
		t.Fatal("replay")
	}
	if e := <-done; e != nil {
		t.Fatal(e)
	}
	s.Close()
	if Configure(p, x) != nil || Authenticate(a) != 0 {
		t.Fatal("revocation")
	}
	if _, err := Reveal(x); err != ErrToken {
		t.Fatal("revoked token revealed")
	}
}

func TestInvalidReceiptEndsBatch(t *testing.T) {
	s := &Session{ProbePolicy: models.ProbePolicy{Agent: 31}}
	active = s
	defer func() { s.Close(); delete(seen, 31) }()
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { _, err := s.Run(ctx, []probewire.Job{{ID: 19}}); done <- err }()
	var b probewire.Batch
	for b.Ticket == "" && ctx.Err() == nil {
		time.Sleep(time.Millisecond)
		b, _ = Exchange(31, probewire.Message{})
	}
	if _, err := Exchange(31, probewire.Message{Ticket: b.Ticket}); err != ErrInvalid {
		t.Fatal("accepted empty results")
	}
	if err := <-done; err != ErrInvalid {
		t.Fatalf("batch hung or accepted an invalid receipt: %v", err)
	}
}

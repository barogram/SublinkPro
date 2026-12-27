package main

import (
	"bytes"
	"io"
	"net/http"
	"strings"
	"testing"

	"sublink/internal/probewire"
)

type response func(*http.Request) (*http.Response, error)

func (f response) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestReceipts(t *testing.T) {
	for _, tc := range []struct {
		download     bool
		code, length int
		want         string
	}{
		{false, 204, 0, "success"}, {false, 200, 0, "http"}, {true, 200, size, "success"}, {true, 200, 70, "short"}, {true, 403, 0, "http"},
	} {
		client := &http.Client{Transport: response(func(r *http.Request) (*http.Response, error) {
			if r.URL.Scheme != "https" {
				t.Fatal("unexpected scheme")
			}
			return &http.Response{StatusCode: tc.code, ContentLength: -1, Body: io.NopCloser(strings.NewReader(strings.Repeat("a", tc.length)))}, nil
		})}
		var v result
		if got := request(client, tc.download, &v); got != tc.want {
			t.Fatalf("got %s want %s", got, tc.want)
		}
		if v.Bytes > size || tc.download && tc.want == "success" && v.Mbps <= 0 {
			t.Fatal("bad receipt")
		}
	}
}
func TestBatch(t *testing.T) {
	var out bytes.Buffer
	if run(strings.NewReader(`[{"ID":1,"Link":"private"},{"ID":1,"Link":"private"}]`), &out) == nil {
		t.Fatal("duplicate")
	}
	if err := run(strings.NewReader(`[{"ID":1,"Link":"private"}]`), &out); err != nil || strings.Contains(out.String(), "private") || !strings.Contains(out.String(), "config") {
		t.Fatal("invalid result")
	}
}

func TestEndpoint(t *testing.T) {
	for _, base := range []string{"http://nas.example", "https://user:pass@nas.example", "https://nas.example/?key=bad", "http://127.0.0.1.example", "https://control.example/login", "https://control.example:65536", "https://control.example/?", "https://control.example/#fragment"} {
		if _, err := probewire.ControllerURL(base); err == nil {
			t.Fatal("insecure or invalid endpoint")
		}
	}
	for _, base := range []string{"http://127.0.0.1:18733", "https://control.example"} {
		if target, err := probewire.ControllerURL(base + "/"); err != nil || target != base {
			t.Fatal("unexpected controller URL")
		}
	}
}

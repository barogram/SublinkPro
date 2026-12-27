package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"runtime"
	"strings"
	"sublink/internal/probewire"
	"time"
)

func endpoint(base string) (string, error) {
	u, err := url.Parse(base)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Scheme != "https" && (u.Scheme != "http" || u.Hostname() != "127.0.0.1" && u.Hostname() != "::1") {
		return "", errors.New("invalid probe controller")
	}
	return strings.TrimRight(u.String(), "/") + "/api/v1/probe/exchange", nil
}

func start(in io.Reader, out io.Writer) error {
	base := os.Getenv("SLPROBE_URL")
	if base == "" {
		return run(in, out)
	}
	target, err := endpoint(base)
	if err != nil {
		return err
	}
	key := strings.TrimSpace(os.Getenv("SLPROBE_TOKEN"))
	if len(key) != 64 {
		return errors.New("missing probe token")
	}
	client := &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	msg := probewire.Message{Platform: runtime.GOOS + "/" + runtime.GOARCH}
	for {
		b, err := exchange(client, target, key, msg)
		if err != nil {
			if errors.Is(err, errRevoked) {
				return err
			}
			fmt.Fprintln(os.Stderr, "controller unavailable")
			time.Sleep(10 * time.Second)
			continue
		}
		msg.Results = nil
		msg.Ticket = ""
		if b.Ticket == "" {
			time.Sleep(5 * time.Second)
			continue
		}
		resultCh := make(chan probewire.Message, 1)
		go func() {
			data, encodeErr := json.Marshal(b.Jobs)
			var buf bytes.Buffer
			m := probewire.Message{Platform: runtime.GOOS + "/" + runtime.GOARCH, Ticket: b.Ticket}
			if encodeErr != nil || run(bytes.NewReader(data), &buf) != nil || json.Unmarshal(buf.Bytes(), &m.Results) != nil {
				m.Ticket = ""
			}
			resultCh <- m
		}()
		tick := time.NewTicker(15 * time.Second)
	waiting:
		for {
			select {
			case msg = <-resultCh:
				tick.Stop()
				if msg.Ticket == "" {
					return errors.New("worker failed")
				}
				break waiting
			case <-tick.C:
				if _, e := exchange(client, target, key, probewire.Message{Platform: msg.Platform, Busy: true}); errors.Is(e, errRevoked) {
					tick.Stop()
					return e
				}
			}
		}
	}
}

var errRevoked = errors.New("agent rejected")

func exchange(client *http.Client, target, key string, m probewire.Message) (probewire.Batch, error) {
	var b probewire.Batch
	data, err := json.Marshal(m)
	if err != nil {
		return b, err
	}
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, target, bytes.NewReader(data)) // #nosec G704 -- endpoint validates the operator-configured controller before polling.
	if err != nil {
		return b, err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/json")
	res, err := client.Do(req) // #nosec G704 -- fixed controller origin, redirects disabled.
	if err != nil {
		return b, err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode == 401 || res.StatusCode == 403 {
		return b, errRevoked
	}
	if res.StatusCode == 409 {
		return b, nil
	}
	if res.StatusCode != 200 {
		return b, errors.New("controller error")
	}
	err = json.NewDecoder(io.LimitReader(res.Body, 8<<20)).Decode(&b)
	return b, err
}

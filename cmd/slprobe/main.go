// Command slprobe polls a trusted controller or reads a single batch from stdin.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"sync"
	"time"

	"sublink/internal/probewire"
	"sublink/services/mihomo"
	"sublink/services/unlock"
	"sublink/utils"
)

const size = 524288

type job = probewire.Job
type result = probewire.Result

func failure(err error) string {
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return "timeout"
	}
	var dns *net.DNSError
	if errors.As(err, &dns) {
		return "dns"
	}
	return "connection"
}

func request(client *http.Client, download bool, r *result) string {
	url := "https://cp.cloudflare.com/generate_204"
	if r.Alternate {
		url = "https://www.gstatic.com/generate_204"
	}
	if download {
		url = "https://speed.cloudflare.com/__down?bytes=524288"
	}
	start := time.Now()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, url, nil)
	if err != nil {
		return "config"
	}
	req.Header.Set("Accept-Encoding", "identity")
	res, err := client.Do(req)
	if err != nil {
		return failure(err)
	}
	defer func() { _ = res.Body.Close() }()
	if !download {
		r.Code = res.StatusCode
		if res.StatusCode != 204 {
			return "http"
		}
		r.Delay = max(1, time.Since(start).Milliseconds())
		return "success"
	}
	if res.StatusCode != 200 || (res.ContentLength >= 0 && res.ContentLength != size) {
		return "http"
	}
	r.Bytes, err = io.Copy(io.Discard, io.LimitReader(res.Body, size))
	if err != nil || r.Bytes != size {
		return "short"
	}
	r.Mbps = float64(size) * 8 / 1e6 / time.Since(start).Seconds()
	return "success"
}

func measure(j job) (r result) {
	r = result{ID: j.ID, Status: "config"}
	defer func() {
		if recover() != nil {
			r = result{ID: j.ID, Status: "adapter"}
		}
	}()
	p, err := mihomo.GetMihomoAdapter(j.Link)
	if err != nil || p == nil {
		return r
	}
	defer func() { _ = p.Close() }()
	if len(j.Providers) > 0 {
		summary := unlock.CheckUnlockWithAdapterFrom(p, 10*time.Second, "", j.Providers, "probe")
		r.Services = make(map[string][2]string)
		for _, s := range summary.Providers {
			r.Services[s.Provider] = [2]string{s.Status, s.Region}
		}
		r.Status = "checked"
		return r
	}
	timeout := 7 * time.Second
	if j.Timeout >= 2 && j.Timeout <= 30 {
		timeout = time.Duration(j.Timeout) * time.Second
	}
	if j.Download {
		timeout = 15 * time.Second
	}
	client := utils.NewHTTPClientWithAdapter(p, timeout, nil)
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	defer utils.CloseHTTPClient(client)
	r.Alternate = j.Alternate
	r.Status = request(client, j.Download, &r)
	if r.Status == "http" && !j.Download && !j.Alternate {
		r.Alternate = true
		if request(client, false, &r) == "success" {
			r.Status = "success"
		}
	}
	return r
}

func run(in io.Reader, out io.Writer) error {
	var jobs []job
	if err := json.NewDecoder(io.LimitReader(in, 8<<20)).Decode(&jobs); err != nil {
		return err
	}
	if len(jobs) > 1000 {
		return errors.New("batch too large")
	}
	n := 4
	seen := map[int]bool{}
	for _, j := range jobs {
		if j.ID < 1 || seen[j.ID] || j.Link == "" || j.Download && len(j.Providers) > 0 {
			return errors.New("invalid batch")
		}
		seen[j.ID] = true
		if j.Parallel > 0 && j.Parallel <= 12 {
			n = j.Parallel
		}
		if j.Download || len(j.Providers) > 0 {
			n = min(2, n)
		}
	}
	results := make([]result, len(jobs))
	var wg sync.WaitGroup
	slots := make(chan struct{}, n)
	for i, j := range jobs {
		slots <- struct{}{}
		wg.Go(func() { defer func() { <-slots }(); results[i] = measure(j) })
	}
	wg.Wait()
	return json.NewEncoder(out).Encode(results)
}

func main() {
	out := os.Stdout
	os.Stdout = os.Stderr
	if err := start(os.Stdin, out); err != nil {
		fmt.Fprintln(os.Stderr, "probe batch failed")
		os.Exit(1)
	}
}

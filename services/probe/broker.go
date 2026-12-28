// Package probe dispatches native node checks to an explicitly selected worker.
package probe

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sublink/internal/probewire"
	"sublink/internal/restoremode"
	"sublink/models"
	"sync"
	"time"
)

type Device struct {
	ConnectedURL string `json:"connectedURL,omitempty"`
	models.ProbeAgent
	Seen     int64  `json:"seen"`
	Platform string `json:"platform"`
	Online   bool   `json:"online"`
}
type State struct {
	Devices []Device           `json:"devices"`
	Policy  models.ProbePolicy `json:"policy"`
	Busy    bool               `json:"busy"`
}
type batch struct {
	probewire.Batch
	delivered bool
	reply     chan []probewire.Result
}

var mu sync.Mutex
var seen = map[int]Device{}
var active *Session
var preferredTarget = map[string]bool{}
var ErrBusy = errors.New("检测任务正在运行")
var ErrOffline = errors.New("检测端离线或尚未接入")
var ErrURL = errors.New("检测端主控地址无效")
var ErrToken = errors.New("检测端密钥不可用")
var ErrInvalid = errors.New("检测端设置无效")

func online(id int) bool       { return time.Now().Unix()-seen[id].Seen < 60 }
func digest(key string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(key))) }
func secret() string {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b[:])
}

func Snapshot() (State, error) {
	mu.Lock()
	defer mu.Unlock()
	p, err := models.ReadProbePolicy()
	if err != nil {
		return State{}, err
	}
	list, err := models.ProbeAgents()
	s := State{Policy: p, Devices: []Device{}, Busy: active != nil}
	for _, a := range list {
		d := seen[a.ID]
		d.ProbeAgent = a
		d.Online = online(a.ID)
		s.Devices = append(s.Devices, d)
	}
	return s, err
}
func SetURL(id int, raw string) error {
	if id < 1 {
		return ErrInvalid
	}
	value, err := probewire.ControllerURL(raw)
	if err != nil {
		return ErrURL
	}
	return models.UpdateProbeURL(id, value)
}

func Reveal(id int) (string, error) {
	if id < 1 {
		return "", ErrInvalid
	}
	key, err := models.ReadProbeToken(id)
	if err != nil || key == "" || Authenticate(key) != id {
		return "", ErrToken
	}
	return key, nil
}

func Register(name, raw string) (string, error) {
	value, err := probewire.ControllerURL(raw)
	if err != nil {
		return "", ErrURL
	}
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 100 {
		return "", ErrInvalid
	}
	key := secret()
	encrypted, err := models.EncryptLocalSecret(key)
	if err != nil {
		return "", ErrToken
	}
	if err := models.CreateProbe(&models.ProbeAgent{Name: name, URL: value, EncryptedToken: encrypted, Digest: digest(key)}); err != nil {
		return "", ErrInvalid
	}
	return key, nil
}
func Configure(p models.ProbePolicy, remove int) error {
	mu.Lock()
	defer mu.Unlock()
	if active != nil {
		return ErrBusy
	}
	old, err := models.ReadProbePolicy()
	if err != nil {
		return err
	}
	if remove > 0 {
		if old.Agent == remove {
			return ErrInvalid
		}
		delete(seen, remove)
		return models.RemoveProbe(remove)
	}
	if p.Timeout < 2 || p.Timeout > 30 || p.Parallel < 1 || p.Parallel > 12 || p.Agent < 0 {
		return ErrInvalid
	}
	if p.Agent != 0 && !online(p.Agent) {
		return ErrOffline
	}
	if old.Agent != p.Agent {
		preferredTarget = map[string]bool{}
	}
	p.LastDownload = old.LastDownload
	return models.WriteProbePolicy(p)
}

func Authenticate(key string) int {
	if len(key) != 64 {
		return 0
	}
	a, err := models.ProbeByDigest(digest(key))
	if err != nil {
		return 0
	}
	return a.ID
}

func Exchange(id int, m probewire.Message) (probewire.Batch, error) {
	if restoremode.Enabled() {
		return probewire.Batch{}, errors.New("恢复模式禁止检测端通信")
	}
	mu.Lock()
	defer mu.Unlock()
	if id <= 0 || len(m.Platform) > 64 {
		return probewire.Batch{}, ErrInvalid
	}
	d := seen[id]
	d.Seen = time.Now().Unix()
	d.Platform = m.Platform
	if m.URL != "" {
		origin, err := probewire.ControllerURL(m.URL)
		if err != nil {
			return probewire.Batch{}, ErrURL
		}
		d.ConnectedURL = origin
	}
	seen[id] = d
	if m.Ticket != "" {
		if active == nil || active.Agent != id || active.pending == nil || !active.pending.delivered || active.pending.Ticket != m.Ticket {
			return probewire.Batch{}, ErrInvalid
		}
		b := active.pending
		if !valid(b.Jobs, m.Results) {
			active.pending = nil
			b.reply <- nil
			return probewire.Batch{}, ErrInvalid
		}
		if len(b.Jobs) > 0 && !b.Jobs[0].Download && len(b.Jobs[0].Providers) == 0 {
			if len(preferredTarget) > 10000 {
				preferredTarget = map[string]bool{}
			}
			for i, r := range m.Results {
				if r.Status == "success" {
					preferredTarget[digest(b.Jobs[i].Link)] = r.Alternate
				}
			}
		}
		active.pending = nil
		b.reply <- m.Results
	} else if !m.Busy && active != nil && active.Agent == id && active.pending != nil && !active.pending.delivered {
		active.pending.delivered = true
		return active.pending.Batch, nil
	}
	return probewire.Batch{}, nil
}

type Session struct {
	models.ProbePolicy
	Name    string
	pending *batch
}

func Begin() (*Session, error) {
	mu.Lock()
	defer mu.Unlock()
	p, err := models.ReadProbePolicy()
	if err != nil || p.Agent == 0 {
		return nil, err
	}
	if active != nil {
		return nil, ErrBusy
	}
	if !online(p.Agent) {
		return nil, ErrOffline
	}
	list, err := models.ProbeAgents()
	if err != nil {
		return nil, err
	}
	for _, a := range list {
		if a.ID == p.Agent {
			active = &Session{ProbePolicy: p, Name: a.Name}
			return active, nil
		}
	}
	return nil, ErrOffline
}
func (s *Session) Close() {
	mu.Lock()
	defer mu.Unlock()
	if active == s {
		active = nil
	}
}
func (s *Session) Run(ctx context.Context, jobs []probewire.Job) (map[int]probewire.Result, error) {
	out := map[int]probewire.Result{}
	if len(jobs) == 0 {
		return out, nil
	}
	if len(jobs) > 1000 {
		return nil, ErrInvalid
	}
	for i := range jobs {
		jobs[i].Timeout = s.Timeout
		jobs[i].Parallel = s.Parallel
	}
	b := &batch{Batch: probewire.Batch{Ticket: secret(), Jobs: jobs}, reply: make(chan []probewire.Result, 1)}
	mu.Lock()
	if active != s || s.pending != nil {
		mu.Unlock()
		return nil, ErrBusy
	}
	for i, j := range b.Jobs {
		if !j.Download && len(j.Providers) == 0 {
			b.Jobs[i].Alternate = preferredTarget[digest(j.Link)]
		}
	}
	s.pending = b
	mu.Unlock()
	timer := time.NewTimer(35 * time.Minute)
	defer timer.Stop()
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-timer.C:
			return nil, ErrOffline
		case <-tick.C:
			mu.Lock()
			ok := online(s.Agent)
			mu.Unlock()
			if !ok {
				return nil, ErrOffline
			}
		case results := <-b.reply:
			if results == nil {
				return nil, ErrInvalid
			}
			for _, v := range results {
				out[v.ID] = v
			}
			return out, nil
		}
	}
}

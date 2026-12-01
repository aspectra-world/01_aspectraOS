// Package uptime checks the household's services every minute (HTTP or TCP)
// and keeps 24 hours of results for the uptime widget. Two failed checks in
// a row count as down; going down and coming back are published as events.
package uptime

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"aspectra.local/aspectrad/internal/events"
	"aspectra.local/aspectrad/internal/store"
)

const settingKey = "uptime.monitors"
const keep = 24 * 60 // one sample per minute

type Monitor struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Target   string `json:"target"`   // https://… or tcp://host:port
	Insecure bool   `json:"insecure"` // accept self-signed certificates
}

type sample struct {
	at time.Time
	ms int // -1 = failed
}

type state struct {
	samples []sample
	fails   int
	down    bool
	since   time.Time
	err     string
}

// Status is what the widget shows.
type Status struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Up      bool      `json:"up"`
	Checked bool      `json:"checked"`
	Latency int       `json:"latency"`
	Since   time.Time `json:"since"`
	Uptime  float64   `json:"uptime"` // last 24 h, 0–100
	Error   string    `json:"error,omitempty"`
	Bars    []float64 `json:"bars"` // 48 half hours, oldest first; -1 = no data, else share up
}

type Service struct {
	st    *store.Store
	bus   *events.Bus
	mu    sync.Mutex
	state map[string]*state
	Now   func() time.Time
	Check func(ctx context.Context, m Monitor) (int, error)
}

func New(st *store.Store, bus *events.Bus) *Service {
	s := &Service{st: st, bus: bus, state: map[string]*state{}, Now: time.Now}
	s.Check = check
	return s
}

func (s *Service) Monitors() []Monitor {
	var out []Monitor
	json.Unmarshal([]byte(s.st.Setting(settingKey, "[]")), &out)
	return out
}

var idRe = regexp.MustCompile(`^[a-z0-9]{4,16}$`)

func (s *Service) Save(in []Monitor) ([]Monitor, error) {
	if len(in) > 50 {
		return nil, errors.New("Höchstens 50 Dienste")
	}
	seen := map[string]bool{}
	for i := range in {
		m := &in[i]
		m.Name, m.Target = strings.TrimSpace(m.Name), strings.TrimSpace(m.Target)
		if !idRe.MatchString(m.ID) || seen[m.ID] {
			return nil, errors.New("Ungültige ID")
		}
		seen[m.ID] = true
		if m.Name == "" || len([]rune(m.Name)) > 40 {
			return nil, errors.New("Name: 1–40 Zeichen")
		}
		if !strings.Contains(m.Target, "://") {
			m.Target = "https://" + m.Target
		}
		u, err := url.Parse(m.Target)
		if err != nil || u.Host == "" || u.User != nil {
			return nil, fmt.Errorf("„%s“: ungültige Adresse", m.Name)
		}
		switch u.Scheme {
		case "http", "https":
		case "tcp":
			if u.Port() == "" {
				return nil, fmt.Errorf("„%s“: tcp:// braucht einen Port", m.Name)
			}
		default:
			return nil, fmt.Errorf("„%s“: http://, https:// oder tcp://", m.Name)
		}
	}
	b, _ := json.Marshal(in)
	if err := s.st.SetSetting(settingKey, string(b)); err != nil {
		return nil, err
	}
	s.mu.Lock()
	for id := range s.state {
		if !seen[id] {
			delete(s.state, id)
		}
	}
	s.mu.Unlock()
	return in, nil
}

var client = &http.Client{Timeout: 10 * time.Second}
var insecureClient = &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}}

func check(ctx context.Context, m Monitor) (int, error) {
	start := time.Now()
	u, err := url.Parse(m.Target)
	if err != nil {
		return 0, err
	}
	if u.Scheme == "tcp" {
		var d net.Dialer
		c, err := d.DialContext(ctx, "tcp", u.Host)
		if err != nil {
			return 0, errors.New("keine Verbindung")
		}
		c.Close()
		return int(time.Since(start).Milliseconds()), nil
	}
	req, _ := http.NewRequestWithContext(ctx, "GET", m.Target, nil)
	req.Header.Set("User-Agent", "aspectraOS-uptime")
	hc := client
	if m.Insecure {
		hc = insecureClient
	}
	resp, err := hc.Do(req)
	if err != nil {
		var cert *tls.CertificateVerificationError
		if errors.As(err, &cert) {
			return 0, errors.New("Zertifikat ungültig")
		}
		if errors.Is(err, context.DeadlineExceeded) || strings.Contains(err.Error(), "Timeout") {
			return 0, errors.New("Zeitüberschreitung")
		}
		return 0, errors.New("keine Verbindung")
	}
	resp.Body.Close()
	// a login page (401/403) still means the service is running
	if resp.StatusCode >= 500 {
		return 0, fmt.Errorf("Status %d", resp.StatusCode)
	}
	return int(time.Since(start).Milliseconds()), nil
}

// Round checks all monitors once (in parallel).
func (s *Service) Round(ctx context.Context) {
	var wg sync.WaitGroup
	for _, m := range s.Monitors() {
		wg.Add(1)
		go func(m Monitor) {
			defer wg.Done()
			cctx, cancel := context.WithTimeout(ctx, 15*time.Second)
			ms, err := s.Check(cctx, m)
			cancel()
			s.record(m, ms, err)
		}(m)
	}
	wg.Wait()
}

func (s *Service) record(m Monitor, ms int, err error) {
	now := s.Now()
	s.mu.Lock()
	st := s.state[m.ID]
	if st == nil {
		st = &state{since: now}
		s.state[m.ID] = st
	}
	smp := sample{now, ms}
	if err != nil {
		smp.ms = -1
		st.fails++
		st.err = err.Error()
	} else {
		st.fails, st.err = 0, ""
	}
	st.samples = append(st.samples, smp)
	if len(st.samples) > keep {
		st.samples = st.samples[len(st.samples)-keep:]
	}
	var ev *events.Event
	switch {
	case st.fails >= 2 && !st.down:
		st.down, st.since = true, now
		ev = &events.Event{Kind: events.MonitorDown, Level: "error", Title: m.Name + " ist nicht erreichbar", Body: st.err, Key: m.Name}
	case st.fails == 0 && st.down:
		ev = &events.Event{Kind: events.MonitorUp, Level: "success", Title: m.Name + " ist wieder erreichbar", Body: "Ausfall: " + now.Sub(st.since).Round(time.Minute).String(), Key: m.Name}
		st.down, st.since = false, now
	}
	s.mu.Unlock()
	if ev != nil && s.bus != nil {
		s.bus.Publish(*ev)
	}
}

func (s *Service) Status() []Status {
	now := s.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []Status{}
	for _, m := range s.Monitors() {
		x := Status{ID: m.ID, Name: m.Name, Up: true, Bars: make([]float64, 48)}
		for i := range x.Bars {
			x.Bars[i] = -1
		}
		if st := s.state[m.ID]; st != nil && len(st.samples) > 0 {
			last := st.samples[len(st.samples)-1]
			x.Checked, x.Up, x.Latency, x.Since, x.Error = true, !st.down, last.ms, st.since, st.err
			up, n := 0, 0
			var bu, bn [48]int
			for _, smp := range st.samples {
				age := now.Sub(smp.at)
				if age > 24*time.Hour {
					continue
				}
				n++
				b := 47 - int(age/(30*time.Minute))
				if b < 0 {
					b = 0
				}
				bn[b]++
				if smp.ms >= 0 {
					up++
					bu[b]++
				}
			}
			if n > 0 {
				x.Uptime = float64(up*1000/n) / 10
			}
			for i := range x.Bars {
				if bn[i] > 0 {
					x.Bars[i] = float64(bu[i]) / float64(bn[i])
				}
			}
		}
		out = append(out, x)
	}
	return out
}

// Start checks every minute.
func (s *Service) Start(ctx context.Context) {
	go func() {
		s.Round(ctx)
		t := time.NewTicker(time.Minute)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				s.Round(ctx)
			}
		}
	}()
}

// Package remotes stores the other Docker hosts (running aspectra-agent) that
// aspectraOS manages, and hands out pinned API clients for them.
package remotes

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"aspectra.local/aspectrad/internal/agent"
	"aspectra.local/aspectrad/internal/docker"
	"aspectra.local/aspectrad/internal/store"
)

type Host struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	URL         string `json:"url"`
	Fingerprint string `json:"fingerprint"`
	AddedAt     int64  `json:"addedAt"`
	Token       string `json:"token,omitempty"` // never sent to the browser
}

// Status is the public view with a live reachability check.
type Status struct {
	Host
	Online     bool   `json:"online"`
	Version    string `json:"version,omitempty"`
	Containers int    `json:"containers"`
	Running    int    `json:"running"`
	Error      string `json:"error,omitempty"`
}

type Registry struct {
	Store *store.Store
	mu    sync.Mutex
}

func (r *Registry) load() []Host {
	var hs []Host
	json.Unmarshal([]byte(r.Store.Setting("docker.hosts", "[]")), &hs)
	return hs
}

func (r *Registry) save(hs []Host) error {
	b, _ := json.Marshal(hs)
	return r.Store.SetSetting("docker.hosts", string(b))
}

func (r *Registry) Get(id string) (Host, bool) {
	for _, h := range r.load() {
		if h.ID == id {
			return h, true
		}
	}
	return Host{}, false
}

func (r *Registry) Client(id string) (*docker.Client, error) {
	h, ok := r.Get(id)
	if !ok {
		return nil, errors.New("unbekannter Docker-Host")
	}
	return docker.NewRemote(h.URL, h.Token, h.Fingerprint), nil
}

var nameRe = regexp.MustCompile(`^[\pL\pN][\pL\pN _.-]{0,39}$`)

// NormalizeURL accepts "host", "host:port" or "https://host:port".
func NormalizeURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.User != nil {
		return "", errors.New("Adresse bitte als host:7443 oder https://host:7443 angeben")
	}
	if u.Port() == "" {
		u.Host += ":7443"
	}
	return "https://" + u.Host, nil
}

// Add verifies the connection with the given key and stores the host.
func (r *Registry) Add(ctx context.Context, name, rawURL, key string) (Status, error) {
	name = strings.TrimSpace(name)
	if !nameRe.MatchString(name) {
		return Status{}, errors.New("Name: 1–40 Zeichen (Buchstaben, Ziffern, Leerzeichen, . _ -)")
	}
	u, err := NormalizeURL(rawURL)
	if err != nil {
		return Status{}, err
	}
	token, fp, err := agent.DecodeKey(key)
	if err != nil {
		return Status{}, err
	}
	b := make([]byte, 6)
	rand.Read(b)
	h := Host{ID: "h" + hex.EncodeToString(b), Name: name, URL: u, Fingerprint: fp, Token: token, AddedAt: time.Now().Unix()}
	st := probe(ctx, h)
	if !st.Online {
		return Status{}, fmt.Errorf("Verbindung fehlgeschlagen: %s", st.Error)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	hs := r.load()
	for _, x := range hs {
		if x.URL == u {
			return Status{}, errors.New("Dieser Host ist bereits eingebunden")
		}
		if strings.EqualFold(x.Name, name) {
			return Status{}, errors.New("Ein Host mit diesem Namen existiert bereits")
		}
	}
	if len(hs) >= 32 {
		return Status{}, errors.New("Höchstens 32 Hosts")
	}
	if err := r.save(append(hs, h)); err != nil {
		return Status{}, err
	}
	st.Token = ""
	return st, nil
}

func (r *Registry) Remove(id string) (Host, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	hs := r.load()
	for i, h := range hs {
		if h.ID == id {
			return h, r.save(append(hs[:i], hs[i+1:]...))
		}
	}
	return Host{}, errors.New("unbekannter Docker-Host")
}

func probe(ctx context.Context, h Host) Status {
	st := Status{Host: h}
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	c := docker.NewRemote(h.URL, h.Token, h.Fingerprint)
	v, err := c.Version(ctx)
	if err != nil {
		st.Error = err.Error()
		return st
	}
	st.Online, st.Version = true, v.Version
	if cs, err := c.Containers(ctx); err == nil {
		st.Containers = len(cs)
		for _, x := range cs {
			if x.State == "running" {
				st.Running++
			}
		}
	}
	return st
}

// List returns all hosts with a concurrent live check (tokens removed).
func (r *Registry) List(ctx context.Context) []Status {
	hs := r.load()
	out := make([]Status, len(hs))
	var wg sync.WaitGroup
	for i, h := range hs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			out[i] = probe(ctx, h)
			out[i].Token = ""
		}()
	}
	wg.Wait()
	return out
}

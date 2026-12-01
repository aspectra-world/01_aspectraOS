// Package home is aspectra Home: a small Home Assistant client. It keeps one
// WebSocket connection to Home Assistant (registries, states, live events),
// suggests the devices it finds, passes the state of the added ones to the
// browsers through aspectrad's hub and forwards a short list of allowed
// commands and camera pictures. The access token never leaves this server.
package home

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"aspectra.local/aspectrad/internal/store"
)

// Publisher sends live events to the browsers (aspectrad's hub).
type Publisher interface{ Publish(kind string, data any) }

type Service struct {
	store *store.Store
	hub   Publisher
	log   *slog.Logger
	hc    *http.Client // REST calls (short timeout)
	sc    *http.Client // camera streams (no timeout, ended by the browser)

	mu       sync.Mutex
	run      context.CancelFunc
	runDone  chan struct{}
	status   Status
	ready    bool // registries and states loaded
	areas    map[string]area
	devices  map[string]regDevice
	entities map[string]regEntity
	states   map[string]State
	watched  map[string]bool // entity ids of added devices: their changes go to the browsers

	// OnState is told about every state change (automations, motion notifications); added: entity of an added device.
	OnState func(entity, from, to string, attrs map[string]any, added bool)
}

type Options struct {
	Store *store.Store
	Hub   Publisher
	Log   *slog.Logger
	HTTP  *http.Client // tests
}

func New(o Options) *Service {
	hc := o.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 15 * time.Second}
	}
	lg := o.Log
	if lg == nil {
		lg = slog.Default()
	}
	return &Service{store: o.Store, hub: o.Hub, log: lg, hc: hc, sc: &http.Client{Transport: hc.Transport},
		areas: map[string]area{}, devices: map[string]regDevice{}, entities: map[string]regEntity{}, states: map[string]State{}, watched: map[string]bool{}}
}

// ---------- configuration ----------

type config struct{ URL, Token string }

func (s *Service) config() config {
	return config{URL: s.store.Setting("home.url", ""), Token: s.store.Setting("home.token", "")}
}

// Credentials of the Home Assistant connection, for other parts of aspectrad
// (aspectra Printing). Empty while not configured. Never sent to a browser.
func (s *Service) Credentials() (url, token string) {
	c := s.config()
	return c.URL, c.Token
}

// Status of the connection. Problem: unreachable, auth, protocol ("" when fine).
type Status struct {
	Configured bool   `json:"configured"`
	Connected  bool   `json:"connected"`
	URL        string `json:"url"`
	Version    string `json:"version"`
	Problem    string `json:"problem,omitempty"`
}

func (s *Service) Status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.status
	c := s.config()
	st.URL, st.Configured = c.URL, c.URL != "" && c.Token != ""
	if !st.Configured {
		st.Connected, st.Problem = false, ""
	}
	return st
}

// Problem is an error with a short code the UI translates.
type Problem string

func (p Problem) Error() string { return string(p) }

const (
	ErrUnreachable  Problem = "unreachable"
	ErrAuth         Problem = "auth"
	ErrProtocol     Problem = "protocol"
	ErrNotConnected Problem = "not-connected"
	ErrBadURL       Problem = "bad-url"
	ErrBadToken     Problem = "bad-token"
)

func normalizeURL(raw string) (string, error) {
	u := strings.TrimRight(strings.TrimSpace(raw), "/")
	u = strings.TrimSuffix(u, "/api")
	p, err := url.Parse(u)
	if err != nil || (p.Scheme != "http" && p.Scheme != "https") || p.Host == "" || p.User != nil || p.RawQuery != "" || p.Fragment != "" {
		return "", ErrBadURL
	}
	return u, nil
}

var tokenRe = regexp.MustCompile(`^[A-Za-z0-9._-]{20,1000}$`)

// Configure checks address and token against Home Assistant, stores them and connects.
// An empty token keeps the stored one (only the address changes).
func (s *Service) Configure(ctx context.Context, rawURL, token string) (Status, error) {
	u, err := normalizeURL(rawURL)
	if err != nil {
		return Status{}, err
	}
	token = strings.TrimSpace(token)
	if token == "" {
		token = s.config().Token
	}
	if !tokenRe.MatchString(token) {
		return Status{}, ErrBadToken
	}
	c := config{URL: u, Token: token}
	if err := s.ping(ctx, c); err != nil {
		return Status{}, err
	}
	s.store.SetSetting("home.url", u)
	s.store.SetSetting("home.token", token)
	s.restart()
	return s.Status(), nil
}

func (s *Service) Disconnect() {
	s.stop()
	s.store.SetSetting("home.url", "")
	s.store.SetSetting("home.token", "")
	s.mu.Lock()
	s.status, s.ready = Status{}, false
	s.areas, s.devices, s.entities, s.states, s.watched = map[string]area{}, map[string]regDevice{}, map[string]regEntity{}, map[string]State{}, map[string]bool{}
	s.mu.Unlock()
	s.publish(map[string]any{"kind": "devices"})
}

// ---------- lifecycle ----------

// Start connects when Home Assistant is set up; the connection lives until Stop.
func (s *Service) Start() { s.restart() }

func (s *Service) Stop() { s.stop() }

func (s *Service) stop() {
	s.mu.Lock()
	cancel, done := s.run, s.runDone
	s.run, s.runDone = nil, nil
	s.mu.Unlock()
	if cancel != nil {
		cancel()
		<-done
	}
}

func (s *Service) restart() {
	s.stop()
	c := s.config()
	if c.URL == "" || c.Token == "" {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	s.mu.Lock()
	s.run, s.runDone = cancel, done
	s.status = Status{}
	s.mu.Unlock()
	go func() {
		defer close(done)
		s.loop(ctx, c)
	}()
}

// loop keeps the WebSocket connection up, with a growing pause after failures.
func (s *Service) loop(ctx context.Context, c config) {
	wait := time.Second
	for ctx.Err() == nil {
		began := time.Now()
		err := s.session(ctx, c)
		if ctx.Err() != nil {
			return
		}
		p := ErrUnreachable
		var pr Problem
		if errors.As(err, &pr) {
			p = pr
		}
		s.log.Warn("home assistant connection lost", "problem", string(p))
		s.mu.Lock()
		s.status.Connected, s.status.Problem = false, string(p)
		s.mu.Unlock()
		s.publishStatus()
		if time.Since(began) > time.Minute {
			wait = time.Second
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		if wait *= 2; wait > time.Minute {
			wait = time.Minute
		}
	}
}

func (s *Service) publish(data any) {
	if s.hub != nil {
		s.hub.Publish("home", data)
	}
}

func (s *Service) publishStatus() { s.publish(map[string]any{"kind": "status", "status": s.Status()}) }

// ---------- decisions & pins ----------

// Device decision: "added" or "ignored"; devices without one are suggestions.
func (s *Service) decisions() map[string]string {
	m := map[string]string{}
	json.Unmarshal([]byte(s.store.Setting("home.devices", "{}")), &m)
	return m
}

var deviceIDRe = regexp.MustCompile(`^[A-Za-z0-9_.]{1,128}$`)

// ValidID: HA device ids, or entity ids for entities without a device.
func ValidID(id string) bool { return deviceIDRe.MatchString(id) }

// Decide stores "added", "ignored" or "" (back to suggestion) for devices.
func (s *Service) Decide(ids []string, decision string) error {
	if decision != "added" && decision != "ignored" && decision != "" {
		return errors.New("unknown decision")
	}
	s.mu.Lock()
	m := s.decisions()
	for _, id := range ids {
		if decision == "" {
			delete(m, id)
		} else {
			m[id] = decision
		}
	}
	b, _ := json.Marshal(m)
	err := s.store.SetSetting("home.devices", string(b))
	s.rewatch(m)
	s.mu.Unlock()
	s.publish(map[string]any{"kind": "devices"})
	return err
}

// rewatch recomputes which entities' changes go to the browsers (mu held).
func (s *Service) rewatch(dec map[string]string) {
	s.watched = map[string]bool{}
	for _, d := range s.buildLocked(dec) {
		if d.Status == "added" {
			for _, e := range d.Entities {
				s.watched[e.ID] = true
			}
		}
	}
}

const maxPins = 24

func pinsKey(uid int64) string { return "home.pins." + itoa(uid) }

func (s *Service) Pins(uid int64) []string {
	p := []string{}
	json.Unmarshal([]byte(s.store.Setting(pinsKey(uid), "[]")), &p)
	return p
}

func (s *Service) SetPins(uid int64, ids []string) ([]string, error) {
	if len(ids) > maxPins {
		return nil, errors.New("too many")
	}
	out, seen := []string{}, map[string]bool{}
	for _, id := range ids {
		if !ValidID(id) {
			return nil, errors.New("bad id")
		}
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	b, _ := json.Marshal(out)
	return out, s.store.SetSetting(pinsKey(uid), string(b))
}

func itoa(n int64) string { b, _ := json.Marshal(n); return string(b) }

// ---------- views ----------

type Area struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type Entity struct {
	ID         string         `json:"id"`
	Domain     string         `json:"domain"`
	Name       string         `json:"name"`
	State      string         `json:"state"`
	Attributes map[string]any `json:"attributes"`
	Changed    string         `json:"changed,omitempty"`
}

type Device struct {
	ID           string        `json:"id"`
	Name         string        `json:"name"`
	Area         string        `json:"area"`
	Manufacturer string        `json:"manufacturer,omitempty"`
	Model        string        `json:"model,omitempty"`
	Kind         string        `json:"kind"`   // domain of the main entity
	Status       string        `json:"status"` // new, added, ignored
	Entities     []Entity      `json:"entities"`
	Power        string        `json:"power,omitempty"`  // sensor entity (W)
	Energy       string        `json:"energy,omitempty"` // sensor entity (kWh)
	Options      DeviceOptions `json:"options"`
}

// DeviceOptions an administrator sets per device.
type DeviceOptions struct {
	ReadOnly bool `json:"readOnly"` // show values only, no switching (e.g. a plug that only meters)
	Confirm  bool `json:"confirm"`  // ask before switching off
}

func (s *Service) options() map[string]DeviceOptions {
	m := map[string]DeviceOptions{}
	json.Unmarshal([]byte(s.store.Setting("home.options", "{}")), &m)
	return m
}

// SetOptions stores a device's options.
func (s *Service) SetOptions(id string, o DeviceOptions) error {
	s.mu.Lock()
	m := s.options()
	if o == (DeviceOptions{}) {
		delete(m, id)
	} else {
		m[id] = o
	}
	b, _ := json.Marshal(m)
	err := s.store.SetSetting("home.options", string(b))
	s.mu.Unlock()
	s.publish(map[string]any{"kind": "devices"})
	return err
}

// ErrReadOnly: the device is set to show values only.
var ErrReadOnly = errors.New("read-only")

type Overview struct {
	Status  Status   `json:"status"`
	Areas   []Area   `json:"areas"`
	Devices []Device `json:"devices"`
}

// Overview lists the areas and devices; with all=false only the added ones.
func (s *Service) Overview(all bool) Overview {
	st := s.Status()
	s.mu.Lock()
	defer s.mu.Unlock()
	o := Overview{Status: st, Areas: []Area{}, Devices: []Device{}}
	for id, a := range s.areas {
		o.Areas = append(o.Areas, Area{ID: id, Name: a.Name})
	}
	sort.Slice(o.Areas, func(i, j int) bool { return strings.ToLower(o.Areas[i].Name) < strings.ToLower(o.Areas[j].Name) })
	for _, d := range s.buildLocked(s.decisions()) {
		if all || d.Status == "added" {
			o.Devices = append(o.Devices, d)
		}
	}
	return o
}

// device finds an added device and the entity in it (mu held).
func (s *Service) addedEntity(entityID string) (Device, Entity, bool) {
	for _, d := range s.buildLocked(s.decisions()) {
		if d.Status != "added" {
			continue
		}
		for _, e := range d.Entities {
			if e.ID == entityID {
				return d, e, true
			}
		}
	}
	return Device{}, Entity{}, false
}

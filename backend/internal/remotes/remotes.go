// Package remotes stores the other Docker hosts (running aspectra-agent) that
// aspectraOS manages, and hands out pinned API clients for them.
package remotes

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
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

// ---------- image updates on remote hosts ----------

type ContainerUpdate struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Image  string `json:"image"`
	Update bool   `json:"update"`
	Error  string `json:"error,omitempty"`
}

type HostUpdates struct {
	ID           string            `json:"id"`
	Name         string            `json:"name"`
	Online       bool              `json:"online"`
	AgentVersion string            `json:"agentVersion"`
	CanUpdate    bool              `json:"canUpdate"`     // agent supports updates
	CanSelf      bool              `json:"canSelfUpdate"` // agent can replace itself (0.10.3+)
	Error        string            `json:"error,omitempty"`
	Containers   []ContainerUpdate `json:"containers"` // only those with an update or a check error
	Checked      int               `json:"checked"`    // containers checked
	// the host's operating system: ok, off (not allowed on the host), old (agent), error
	SystemState string            `json:"systemState,omitempty"`
	System      *agent.HostSystem `json:"system,omitempty"`
	SystemError string            `json:"systemError,omitempty"`
}

// SystemUpdates: packages of the host with a newer version.
func (h HostUpdates) SystemUpdates() int {
	if h.System == nil {
		return 0
	}
	return len(h.System.Packages)
}

func hasFeature(fs []string, f string) bool {
	for _, x := range fs {
		if x == f {
			return true
		}
	}
	return false
}

// CheckUpdates compares, for every container on every connected host, the
// image digest it runs with the registry's current digest for its tag. The
// registry is asked by the remote engine (its own credentials and network).
func (r *Registry) CheckUpdates(ctx context.Context) []HostUpdates {
	hs := r.load()
	out := make([]HostUpdates, len(hs))
	var wg sync.WaitGroup
	for i, h := range hs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			out[i] = checkHost(ctx, h)
		}()
	}
	wg.Wait()
	return out
}

func checkHost(ctx context.Context, h Host) (hu HostUpdates) {
	hu = HostUpdates{ID: h.ID, Name: h.Name, Containers: []ContainerUpdate{}}
	c := docker.NewRemote(h.URL, h.Token, h.Fingerprint)
	var info struct {
		Version  string   `json:"version"`
		Features []string `json:"features"`
	}
	ictx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	if err := c.Raw(ictx, "GET", "/aspectra/v1/info", nil, nil, &info); err != nil {
		if docker.IsNotFound(err) || strings.Contains(err.Error(), "nicht erlaubt") {
			hu.Online = true
			hu.Error = "aspectra-agent ist zu alt für Updates – bitte auf dem Host aktualisieren (docker pull ghcr.io/aspectra-world/aspectra-agent:latest, Container neu erstellen)"
			return hu
		}
		hu.Error = err.Error()
		return hu
	}
	hu.Online, hu.AgentVersion, hu.CanUpdate = true, info.Version, hasFeature(info.Features, "update")
	hu.CanSelf = hasFeature(info.Features, "self-update")
	switch {
	case hasFeature(info.Features, "host-updates"):
		done := make(chan struct{})
		defer func() { <-done }()
		go func() { // next to the containers: reading the package sources takes a while
			defer close(done)
			hu.setSystem(hostSystem(ctx, c, true))
		}()
	case hasFeature(info.Features, "host-updates-off"):
		hu.SystemState = "off"
	default:
		hu.SystemState = "old"
	}
	checked, ups, err := CheckContainers(ctx, c, nil)
	if err != nil {
		hu.Error = err.Error()
		return hu
	}
	hu.Checked, hu.Containers = checked, ups
	return hu
}

func (h *HostUpdates) setSystem(st agent.HostSystem, err error) {
	h.SystemState, h.System, h.SystemError = "ok", &st, ""
	if err != nil {
		h.SystemState, h.System, h.SystemError = "error", nil, err.Error()
	}
}

func hostSystem(ctx context.Context, c *docker.Client, refresh bool) (agent.HostSystem, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	q := url.Values{}
	if refresh {
		q.Set("refresh", "1")
	}
	var st agent.HostSystem
	return st, c.Raw(ctx, "GET", "/aspectra/v1/host/system", q, nil, &st)
}

// ReadSystem asks a host again for its open system updates (without reading
// the package sources) and puts the answer into hu.
func (r *Registry) ReadSystem(ctx context.Context, hu *HostUpdates) {
	c, err := r.Client(hu.ID)
	if err != nil {
		return
	}
	hu.setSystem(hostSystem(ctx, c, false))
}

// StartSystemUpgrade begins the upgrade of the host's packages. It runs there
// as a service of its own; if one is already under way, that one goes on.
func (r *Registry) StartSystemUpgrade(ctx context.Context, hostID string) error {
	c, err := r.Client(hostID)
	if err != nil {
		return err
	}
	return c.Raw(ctx, "POST", "/aspectra/v1/host/upgrade", nil, nil, nil)
}

// FollowSystemUpgrade hands the upgrade's log to fn, from line skip on, until
// the connection ends.
func (r *Registry) FollowSystemUpgrade(ctx context.Context, hostID string, skip int, fn func(string)) error {
	c, err := r.Client(hostID)
	if err != nil {
		return err
	}
	resp, err := c.Stream(ctx, "GET", "/aspectra/v1/host/upgrade", url.Values{"skip": {fmt.Sprint(skip)}})
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		fn(sc.Text())
	}
	return sc.Err()
}

// RebootHost restarts the host itself.
func (r *Registry) RebootHost(ctx context.Context, hostID string) error {
	c, err := r.Client(hostID)
	if err != nil {
		return err
	}
	return c.Raw(ctx, "POST", "/aspectra/v1/host/reboot", nil, nil, nil)
}

// CheckContainers compares the image digest of every container the engine of c
// runs (skip leaves some out) with the registry's current one for its tag. It
// returns how many were compared and those with an update or a check error.
func CheckContainers(ctx context.Context, c *docker.Client, skip func(docker.ContainerSummary) bool) (int, []ContainerUpdate, error) {
	out := []ContainerUpdate{}
	all, err := c.Containers(ctx)
	if err != nil {
		return 0, out, err
	}
	cs := all[:0:0]
	for _, x := range all {
		if skip == nil || !skip(x) {
			cs = append(cs, x)
		}
	}
	checked := 0
	// one registry lookup per image reference
	type res struct {
		digest string
		err    error
	}
	refs := map[string]*res{}
	for _, x := range cs {
		if x.Image != "" && !strings.HasPrefix(x.Image, "sha256:") && !strings.Contains(x.Image, "@") {
			refs[x.Image] = nil
		}
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)
	for ref := range refs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			d, err := c.RemoteDigest(ctx, ref)
			mu.Lock()
			refs[ref] = &res{d, err}
			mu.Unlock()
		}()
	}
	wg.Wait()
	local := map[string][]string{} // image id → repo digests
	for _, x := range cs {
		name := strings.TrimPrefix(firstName(x.Names), "/")
		rr, ok := refs[x.Image]
		if !ok {
			continue // pinned by digest or started from an image id: nothing to compare
		}
		checked++
		if rr.err != nil {
			out = append(out, ContainerUpdate{ID: x.ID, Name: name, Image: x.Image, Error: "Registry nicht erreichbar: " + rr.err.Error()})
			continue
		}
		ds, seen := local[x.ImageID]
		if !seen {
			ds, _, _ = c.ImageDigests(ctx, x.ImageID)
			local[x.ImageID] = ds
		}
		if len(ds) == 0 {
			continue // locally built image, no registry version to compare
		}
		current := false
		for _, d := range ds {
			if strings.HasSuffix(d, "@"+rr.digest) {
				current = true
			}
		}
		if !current {
			out = append(out, ContainerUpdate{ID: x.ID, Name: name, Image: x.Image, Update: true})
		}
	}
	return checked, out, nil
}

func firstName(n []string) string {
	if len(n) == 0 {
		return ""
	}
	return n[0]
}

// UpdateContainer asks the host's agent to update one container. It blocks
// until the agent finished (pull, re-create, health check, rollback).
func (r *Registry) UpdateContainer(ctx context.Context, hostID, containerID string) (agent.UpdateResult, error) {
	h, ok := r.Get(hostID)
	if !ok {
		return agent.UpdateResult{}, errors.New("unbekannter Docker-Host")
	}
	if !docker.ValidID(containerID) {
		return agent.UpdateResult{}, errors.New("ungültige Container-ID")
	}
	return r.updateStream(ctx, h, containerID, nil)
}

// UpdateContainerProgress is UpdateContainer with the agent's steps as they
// happen. Agents before 0.12.5 answer with the result alone; then there are no steps.
func (r *Registry) UpdateContainerProgress(ctx context.Context, hostID, containerID string, report agent.Progress) (agent.UpdateResult, error) {
	h, ok := r.Get(hostID)
	if !ok {
		return agent.UpdateResult{}, errors.New("unbekannter Docker-Host")
	}
	if !docker.ValidID(containerID) {
		return agent.UpdateResult{}, errors.New("ungültige Container-ID")
	}
	return r.updateStream(ctx, h, containerID, report)
}

func (r *Registry) updateStream(ctx context.Context, h Host, containerID string, report agent.Progress) (agent.UpdateResult, error) {
	var res agent.UpdateResult
	resp, err := docker.NewRemote(h.URL, h.Token, h.Fingerprint).Stream(ctx, "POST", "/aspectra/v1/containers/"+containerID+"/update", url.Values{"progress": {"1"}})
	if err != nil {
		return res, err
	}
	defer resp.Body.Close()
	return decodeUpdate(resp.Body, report)
}

// decodeUpdate reads an agent's answer: progress lines and the result, or (older
// agents) the result alone.
func decodeUpdate(body io.Reader, report agent.Progress) (agent.UpdateResult, error) {
	var res agent.UpdateResult
	dec := json.NewDecoder(body)
	for {
		var line struct {
			Progress *agent.UpdateStep   `json:"progress"`
			Result   *agent.UpdateResult `json:"result"`
		}
		raw := json.RawMessage{}
		if err := dec.Decode(&raw); err != nil {
			return res, fmt.Errorf("Antwort des Agents unvollständig: %w", err)
		}
		if err := json.Unmarshal(raw, &line); err != nil {
			return res, err
		}
		switch {
		case line.Progress != nil:
			if report != nil {
				report(line.Progress.Step, line.Progress.Pct)
			}
		case line.Result != nil:
			return *line.Result, nil
		default: // an older agent: the result itself
			return res, json.Unmarshal(raw, &res)
		}
	}
}

// UpdateAgent asks the host's agent to pull its newest image and replace itself.
func (r *Registry) UpdateAgent(ctx context.Context, hostID string) (agent.SelfUpdateResult, error) {
	h, ok := r.Get(hostID)
	if !ok {
		return agent.SelfUpdateResult{}, errors.New("unbekannter Docker-Host")
	}
	var res agent.SelfUpdateResult
	err := docker.NewRemote(h.URL, h.Token, h.Fingerprint).Raw(ctx, "POST", "/aspectra/v1/self-update", nil, nil, &res)
	if docker.IsNotFound(err) {
		return res, errors.New("Dieser Agent kann sich noch nicht selbst aktualisieren – einmal von Hand auf dem Host neu starten")
	}
	return res, err
}

// Poweroff asks the host's agent to shut the host down (UPS; needs AGENT_ALLOW_POWEROFF=1 there).
func (r *Registry) Poweroff(ctx context.Context, hostID string) error {
	h, ok := r.Get(hostID)
	if !ok {
		return errors.New("unbekannter Docker-Host")
	}
	return docker.NewRemote(h.URL, h.Token, h.Fingerprint).Raw(ctx, "POST", "/aspectra/v1/poweroff", nil, nil, nil)
}

// ErrAgentTooOld: the host's agent predates the stats endpoint (0.6.0).
var ErrAgentTooOld = errors.New("aspectra-agent zu alt für Ressourcen – bitte auf dem Host aktualisieren")

// Stats reads the host's CPU, memory, disk and (with host networking) network
// through its agent.
func (r *Registry) Stats(ctx context.Context, hostID string) (agent.HostStats, error) {
	h, ok := r.Get(hostID)
	if !ok {
		return agent.HostStats{}, errors.New("unbekannter Docker-Host")
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var st agent.HostStats
	err := docker.NewRemote(h.URL, h.Token, h.Fingerprint).Raw(ctx, "GET", "/aspectra/v1/stats", nil, nil, &st)
	if err != nil && (docker.IsNotFound(err) || strings.Contains(err.Error(), "unbekannte Agent-Funktion") || strings.Contains(err.Error(), "nicht erlaubt")) {
		return st, ErrAgentTooOld
	}
	st.Host = h.Name
	return st, err
}

// ---------- backup of remote hosts ----------

// ErrNoBackup: the host's agent is too old for backups, or they are switched off there.
var ErrNoBackup = errors.New("Der Agent auf diesem Host kann noch keine Sicherungen – bitte unter Docker → Hosts aktualisieren")

func backupErr(err error) error {
	if err == nil {
		return nil
	}
	if docker.IsNotFound(err) && strings.Contains(err.Error(), "unbekannte Agent-Funktion") {
		return ErrNoBackup
	}
	return err
}

// Names lists the hosts (id and name), without checking them.
func (r *Registry) Names() [][2]string {
	out := [][2]string{}
	for _, h := range r.load() {
		out = append(out, [2]string{h.ID, h.Name})
	}
	return out
}

// BackupList: the host's containers and what of them can be backed up.
func (r *Registry) BackupList(ctx context.Context, hostID string) ([]agent.BackupContainer, error) {
	c, err := r.Client(hostID)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	var out []agent.BackupContainer
	return out, backupErr(c.Raw(ctx, "GET", "/aspectra/v1/backup", nil, nil, &out))
}

// BackupStream opens the backup of one container. Reading it to the end returns
// io.EOF only if the agent says it is complete.
func (r *Registry) BackupStream(ctx context.Context, hostID, container string, stop bool, skip []string) (io.ReadCloser, error) {
	c, err := r.Client(hostID)
	if err != nil {
		return nil, err
	}
	q := url.Values{"skip": skip}
	if stop {
		q.Set("stop", "1")
	}
	resp, err := c.Stream(ctx, "GET", "/aspectra/v1/containers/"+url.PathEscape(container)+"/backup", q)
	if err != nil {
		return nil, backupErr(err)
	}
	return &checkedBody{resp}, nil
}

type checkedBody struct{ resp *http.Response }

func (b *checkedBody) Close() error { return b.resp.Body.Close() }

func (b *checkedBody) Read(p []byte) (int, error) {
	n, err := b.resp.Body.Read(p)
	if err == io.EOF && b.resp.Trailer.Get("X-Aspectra-Complete") != "1" {
		if msg, _ := url.QueryUnescape(b.resp.Trailer.Get("X-Aspectra-Error")); msg != "" {
			return n, errors.New(msg)
		}
		return n, errors.New("Übertragung vom Host abgebrochen")
	}
	return n, err
}

// RestoreStream sends a backup back to the host.
func (r *Registry) RestoreStream(ctx context.Context, hostID, container string, body io.Reader) (agent.RestoreResult, error) {
	var res agent.RestoreResult
	c, err := r.Client(hostID)
	if err != nil {
		return res, err
	}
	resp, err := c.Upload(ctx, "POST", "/aspectra/v1/containers/"+url.PathEscape(container)+"/restore", nil, body)
	if err != nil {
		return res, backupErr(err)
	}
	defer resp.Body.Close()
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		return res, fmt.Errorf("Antwort des Agents unvollständig: %w", err)
	}
	return res, nil
}

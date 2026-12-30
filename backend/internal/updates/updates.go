// Package updates aggregates update information (apps, Docker Engine/Compose,
// Debian system packages), runs platform update jobs and the conservative
// auto-update scheduler.
package updates

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"aspectra.local/aspectrad/internal/agent"
	"aspectra.local/aspectrad/internal/apps"
	"aspectra.local/aspectrad/internal/docker"
	"aspectra.local/aspectrad/internal/events"
	"aspectra.local/aspectrad/internal/hub"
	"aspectra.local/aspectrad/internal/jobs"
	"aspectra.local/aspectrad/internal/remotes"
	"aspectra.local/aspectrad/internal/selfupdate"
	"aspectra.local/aspectrad/internal/store"
	"aspectra.local/aspectrad/internal/system"
)

type Settings struct {
	AutoCheck     bool   `json:"autoCheck"`
	CheckHours    int    `json:"checkHours"`
	AutoApps      string `json:"autoApps"` // off | selected | all
	WindowStart   string `json:"windowStart"`
	WindowEnd     string `json:"windowEnd"`
	NotifySuccess bool   `json:"notifySuccess"`
	NotifyFailure bool   `json:"notifyFailure"`
	AutoDocker    bool   `json:"autoDocker"`
	AutoSystem    bool   `json:"autoSystem"`
	Paused        bool   `json:"paused"`
}

func DefaultSettings() Settings {
	return Settings{AutoCheck: true, CheckHours: 12, AutoApps: "off", WindowStart: "03:00", WindowEnd: "05:00",
		NotifySuccess: true, NotifyFailure: true}
}

var hhmm = regexp.MustCompile(`^([01]\d|2[0-3]):[0-5]\d$`)

func (s Settings) Validate() error {
	if s.CheckHours < 1 || s.CheckHours > 168 {
		return errors.New("Prüfintervall: 1–168 Stunden")
	}
	if s.AutoApps != "off" && s.AutoApps != "selected" && s.AutoApps != "all" {
		return errors.New("ungültiger Modus für App-Updates")
	}
	if !hhmm.MatchString(s.WindowStart) || !hhmm.MatchString(s.WindowEnd) {
		return errors.New("Zeitfenster im Format HH:MM")
	}
	return nil
}

type Component struct {
	Installed string `json:"installed"`
	Available string `json:"available"`
	Update    bool   `json:"update"`
	Error     string `json:"error,omitempty"`
}

type Result struct {
	LastCheck  int64                 `json:"lastCheck"`
	Apps       []apps.AppUpdate      `json:"apps"`
	Docker     Component             `json:"docker"`
	Compose    Component             `json:"compose"`
	System     Component             `json:"system"`
	SystemPkgs []string              `json:"systemPackages"`
	Aspectra   Component             `json:"aspectra"`
	Hosts      []remotes.HostUpdates `json:"hosts"`
	// containers on this server outside the App Store (those are under Apps)
	Local        []remotes.ContainerUpdate `json:"local"`
	LocalError   string                    `json:"localError,omitempty"`
	RebootNeeded bool                      `json:"rebootNeeded"`
	Count        int                       `json:"count"`
}

type Service struct {
	Store   *store.Store
	Apps    *apps.Manager
	Docker  *docker.Client
	Jobs    *jobs.Manager
	Hub     *hub.Hub
	Host    *system.Host
	Self    *selfupdate.Service
	Remotes *remotes.Registry
	Bus     *events.Bus
	checkMu sync.Mutex
}

func (s *Service) Settings() Settings {
	st := DefaultSettings()
	json.Unmarshal([]byte(s.Store.Setting("updates.settings", "{}")), &st)
	return st
}

func (s *Service) SaveSettings(st Settings) error {
	if err := st.Validate(); err != nil {
		return err
	}
	b, _ := json.Marshal(st)
	return s.Store.SetSetting("updates.settings", string(b))
}

func (s *Service) Cached() Result {
	var r Result
	json.Unmarshal([]byte(s.Store.Setting("updates.cache", "{}")), &r)
	if r.Apps == nil {
		r.Apps = []apps.AppUpdate{}
	}
	if r.SystemPkgs == nil {
		r.SystemPkgs = []string{}
	}
	if r.Hosts == nil {
		r.Hosts = []remotes.HostUpdates{}
	}
	r.Aspectra = selfComponent(s.Self.Cached())
	if r.Aspectra.Update {
		r.Count++ // the stored count never includes aspectraOS itself
	}
	r.RebootNeeded = rebootRequired()
	return r
}

func selfComponent(st selfupdate.Status) Component {
	c := Component{Installed: st.Installed, Available: st.Installed, Update: st.Update, Error: st.Error}
	if st.Release != nil {
		c.Available = st.Release.Version
	}
	return c
}

func rebootRequired() bool {
	_, err := os.Stat("/var/run/reboot-required")
	return err == nil
}

var ErrChecking = errors.New("Prüfung läuft bereits")

// Check performs a real update check and stores the result.
func (s *Service) Check(ctx context.Context) (Result, error) {
	// one check at a time; a caller arriving during a running check waits and
	// gets that fresh result instead of an error
	started := time.Now()
	s.checkMu.Lock()
	defer s.checkMu.Unlock()
	if c := s.Cached(); c.LastCheck >= started.Unix()-1 && c.LastCheck > 0 {
		return c, nil
	}

	s.Hub.Publish("updates.checking", true)
	r := Result{LastCheck: time.Now().Unix()}
	r.Apps = s.Apps.CheckUpdates(ctx)
	if v, err := s.Docker.Version(ctx); err == nil {
		r.Docker.Installed = v.Version
	} else {
		r.Docker.Error = err.Error()
	}
	if out, err := system.Run(ctx, 20*time.Second, "docker", "compose", "version", "--short"); err == nil {
		r.Compose.Installed = strings.TrimPrefix(strings.TrimSpace(out), "v")
	} else {
		r.Compose.Error = "Docker Compose nicht gefunden"
	}
	if s.Host.Managed {
		if _, err := system.RunHost(ctx, 5*time.Minute, "apt-get", "update", "-q"); err != nil {
			r.System.Error = "Paketquellen konnten nicht aktualisiert werden: " + err.Error()
		}
		r.Docker.Available = aptCandidate(ctx, "docker-ce", r.Docker.Installed)
		r.Compose.Available = aptCandidate(ctx, "docker-compose-plugin", r.Compose.Installed)
		r.SystemPkgs = upgradable(ctx)
		r.System.Installed = fmt.Sprintf("%d Pakete aktualisierbar", len(r.SystemPkgs))
		r.System.Update = len(r.SystemPkgs) > 0
	} else {
		msg := "Nur auf einem installierten aspectraOS prüfbar"
		r.Docker.Available, r.Compose.Available = r.Docker.Installed, r.Compose.Installed
		r.System.Error = msg
		r.SystemPkgs = []string{}
	}
	r.Docker.Update = r.Docker.Available != "" && r.Docker.Available != r.Docker.Installed
	r.Compose.Update = r.Compose.Available != "" && r.Compose.Available != r.Compose.Installed
	for _, a := range r.Apps {
		if a.CatalogUpdate || len(a.ImageUpdates) > 0 {
			r.Count++
		}
	}
	if r.Docker.Update {
		r.Count++
	}
	if r.Compose.Update && !r.Docker.Update {
		r.Count++
	}
	if r.System.Update {
		r.Count++
	}
	r.Local = []remotes.ContainerUpdate{}
	if s.Docker != nil {
		self, _ := os.Hostname()
		_, ups, err := remotes.CheckContainers(ctx, s.Docker, func(c docker.ContainerSummary) bool {
			return strings.HasPrefix(c.Labels["com.docker.compose.project"], "aspectra-app-") || (self != "" && strings.HasPrefix(c.ID, self))
		})
		if err != nil {
			r.LocalError = err.Error()
		}
		r.Local = ups
		for _, c := range ups {
			if c.Update {
				r.Count++
			}
		}
	}
	s.Self.Check(ctx) // cached separately; merged in Cached()
	if s.Remotes != nil {
		r.Hosts = s.Remotes.CheckUpdates(ctx)
		for _, h := range r.Hosts {
			for _, c := range h.Containers {
				if c.Update {
					r.Count++
				}
			}
			if h.SystemUpdates() > 0 {
				r.Count++
			}
		}
	}
	b, _ := json.Marshal(r)
	s.Store.SetSetting("updates.cache", string(b))
	r = s.Cached()
	s.Hub.Publish("updates", r)
	return r, nil
}

// aptCandidate returns the upstream version of the apt candidate ("5:28.1.1-1~debian.13~trixie" → "28.1.1").
func aptCandidate(ctx context.Context, pkg, installed string) string {
	out, err := system.Run(ctx, 30*time.Second, "apt-cache", "policy", pkg)
	if err != nil {
		return installed
	}
	for _, l := range strings.Split(out, "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(l), "Candidate:"); ok {
			return upstreamVersion(strings.TrimSpace(v))
		}
	}
	return installed
}

func upstreamVersion(v string) string {
	if i := strings.Index(v, ":"); i >= 0 {
		v = v[i+1:]
	}
	if i := strings.IndexAny(v, "-~"); i >= 0 {
		v = v[:i]
	}
	return v
}

var dockerPkgs = []string{"docker-ce", "docker-ce-cli", "containerd.io", "docker-compose-plugin", "docker-buildx-plugin"}

func upgradable(ctx context.Context) []string {
	out, err := system.Run(ctx, time.Minute, "apt", "list", "--upgradable", "-qq")
	if err != nil {
		return []string{}
	}
	pkgs := []string{}
	for _, l := range strings.Split(out, "\n") {
		name, _, ok := strings.Cut(l, "/")
		if !ok || name == "" {
			continue
		}
		isDocker := false
		for _, d := range dockerPkgs {
			if name == d {
				isDocker = true
			}
		}
		if !isDocker { // Docker packages are held and updated separately
			pkgs = append(pkgs, strings.TrimSpace(l))
		}
	}
	return pkgs
}

// UpdateDocker upgrades Docker Engine + Compose through apt.
func (s *Service) UpdateDocker(trigger, user string) (jobs.Info, error) {
	if !s.Host.Managed {
		return jobs.Info{}, system.ErrUnavailable
	}
	return s.Jobs.Start("docker-update", "docker-engine", trigger, user, func(j *jobs.Job) error {
		ctx := context.Background()
		before, _ := s.Docker.Version(ctx)
		j.SetVersions(before.Version, "")
		j.Logf("Hinweis: Während des Updates werden laufende Container kurz unterbrochen (live-restore ist aktiv, wo möglich).")
		j.Step("Paketquellen aktualisieren", 10)
		if _, err := system.RunHost(ctx, 5*time.Minute, "apt-get", "update", "-q"); err != nil {
			return err
		}
		j.Step("Docker-Pakete herunterladen", 15)
		system.RunHost(ctx, time.Minute, "apt-mark", append([]string{"unhold"}, dockerPkgs...)...)
		defer system.RunHost(context.Background(), time.Minute, "apt-mark", append([]string{"hold"}, dockerPkgs...)...)
		args := append([]string{"install", "-y", "-q", "--only-upgrade", "-o", "Dpkg::Options::=--force-confold"}, dockerPkgs...)
		if out, err := aptWithStatus(ctx, j, 30*time.Minute, args...); err != nil {
			j.Logf("%s", out)
			return err
		}
		j.Step("Docker aktivieren und starten", 70)
		if _, err := system.Run(ctx, 2*time.Minute, "systemctl", "enable", "--now", "docker.service"); err != nil {
			return err
		}
		j.Step("Version prüfen", 90)
		var after docker.Version
		var err error
		for i := 0; i < 20; i++ {
			if after, err = s.Docker.Version(ctx); err == nil {
				break
			}
			time.Sleep(3 * time.Second)
		}
		if err != nil {
			return fmt.Errorf("Docker antwortet nach dem Update nicht: %w", err)
		}
		j.SetVersions(before.Version, after.Version)
		if rebootRequired() {
			j.Logf("Ein Neustart des Systems wird empfohlen.")
		}
		go s.Check(context.Background())
		return nil
	})
}

// aptWithStatus runs apt-get with its machine-readable status on stdout and
// moves the job along: downloading 15–45 %, installing 45–90 %.
func aptWithStatus(ctx context.Context, j *jobs.Job, timeout time.Duration, args ...string) (string, error) {
	installing := false
	full := append([]string{"-o", "APT::Status-Fd=1"}, args...)
	return system.RunHostLines(ctx, timeout, func(line string) {
		kind, pct, ok := aptStatus(line)
		if !ok {
			return
		}
		switch kind {
		case "dlstatus":
			j.Progress(15 + int(30*pct/100))
		case "pmstatus":
			if !installing {
				installing = true
				j.Step("Pakete installieren", 45)
			}
			j.Progress(45 + int(45*pct/100))
		}
	}, "apt-get", full...)
}

// aptStatus reads "dlstatus:1:42.5:…" / "pmstatus:pkg:42.5:…" lines of APT::Status-Fd.
func aptStatus(line string) (string, float64, bool) {
	parts := strings.SplitN(line, ":", 4)
	if len(parts) < 4 || (parts[0] != "dlstatus" && parts[0] != "pmstatus") {
		return "", 0, false
	}
	p, err := strconv.ParseFloat(parts[2], 64)
	if err != nil {
		return "", 0, false
	}
	return parts[0], min(max(p, 0), 100), true
}

func (s *Service) UpdateSystem(trigger, user string) (jobs.Info, error) {
	if !s.Host.Managed {
		return jobs.Info{}, system.ErrUnavailable
	}
	return s.Jobs.Start("system-update", "system", trigger, user, func(j *jobs.Job) error {
		ctx := context.Background()
		j.Step("Paketquellen aktualisieren", 5)
		if _, err := system.RunHost(ctx, 5*time.Minute, "apt-get", "update", "-q"); err != nil {
			return err
		}
		j.Step("Systempakete herunterladen", 15)
		out, err := aptWithStatus(ctx, j, 60*time.Minute, "upgrade", "-y", "-q", "-o", "Dpkg::Options::=--force-confold", "-o", "Dpkg::Options::=--force-confdef")
		for _, l := range strings.Split(out, "\n") {
			if strings.HasPrefix(l, "Setting up") || strings.HasPrefix(l, "Unpacking") {
				j.Logf("%s", l)
			}
		}
		if err != nil {
			return err
		}
		if rebootRequired() {
			j.Logf("Ein Neustart ist erforderlich, um alle Updates zu aktivieren.")
		}
		go s.Check(context.Background())
		return nil
	})
}

// ---- scheduler ----

func inWindow(now time.Time, start, end string) bool {
	cur := now.Format("15:04")
	if start <= end {
		return cur >= start && cur < end
	}
	return cur >= start || cur < end // window over midnight
}

func (s *Service) notify(level, title, body string) {
	st := s.Settings()
	if (level == "error" && !st.NotifyFailure) || (level == "success" && !st.NotifySuccess) {
		return
	}
	s.Store.Notify(level, title, body, time.Now().Unix())
	s.Hub.Publish("notification", map[string]string{"level": level, "title": title, "body": body})
}

// WatchJobs turns finished update jobs into notifications.
func (s *Service) JobFinished(in jobs.Info) {
	if !strings.HasSuffix(in.Kind, "update") {
		return
	}
	switch in.Status {
	case "succeeded":
		s.notify("success", "Update erfolgreich", fmt.Sprintf("%s wurde aktualisiert.", in.Target))
		s.Bus.Publish(events.Event{Kind: events.UpdateSucceeded, Level: "success", Key: in.Target, Title: "Update erfolgreich: " + in.Target, Body: fmt.Sprintf("%s wurde aktualisiert.", in.Target)})
	case "failed", "rolled_back", "interrupted":
		s.notify("error", "Update fehlgeschlagen", fmt.Sprintf("%s: %s", in.Target, in.Error))
		s.Bus.Publish(events.Event{Kind: events.UpdateFailed, Level: "error", Key: in.Target, Title: "Update fehlgeschlagen: " + in.Target, Body: in.Error})
	}
}

func (s *Service) RunScheduler(ctx context.Context) {
	t := time.NewTicker(5 * time.Minute)
	defer t.Stop()
	for {
		s.tick(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (s *Service) tick(ctx context.Context) {
	st := s.Settings()
	if st.Paused {
		return
	}
	cache := s.Cached()
	if st.AutoCheck && time.Since(time.Unix(cache.LastCheck, 0)) >= time.Duration(st.CheckHours)*time.Hour {
		slog.Info("automatic update check")
		if r, err := s.Check(ctx); err == nil {
			cache = r
		}
	}
	if !inWindow(time.Now(), st.WindowStart, st.WindowEnd) {
		return
	}
	if st.AutoApps != "off" {
		installed := s.Apps.InstalledApps()
		for _, a := range cache.Apps {
			if !(a.CatalogUpdate || len(a.ImageUpdates) > 0) || a.Notice != "" || a.Critical {
				continue // notices and critical apps always need a human
			}
			if st.AutoApps == "selected" && !installed[a.ID].AutoUpdate {
				continue
			}
			if _, err := s.Apps.Update(a.ID, apps.UpdateOptions{Trigger: "auto", User: "system"}); err == nil {
				// one at a time: wait for this app before starting the next
				for s.Jobs.Busy(a.ID) {
					time.Sleep(5 * time.Second)
				}
			}
		}
	}
	if st.AutoSystem && cache.System.Update {
		s.UpdateSystem("auto", "system")
	}
	if st.AutoDocker && cache.Docker.Update {
		for s.Jobs.Busy("system") {
			time.Sleep(5 * time.Second)
		}
		s.UpdateDocker("auto", "system")
	}
}

// UpdateHostContainer updates one container on a connected Docker host via its
// aspectra-agent (pull, re-create with the same settings, health check,
// automatic restore of the old container on failure).
func (s *Service) UpdateHostContainer(hostID, containerID, user string) (jobs.Info, error) {
	return s.updateHostContainer(hostID, containerID, "manual", user)
}

func (s *Service) updateHostContainer(hostID, containerID, trigger, user string) (jobs.Info, error) {
	h, ok := s.Remotes.Get(hostID)
	if !ok {
		return jobs.Info{}, errors.New("unbekannter Docker-Host")
	}
	name := containerID
	for _, hu := range s.Cached().Hosts {
		for _, c := range hu.Containers {
			if hu.ID == hostID && c.ID == containerID {
				name = c.Name
			}
		}
	}
	if name == containerID { // not in the last check: ask the host for its name
		if c, err := s.Remotes.Client(hostID); err == nil {
			var info struct{ Name string }
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			if c.Raw(ctx, "GET", docker.V+"/containers/"+containerID+"/json", nil, nil, &info) == nil && info.Name != "" {
				name = strings.TrimPrefix(info.Name, "/")
			}
			cancel()
		}
	}
	return s.Jobs.Start("host-update", h.Name+"/"+name, trigger, user, func(j *jobs.Job) error {
		j.Step(fmt.Sprintf("%s auf %s aktualisieren", name, h.Name), 2)
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
		defer cancel()
		res, err := s.Remotes.UpdateContainerProgress(ctx, hostID, containerID, stepper(j))
		for _, l := range strings.Split(strings.TrimSpace(res.Log), "\n") {
			if l != "" {
				j.Logf("%s", l)
			}
		}
		if err != nil {
			return err
		}
		short := func(id string) string { id = strings.TrimPrefix(id, "sha256:"); return id[:min(12, len(id))] }
		j.SetVersions(res.Image+" "+short(res.FromID), res.Image+" "+short(res.ToID))
		if res.RolledBack {
			j.Recovered("Alter Container läuft wieder (Konfiguration und Volumes unverändert)")
		}
		if res.Error != "" {
			return errors.New(res.Error)
		}
		s.markHostContainer(hostID, containerID)
		if !res.Updated {
			j.Logf("Container war bereits aktuell")
		}
		return nil
	})
}

// ErrManagedApp: the container belongs to an app installed from the catalog;
// those are updated as a whole under Updates → Apps (versions, migrations).
var ErrManagedApp = errors.New("Dieser Container gehört zu einer App aus dem App Store – bitte unter Updates → Apps aktualisieren")

// UpdateLocalContainer updates one container on this server like a host
// container: pull its image, re-create it with the same settings when the
// image changed, wait until it runs (or is healthy), otherwise restore the old one.
func (s *Service) UpdateLocalContainer(containerID, user string) (jobs.Info, error) {
	return s.updateLocalContainer(containerID, "manual", user)
}

func (s *Service) updateLocalContainer(containerID, trigger, user string) (jobs.Info, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var c struct {
		Name   string
		Config struct{ Labels map[string]string }
	}
	if err := s.Docker.Raw(ctx, "GET", docker.V+"/containers/"+containerID+"/json", nil, nil, &c); err != nil {
		return jobs.Info{}, err
	}
	if strings.HasPrefix(c.Config.Labels["com.docker.compose.project"], "aspectra-app-") {
		return jobs.Info{}, ErrManagedApp
	}
	name := strings.TrimPrefix(c.Name, "/")
	self, _ := os.Hostname() // aspectrad itself, when it runs in a container (development)
	return s.Jobs.Start("container-update", name, trigger, user, func(j *jobs.Job) error {
		j.Step(name+" aktualisieren", 2)
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
		defer cancel()
		res := agent.UpdateProgress(ctx, s.Docker, containerID, self, stepper(j))
		for _, l := range strings.Split(strings.TrimSpace(res.Log), "\n") {
			if l != "" {
				j.Logf("%s", l)
			}
		}
		short := func(id string) string { id = strings.TrimPrefix(id, "sha256:"); return id[:min(12, len(id))] }
		j.SetVersions(res.Image+" "+short(res.FromID), res.Image+" "+short(res.ToID))
		if res.RolledBack {
			j.Recovered("Alter Container läuft wieder (Konfiguration und Volumes unverändert)")
		}
		if res.Error != "" {
			return errors.New(res.Error)
		}
		if !res.Updated {
			j.Logf("Container war bereits aktuell")
		}
		s.markLocalContainer(containerID)
		return nil
	})
}

// markLocalContainer removes an updated container of this server from the cached list.
func (s *Service) markLocalContainer(containerID string) {
	s.checkMu.Lock()
	defer s.checkMu.Unlock()
	var r Result
	if json.Unmarshal([]byte(s.Store.Setting("updates.cache", "{}")), &r) != nil {
		return
	}
	keep := []remotes.ContainerUpdate{}
	for _, c := range r.Local {
		if c.ID == containerID && c.Update {
			r.Count--
			continue
		}
		keep = append(keep, c)
	}
	r.Local = keep
	b, _ := json.Marshal(r)
	s.Store.SetSetting("updates.cache", string(b))
	s.Hub.Publish("updates", s.Cached())
}

// UpdateContainers is what an automation runs at night: check again, then update
// the containers that have a new image – all of them, or only those named in
// targets ("local/<name>" for this server, "<host id>/<name>" for a Docker host).
// One after the other; it returns when all are done and says how it went.
func (s *Service) UpdateContainers(ctx context.Context, all bool, targets []string) (string, error) {
	r, err := s.Check(ctx)
	if err != nil {
		return "", err
	}
	todo := pick(r, all, targets)
	if len(todo) == 0 {
		return "keine Updates", nil
	}
	var failed []string
	for _, c := range todo {
		var info jobs.Info
		if c.host == "" {
			info, err = s.updateLocalContainer(c.id, "automation", "automation")
		} else {
			info, err = s.updateHostContainer(c.host, c.id, "automation", "automation")
		}
		if err == nil {
			err = s.waitJob(ctx, info.ID)
		}
		if err != nil {
			failed = append(failed, c.name+": "+err.Error())
		}
	}
	done := fmt.Sprintf("%d von %d aktualisiert", len(todo)-len(failed), len(todo))
	if len(failed) > 0 {
		return done, fmt.Errorf("%s; %s", done, strings.Join(failed, "; "))
	}
	return done, nil
}

type candidate struct{ host, id, name string }

// pick: the containers of a check that have an update and are wanted.
func pick(r Result, all bool, targets []string) []candidate {
	want := map[string]bool{}
	for _, t := range targets {
		want[t] = true
	}
	var todo []candidate
	for _, c := range r.Local {
		if c.Update && (all || want["local/"+c.Name]) {
			todo = append(todo, candidate{"", c.ID, c.Name})
		}
	}
	for _, h := range r.Hosts {
		if !h.CanUpdate {
			continue
		}
		for _, c := range h.Containers {
			if c.Update && (all || want[h.ID+"/"+c.Name]) {
				todo = append(todo, candidate{h.ID, c.ID, c.Name})
			}
		}
	}
	return todo
}

// waitJob waits until a job has finished; an error when it did not succeed.
func (s *Service) waitJob(ctx context.Context, id int64) error {
	for {
		in, _, err := s.Jobs.Get(id)
		if err != nil {
			return err
		}
		switch in.Status {
		case "succeeded":
			return nil
		case "running", "queued", "":
		default:
			if in.Error != "" {
				return errors.New(in.Error)
			}
			return errors.New(in.Status)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
}

// stepper turns an update's reports into the job's steps: a new step gets a
// log line, the same step only moves the bar.
func stepper(j *jobs.Job) agent.Progress {
	last := ""
	return func(step string, pct int) {
		if step != last {
			last = step
			j.Step(step, pct)
			return
		}
		j.Progress(pct)
	}
}

// markHostContainer removes an updated container from the cached update list.
func (s *Service) markHostContainer(hostID, containerID string) {
	s.checkMu.Lock()
	defer s.checkMu.Unlock()
	var r Result
	if json.Unmarshal([]byte(s.Store.Setting("updates.cache", "{}")), &r) != nil {
		return
	}
	for i, h := range r.Hosts {
		if h.ID != hostID {
			continue
		}
		keep := []remotes.ContainerUpdate{}
		for _, c := range h.Containers {
			if c.ID == containerID && c.Update {
				r.Count--
				continue
			}
			keep = append(keep, c)
		}
		r.Hosts[i].Containers = keep
	}
	b, _ := json.Marshal(r)
	s.Store.SetSetting("updates.cache", string(b))
	s.Hub.Publish("updates", s.Cached())
}

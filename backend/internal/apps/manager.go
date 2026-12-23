package apps

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/tls"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"aspectra.local/aspectrad/internal/docker"
	"aspectra.local/aspectrad/internal/jobs"
	"aspectra.local/aspectrad/internal/system"
)

type Manager struct {
	cat       atomic.Pointer[Catalog] // swapped as a whole when store sources change
	DataDir   string                  // <data>/apps
	DB        *sql.DB
	Docker    *docker.Client
	Jobs      *jobs.Manager
	Sampler   *system.Sampler
	Cert      func() (cert, key []byte, err error) // for apps with https: true
	ProbeHost string                               // host used for HTTP health probes (127.0.0.1 on the server)
}

// Cat returns the current catalog (built-in apps plus imported store sources).
// A catalog is never modified after it was published.
func (m *Manager) Cat() *Catalog {
	if c := m.cat.Load(); c != nil {
		return c
	}
	return &Catalog{Apps: map[string]*Manifest{}, Errors: map[string]string{}}
}

func (m *Manager) SetCatalog(c *Catalog) { m.cat.Store(c) }

const projectPrefix = "aspectra-app-"

func Project(id string) string { return projectPrefix + id }

// AppFromProject returns the app id for a compose project name, or "".
func AppFromProject(p string) string {
	if id, ok := strings.CutPrefix(p, projectPrefix); ok && ValidAppID(id) {
		return id
	}
	return ""
}

func (m *Manager) appDir(id string) string { return filepath.Join(m.DataDir, id) }

type Installed struct {
	ID          string `json:"id"`
	Version     string `json:"version"`
	InstalledAt int64  `json:"installedAt"`
	AutoUpdate  bool   `json:"autoUpdate"`
}

func (m *Manager) InstalledApps() map[string]Installed {
	out := map[string]Installed{}
	rows, err := m.DB.Query(`SELECT id,version,installed_at,auto_update FROM apps`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var i Installed
		rows.Scan(&i.ID, &i.Version, &i.InstalledAt, &i.AutoUpdate)
		out[i.ID] = i
	}
	return out
}

func (m *Manager) SetAutoUpdate(id string, on bool) error {
	res, err := m.DB.Exec(`UPDATE apps SET auto_update=? WHERE id=?`, on, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errors.New("App ist nicht installiert")
	}
	return nil
}

// Availability explains whether an app can be installed on this machine.
type Availability struct {
	Installable bool     `json:"installable"`
	Reasons     []string `json:"reasons"`
}

func (m *Manager) Check(man *Manifest) Availability {
	a := Availability{Installable: true, Reasons: []string{}}
	add := func(s string) { a.Installable = false; a.Reasons = append(a.Reasons, s) }
	if len(man.Architectures) > 0 && !slices.Contains(man.Architectures, runtime.GOARCH) {
		add(fmt.Sprintf("Nicht für diese CPU-Architektur (%s) verfügbar", runtime.GOARCH))
	}
	st := m.Sampler.Last()
	if man.Requires.MemoryMB > 0 && st.MemTotal > 0 && st.MemTotal < uint64(man.Requires.MemoryMB)<<20 {
		add(fmt.Sprintf("Benötigt mindestens %d MB Arbeitsspeicher", man.Requires.MemoryMB))
	}
	if man.Requires.DiskGB > 0 && freeBytes(m.DataDir) < uint64(man.Requires.DiskGB)<<30 {
		add(fmt.Sprintf("Benötigt mindestens %d GB freien Speicher", man.Requires.DiskGB))
	}
	inst := m.InstalledApps()
	for _, d := range man.Dependencies {
		if _, ok := inst[d]; !ok {
			name := d
			if dm, ok := m.Cat().Apps[d]; ok {
				name = dm.Name
			}
			add("Benötigt zuerst die App „" + name + "“")
		}
	}
	for _, c := range man.Conflicts {
		if _, ok := inst[c]; ok {
			name := c
			if cm, ok := m.Cat().Apps[c]; ok {
				name = cm.Name
			}
			add("Nicht gleichzeitig mit „" + name + "“ nutzbar")
		}
	}
	if man.Port > 0 {
		for id := range inst {
			if o, ok := m.Cat().Apps[id]; ok && id != man.ID && o.Port == man.Port {
				add(fmt.Sprintf("Port %d wird bereits von %s verwendet", man.Port, o.Name))
			}
		}
	}
	if err := m.Docker.Ping(context.Background()); err != nil {
		add("Docker ist nicht erreichbar")
	}
	return a
}

func freeBytes(path string) uint64 {
	os.MkdirAll(path, 0o755)
	var fs syscall.Statfs_t
	if syscall.Statfs(path, &fs) != nil {
		return 0
	}
	return fs.Bavail * uint64(fs.Bsize)
}

// ---- compose ----

func (m *Manager) compose(ctx context.Context, j *jobs.Job, id string, args ...string) (string, error) {
	dir := m.appDir(id)
	full := append([]string{"compose", "--project-name", Project(id), "--project-directory", dir,
		"-f", filepath.Join(dir, "compose.yml"), "--env-file", filepath.Join(dir, ".env"), "--progress", "plain"}, args...)
	cmd := exec.CommandContext(ctx, "docker", full...)
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	pr, pw := io.Pipe()
	cmd.Stdout, cmd.Stderr = pw, pw
	var out strings.Builder
	done := make(chan struct{})
	go func() {
		sc := bufio.NewScanner(pr)
		for sc.Scan() {
			l := sc.Text()
			if out.Len() < 64<<10 {
				out.WriteString(l + "\n")
			}
			if j != nil {
				j.Logf("  %s", l)
			}
		}
		close(done)
	}()
	err := cmd.Run()
	pw.Close()
	<-done
	if err != nil {
		return out.String(), fmt.Errorf("docker compose %s fehlgeschlagen: %s", args[0], lastLine(out.String()))
	}
	return out.String(), nil
}

func lastLine(s string) string {
	l := strings.Split(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(l[len(l)-1])
}

// ---- env ----

var envLineRe = regexp.MustCompile(`^([A-Z][A-Z0-9_]*)=(.*)$`)

func readEnv(path string) map[string]string {
	out := map[string]string{}
	b, err := os.ReadFile(path)
	if err != nil {
		return out
	}
	for _, l := range strings.Split(string(b), "\n") {
		if mm := envLineRe.FindStringSubmatch(l); mm != nil {
			out[mm[1]] = unquote(mm[2])
		}
	}
	return out
}

func unquote(s string) string {
	if len(s) >= 2 && s[0] == '\'' && s[len(s)-1] == '\'' {
		return strings.ReplaceAll(s[1:len(s)-1], `'\''`, `'`)
	}
	return s
}

func writeEnv(path string, env map[string]string) error {
	keys := make([]string, 0, len(env))
	for k := range env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	b.WriteString("# Generated by aspectraOS. Contains secrets – do not share.\n")
	for _, k := range keys {
		// single-quoted: compose treats the content literally
		fmt.Fprintf(&b, "%s='%s'\n", k, strings.ReplaceAll(env[k], `'`, `'\''`))
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(b.String()), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

const secretAlphabet = "abcdefghijkmnopqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789"

func genSecret(n int) string {
	b := make([]byte, n)
	for i := range b {
		x, _ := rand.Int(rand.Reader, big.NewInt(int64(len(secretAlphabet))))
		b[i] = secretAlphabet[x.Int64()]
	}
	return string(b)
}

// buildEnv merges existing values, user input and manifest defaults.
// Existing secrets are never regenerated (that would lock apps out of their DBs).
func (m *Manager) buildEnv(man *Manifest, existing, input map[string]string) (map[string]string, error) {
	env := map[string]string{}
	for k, v := range existing {
		env[k] = v
	}
	for _, f := range man.Env {
		v, ok := input[f.Key]
		if !ok {
			if cur, has := env[f.Key]; has {
				v = cur
			} else {
				v = f.Default
			}
		}
		v = strings.TrimSpace(v)
		if strings.ContainsAny(v, "\n\r\x00") || len(v) > 1024 {
			return nil, fmt.Errorf("%s: ungültiger Wert", f.Label)
		}
		if f.Required && v == "" {
			return nil, fmt.Errorf("%s ist erforderlich", f.Label)
		}
		if f.Pattern != "" && v != "" && !regexp.MustCompile(f.Pattern).MatchString(v) {
			return nil, fmt.Errorf("%s: ungültiges Format", f.Label)
		}
		env[f.Key] = v
	}
	for _, s := range man.Secrets {
		if env[s.Key] == "" {
			env[s.Key] = genSecret(s.Length)
		}
	}
	dir := m.appDir(man.ID)
	env["APP_ID"] = man.ID
	env["APP_DATA_DIR"] = filepath.Join(dir, "data")
	env["APP_TLS_DIR"] = filepath.Join(dir, "tls")
	env["APP_PORT"] = fmt.Sprint(man.Port)
	hosts := []string{"localhost"}
	if hn, err := os.Hostname(); err == nil {
		hosts = append(hosts, hn, hn+".local")
	}
	env["APP_TRUSTED_HOSTS"] = strings.Join(append(hosts, system.LocalIPs()...), " ")
	if _, ok := env["TZ"]; !ok {
		env["TZ"] = hostTZ()
	}
	return env, nil
}

func hostTZ() string {
	if tz, err := os.Readlink("/etc/localtime"); err == nil {
		if z, ok := strings.CutPrefix(tz, "/usr/share/zoneinfo/"); ok {
			return z
		}
	}
	if b, err := os.ReadFile("/etc/timezone"); err == nil {
		return strings.TrimSpace(string(b))
	}
	return "Etc/UTC"
}

// PublicEnv returns the configurable fields with current values; secrets are masked.
func (m *Manager) PublicEnv(id string) map[string]string {
	man, ok := m.Cat().Apps[id]
	if !ok {
		return nil
	}
	cur := readEnv(filepath.Join(m.appDir(id), ".env"))
	out := map[string]string{}
	for _, f := range man.Env {
		if f.Secret {
			if cur[f.Key] != "" {
				out[f.Key] = "••••••••"
			}
			continue
		}
		out[f.Key] = cur[f.Key]
	}
	return out
}

func copyFile(src, dst string, mode os.FileMode) error {
	b, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, b, mode)
}

// ---- lifecycle ----

func (m *Manager) Install(id string, input map[string]string, user string) (jobs.Info, error) {
	man, ok := m.Cat().Apps[id]
	if !ok {
		return jobs.Info{}, errors.New("App nicht im Katalog")
	}
	if _, inst := m.InstalledApps()[id]; inst {
		return jobs.Info{}, errors.New("App ist bereits installiert")
	}
	if av := m.Check(man); !av.Installable {
		return jobs.Info{}, errors.New(strings.Join(av.Reasons, "; "))
	}
	existing := readEnv(filepath.Join(m.appDir(id), ".env")) // reinstall keeps secrets of kept data
	env, err := m.buildEnv(man, existing, input)
	if err != nil {
		return jobs.Info{}, err
	}
	return m.Jobs.Start("install", id, "manual", user, func(j *jobs.Job) error {
		ctx := context.Background()
		j.SetVersions("", man.Version)
		j.Step("Dateien vorbereiten", 5)
		dir := m.appDir(id)
		if err := os.MkdirAll(filepath.Join(dir, "data"), 0o755); err != nil {
			return err
		}
		if err := copyFile(filepath.Join(man.dir, man.Compose), filepath.Join(dir, "compose.yml"), 0o644); err != nil {
			return err
		}
		if err := writeEnv(filepath.Join(dir, ".env"), env); err != nil {
			return err
		}
		if _, err := m.writeCert(man); err != nil {
			return err
		}
		if _, err := m.compose(ctx, j, id, "config", "--quiet"); err != nil {
			return err
		}
		j.Step("Images herunterladen", 15)
		if _, err := m.compose(ctx, j, id, "pull"); err != nil {
			return err
		}
		j.Step("Container starten", 70)
		if _, err := m.compose(ctx, j, id, "up", "-d"); err != nil {
			return err
		}
		if _, err := m.DB.Exec(`INSERT INTO apps(id,version,installed_at) VALUES(?,?,?)`, id, man.Version, time.Now().Unix()); err != nil {
			return err
		}
		j.Step("Auf Bereitschaft warten", 85)
		if err := m.waitHealthy(ctx, j, man); err != nil {
			return fmt.Errorf("App installiert, aber nicht bereit: %w", err)
		}
		digests, _ := m.currentDigests(ctx, id)
		j.SetDigests("", digests)
		return nil
	})
}

func (m *Manager) Uninstall(id string, deleteData bool, user string) (jobs.Info, error) {
	if _, inst := m.InstalledApps()[id]; !inst {
		return jobs.Info{}, errors.New("App ist nicht installiert")
	}
	for _, other := range m.Cat().Apps {
		if _, inst := m.InstalledApps()[other.ID]; inst && slices.Contains(other.Dependencies, id) {
			return jobs.Info{}, fmt.Errorf("„%s“ hängt von dieser App ab", other.Name)
		}
	}
	return m.Jobs.Start("uninstall", id, "manual", user, func(j *jobs.Job) error {
		ctx := context.Background()
		j.Step("Container stoppen und entfernen", 20)
		// "down" without -v: named volumes are kept unless the user asked to delete data
		args := []string{"down", "--remove-orphans"}
		if deleteData {
			args = append(args, "--volumes")
		}
		if _, err := m.compose(ctx, j, id, args...); err != nil {
			return err
		}
		m.DB.Exec(`DELETE FROM apps WHERE id=?`, id)
		if deleteData {
			j.Step("App-Daten löschen", 70)
			if err := os.RemoveAll(m.appDir(id)); err != nil {
				return fmt.Errorf("Daten konnten nicht vollständig gelöscht werden: %w", err)
			}
		} else {
			j.Logf("App-Daten bleiben erhalten in %s", m.appDir(id))
		}
		return nil
	})
}

func (m *Manager) Action(id, action, user string) (jobs.Info, error) {
	if _, inst := m.InstalledApps()[id]; !inst {
		return jobs.Info{}, errors.New("App ist nicht installiert")
	}
	var args []string
	switch action {
	case "start":
		args = []string{"start"}
	case "stop":
		args = []string{"stop"}
	case "restart":
		args = []string{"restart"}
	default:
		return jobs.Info{}, errors.New("unbekannte Aktion")
	}
	return m.Jobs.Start(action, id, "manual", user, func(j *jobs.Job) error {
		j.Step(map[string]string{"start": "Starten", "stop": "Stoppen", "restart": "Neu starten"}[action], 30)
		_, err := m.compose(context.Background(), j, id, args...)
		return err
	})
}

// ---- status ----

type ContainerState struct {
	Name   string `json:"name"`
	State  string `json:"state"`
	Health string `json:"health"`
}

type Status struct {
	State      string           `json:"state"` // running | stopped | starting | error | partial
	Containers []ContainerState `json:"containers"`
}

func (m *Manager) Statuses(ctx context.Context) map[string]Status {
	out := map[string]Status{}
	cs, err := m.Docker.Containers(ctx)
	if err != nil {
		return out
	}
	for _, c := range cs {
		id := AppFromProject(c.Labels["com.docker.compose.project"])
		if id == "" {
			continue
		}
		st := out[id]
		health := ""
		if strings.Contains(c.Status, "(healthy)") {
			health = "healthy"
		} else if strings.Contains(c.Status, "(unhealthy)") {
			health = "unhealthy"
		} else if strings.Contains(c.Status, "health: starting") {
			health = "starting"
		}
		st.Containers = append(st.Containers, ContainerState{Name: strings.TrimPrefix(firstName(c.Names), "/"), State: c.State, Health: health})
		out[id] = st
	}
	for id, st := range out {
		running, total, bad, starting := 0, len(st.Containers), 0, 0
		for _, c := range st.Containers {
			if c.State == "running" {
				running++
			}
			if c.State == "restarting" || c.State == "dead" || c.Health == "unhealthy" {
				bad++
			}
			if c.Health == "starting" {
				starting++
			}
		}
		switch {
		case bad > 0:
			st.State = "error"
		case running == 0:
			st.State = "stopped"
		case starting > 0:
			st.State = "starting"
		case running < total:
			st.State = "partial"
		default:
			st.State = "running"
		}
		out[id] = st
	}
	return out
}

func firstName(n []string) string {
	if len(n) == 0 {
		return ""
	}
	return n[0]
}

// waitHealthy waits until all containers run (and are healthy, if they have a
// healthcheck) and the web UI answers, or the manifest timeout passes.
func (m *Manager) waitHealthy(ctx context.Context, j *jobs.Job, man *Manifest) error {
	deadline := time.Now().Add(time.Duration(man.Health.TimeoutSec) * time.Second)
	var last string
	for time.Now().Before(deadline) {
		st, ok := m.Statuses(ctx)[man.ID]
		switch {
		case !ok:
			last = "keine Container gefunden"
		case st.State == "running":
			if man.Port == 0 || m.httpOK(man) {
				j.Logf("App ist bereit")
				return nil
			}
			last = "Weboberfläche antwortet noch nicht"
		case st.State == "error":
			last = "Container ist fehlerhaft oder startet ständig neu"
		default:
			last = "Status: " + st.State
		}
		time.Sleep(3 * time.Second)
	}
	return fmt.Errorf("Zeitüberschreitung nach %ds (%s)", man.Health.TimeoutSec, last)
}

func (m *Manager) httpOK(man *Manifest) bool {
	path := man.Health.HTTPPath
	if path == "" {
		path = "/"
	}
	c := &http.Client{Timeout: 4 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	scheme := "http"
	if man.HTTPS { // our own certificate, asked on this machine
		scheme, c.Transport = "https", &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, DisableKeepAlives: true}
	}
	resp, err := c.Get(fmt.Sprintf(scheme+"://%s%s", net.JoinHostPort(m.ProbeHost, fmt.Sprint(man.Port)), path))
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode < 500
}

// currentDigests maps each service image to its local RepoDigest/ID (JSON).
func (m *Manager) currentDigests(ctx context.Context, id string) (string, map[string]string) {
	out := map[string]string{}
	for _, ref := range m.images(ctx, id) {
		ds, imgID, err := m.Docker.ImageDigests(ctx, ref)
		if err != nil {
			continue
		}
		v := imgID
		name, _ := docker.SplitRef(ref)
		for _, d := range ds {
			if n, _, _ := strings.Cut(d, "@"); n == name || strings.HasSuffix(n, "/"+name) {
				v = d
				break
			}
		}
		if v == imgID && len(ds) > 0 {
			v = ds[0]
		}
		out[ref] = v + " (" + shortID(imgID) + ")"
	}
	b, _ := json.Marshal(out)
	return string(b), out
}

func shortID(id string) string {
	id = strings.TrimPrefix(id, "sha256:")
	if len(id) > 12 {
		return id[:12]
	}
	return id
}

func (m *Manager) images(ctx context.Context, id string) []string {
	out, err := m.compose(ctx, nil, id, "config", "--images")
	if err != nil {
		return nil
	}
	var refs []string
	for _, l := range strings.Split(strings.TrimSpace(out), "\n") {
		if l = strings.TrimSpace(l); l != "" && docker.ValidImage(l) {
			refs = append(refs, l)
		}
	}
	return refs
}

// Compose runs a docker compose command for an installed app (used by backups to stop/start apps).
func (m *Manager) Compose(ctx context.Context, id string, args ...string) error {
	_, err := m.compose(ctx, nil, id, args...)
	return err
}

// AppDir is the directory holding an app's compose file, .env and data.
func (m *Manager) AppDir(id string) string { return m.appDir(id) }

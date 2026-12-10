// Package backup backs up aspectraOS (database + app data) with restic:
// encrypted, deduplicated, to a local path (USB disk, mounted NAS), S3, a
// restic REST server or WebDAV (e.g. Nextcloud, through rclone). It runs on a
// schedule, keeps a retention policy, tests restores and restores single apps.
//
// The repository key and target secrets stay in the database; they reach
// restic only through its environment and are never logged.
package backup

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"aspectra.local/aspectrad/internal/events"
	"aspectra.local/aspectrad/internal/jobs"
	"aspectra.local/aspectrad/internal/store"
	"aspectra.local/aspectrad/internal/vm"
)

const (
	configKey = "backup.config"
	stateKey  = "backup.state"
	keyKey    = "backup.key"
	mask      = "••••"
)

type Target struct {
	Type   string `json:"type"`   // local | s3 | rest | webdav
	Path   string `json:"path"`   // local directory, or path inside bucket / WebDAV
	URL    string `json:"url"`    // S3 endpoint, REST server or WebDAV address
	Bucket string `json:"bucket"` // S3
	User   string `json:"user"`   // S3 access key, REST/WebDAV user
	Secret string `json:"secret"` // S3 secret key, REST/WebDAV password
	Vendor string `json:"vendor"` // WebDAV: nextcloud | owncloud | other
}

type Schedule struct {
	Enabled bool   `json:"enabled"`
	At      string `json:"at"`   // HH:MM
	Days    []int  `json:"days"` // 0 = Sunday; empty = daily
}

type Keep struct {
	Daily   int `json:"daily"`
	Weekly  int `json:"weekly"`
	Monthly int `json:"monthly"`
}

type Config struct {
	Target    Target   `json:"target"`
	Schedule  Schedule `json:"schedule"`
	Keep      Keep     `json:"keep"`
	Apps      []string `json:"apps"`      // empty = all installed apps
	VMs       []string `json:"vms"`       // empty = all virtual machines
	SkipVMs   bool     `json:"skipVms"`   // back up no virtual machines
	StopApps  bool     `json:"stopApps"`  // stop apps while their data is read (consistent databases)
	AutoCheck bool     `json:"autoCheck"` // restore test after the Sunday backup
	KeySaved  bool     `json:"keySaved"`  // the admin confirmed the key is stored elsewhere
}

type State struct {
	LastRun    int64  `json:"lastRun"`
	LastOK     int64  `json:"lastOk"`
	LastError  string `json:"lastError"`
	Warning    string `json:"warning"`   // last snapshot incomplete (unreadable files)
	LastAdded  int64  `json:"lastAdded"` // bytes new in the last snapshot
	LastTotal  int64  `json:"lastTotal"` // bytes processed in the last snapshot
	LastCheck  int64  `json:"lastCheck"`
	CheckOK    bool   `json:"checkOk"`
	CheckError string `json:"checkError"`
}

type Snapshot struct {
	ID    string    `json:"id"`
	Short string    `json:"short_id"`
	Time  time.Time `json:"time"`
	Paths []string  `json:"paths"`
	Tags  []string  `json:"tags"`
	Apps  []string  `json:"apps"`
	VMs   []vm.Ref  `json:"vms"`
}

// Runner runs restic with the given extra environment; every output line goes to line.
// It returns ErrPartial when restic exits with 3 (snapshot made, some files unreadable).
type Runner func(ctx context.Context, env, args []string, line func(string)) error

var ErrPartial = errors.New("restic: some files could not be read")

type Deps struct {
	DB      *sql.DB
	Jobs    *jobs.Manager
	Bus     *events.Bus
	DataDir string
	Apps    func() []string                                            // installed app IDs
	AppDir  func(id string) string                                     // directory of an app
	Compose func(ctx context.Context, id string, args ...string) error // stop/start an app
	Run     Runner                                                     // nil = real restic
	Obscure func(string) (string, error)                               // rclone password obscuring; nil = rclone obscure
	VMs     VMSource                                                   // nil = no virtual machines
}

// VMSource gives the backup access to the virtual machines (vm.Service).
type VMSource interface {
	Refs() []vm.Ref
	VMDir(id string) string
	Hold(ctx context.Context, id string, logf func(string, ...any)) (func(context.Context) error, error)
	RestoreFrom(ctx context.Context, id, dir string) error
}

type Service struct {
	st  *store.Store
	log *slog.Logger
	d   Deps
	mu  sync.Mutex
	Now func() time.Time
}

func New(st *store.Store, log *slog.Logger, d Deps) *Service {
	if d.Run == nil {
		d.Run = execRestic(filepath.Join(d.DataDir, "cache"))
	}
	if d.Obscure == nil {
		d.Obscure = rcloneObscure
	}
	s := &Service{st: st, log: log, d: d, Now: time.Now}
	if st.Setting(keyKey, "") == "" {
		b := make([]byte, 32)
		rand.Read(b)
		st.SetSetting(keyKey, base64.RawURLEncoding.EncodeToString(b))
	}
	return s
}

// Installed reports whether the restic binary is present.
func Installed() bool { _, err := exec.LookPath("restic"); return err == nil }

func (s *Service) Key() string { return s.st.Setting(keyKey, "") }

func (s *Service) Config() Config {
	c := Config{Schedule: Schedule{At: "03:00"}, Keep: Keep{Daily: 7, Weekly: 4, Monthly: 6}, StopApps: true, AutoCheck: true}
	json.Unmarshal([]byte(s.st.Setting(configKey, "")), &c)
	if c.Apps == nil {
		c.Apps = []string{}
	}
	if c.Schedule.Days == nil {
		c.Schedule.Days = []int{}
	}
	return c
}

func (s *Service) Public() Config {
	c := s.Config()
	if c.Target.Secret != "" {
		c.Target.Secret = mask
	}
	return c
}

func (s *Service) State() State {
	var st State
	json.Unmarshal([]byte(s.st.Setting(stateKey, "")), &st)
	return st
}

func (s *Service) setState(f func(*State)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.State()
	f(&st)
	b, _ := json.Marshal(st)
	s.st.SetSetting(stateKey, string(b))
}

var (
	hhmm   = regexp.MustCompile(`^([01]\d|2[0-3]):[0-5]\d$`)
	appID  = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)
	vmID   = regexp.MustCompile(`^[0-9a-f]{8}$`)
	bucket = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{1,62}$`)
)

func (s *Service) Save(in Config) (Config, error) {
	old := s.Config()
	if in.Target.Secret == mask {
		in.Target.Secret = old.Target.Secret
	}
	t := &in.Target
	t.Path, t.URL, t.User = strings.TrimSpace(t.Path), strings.TrimRight(strings.TrimSpace(t.URL), "/"), strings.TrimSpace(t.User)
	switch t.Type {
	case "":
	case "local":
		if !filepath.IsAbs(t.Path) || strings.Contains(t.Path, "..") {
			return Config{}, errors.New("Bitte einen absoluten Pfad angeben, z. B. /mnt/usb/aspectra-backup")
		}
	case "s3":
		if !bucket.MatchString(t.Bucket) {
			return Config{}, errors.New("Ungültiger Bucket-Name")
		}
		if t.URL == "" {
			t.URL = "https://s3.amazonaws.com"
		}
		if t.User == "" || t.Secret == "" {
			return Config{}, errors.New("Zugangsschlüssel und geheimer Schlüssel fehlen")
		}
	case "rest", "webdav":
		if t.Type == "webdav" && t.User == "" {
			return Config{}, errors.New("Benutzername fehlt")
		}
	default:
		return Config{}, errors.New("Unbekanntes Backup-Ziel")
	}
	if t.Type == "s3" || t.Type == "rest" || t.Type == "webdav" {
		u, err := url.Parse(t.URL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
			return Config{}, errors.New("Ungültige Adresse (http:// oder https://, ohne Zugangsdaten)")
		}
	}
	if t.Type != "local" && strings.Contains(t.Path, "..") {
		return Config{}, errors.New("Ungültiger Pfad")
	}
	if t.Vendor == "" {
		t.Vendor = "nextcloud"
	} else if !slices.Contains([]string{"nextcloud", "owncloud", "other"}, t.Vendor) {
		return Config{}, errors.New("Ungültiger WebDAV-Anbieter")
	}
	if in.Schedule.At == "" {
		in.Schedule.At = "03:00"
	}
	if !hhmm.MatchString(in.Schedule.At) {
		return Config{}, errors.New("Ungültige Uhrzeit")
	}
	for _, d := range in.Schedule.Days {
		if d < 0 || d > 6 {
			return Config{}, errors.New("Ungültiger Wochentag")
		}
	}
	for _, k := range []int{in.Keep.Daily, in.Keep.Weekly, in.Keep.Monthly} {
		if k < 0 || k > 1000 {
			return Config{}, errors.New("Ungültige Aufbewahrung")
		}
	}
	if in.Keep.Daily+in.Keep.Weekly+in.Keep.Monthly == 0 {
		in.Keep.Daily = 1
	}
	for _, a := range in.Apps {
		if !appID.MatchString(a) {
			return Config{}, errors.New("Ungültige App")
		}
	}
	for _, v := range in.VMs {
		if !vmID.MatchString(v) {
			return Config{}, errors.New("Ungültige VM")
		}
	}
	b, _ := json.Marshal(in)
	if err := s.st.SetSetting(configKey, string(b)); err != nil {
		return Config{}, err
	}
	return s.Public(), nil
}

// env builds restic's environment: repository, key and target credentials.
func (s *Service) env(c Config) ([]string, error) {
	t := c.Target
	env := []string{"RESTIC_PASSWORD=" + s.Key()}
	p := strings.Trim(t.Path, "/")
	switch t.Type {
	case "local":
		env = append(env, "RESTIC_REPOSITORY="+t.Path)
	case "s3":
		repo := "s3:" + t.URL + "/" + t.Bucket
		if p != "" {
			repo += "/" + p
		}
		env = append(env, "RESTIC_REPOSITORY="+repo, "AWS_ACCESS_KEY_ID="+t.User, "AWS_SECRET_ACCESS_KEY="+t.Secret)
	case "rest":
		repo := "rest:" + t.URL + "/"
		if p != "" {
			repo += p + "/"
		}
		env = append(env, "RESTIC_REPOSITORY="+repo)
		if t.User != "" {
			env = append(env, "RESTIC_REST_USERNAME="+t.User, "RESTIC_REST_PASSWORD="+t.Secret)
		}
	case "webdav":
		pass, err := s.d.Obscure(t.Secret)
		if err != nil {
			return nil, fmt.Errorf("WebDAV-Passwort: %w", err)
		}
		if p == "" {
			p = "aspectra-backup"
		}
		env = append(env, "RESTIC_REPOSITORY=rclone:aos:"+p, "RCLONE_CONFIG_AOS_TYPE=webdav", "RCLONE_CONFIG_AOS_URL="+t.URL,
			"RCLONE_CONFIG_AOS_VENDOR="+t.Vendor, "RCLONE_CONFIG_AOS_USER="+t.User, "RCLONE_CONFIG_AOS_PASS="+pass)
	default:
		return nil, errors.New("Noch kein Backup-Ziel eingerichtet")
	}
	return env, nil
}

// restic runs one restic command and returns its output (the last 64 KB).
func (s *Service) restic(ctx context.Context, c Config, line func(string), args ...string) (string, error) {
	env, err := s.env(c)
	if err != nil {
		return "", err
	}
	var out strings.Builder
	err = s.d.Run(ctx, env, args, func(l string) {
		if out.Len() < 4<<20 {
			out.WriteString(l + "\n")
		}
		if line != nil {
			line(l)
		}
	})
	return out.String(), err
}

func (s *Service) staging() string { return filepath.Join(s.d.DataDir, "backup-staging") }
func (s *Service) dbCopy() string  { return filepath.Join(s.staging(), "aspectra.db") }

func (s *Service) apps(c Config) []string {
	all := s.d.Apps()
	if len(c.Apps) == 0 {
		return all
	}
	var out []string
	for _, a := range c.Apps {
		if slices.Contains(all, a) {
			out = append(out, a)
		}
	}
	return out
}

func (s *Service) vms(c Config) []vm.Ref {
	if s.d.VMs == nil || c.SkipVMs {
		return nil
	}
	all := s.d.VMs.Refs()
	if len(c.VMs) == 0 {
		return all
	}
	return slices.DeleteFunc(all, func(r vm.Ref) bool { return !slices.Contains(c.VMs, r.ID) })
}

// ensureRepo initialises the repository on first use.
func (s *Service) ensureRepo(ctx context.Context, c Config, j *jobs.Job) error {
	if _, err := s.restic(ctx, c, nil, "cat", "config"); err == nil {
		return nil
	}
	j.Logf("Repository wird angelegt")
	if out, err := s.restic(ctx, c, nil, "init"); err != nil {
		return fmt.Errorf("Backup-Ziel nicht erreichbar oder nicht beschreibbar: %s", lastLine(out, err))
	}
	return nil
}

// Run starts a backup job.
func (s *Service) Run(trigger, user string) (jobs.Info, error) {
	c := s.Config()
	if _, err := s.env(c); err != nil {
		return jobs.Info{}, err
	}
	return s.d.Jobs.Start("backup", "backup", trigger, user, func(j *jobs.Job) error {
		err := s.backup(context.Background(), c, j)
		s.setState(func(st *State) {
			st.LastRun = s.Now().Unix()
			if err != nil {
				st.LastError = err.Error()
			} else {
				st.LastOK, st.LastError = st.LastRun, ""
			}
		})
		if s.d.Bus != nil {
			if err != nil {
				s.d.Bus.Publish(events.Event{Kind: events.BackupFailed, Level: "error", Title: "Backup fehlgeschlagen", Body: err.Error(), Key: "backup"})
			} else {
				st := s.State()
				if st.Warning != "" {
					s.d.Bus.Publish(events.Event{Kind: events.BackupFailed, Level: "warning", Title: "Backup unvollständig", Body: st.Warning, Key: "backup"})
				} else {
					s.d.Bus.Publish(events.Event{Kind: events.BackupSucceeded, Level: "success", Title: "Backup erfolgreich", Body: fmt.Sprintf("%s neu gesichert", human(st.LastAdded)), Key: "backup"})
				}
			}
		}
		return err
	})
}

func (s *Service) backup(ctx context.Context, c Config, j *jobs.Job) error {
	j.Step("Backup-Ziel prüfen", 5)
	if err := s.ensureRepo(ctx, c, j); err != nil {
		return err
	}
	j.Step("Datenbank sichern", 10)
	os.RemoveAll(s.staging())
	if err := os.MkdirAll(s.staging(), 0o700); err != nil {
		return err
	}
	defer os.RemoveAll(s.staging())
	if _, err := s.d.DB.Exec("VACUUM INTO ?", s.dbCopy()); err != nil {
		return fmt.Errorf("Datenbank-Kopie: %w", err)
	}
	paths := []string{s.staging()}
	var unreadableVMs []string
	apps := s.apps(c)
	for _, a := range apps {
		paths = append(paths, s.d.AppDir(a))
	}
	if c.StopApps && len(apps) > 0 {
		j.Step("Apps anhalten", 15)
		for _, a := range apps {
			if err := s.d.Compose(ctx, a, "stop"); err != nil {
				j.Logf("  %s: %v", a, err)
			}
		}
		defer func() {
			j.Logf("» Apps wieder starten")
			for _, a := range apps {
				if err := s.d.Compose(context.Background(), a, "start"); err != nil {
					j.Logf("  %s: %v", a, err)
				}
			}
		}()
	}
	vms := s.vms(c)
	if len(vms) > 0 {
		j.Step("Virtuelle Maschinen vorbereiten", 18)
	}
	var held []vm.Ref
	var releases []func()
	releaseVMs := func() { // as soon as restic has read them, or when the backup fails
		for _, r := range releases {
			r()
		}
		releases = nil
	}
	defer releaseVMs()
	for _, v := range vms {
		release, err := s.d.VMs.Hold(ctx, v.ID, j.Logf)
		if err != nil {
			j.Logf("  VM %s wird nicht gesichert: %v", v.Name, err)
			unreadableVMs = append(unreadableVMs, v.Name)
			continue
		}
		held = append(held, v)
		paths = append(paths, s.d.VMs.VMDir(v.ID))
		releases = append(releases, func() {
			if err := release(context.Background()); err != nil {
				j.Logf("  VM %s: %v", v.Name, err)
			}
		})
	}
	what := fmt.Sprintf("%d Apps", len(apps))
	if len(held) > 0 {
		what += fmt.Sprintf(", %d VMs", len(held))
	}
	j.Step("Sichern ("+what+")", 20)
	args := []string{"backup", "--json", "--host", "aspectraos", "--tag", "aspectra", "--exclude", "*.sock", "--exclude", "backup-overlay.qcow2"}
	for _, a := range apps {
		args = append(args, "--tag", "app:"+a)
	}
	for _, v := range held {
		args = append(args, "--tag", "vm:"+v.ID+":"+url.QueryEscape(v.Name))
	}
	var added, total int64
	unreadable := 0
	last := 0
	out, err := s.restic(ctx, c, func(l string) {
		var m struct {
			Type    string  `json:"message_type"`
			Percent float64 `json:"percent_done"`
			Added   int64   `json:"data_added"`
			Total   int64   `json:"total_bytes_processed"`
			ID      string  `json:"snapshot_id"`
			Error   struct {
				Message string `json:"message"`
			} `json:"error"`
			Item string `json:"item"`
		}
		if json.Unmarshal([]byte(l), &m) != nil {
			return
		}
		switch m.Type {
		case "status":
			if p := 20 + int(m.Percent*65); p >= last+5 {
				last = p
				j.Step(fmt.Sprintf("Sichern … %d %%", int(m.Percent*100)), p)
			}
		case "error":
			if unreadable++; unreadable <= 20 {
				j.Logf("  Nicht lesbar: %s (%s)", m.Item, m.Error.Message)
			}
		case "summary":
			added, total = m.Added, m.Total
			j.Logf("  Snapshot %s: %s neu, %s insgesamt", short(m.ID), human(m.Added), human(m.Total))
		}
	}, append(args, paths...)...)
	releaseVMs()
	warning := ""
	if errors.Is(err, ErrPartial) {
		warning = fmt.Sprintf("%d Dateien konnten nicht gelesen werden – der Rest ist gesichert", unreadable)
		j.Logf("  %s", warning)
		err = nil
	}
	if err == nil && len(unreadableVMs) > 0 {
		w := "Nicht gesichert: VM " + strings.Join(unreadableVMs, ", ")
		if warning != "" {
			w = warning + ". " + w
		}
		warning = w
	}
	if err != nil {
		return fmt.Errorf("restic backup: %s", lastLine(out, err))
	}
	s.setState(func(st *State) { st.LastAdded, st.LastTotal, st.Warning = added, total, warning })
	j.Step("Alte Sicherungen aufräumen", 90)
	k := c.Keep
	if out, err := s.restic(ctx, c, nil, "forget", "--prune", "--host", "aspectraos", "--tag", "aspectra",
		"--keep-daily", fmt.Sprint(k.Daily), "--keep-weekly", fmt.Sprint(k.Weekly), "--keep-monthly", fmt.Sprint(k.Monthly)); err != nil {
		j.Logf("  Aufräumen fehlgeschlagen: %s", lastLine(out, err))
	}
	j.Step("Fertig", 100)
	return nil
}

// Snapshots lists the snapshots, newest first.
func (s *Service) Snapshots(ctx context.Context) ([]Snapshot, error) {
	out, err := s.restic(ctx, s.Config(), nil, "snapshots", "--json", "--host", "aspectraos", "--tag", "aspectra")
	if err != nil {
		return nil, errors.New(lastLine(out, err))
	}
	var list []Snapshot
	if err := json.Unmarshal([]byte(jsonPart(out)), &list); err != nil {
		return nil, fmt.Errorf("restic snapshots: %w", err)
	}
	for i := range list {
		for _, t := range list[i].Tags {
			if a, ok := strings.CutPrefix(t, "app:"); ok {
				list[i].Apps = append(list[i].Apps, a)
			}
			if v, ok := strings.CutPrefix(t, "vm:"); ok {
				id, name, _ := strings.Cut(v, ":")
				name, _ = url.QueryUnescape(name)
				list[i].VMs = append(list[i].VMs, vm.Ref{ID: id, Name: name})
			}
		}
	}
	slices.SortFunc(list, func(a, b Snapshot) int { return b.Time.Compare(a.Time) })
	return list, nil
}

// Check starts a restore test: restic check on 5 % of the data, then the
// database of the newest snapshot is restored and checked by SQLite.
func (s *Service) Check(trigger, user string) (jobs.Info, error) {
	c := s.Config()
	if _, err := s.env(c); err != nil {
		return jobs.Info{}, err
	}
	return s.d.Jobs.Start("backup-check", "backup", trigger, user, func(j *jobs.Job) error {
		err := s.check(context.Background(), c, j)
		s.setState(func(st *State) {
			st.LastCheck, st.CheckOK, st.CheckError = s.Now().Unix(), err == nil, ""
			if err != nil {
				st.CheckError = err.Error()
			}
		})
		if err != nil && s.d.Bus != nil {
			s.d.Bus.Publish(events.Event{Kind: events.BackupFailed, Level: "error", Title: "Wiederherstellungstest fehlgeschlagen", Body: err.Error(), Key: "backup-check"})
		}
		return err
	})
}

func (s *Service) check(ctx context.Context, c Config, j *jobs.Job) error {
	j.Step("Daten prüfen (Stichprobe 5 %)", 10)
	if out, err := s.restic(ctx, c, nil, "check", "--read-data-subset", "5%"); err != nil {
		return fmt.Errorf("restic check: %s", lastLine(out, err))
	}
	j.Step("Datenbank aus dem neuesten Snapshot wiederherstellen", 60)
	tmp, err := os.MkdirTemp(s.d.DataDir, "restore-test-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	if out, err := s.restic(ctx, c, nil, "restore", "latest", "--host", "aspectraos", "--tag", "aspectra", "--target", tmp, "--include", s.dbCopy()); err != nil {
		return fmt.Errorf("restic restore: %s", lastLine(out, err))
	}
	j.Step("Datenbank prüfen", 85)
	restored := filepath.Join(tmp, s.dbCopy())
	if _, err := os.Stat(restored); err != nil {
		return errors.New("Die Datenbank fehlt im neuesten Snapshot – war die letzte Sicherung unvollständig?")
	}
	db, err := sql.Open("sqlite", restored)
	if err != nil {
		return err
	}
	defer db.Close()
	var res string
	var apps int
	if err := db.QueryRow("PRAGMA integrity_check").Scan(&res); err != nil || res != "ok" {
		return fmt.Errorf("wiederhergestellte Datenbank beschädigt: %v %s", err, res)
	}
	if err := db.QueryRow("SELECT count(*) FROM settings").Scan(&apps); err != nil {
		return fmt.Errorf("wiederhergestellte Datenbank unvollständig: %v", err)
	}
	j.Logf("  Datenbank in Ordnung (%d Einstellungen)", apps)
	j.Step("Wiederherstellung funktioniert", 100)
	return nil
}

var snapID = regexp.MustCompile(`^[0-9a-f]{8,64}$`)

// RestoreApp restores one app's data from a snapshot. The current data is
// kept next to it as <dir>.before-restore-<time>.
func (s *Service) RestoreApp(snapshot, app, user string) (jobs.Info, error) {
	c := s.Config()
	if !snapID.MatchString(snapshot) || !appID.MatchString(app) || !slices.Contains(s.d.Apps(), app) {
		return jobs.Info{}, errors.New("Ungültiger Snapshot oder App")
	}
	return s.d.Jobs.Start("backup-restore", "app:"+app, "manual", user, func(j *jobs.Job) error {
		ctx := context.Background()
		dir := s.d.AppDir(app)
		tmp, err := os.MkdirTemp(filepath.Dir(dir), ".restore-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(tmp)
		j.Step("Daten aus dem Snapshot holen", 20)
		if out, err := s.restic(ctx, c, nil, "restore", snapshot, "--target", tmp, "--include", dir); err != nil {
			return fmt.Errorf("restic restore: %s", lastLine(out, err))
		}
		restored := filepath.Join(tmp, dir)
		if _, err := os.Stat(restored); err != nil {
			return errors.New("Dieser Snapshot enthält die App nicht")
		}
		j.Step("App anhalten", 60)
		if err := s.d.Compose(ctx, app, "down"); err != nil {
			j.Logf("  %v", err)
		}
		old := dir + ".before-restore-" + s.Now().Format("20060102-150405")
		j.Step("Daten austauschen", 75)
		if err := os.Rename(dir, old); err != nil {
			return err
		}
		if err := os.Rename(restored, dir); err != nil {
			os.Rename(old, dir)
			return err
		}
		j.Logf("  Bisherige Daten liegen in %s", old)
		j.Step("App starten", 90)
		if err := s.d.Compose(ctx, app, "up", "-d"); err != nil {
			return err
		}
		j.Step("Wiederhergestellt", 100)
		return nil
	})
}

// RestoreVM restores a virtual machine (settings, disk, UEFI variables) from a
// snapshot. An existing VM with the same ID must be off and is replaced; a
// deleted one (or one from another system's backup) comes back.
func (s *Service) RestoreVM(snapshot, id, user string) (jobs.Info, error) {
	c := s.Config()
	if s.d.VMs == nil || !snapID.MatchString(snapshot) || !vmID.MatchString(id) {
		return jobs.Info{}, errors.New("Ungültiger Snapshot oder VM")
	}
	return s.d.Jobs.Start("backup-restore", "vm:"+id, "manual", user, func(j *jobs.Job) error {
		ctx := context.Background()
		dir := s.d.VMs.VMDir(id)
		os.MkdirAll(filepath.Dir(dir), 0o755)
		tmp, err := os.MkdirTemp(filepath.Dir(dir), ".restore-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(tmp)
		j.Step("VM aus dem Snapshot holen", 10)
		last := 0
		if out, err := s.restic(ctx, c, func(l string) {
			var m struct {
				Type    string  `json:"message_type"`
				Percent float64 `json:"percent_done"`
			}
			if json.Unmarshal([]byte(l), &m) == nil && m.Type == "status" {
				if p := 10 + int(m.Percent*75); p >= last+5 {
					last = p
					j.Step(fmt.Sprintf("VM aus dem Snapshot holen … %d %%", int(m.Percent*100)), p)
				}
			}
		}, "restore", snapshot, "--json", "--target", tmp, "--include", dir); err != nil {
			return fmt.Errorf("restic restore: %s", lastLine(out, err))
		}
		j.Step("VM einsetzen", 90)
		if err := s.d.VMs.RestoreFrom(ctx, id, filepath.Join(tmp, dir)); err != nil {
			return err
		}
		j.Step("Wiederhergestellt", 100)
		return nil
	})
}

// Start runs scheduled backups (and the Sunday restore test).
func (s *Service) Start(ctx context.Context) {
	go func() {
		t := time.NewTicker(20 * time.Second)
		defer t.Stop()
		var last string
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				now := s.Now()
				c := s.Config()
				minute := now.Format("2006-01-02 15:04")
				if !c.Schedule.Enabled || c.Target.Type == "" || now.Format("15:04") != c.Schedule.At || minute == last {
					continue
				}
				if len(c.Schedule.Days) > 0 && !slices.Contains(c.Schedule.Days, int(now.Weekday())) {
					continue
				}
				last = minute
				info, err := s.Run("schedule", "system")
				if err != nil {
					s.log.Warn("scheduled backup", "err", err)
					continue
				}
				if c.AutoCheck && now.Weekday() == time.Sunday {
					go s.checkAfter(ctx, info.ID)
				}
			}
		}
	}()
}

// checkAfter starts the restore test once the backup job id is no longer running.
func (s *Service) checkAfter(ctx context.Context, id int64) {
	for i := 0; i < 24*60*6; i++ {
		select {
		case <-ctx.Done():
			return
		case <-time.After(10 * time.Second):
		}
		if !s.d.Jobs.Busy("backup") {
			if s.State().LastError == "" {
				s.Check("schedule", "system")
			}
			return
		}
	}
	_ = id
}

// ---- helpers ----

func jsonPart(out string) string {
	if i := strings.IndexAny(out, "[{"); i >= 0 {
		return out[i:]
	}
	return out
}

func lastLine(out string, err error) string {
	l := strings.Split(strings.TrimSpace(out), "\n")
	for i := len(l) - 1; i >= 0; i-- {
		if t := strings.TrimSpace(l[i]); t != "" && !strings.HasPrefix(t, "{") {
			return t
		}
	}
	if err != nil {
		return err.Error()
	}
	return "unbekannter Fehler"
}

func short(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

func human(b int64) string {
	const u = 1024
	if b < u {
		return fmt.Sprintf("%d B", b)
	}
	div, exp := int64(u), 0
	for n := b / u; n >= u; n /= u {
		div *= u
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(b)/float64(div), "KMGTPE"[exp])
}

func execRestic(cache string) Runner {
	return func(ctx context.Context, env, args []string, line func(string)) error {
		cmd := exec.CommandContext(ctx, "restic", args...)
		cmd.Env = append([]string{"PATH=" + os.Getenv("PATH"), "HOME=" + cache, "RESTIC_CACHE_DIR=" + cache, "LC_ALL=C"}, env...)
		pr, pw := io.Pipe()
		cmd.Stdout, cmd.Stderr = pw, pw
		done := make(chan struct{})
		go func() {
			sc := bufio.NewScanner(pr)
			sc.Buffer(make([]byte, 64<<10), 1<<20)
			for sc.Scan() {
				line(sc.Text())
			}
			io.Copy(io.Discard, pr)
			close(done)
		}()
		err := cmd.Run()
		pw.Close()
		<-done
		var ee *exec.ExitError
		if errors.As(err, &ee) && ee.ExitCode() == 3 {
			return ErrPartial
		}
		return err
	}
}

func rcloneObscure(pw string) (string, error) {
	cmd := exec.Command("rclone", "obscure", "-")
	cmd.Stdin = strings.NewReader(pw)
	out, err := cmd.Output()
	if err != nil {
		return "", errors.New("rclone fehlt oder schlug fehl")
	}
	return string(bytes.TrimSpace(out)), nil
}

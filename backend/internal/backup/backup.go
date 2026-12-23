// Package backup backs up aspectraOS (settings, app data, virtual machines,
// folders) and other Docker hosts with restic: encrypted, deduplicated, to a
// NAS (SMB or NFS), a local disk, S3, a restic REST server or WebDAV (e.g.
// Nextcloud, through rclone). It runs on a schedule, keeps a retention policy,
// tests restores and restores single parts or everything.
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
	"sync/atomic"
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
	Type   string `json:"type"`   // smb | nfs | local | s3 | rest | webdav
	Host   string `json:"host"`   // SMB/NFS: address of the NAS
	Share  string `json:"share"`  // SMB share name or NFS export path
	Path   string `json:"path"`   // local directory, or folder inside share / bucket / WebDAV
	URL    string `json:"url"`    // S3 endpoint, REST server or WebDAV address
	Bucket string `json:"bucket"` // S3
	User   string `json:"user"`   // S3 access key, REST/WebDAV user
	Secret string `json:"secret"` // S3 secret key, REST/WebDAV password
	Vendor string `json:"vendor"` // WebDAV: nextcloud | owncloud | other

	slot int // which of the configured targets this is (nas.go)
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
	Target    Target    `json:"target"`
	Schedule  Schedule  `json:"schedule"`
	Keep      Keep      `json:"keep"`
	Since     int64     `json:"since"`     // when the schedule was last changed
	Apps      []string  `json:"apps"`      // empty = all installed apps
	SkipApps  bool      `json:"skipApps"`  // back up no apps
	VMs       []string  `json:"vms"`       // empty = all virtual machines
	SkipVMs   bool      `json:"skipVms"`   // back up no virtual machines
	Folders   []string  `json:"folders"`   // other folders on this server (shares, disks)
	Hosts     []HostSel `json:"hosts"`     // Docker hosts connected through the agent
	StopApps  bool      `json:"stopApps"`  // stop apps while their data is read (consistent databases)
	AutoCheck bool      `json:"autoCheck"` // restore test after the Sunday backup
	Copy      CopyTo    `json:"copy"`      // second target
	KeySaved  bool      `json:"keySaved"`  // the admin confirmed the key is stored elsewhere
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
	CopyOK     int64  `json:"copyOk"` // last complete copy to the second target
	CopyError  string `json:"copyError"`
}

type Snapshot struct {
	ID    string    `json:"id"`
	Short string    `json:"short_id"`
	Time  time.Time `json:"time"`
	Paths []string  `json:"paths"`
	Tags  []string  `json:"tags"`
	Apps  []string  `json:"apps"`
	VMs   []vm.Ref  `json:"vms"`

	Folders   []string `json:"folders"`
	System    bool     `json:"system"`    // holds aspectraOS itself
	Host      *vm.Ref  `json:"host"`      // a container of this Docker host …
	Container string   `json:"container"` // … namely this one
	Run       string   `json:"run"`       // snapshots of one backup run belong together
	Safety    bool     `json:"safety"`    // made automatically before a restore
}

// safetyHost groups the automatic snapshots before restores: they follow their
// own retention and never push out a regular backup.
const (
	mainHost   = "aspectraos"
	safetyHost = "aspectraos-safety"
)

// Runner runs restic with the given extra environment; every output line goes to line.
// It returns ErrPartial when restic exits with 3 (snapshot made, some files unreadable).
type Runner func(ctx context.Context, env, args []string, line func(string)) error

// Piper is Runner with stdin and stdout; line gets stderr when out is set.
type Piper func(ctx context.Context, env, args []string, in io.Reader, out io.Writer, line func(string)) error

var ErrPartial = errors.New("restic: some files could not be read")

type Deps struct {
	DB       *sql.DB
	Jobs     *jobs.Manager
	Bus      *events.Bus
	DataDir  string
	Apps     func() []string                                            // installed app IDs
	AppDir   func(id string) string                                     // directory of an app
	Compose  func(ctx context.Context, id string, args ...string) error // stop/start an app
	Run      Runner                                                     // nil = real restic
	Obscure  func(string) (string, error)                               // rclone password obscuring; nil = rclone obscure
	VMs      VMSource                                                   // nil = no virtual machines
	Pipe     Piper                                                      // restic with stdin/stdout; nil = real restic
	Hosts    HostSource                                                 // nil = no Docker hosts
	Host     HostExec                                                   // mounts on the host; nil = directly
	MountDir string                                                     // "" = DefaultMount
	Etc      string                                                     // the server's configuration folder, "" = none
	Restart  func() error                                               // restarts aspectrad; nil = not on this system
	Version  string
}

// VMSource gives the backup access to the virtual machines (vm.Service).
type VMSource interface {
	Refs() []vm.Ref
	VMDir(id string) string
	Hold(ctx context.Context, id string, logf func(string, ...any)) (func(context.Context) error, error)
	RestoreFrom(ctx context.Context, id, dir string) error
	PowerDown(ctx context.Context, id string) (wasRunning bool, err error)
	Start(ctx context.Context, id string) error
}

type Service struct {
	st  *store.Store
	log *slog.Logger
	d   Deps
	mu  sync.Mutex
	Now func() time.Time

	nas [3]nasMount // per slot (nasMu)
}

func New(st *store.Store, log *slog.Logger, d Deps) *Service {
	if d.Pipe == nil {
		d.Pipe = execRestic(filepath.Join(d.DataDir, "cache"))
	}
	if d.Run == nil {
		d.Run = func(ctx context.Context, env, args []string, line func(string)) error {
			return d.Pipe(ctx, env, args, nil, nil, line)
		}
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
	c := Config{Schedule: Schedule{At: "03:00"}, Keep: Keep{Daily: 7, Weekly: 4, Monthly: 6}, StopApps: true, AutoCheck: true,
		Copy: CopyTo{Weekly: true, Keep: Keep{Weekly: 4, Monthly: 12}}}
	json.Unmarshal([]byte(s.st.Setting(configKey, "")), &c)
	if c.Apps == nil {
		c.Apps = []string{}
	}
	if c.Schedule.Days == nil {
		c.Schedule.Days = []int{}
	}
	if c.Folders == nil {
		c.Folders = []string{}
	}
	if c.Hosts == nil {
		c.Hosts = []HostSel{}
	}
	c.Copy.Target.slot = slotCopy
	return c
}

func (s *Service) Public() Config {
	c := s.Config()
	if c.Target.Secret != "" {
		c.Target.Secret = mask
	}
	if c.Copy.Target.Secret != "" {
		c.Copy.Target.Secret = mask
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

func checkTarget(t *Target) error {
	t.Path, t.URL, t.User = strings.TrimSpace(t.Path), strings.TrimRight(strings.TrimSpace(t.URL), "/"), strings.TrimSpace(t.User)
	switch t.Type {
	case "":
	case "smb", "nfs":
		if err := checkNAS(t); err != nil {
			return err
		}
	case "local":
		if !filepath.IsAbs(t.Path) || strings.Contains(t.Path, "..") {
			return errors.New("Bitte einen absoluten Pfad angeben, z. B. /mnt/usb/aspectra-backup")
		}
	case "s3":
		if !bucket.MatchString(t.Bucket) {
			return errors.New("Ungültiger Bucket-Name")
		}
		if t.URL == "" {
			t.URL = "https://s3.amazonaws.com"
		}
		if t.User == "" || t.Secret == "" {
			return errors.New("Zugangsschlüssel und geheimer Schlüssel fehlen")
		}
	case "rest", "webdav":
		if t.Type == "webdav" && t.User == "" {
			return errors.New("Benutzername fehlt")
		}
	default:
		return errors.New("Unbekanntes Backup-Ziel")
	}
	if t.Type == "s3" || t.Type == "rest" || t.Type == "webdav" {
		u, err := url.Parse(t.URL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
			return errors.New("Ungültige Adresse (http:// oder https://, ohne Zugangsdaten)")
		}
	}
	if t.Type != "local" && !isNAS(*t) && strings.Contains(t.Path, "..") {
		return errors.New("Ungültiger Pfad")
	}
	if t.Vendor == "" {
		t.Vendor = "nextcloud"
	} else if !slices.Contains([]string{"nextcloud", "owncloud", "other"}, t.Vendor) {
		return errors.New("Ungültiger WebDAV-Anbieter")
	}
	return nil
}

// folderOK: extra folders are data disks and shares, never system folders.
func (s *Service) folderOK(p string) bool {
	for _, root := range []string{"/mnt/aspectra", filepath.Join(s.d.DataDir, "shares")} {
		if strings.HasPrefix(p, root+"/") || p == filepath.Join(s.d.DataDir, "shares") {
			return true
		}
	}
	return false
}

func (s *Service) Save(in Config) (Config, error) {
	old := s.Config()
	if in.Target.Secret == mask {
		in.Target.Secret = old.Target.Secret
	}
	if err := checkCopy(&in, old); err != nil {
		return Config{}, err
	}
	if err := checkTarget(&in.Target); err != nil {
		return Config{}, err
	}
	if err := checkHosts(in.Hosts); err != nil {
		return Config{}, err
	}
	for i, f := range in.Folders {
		if in.Folders[i] = filepath.Clean(f); !s.folderOK(in.Folders[i]) {
			return Config{}, fmt.Errorf("Dieser Ordner kann nicht gesichert werden: %s", f)
		}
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
	if err := in.Keep.check(); err != nil {
		return Config{}, err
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
	in.Since = old.Since
	if a, b := fmt.Sprint(in.Schedule), fmt.Sprint(old.Schedule); a != b || in.Since == 0 {
		in.Since = s.Now().Unix()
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
	case "smb", "nfs":
		// restic's advice for CIFS: Go's preemption signals interrupt slow system calls
		env = append(env, "RESTIC_REPOSITORY="+s.localRepo(t), "GODEBUG=asyncpreemptoff=1")
	case "s3":
		if t.slot == slotCopy { // through rclone: restic knows only one set of S3 keys per run
			env = append(env, strings.TrimSuffix("RESTIC_REPOSITORY=rclone:aos2:"+t.Bucket+"/"+p, "/"), "RCLONE_CONFIG_AOS2_TYPE=s3", "RCLONE_CONFIG_AOS2_PROVIDER=Other",
				"RCLONE_CONFIG_AOS2_ENDPOINT="+t.URL, "RCLONE_CONFIG_AOS2_ACCESS_KEY_ID="+t.User, "RCLONE_CONFIG_AOS2_SECRET_ACCESS_KEY="+t.Secret, "RCLONE_CONFIG_AOS2_NO_CHECK_BUCKET=true")
			break
		}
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
		if t.slot == slotCopy && t.User != "" { // the same for the REST login
			u, err := url.Parse(t.URL)
			if err != nil {
				return nil, err
			}
			u.User = url.UserPassword(t.User, t.Secret)
			env = append(env, "RESTIC_REPOSITORY=rest:"+u.String()+strings.TrimPrefix(repo, "rest:"+t.URL))
			break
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
		name := "aos"
		if t.slot == slotCopy {
			name = "aos2"
		}
		v := "RCLONE_CONFIG_" + strings.ToUpper(name) + "_"
		env = append(env, "RESTIC_REPOSITORY=rclone:"+name+":"+p, v+"TYPE=webdav", v+"URL="+t.URL, v+"VENDOR="+t.Vendor, v+"USER="+t.User, v+"PASS="+pass)
	default:
		return nil, errors.New("Noch kein Backup-Ziel eingerichtet")
	}
	return env, nil
}

// localRepo is the repository's folder in this server's file system, "" for
// targets reached over their own protocol.
func (s *Service) localRepo(t Target) string {
	switch t.Type {
	case "local":
		return t.Path
	case "smb", "nfs":
		return filepath.Join(s.mountDir(t), t.Path)
	}
	return ""
}

// exit codes of restic (since 0.17), with its messages for older ones
func exitCode(err error) int {
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return ee.ExitCode()
	}
	return 0
}

func noRepo(out string, err error) bool {
	return exitCode(err) == 10 || strings.Contains(out, "Is there a repository at")
}

func wrongKey(out string, err error) bool {
	return exitCode(err) == 12 || strings.Contains(out, "wrong password or no key found")
}

// pipe is restic with a stream on stdin or stdout.
func (s *Service) pipe(ctx context.Context, c Config, in io.Reader, w io.Writer, line func(string), args ...string) (string, error) {
	env, err := s.env(c)
	if err != nil {
		return "", err
	}
	var out strings.Builder
	err = s.d.Pipe(ctx, env, args, in, w, func(l string) {
		if out.Len() < 1<<20 {
			out.WriteString(l + "\n")
		}
		if line != nil {
			line(l)
		}
	})
	return out.String(), err
}

type countWriter struct {
	w io.Writer
	n atomic.Int64
}

func (c *countWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n.Add(int64(n))
	return n, err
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
	if c.SkipApps {
		return nil
	}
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
	if out, err := s.restic(ctx, c, nil, "cat", "config"); err == nil {
		s.restic(ctx, c, nil, "unlock") // locks of a backup the power cut ended (only stale ones)
		return nil
	} else if wrongKey(out, err) {
		return errors.New("Am Ziel liegt schon eine Sicherung mit einem anderen Schlüssel. Unter Wiederherstellen → „Vorhandene Sicherung verbinden“ den alten Schlüssel eingeben oder einen anderen Ordner wählen.")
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
		run, err := s.backup(context.Background(), c, j)
		if err == nil && s.copyDue(c) {
			s.copyRun(context.Background(), c, j, run, 92)
		}
		if err == nil {
			j.Step("Fertig", 100)
		}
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

// backup saves everything to the main target and returns the tag of the run.
func (s *Service) backup(ctx context.Context, c Config, j *jobs.Job) (run string, err error) {
	j.Step("Backup-Ziel prüfen", 5)
	done, err := s.open(ctx, c.Target)
	if err != nil {
		return "", err
	}
	defer done()
	run = fmt.Sprintf("run:%d", s.Now().Unix())
	if err := s.ensureRepo(ctx, c, j); err != nil {
		return "", err
	}
	j.Step("Datenbank sichern", 10)
	os.RemoveAll(s.staging())
	if err := os.MkdirAll(s.staging(), 0o700); err != nil {
		return "", err
	}
	defer os.RemoveAll(s.staging())
	if err := s.copyDBs(s.staging()); err != nil {
		return "", err
	}
	paths := append([]string{s.staging()}, s.systemPaths()...)
	var folders, missing []string
	for _, f := range c.Folders {
		if _, err := os.Stat(f); err != nil {
			j.Logf("  Ordner %s fehlt: %v", f, err)
			missing = append(missing, f)
			continue
		}
		folders = append(folders, f)
	}
	paths = append(paths, folders...)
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
	}
	startApps := func() { // as soon as they are read, not only when everything is done
		if !c.StopApps || len(apps) == 0 {
			return
		}
		j.Logf("» Apps wieder starten")
		for _, a := range apps {
			if err := s.d.Compose(context.Background(), a, "start"); err != nil {
				j.Logf("  %s: %v", a, err)
			}
		}
	}
	appsUp := sync.OnceFunc(startApps)
	defer appsUp()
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
	if len(folders) > 0 {
		what += fmt.Sprintf(", %d Ordner", len(folders))
	}
	j.Step("Sichern ("+what+")", 20)
	args := []string{"backup", "--json", "--retry-lock", "10m", "--host", mainHost, "--tag", "aspectra", "--tag", "system", "--tag", run,
		"--exclude", "*.sock", "--exclude", "backup-overlay.qcow2", "--exclude", s.printingDB() + "*"}
	for _, f := range folders {
		args = append(args, "--tag", "dir:"+url.QueryEscape(f))
	}
	for _, a := range apps {
		args = append(args, "--tag", "app:"+a)
	}
	for _, v := range held {
		args = append(args, "--tag", "vm:"+v.ID+":"+url.QueryEscape(v.Name))
	}
	local := 85 // where this server's part of the progress ends
	if len(c.Hosts) > 0 {
		local = 55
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
			if p := 20 + int(m.Percent*float64(local-20)); p >= last+5 {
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
	appsUp()
	warning := ""
	if errors.Is(err, ErrPartial) {
		warning = fmt.Sprintf("%d Dateien konnten nicht gelesen werden – der Rest ist gesichert", unreadable)
		j.Logf("  %s", warning)
		err = nil
	}
	if err != nil {
		return "", fmt.Errorf("restic backup: %s", lastLine(out, err))
	}
	var left []string
	for _, v := range unreadableVMs {
		left = append(left, "VM "+v)
	}
	left = append(left, missing...)
	a, t, problems := s.backupHosts(ctx, c, j, run, local, 86)
	added, total = added+a, total+t
	if left = append(left, problems...); len(left) > 0 {
		w := "Nicht gesichert: " + strings.Join(left, ", ")
		if warning != "" {
			w = warning + ". " + w
		}
		warning = w
	}
	s.setState(func(st *State) { st.LastAdded, st.LastTotal, st.Warning = added, total, warning })
	j.Step("Alte Sicherungen aufräumen", 88)
	s.tidy(ctx, c, c.Keep, j)
	return run, nil
}

// tidy removes old snapshots from a target.
func (s *Service) tidy(ctx context.Context, c Config, k Keep, j *jobs.Job) {
	keep := []string{"--keep-daily", fmt.Sprint(k.Daily), "--keep-weekly", fmt.Sprint(k.Weekly), "--keep-monthly", fmt.Sprint(k.Monthly)}
	forget := [][]string{
		// grouped by host only: installing an app changes the paths and would
		// otherwise start a new group whose predecessors are kept forever
		append([]string{"--host", mainHost, "--group-by", "host"}, keep...),
		{"--host", safetyHost, "--group-by", "host", "--keep-within", "30d"},
	}
	for _, h := range c.Hosts { // one group per container
		forget = append(forget, append([]string{"--host", "host-" + h.ID, "--group-by", "host,paths"}, keep...))
	}
	for _, f := range forget {
		if out, err := s.restic(ctx, c, nil, append([]string{"forget", "--retry-lock", "10m", "--tag", "aspectra"}, f...)...); err != nil {
			j.Logf("  Aufräumen fehlgeschlagen: %s", lastLine(out, err))
		}
	}
	if out, err := s.restic(ctx, c, nil, "prune", "--retry-lock", "10m"); err != nil {
		j.Logf("  Aufräumen fehlgeschlagen: %s", lastLine(out, err))
	}
}

// Snapshots lists the snapshots, newest first.
// second lists those of the second target; their IDs start with "2:".
func (s *Service) Snapshots(ctx context.Context, second bool) ([]Snapshot, error) {
	c := s.Config()
	if second {
		c = c.second()
	}
	done, err := s.open(ctx, c.Target)
	if err != nil {
		return nil, err
	}
	defer done()
	list, err := s.snapshots(ctx, c)
	for i := range list {
		if second {
			list[i].ID = secondID + list[i].ID
		}
	}
	return list, err
}

func (s *Service) snapshots(ctx context.Context, c Config) ([]Snapshot, error) {
	out, err := s.restic(ctx, c, nil, "snapshots", "--no-lock", "--json", "--tag", "aspectra")
	if err != nil {
		if wrongKey(out, err) {
			return nil, errors.New("Diese Sicherung hat einen anderen Schlüssel – unten „Vorhandene Sicherung verbinden“")
		}
		if noRepo(out, err) {
			return []Snapshot{}, nil
		}
		return nil, errors.New(lastLine(out, err))
	}
	var list []Snapshot
	if err := json.Unmarshal([]byte(jsonPart(out)), &list); err != nil {
		return nil, fmt.Errorf("restic snapshots: %w", err)
	}
	for i := range list {
		x := &list[i]
		x.Folders = []string{}
		for _, p := range x.Paths { // also snapshots made before 0.13
			x.System = x.System || filepath.Base(p) == "backup-staging"
		}
		for _, t := range list[i].Tags {
			if h, ok := strings.CutPrefix(t, "host:"); ok {
				id, name, _ := strings.Cut(h, ":")
				name, _ = url.QueryUnescape(name)
				x.Host = &vm.Ref{ID: id, Name: name}
			}
			if v, ok := strings.CutPrefix(t, "ctr:"); ok {
				x.Container = v
			}
			if v, ok := strings.CutPrefix(t, "run:"); ok {
				x.Run = v
			}
			if v, ok := strings.CutPrefix(t, "dir:"); ok {
				if f, err := url.QueryUnescape(v); err == nil {
					x.Folders = append(x.Folders, f)
				}
			}
			x.Safety = x.Safety || t == "safety"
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
	done, err := s.open(ctx, c.Target)
	if err != nil {
		return err
	}
	defer done()
	j.Step("Daten prüfen (Stichprobe 5 %)", 10)
	if out, err := s.restic(ctx, c, nil, "check", "--retry-lock", "10m", "--read-data-subset", "5%"); err != nil {
		return fmt.Errorf("restic check: %s", lastLine(out, err))
	}
	j.Step("Datenbank aus dem neuesten Snapshot wiederherstellen", 60)
	tmp, err := os.MkdirTemp(s.d.DataDir, "restore-test-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	if out, err := s.restic(ctx, c, nil, "restore", "latest", "--host", mainHost, "--tag", "aspectra", "--target", tmp, "--include", s.dbCopy()); err != nil {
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

// safety saves paths of this server before a restore replaces them. It shows up
// among the backups and is restored like any other.
func (s *Service) safety(ctx context.Context, c Config, j *jobs.Job, tag string, paths ...string) error {
	j.Step("Jetzigen Stand vorher sichern", 10)
	args := []string{"backup", "--json", "--retry-lock", "10m", "--host", safetyHost, "--tag", "aspectra", "--tag", "safety", "--tag", tag, "--exclude", "*.sock"}
	if out, err := s.restic(ctx, c, nil, append(args, paths...)...); err != nil && !errors.Is(err, ErrPartial) {
		return fmt.Errorf("Jetziger Stand nicht gesichert, nichts verändert: %s", lastLine(out, err))
	}
	return nil
}

// restoreProgress shows restic's percentage between two marks.
func restoreProgress(j *jobs.Job, what string, from, to int) func(string) {
	last := 0
	return func(l string) {
		var m struct {
			Type    string  `json:"message_type"`
			Percent float64 `json:"percent_done"`
		}
		if json.Unmarshal([]byte(l), &m) == nil && m.Type == "status" {
			if p := from + int(m.Percent*float64(to-from)); p >= last+5 {
				last = p
				j.Step(fmt.Sprintf("%s … %d %%", what, int(m.Percent*100)), p)
			}
		}
	}
}

func (s *Service) restoreJob(target, user string, c Config, fn func(ctx context.Context, j *jobs.Job) error) (jobs.Info, error) {
	if _, err := s.env(c); err != nil {
		return jobs.Info{}, err
	}
	return s.d.Jobs.Start("backup-restore", target, "manual", user, func(j *jobs.Job) error {
		ctx := context.Background()
		j.Step("Backup-Ziel verbinden", 5)
		done, err := s.open(ctx, c.Target)
		if err != nil {
			return err
		}
		defer done()
		if err := fn(ctx, j); err != nil {
			return err
		}
		j.Step("Wiederhergestellt", 100)
		return nil
	})
}

// RestoreApp restores one app's data from a snapshot. Its present data is
// backed up first.
func (s *Service) RestoreApp(snapshot, app, user string) (jobs.Info, error) {
	c, snapshot := s.pick(snapshot)
	if !snapID.MatchString(snapshot) || !appID.MatchString(app) {
		return jobs.Info{}, errors.New("Ungültiger Snapshot oder App")
	}
	if !slices.Contains(s.d.Apps(), app) {
		return jobs.Info{}, errors.New("Diese App ist nicht installiert – erst im App Store installieren, dann ihre Daten wiederherstellen")
	}
	return s.restoreJob("app:"+app, user, c, func(ctx context.Context, j *jobs.Job) error {
		return s.restoreApp(ctx, c, j, snapshot, app, true, restoreProgress(j, "Daten aus dem Snapshot holen", 25, 70))
	})
}

func (s *Service) restoreApp(ctx context.Context, c Config, j *jobs.Job, snapshot, app string, safety bool, line func(string)) error {
	dir := s.d.AppDir(app)
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(filepath.Dir(dir), ".restore-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	if out, err := s.restic(ctx, c, line, "restore", snapshot, "--retry-lock", "10m", "--json", "--target", tmp, "--include", dir); err != nil {
		return fmt.Errorf("restic restore: %s", lastLine(out, err))
	}
	restored := filepath.Join(tmp, dir)
	if _, err := os.Stat(restored); err != nil {
		return errors.New("Dieser Snapshot enthält die App nicht")
	}
	old := ""
	if _, err := os.Stat(dir); err == nil {
		j.Logf("  %s anhalten", app)
		if err := s.d.Compose(ctx, app, "down"); err != nil {
			j.Logf("  %v", err)
		}
		if safety {
			if err := s.safety(ctx, c, j, "app:"+app, dir); err != nil {
				s.d.Compose(ctx, app, "up", "-d")
				return err
			}
		}
		old = dir + ".before-restore-" + s.Now().Format("20060102-150405")
		if err := os.Rename(dir, old); err != nil {
			return err
		}
	}
	if err := os.Rename(restored, dir); err != nil {
		if old != "" {
			os.Rename(old, dir)
			s.d.Compose(ctx, app, "up", "-d")
		}
		return err
	}
	j.Logf("  %s starten", app)
	if err := s.d.Compose(ctx, app, "up", "-d"); err != nil {
		if old != "" { // the restored state does not run: back to the one that did
			j.Logf("  %v", err)
			s.d.Compose(ctx, app, "down")
			if e := os.RemoveAll(dir); e == nil {
				if e := os.Rename(old, dir); e == nil {
					s.d.Compose(ctx, app, "up", "-d")
					return fmt.Errorf("Der wiederhergestellte Stand startet nicht, der bisherige läuft wieder: %w", err)
				}
			}
		}
		return err
	}
	if old != "" {
		if safety {
			os.RemoveAll(old) // it is in the backup now
		} else {
			j.Logf("  Bisherige Daten liegen in %s", old)
		}
	}
	return nil
}

// RestoreVM restores a virtual machine (settings, disk, UEFI variables) from a
// snapshot. An existing VM with the same ID is shut down and replaced (its
// present state is backed up first) and started again if it was running; a
// deleted one, or one from another system's backup, comes back.
func (s *Service) RestoreVM(snapshot, id, user string) (jobs.Info, error) {
	c, snapshot := s.pick(snapshot)
	if s.d.VMs == nil || !snapID.MatchString(snapshot) || !vmID.MatchString(id) {
		return jobs.Info{}, errors.New("Ungültiger Snapshot oder VM")
	}
	return s.restoreJob("vm:"+id, user, c, func(ctx context.Context, j *jobs.Job) error {
		if i := slices.IndexFunc(s.d.VMs.Refs(), func(r vm.Ref) bool { return r.ID == id }); i >= 0 {
			name := s.d.VMs.Refs()[i].Name
			j.Step("VM herunterfahren", 7)
			was, err := s.d.VMs.PowerDown(ctx, id)
			if was {
				defer func() {
					if err := s.d.VMs.Start(ctx, id); err != nil {
						j.Logf("  VM %s nicht gestartet: %v", name, err)
					}
				}()
			}
			if err != nil {
				return err
			}
			release, err := s.d.VMs.Hold(ctx, id, nil)
			if err != nil {
				return err
			}
			err = s.safety(ctx, c, j, "vm:"+id+":"+url.QueryEscape(name), s.d.VMs.VMDir(id))
			if e := release(ctx); err == nil {
				err = e
			}
			if err != nil {
				return err
			}
		}
		return s.restoreVM(ctx, c, snapshot, id, restoreProgress(j, "VM aus dem Snapshot holen", 30, 90))
	})
}

func (s *Service) restoreVM(ctx context.Context, c Config, snapshot, id string, line func(string)) error {
	dir := s.d.VMs.VMDir(id)
	os.MkdirAll(filepath.Dir(dir), 0o755)
	tmp, err := os.MkdirTemp(filepath.Dir(dir), ".restore-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	if out, err := s.restic(ctx, c, line, "restore", snapshot, "--retry-lock", "10m", "--json", "--sparse", "--target", tmp, "--include", dir); err != nil {
		return fmt.Errorf("restic restore: %s", lastLine(out, err))
	}
	return s.d.VMs.RestoreFrom(ctx, id, filepath.Join(tmp, dir))
}

// RestoreFolder puts the files of a folder back. Files that were added since
// the backup stay.
func (s *Service) RestoreFolder(snapshot, folder, user string) (jobs.Info, error) {
	c, snapshot := s.pick(snapshot)
	folder = filepath.Clean(folder)
	if !snapID.MatchString(snapshot) || !s.folderOK(folder) {
		return jobs.Info{}, errors.New("Ungültiger Snapshot oder Ordner")
	}
	return s.restoreJob("folder:"+folder, user, c, func(ctx context.Context, j *jobs.Job) error {
		if _, err := os.Stat(folder); err == nil {
			if err := s.safety(ctx, c, j, "dir:"+url.QueryEscape(folder), folder); err != nil {
				return err
			}
		}
		return s.restoreFolder(ctx, c, snapshot, folder, restoreProgress(j, "Dateien zurückholen", 40, 95))
	})
}

func (s *Service) restoreFolder(ctx context.Context, c Config, snapshot, folder string, line func(string)) error {
	if err := os.MkdirAll(folder, 0o775); err != nil {
		return err
	}
	if out, err := s.restic(ctx, c, line, "restore", snapshot+":"+folder, "--retry-lock", "10m", "--json", "--target", folder); err != nil {
		return fmt.Errorf("restic restore: %s", lastLine(out, err))
	}
	return nil
}

// Connect takes over an existing backup made with another key (a new server,
// or a reinstalled one).
func (s *Service) Connect(ctx context.Context, key string) error {
	key = strings.TrimSpace(key)
	if len(key) < 8 || len(key) > 200 || strings.ContainsAny(key, "\r\n\x00") {
		return errors.New("Bitte den Schlüssel der vorhandenen Sicherung eingeben")
	}
	c := s.Config()
	env, err := s.env(c)
	if err != nil {
		return err
	}
	done, err := s.open(ctx, c.Target)
	if err != nil {
		return err
	}
	defer done()
	env[0] = "RESTIC_PASSWORD=" + key
	var out strings.Builder
	if err := s.d.Run(ctx, env, []string{"cat", "config"}, func(l string) { out.WriteString(l + "\n") }); err != nil {
		switch {
		case wrongKey(out.String(), err):
			return errors.New("Dieser Schlüssel passt nicht zur Sicherung")
		case noRepo(out.String(), err):
			return errors.New("Am eingestellten Ziel liegt keine Sicherung")
		}
		return errors.New(lastLine(out.String(), err))
	}
	return s.st.SetSetting(keyKey, key)
}

// lastDue is the most recent moment the schedule asked for a backup.
func lastDue(sc Schedule, now time.Time) time.Time {
	at, err := time.Parse("15:04", sc.At)
	if err != nil {
		return time.Time{}
	}
	for i := 0; i < 8; i++ {
		d := now.AddDate(0, 0, -i)
		t := time.Date(d.Year(), d.Month(), d.Day(), at.Hour(), at.Minute(), 0, 0, now.Location())
		if !t.After(now) && (len(sc.Days) == 0 || slices.Contains(sc.Days, int(t.Weekday()))) {
			return t
		}
	}
	return time.Time{}
}

// isDue: a scheduled backup has not run yet – also one missed while the server was off.
func (s *Service) isDue(now time.Time) bool {
	c := s.Config()
	if !c.Schedule.Enabled || c.Target.Type == "" {
		return false
	}
	due := lastDue(c.Schedule, now)
	return !due.IsZero() && due.Unix() > c.Since && due.Unix() > s.State().LastRun
}

// Start runs scheduled backups (and the Sunday restore test) and a daily local
// restore point.
func (s *Service) Start(ctx context.Context) {
	go func() {
		t := time.NewTicker(20 * time.Second)
		defer t.Stop()
		started := time.Now()
		var tried time.Time
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
			now := s.Now()
			if p := s.Points(); time.Since(started) > time.Minute && (len(p) == 0 || now.Unix()-p[0].Time > 23*3600) && now.Sub(tried) > time.Hour {
				tried = now
				if err := s.SavePoint("daily"); err != nil {
					s.log.Warn("restore point", "err", err)
				}
			}
			// a missed backup waits until the server has settled after booting
			if !s.isDue(now) || (time.Since(started) < 10*time.Minute && now.Sub(lastDue(s.Config().Schedule, now)) > 2*time.Minute) {
				continue
			}
			info, err := s.Run("schedule", "system")
			if err != nil {
				s.log.Warn("scheduled backup", "err", err)
				continue
			}
			if s.Config().AutoCheck && now.Weekday() == time.Sunday {
				go s.checkAfter(ctx, info.ID)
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
		t := strings.TrimSpace(l[i])
		if strings.HasPrefix(t, "{") { // with --json restic reports errors that way
			var m struct {
				Type    string `json:"message_type"`
				Message string `json:"message"`
			}
			if json.Unmarshal([]byte(t), &m) != nil || m.Type != "exit_error" || m.Message == "" {
				continue
			}
			t = m.Message
		}
		if t != "" {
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

func execRestic(cache string) Piper {
	return func(ctx context.Context, env, args []string, in io.Reader, out io.Writer, line func(string)) error {
		cmd := exec.CommandContext(ctx, "restic", args...)
		cmd.Env = append([]string{"PATH=" + os.Getenv("PATH"), "HOME=" + cache, "RESTIC_CACHE_DIR=" + cache, "LC_ALL=C"}, env...)
		cmd.Stdin = in
		cmd.WaitDelay = 30 * time.Second // a stuck input stream must not keep a dead restic waiting
		pr, pw := io.Pipe()
		cmd.Stdout, cmd.Stderr = pw, pw
		if out != nil {
			cmd.Stdout = out
		}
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
		if exitCode(err) == 3 {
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

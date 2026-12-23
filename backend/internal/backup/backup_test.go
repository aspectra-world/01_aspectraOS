package backup

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/iotest"
	"time"

	"aspectra.local/aspectrad/internal/agent"
	"aspectra.local/aspectrad/internal/events"
	"aspectra.local/aspectrad/internal/hub"
	"aspectra.local/aspectrad/internal/jobs"
	"aspectra.local/aspectrad/internal/store"
	"aspectra.local/aspectrad/internal/vm"
)

// fakeRestic keeps "snapshots" as copies of the backed up paths in memory.
type fakeRestic struct {
	mu       sync.Mutex
	inited   bool
	calls    []string
	envs     [][]string
	snapshot map[string][]byte // absolute path -> content
	failNext string
	partial  bool
}

func (f *fakeRestic) run(ctx context.Context, env, args []string, line func(string)) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, strings.Join(args, " "))
	f.envs = append(f.envs, env)
	if f.failNext != "" && args[0] == f.failNext {
		f.failNext = ""
		line("Fatal: unable to open repository")
		return errors.New("exit status 1")
	}
	switch args[0] {
	case "cat":
		if !f.inited {
			return errors.New("exit status 10")
		}
	case "init":
		f.inited = true
	case "backup":
		if slices.Contains(args, "safety") { // before a restore: a snapshot of its own
			line(`{"message_type":"summary","snapshot_id":"5afe5afe5afe5afe"}`)
			return nil
		}
		f.snapshot = map[string][]byte{}
		for _, p := range args {
			if !filepath.IsAbs(p) {
				continue
			}
			filepath.Walk(p, func(path string, info os.FileInfo, err error) error {
				if err == nil && !info.IsDir() {
					b, _ := os.ReadFile(path)
					f.snapshot[path] = b
				}
				return nil
			})
		}
		line(`{"message_type":"status","percent_done":0.5}`)
		if f.partial {
			line(`{"message_type":"error","error":{"message":"permission denied"},"during":"archival","item":"/x/locked"}`)
			line(`{"message_type":"summary","snapshot_id":"abcdef0123456789","data_added":10,"total_bytes_processed":20}`)
			return ErrPartial
		}
		line(`{"message_type":"summary","snapshot_id":"abcdef0123456789","data_added":2048,"total_bytes_processed":4096}`)
	case "restore":
		target, include := "", ""
		for i, a := range args {
			if a == "--target" {
				target = args[i+1]
			}
			if a == "--include" {
				include = args[i+1]
			}
		}
		for p, b := range f.snapshot {
			if strings.HasPrefix(p, include) {
				os.MkdirAll(filepath.Dir(filepath.Join(target, p)), 0o755)
				os.WriteFile(filepath.Join(target, p), b, 0o644)
			}
		}
	case "snapshots":
		line(`[{"id":"aaaa000011112222","short_id":"aaaa0000","time":"2026-11-30T03:00:00Z","paths":["/x"],"tags":["aspectra","app:immich"]},` +
			`{"id":"bbbb000011112222","short_id":"bbbb0000","time":"2026-12-01T03:00:00Z","paths":["/x"],"tags":["aspectra","app:immich","app:jellyfin"]}]`)
	}
	return nil
}

func (f *fakeRestic) has(prefix string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.ContainsFunc(f.calls, func(c string) bool { return strings.HasPrefix(c, prefix) })
}

type env struct {
	s       *Service
	f       *fakeRestic
	jm      *jobs.Manager
	appsDir string
	compose *[]string
	events  *[]events.Event
}

func setup(t *testing.T) env {
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "data"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.DB.Close() })
	appsDir := filepath.Join(dir, "data", "apps")
	for _, a := range []string{"immich", "jellyfin"} {
		os.MkdirAll(filepath.Join(appsDir, a, "data"), 0o755)
		os.WriteFile(filepath.Join(appsDir, a, "data", "file.txt"), []byte("original "+a), 0o644)
	}
	jm := jobs.New(st.DB, hub.New())
	f := &fakeRestic{}
	var mu sync.Mutex
	var compose []string
	var evs []events.Event
	bus := events.New()
	bus.Subscribe(func(e events.Event) { mu.Lock(); evs = append(evs, e); mu.Unlock() })
	s := New(st, slog.New(slog.NewTextHandler(io.Discard, nil)), Deps{
		DB: st.DB, Jobs: jm, Bus: bus, DataDir: filepath.Join(dir, "data"),
		Apps:   func() []string { return []string{"immich", "jellyfin"} },
		AppDir: func(id string) string { return filepath.Join(appsDir, id) },
		Compose: func(ctx context.Context, id string, args ...string) error {
			mu.Lock()
			compose = append(compose, id+":"+strings.Join(args, " "))
			mu.Unlock()
			return nil
		},
		Run:     f.run,
		Obscure: func(p string) (string, error) { return "obscured-" + p, nil },
	})
	return env{s, f, jm, appsDir, &compose, &evs}
}

func wait(t *testing.T, jm *jobs.Manager, id int64) jobs.Info {
	t.Helper()
	jm.Wait()
	info, _, err := jm.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	return info
}

func TestBackupCheckAndRestore(t *testing.T) {
	e := setup(t)
	if _, err := e.s.Run("manual", "admin"); err == nil {
		t.Fatal("backup without target accepted")
	}
	target := filepath.Join(t.TempDir(), "usb")
	if _, err := e.s.Save(Config{Target: Target{Type: "local", Path: target}, Keep: Keep{Daily: 7}, StopApps: true}); err != nil {
		t.Fatal(err)
	}
	info, err := e.s.Run("manual", "admin")
	if err != nil {
		t.Fatal(err)
	}
	if got := wait(t, e.jm, info.ID); got.Status != "succeeded" {
		t.Fatalf("backup: %+v", got)
	}
	if !e.f.has("init") || !e.f.has("forget --retry-lock 10m --tag aspectra --host aspectraos --group-by host --keep-daily 7") || !e.f.has("prune") {
		t.Errorf("calls: %v", e.f.calls)
	}
	var backupCall string
	for _, c := range e.f.calls {
		if strings.HasPrefix(c, "backup") {
			backupCall = c
		}
	}
	if !strings.Contains(backupCall, "--tag app:immich") || !strings.Contains(backupCall, filepath.Join(e.appsDir, "jellyfin")) {
		t.Errorf("backup call %q", backupCall)
	}
	if !slices.Contains(e.f.envs[0], "RESTIC_REPOSITORY="+target) || !strings.HasPrefix(e.f.envs[0][0], "RESTIC_PASSWORD=") {
		t.Errorf("env %v", e.f.envs[0])
	}
	if strings.Join(*e.compose, ",") != "immich:stop,jellyfin:stop,immich:start,jellyfin:start" {
		t.Errorf("compose %v", *e.compose)
	}
	if _, err := os.Stat(e.s.staging()); !os.IsNotExist(err) {
		t.Error("staging not removed")
	}
	st := e.s.State()
	if st.LastOK == 0 || st.LastAdded != 2048 || st.LastError != "" {
		t.Errorf("state %+v", st)
	}

	// restore test: the database from the snapshot opens and is intact
	info, _ = e.s.Check("manual", "admin")
	if got := wait(t, e.jm, info.ID); got.Status != "succeeded" {
		_, log, _ := e.jm.Get(info.ID)
		t.Fatalf("check: %+v\n%s", got, log)
	}
	if !e.s.State().CheckOK {
		t.Error("check not recorded")
	}

	// restore one app; the current data is backed up first
	os.WriteFile(filepath.Join(e.appsDir, "immich", "data", "file.txt"), []byte("broken"), 0o644)
	info, err = e.s.RestoreApp("abcdef0123456789", "immich", "admin")
	if err != nil {
		t.Fatal(err)
	}
	if got := wait(t, e.jm, info.ID); got.Status != "succeeded" {
		_, log, _ := e.jm.Get(info.ID)
		t.Fatalf("restore: %+v\n%s", got, log)
	}
	if b, _ := os.ReadFile(filepath.Join(e.appsDir, "immich", "data", "file.txt")); string(b) != "original immich" {
		t.Errorf("restored %q", b)
	}
	old, _ := filepath.Glob(filepath.Join(e.appsDir, "immich.before-restore-*", "data", "file.txt"))
	if len(old) != 0 {
		t.Error("copy of the previous data left although it is in the backup")
	}
	if !slices.ContainsFunc(e.f.calls, func(c string) bool {
		return strings.HasPrefix(c, "backup") && strings.Contains(c, "--host aspectraos-safety") && strings.Contains(c, "--tag safety --tag app:immich")
	}) {
		t.Error("previous data not backed up before the restore")
	}
	if _, err := e.s.RestoreApp("../x", "immich", "admin"); err == nil {
		t.Error("bad snapshot id accepted")
	}
	if _, err := e.s.RestoreApp("abcdef01", "nextcloud", "admin"); err == nil {
		t.Error("unknown app accepted")
	}
	time.Sleep(50 * time.Millisecond)
	if !slices.ContainsFunc(*e.events, func(x events.Event) bool { return x.Kind == events.BackupSucceeded }) {
		t.Error("no success event")
	}
}

func TestFailureEventAndSnapshots(t *testing.T) {
	e := setup(t)
	e.s.Save(Config{Target: Target{Type: "local", Path: "/mnt/nas"}})
	e.f.inited = true
	e.f.failNext = "backup"
	info, _ := e.s.Run("schedule", "system")
	if got := wait(t, e.jm, info.ID); got.Status != "failed" || !strings.Contains(got.Error, "unable to open repository") {
		t.Fatalf("%+v", got)
	}
	time.Sleep(50 * time.Millisecond)
	if !slices.ContainsFunc(*e.events, func(x events.Event) bool { return x.Kind == events.BackupFailed }) {
		t.Error("no failure event")
	}
	if e.s.State().LastError == "" {
		t.Error("error not recorded")
	}
	list, err := e.s.Snapshots(context.Background(), false)
	if err != nil || len(list) != 2 || list[0].Short != "bbbb0000" || fmt.Sprint(list[0].Apps) != "[immich jellyfin]" {
		t.Errorf("%v %+v", err, list)
	}
}

func TestTargetsAndSecrets(t *testing.T) {
	e := setup(t)
	pub, err := e.s.Save(Config{Target: Target{Type: "webdav", URL: "https://cloud.example.de/remote.php/dav/files/anna", User: "anna", Secret: "app-pass"}})
	if err != nil {
		t.Fatal(err)
	}
	if pub.Target.Secret != mask || pub.Target.Vendor != "nextcloud" {
		t.Errorf("public %+v", pub.Target)
	}
	if _, err := e.s.Save(pub); err != nil || e.s.Config().Target.Secret != "app-pass" {
		t.Error("secret lost")
	}
	env, _ := e.s.env(e.s.Config())
	for _, want := range []string{"RESTIC_REPOSITORY=rclone:aos:aspectra-backup", "RCLONE_CONFIG_AOS_PASS=obscured-app-pass", "RCLONE_CONFIG_AOS_VENDOR=nextcloud"} {
		if !slices.Contains(env, want) {
			t.Errorf("missing %s in %v", want, env)
		}
	}
	e.s.Save(Config{Target: Target{Type: "s3", URL: "https://s3.eu-central-1.amazonaws.com", Bucket: "haus-backup", Path: "/aos/", User: "AKIA", Secret: "sk"}})
	env, _ = e.s.env(e.s.Config())
	if !slices.Contains(env, "RESTIC_REPOSITORY=s3:https://s3.eu-central-1.amazonaws.com/haus-backup/aos") || !slices.Contains(env, "AWS_SECRET_ACCESS_KEY=sk") {
		t.Errorf("s3 env %v", env)
	}
	e.s.Save(Config{Target: Target{Type: "rest", URL: "http://192.168.1.5:8000", User: "u", Secret: "p"}})
	env, _ = e.s.env(e.s.Config())
	if !slices.Contains(env, "RESTIC_REPOSITORY=rest:http://192.168.1.5:8000/") || !slices.Contains(env, "RESTIC_REST_PASSWORD=p") {
		t.Errorf("rest env %v", env)
	}
	for name, c := range map[string]Config{
		"relative": {Target: Target{Type: "local", Path: "backup"}},
		"dotdot":   {Target: Target{Type: "local", Path: "/mnt/../etc"}},
		"scheme":   {Target: Target{Type: "rest", URL: "file:///etc"}},
		"creds":    {Target: Target{Type: "rest", URL: "https://u:p@host"}},
		"bucket":   {Target: Target{Type: "s3", Bucket: "A B", User: "a", Secret: "b"}},
		"type":     {Target: Target{Type: "ftp"}},
		"time":     {Schedule: Schedule{At: "24:00"}},
		"app":      {Apps: []string{"../etc"}},
	} {
		if _, err := e.s.Save(c); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	if len(e.s.Key()) < 40 {
		t.Error("no repository key")
	}
}

func TestPartialBackupIsAWarning(t *testing.T) {
	e := setup(t)
	e.s.Save(Config{Target: Target{Type: "local", Path: "/mnt/usb"}})
	e.f.inited, e.f.partial = true, true
	info, _ := e.s.Run("manual", "admin")
	if got := wait(t, e.jm, info.ID); got.Status != "succeeded" {
		t.Fatalf("partial backup failed: %+v", got)
	}
	st := e.s.State()
	if st.LastOK == 0 || !strings.Contains(st.Warning, "1 Dateien") {
		t.Errorf("state %+v", st)
	}
	time.Sleep(50 * time.Millisecond)
	if !slices.ContainsFunc(*e.events, func(x events.Event) bool { return x.Level == "warning" && x.Title == "Backup unvollständig" }) {
		t.Error("no warning event")
	}
	if c := e.s.Public(); c.Apps == nil || c.Schedule.Days == nil {
		t.Error("null lists in the public config")
	}
}

// heldVMs wraps vm.Service and records when a VM is held and released.
type heldVMs struct {
	*vm.Service
	log *[]string
}

func (h heldVMs) Hold(ctx context.Context, id string, logf func(string, ...any)) (func(context.Context) error, error) {
	release, err := h.Service.Hold(ctx, id, logf)
	if err != nil {
		return nil, err
	}
	*h.log = append(*h.log, "hold "+id)
	return func(ctx context.Context) error { *h.log = append(*h.log, "release "+id); return release(ctx) }, nil
}

func TestVMBackupAndRestore(t *testing.T) {
	e := setup(t)
	vmDir := filepath.Join(e.s.d.DataDir, "vms")
	vs := &vm.Service{Dir: vmDir, Jobs: e.jm}
	for id, name := range map[string]string{"a1b2c3d4": "Home Assistant", "e5f6a7b8": "Windows, 11"} {
		os.MkdirAll(filepath.Join(vmDir, id), 0o700)
		os.WriteFile(filepath.Join(vmDir, id, "vm.json"), []byte(`{"id":"`+id+`","name":"`+name+`","os":"other","cpus":1,"memoryMB":512,"diskGB":1}`), 0o600)
		os.WriteFile(filepath.Join(vmDir, id, "disk.qcow2"), []byte("disk of "+name), 0o600)
		os.WriteFile(filepath.Join(vmDir, id, "qmp.sock"), nil, 0o600)
	}
	var log []string
	e.s.d.VMs = heldVMs{vs, &log}
	if _, err := e.s.Save(Config{Target: Target{Type: "local", Path: t.TempDir()}, VMs: []string{"a1b2c3d4"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.Save(Config{Target: Target{Type: "local", Path: t.TempDir()}, VMs: []string{"../x"}}); err == nil {
		t.Error("bad VM id accepted")
	}
	info, _ := e.s.Run("manual", "admin")
	if got := wait(t, e.jm, info.ID); got.Status != "succeeded" {
		_, l, _ := e.jm.Get(info.ID)
		t.Fatalf("backup: %+v\n%s", got, l)
	}
	var call string
	for _, c := range e.f.calls {
		if strings.HasPrefix(c, "backup") {
			call = c
		}
	}
	if !strings.Contains(call, "--tag vm:a1b2c3d4:Home+Assistant") || !strings.Contains(call, filepath.Join(vmDir, "a1b2c3d4")) ||
		strings.Contains(call, "e5f6a7b8") || !strings.Contains(call, "--exclude *.sock") {
		t.Errorf("backup call %q", call)
	}
	if strings.Join(log, ",") != "hold a1b2c3d4,release a1b2c3d4" {
		t.Errorf("hold/release %v", log)
	}
	// all VMs when none are picked, none with SkipVMs
	e.s.Save(Config{Target: Target{Type: "local", Path: t.TempDir()}})
	if got := e.s.vms(e.s.Config()); len(got) != 2 {
		t.Errorf("all VMs: %v", got)
	}
	e.s.Save(Config{Target: Target{Type: "local", Path: t.TempDir()}, SkipVMs: true})
	if got := e.s.vms(e.s.Config()); len(got) != 0 {
		t.Errorf("skip VMs: %v", got)
	}

	// restore: replaces the (broken) VM, and brings back a deleted one
	os.WriteFile(filepath.Join(vmDir, "a1b2c3d4", "disk.qcow2"), []byte("broken"), 0o600)
	info, err := e.s.RestoreVM("abcdef0123456789", "a1b2c3d4", "admin")
	if err != nil {
		t.Fatal(err)
	}
	if got := wait(t, e.jm, info.ID); got.Status != "succeeded" {
		_, l, _ := e.jm.Get(info.ID)
		t.Fatalf("restore: %+v\n%s", got, l)
	}
	if b, _ := os.ReadFile(filepath.Join(vmDir, "a1b2c3d4", "disk.qcow2")); string(b) != "disk of Home Assistant" {
		t.Errorf("restored disk %q", b)
	}
	os.RemoveAll(filepath.Join(vmDir, "a1b2c3d4"))
	info, _ = e.s.RestoreVM("abcdef0123456789", "a1b2c3d4", "admin")
	if got := wait(t, e.jm, info.ID); got.Status != "succeeded" {
		t.Fatalf("restore deleted VM: %+v", got)
	}
	if refs := vs.Refs(); len(refs) != 2 {
		t.Errorf("VMs after restore %v", refs)
	}
	if ents, _ := os.ReadDir(vmDir); len(ents) != 2 {
		t.Errorf("leftovers in %s: %v", vmDir, ents)
	}
	info, _ = e.s.RestoreVM("abcdef0123456789", "e5f6a7b8", "admin") // not in this backup
	if got := wait(t, e.jm, info.ID); got.Status != "failed" {
		t.Errorf("restore of a VM not in the backup: %+v", got)
	}
	if _, err := e.s.RestoreVM("abcdef0123456789", "../x", "admin"); err == nil {
		t.Error("bad VM id accepted")
	}
}

func TestSchedule(t *testing.T) {
	at := func(s string) time.Time {
		v, err := time.ParseInLocation("2006-01-02 15:04", s, time.Local)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	daily := Schedule{Enabled: true, At: "03:00"}
	if got := lastDue(daily, at("2026-12-23 02:59")); !got.Equal(at("2026-12-22 03:00")) {
		t.Errorf("before the time: %v", got)
	}
	if got := lastDue(daily, at("2026-12-23 03:00")); !got.Equal(at("2026-12-23 03:00")) {
		t.Errorf("at the time: %v", got)
	}
	sunday := Schedule{Enabled: true, At: "03:00", Days: []int{0}}
	if got := lastDue(sunday, at("2026-12-23 12:00")); !got.Equal(at("2026-12-20 03:00")) {
		t.Errorf("sundays: %v", got)
	}

	e := setup(t)
	now := at("2026-12-23 15:00")
	e.s.Now = func() time.Time { return now }
	e.s.Save(Config{Target: Target{Type: "local", Path: "/mnt/usb"}, Schedule: daily})
	if e.s.isDue(now) {
		t.Error("switching the schedule on in the afternoon must not start last night's backup")
	}
	if !e.s.isDue(at("2026-12-24 03:00")) {
		t.Error("not due the next night")
	}
	if !e.s.isDue(at("2026-12-24 08:30")) {
		t.Error("a backup missed while the server was off is not caught up")
	}
	e.s.setState(func(st *State) { st.LastRun = at("2026-12-24 03:05").Unix() })
	if e.s.isDue(at("2026-12-24 08:30")) {
		t.Error("due again although it ran")
	}
}

func TestNASTargets(t *testing.T) {
	e := setup(t)
	good := []Target{
		{Type: "smb", Host: "smb://192.168.1.20/", Share: `\\backup\\`, User: "anna", Secret: "geheim", Path: "/server/"},
		{Type: "smb", Host: "nas.local", Share: "Meine Sicherung", User: ""},
		{Type: "nfs", Host: "nas", Share: "/volume1/backup/"},
	}
	for _, g := range good {
		if err := checkTarget(&g); err != nil {
			t.Errorf("%+v: %v", g, err)
		}
		if g.Path == "" || strings.HasPrefix(g.Path, "/") {
			t.Errorf("folder %q", g.Path)
		}
	}
	for _, b := range []Target{
		{Type: "smb", Host: "-o evil", Share: "x"}, {Type: "smb", Host: "nas", Share: "a,uid=0"}, {Type: "smb", Host: "nas", Share: "a/b"},
		{Type: "smb", Host: "nas", Share: "x", User: "a\npassword=b"}, {Type: "nfs", Host: "nas", Share: "volume1"},
		{Type: "nfs", Host: "nas", Share: "/v", Path: "../x"}, {Type: "smb", Host: "", Share: "x"},
	} {
		if err := checkTarget(&b); err == nil {
			t.Errorf("accepted %+v", b)
		}
	}
	a := strings.Join(e.s.mountArgs(Target{Type: "smb", Host: "nas", Share: "b", User: "anna", Secret: "geheim"}, "/m"), " ")
	if strings.Contains(a, "geheim") || !strings.Contains(a, "credentials=") || !strings.Contains(a, "soft") || !strings.HasSuffix(a, "//nas/b /m") {
		t.Errorf("mount %s", a)
	}
	if m := mountError(Target{Type: "smb", Host: "nas", Share: "b"}, "mount error(13): Permission denied"); !strings.Contains(m, "Anmeldung") {
		t.Error(m)
	}
}

// fakeHosts serves one Docker host with two containers.
type fakeHosts struct {
	data     map[string]string
	broken   string // this container's stream breaks off
	restored map[string]string
	stops    []string
}

func (f *fakeHosts) Names() [][2]string { return [][2]string{{"h1", "Keller NAS"}} }
func (f *fakeHosts) BackupList(context.Context, string) ([]agent.BackupContainer, error) {
	return []agent.BackupContainer{{Name: "db"}, {Name: "web"}}, nil
}
func (f *fakeHosts) BackupStream(_ context.Context, _, c string, stop bool, skip []string) (io.ReadCloser, error) {
	f.stops = append(f.stops, fmt.Sprint(c, stop, skip))
	r := io.Reader(strings.NewReader(f.data[c]))
	if c == f.broken {
		r = io.MultiReader(strings.NewReader("half"), iotest.ErrReader(errors.New("Übertragung vom Host abgebrochen")))
	}
	return io.NopCloser(r), nil
}
func (f *fakeHosts) RestoreStream(_ context.Context, _, c string, r io.Reader) (agent.RestoreResult, error) {
	b, err := io.ReadAll(r)
	f.restored[c] = string(b)
	return agent.RestoreResult{Log: "ok"}, err
}

func init() { killGrace = 300 * time.Millisecond }

func hostSetup(t *testing.T) (*Service, *jobs.Manager, *fakeHosts) {
	if _, err := exec.LookPath("restic"); err != nil {
		t.Skip("restic not installed")
	}
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "data"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.DB.Close() })
	jm := jobs.New(st.DB, hub.New())
	fh := &fakeHosts{data: map[string]string{"db": strings.Repeat("rows ", 5000), "web": "html"}, restored: map[string]string{}}
	s := New(st, slog.New(slog.NewTextHandler(io.Discard, nil)), Deps{DB: st.DB, Jobs: jm, DataDir: filepath.Join(dir, "data"),
		Apps: func() []string { return nil }, AppDir: func(id string) string { return id }, Hosts: fh})
	if _, err := s.Save(Config{Target: Target{Type: "local", Path: filepath.Join(dir, "repo")}, Keep: Keep{Daily: 3},
		Hosts: []HostSel{{ID: "h1", Stop: true, Skip: []string{"db:/media"}}}}); err != nil {
		t.Fatal(err)
	}
	return s, jm, fh
}

func TestHostBackupRealRestic(t *testing.T) {
	t.Parallel()
	s, jm, fh := hostSetup(t)
	info, err := s.Run("manual", "test")
	if err != nil {
		t.Fatal(err)
	}
	if got := wait(t, jm, info.ID); got.Status != "succeeded" || s.State().Warning != "" {
		_, l, _ := jm.Get(info.ID)
		t.Fatalf("%+v %q\n%s", got, s.State().Warning, l)
	}
	if strings.Join(fh.stops, ",") != "dbtrue [/media],webtrue []" {
		t.Errorf("streams %v", fh.stops)
	}
	snaps, err := s.Snapshots(context.Background(), false)
	if err != nil || len(snaps) != 3 {
		t.Fatalf("%v %+v", err, snaps)
	}
	runs := map[string]bool{}
	db := ""
	for _, x := range snaps {
		runs[x.Run] = true
		if x.Container == "db" {
			db = x.ID
			if x.Host == nil || x.Host.Name != "Keller NAS" || x.System {
				t.Errorf("%+v", x)
			}
		}
	}
	if len(runs) != 1 {
		t.Errorf("runs %v", runs)
	}
	saved := fh.data["db"]
	fh.data["db"] = "ruined"
	info, err = s.RestoreContainer(db, "h1", "db", "test")
	if err != nil {
		t.Fatal(err)
	}
	if got := wait(t, jm, info.ID); got.Status != "succeeded" || fh.restored["db"] != saved {
		t.Fatalf("%+v restored %d bytes", got, len(fh.restored["db"]))
	}
	// the state before the restore is a backup of its own
	snaps, _ = s.Snapshots(context.Background(), false)
	i := slices.IndexFunc(snaps, func(x Snapshot) bool { return x.Safety && x.Container == "db" })
	if i < 0 {
		t.Fatal("no safety snapshot")
	}
	info, _ = s.RestoreContainer(snaps[i].ID, "h1", "db", "test")
	if wait(t, jm, info.ID); fh.restored["db"] != "ruined" {
		t.Errorf("undo gave %q", fh.restored["db"])
	}
}

// A stream that breaks off must not become a snapshot that looks complete.
func TestBrokenHostStreamLeavesNoSnapshot(t *testing.T) {
	t.Parallel()
	s, jm, fh := hostSetup(t)
	fh.broken = "db"
	info, _ := s.Run("manual", "test")
	if got := wait(t, jm, info.ID); got.Status != "succeeded" || !strings.Contains(s.State().Warning, "Keller NAS/db") {
		t.Fatalf("%+v %q", got, s.State().Warning)
	}
	snaps, _ := s.Snapshots(context.Background(), false)
	if slices.ContainsFunc(snaps, func(x Snapshot) bool { return x.Container == "db" }) || !slices.ContainsFunc(snaps, func(x Snapshot) bool { return x.Container == "web" }) {
		t.Errorf("%+v", snaps)
	}
}

// Full circle: back up aspectraOS, change things, restore, "restart", undo.
func TestSystemRestoreAndRollback(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("restic"); err != nil {
		t.Skip("restic not installed")
	}
	dir := t.TempDir()
	data := filepath.Join(dir, "data")
	apps := filepath.Join(data, "apps")
	write := func(p, v string) {
		t.Helper()
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(v), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	read := func(p string) string { b, _ := os.ReadFile(p); return string(b) }
	var st *store.Store
	var jm *jobs.Manager
	var s *Service
	restarts := make(chan bool, 4)
	boot := func() *Applied {
		t.Helper()
		if st != nil {
			st.DB.Close()
		}
		a, err := ApplyPending(data, "test")
		if err != nil {
			t.Fatal(err)
		}
		if st, err = store.Open(data); err != nil {
			t.Fatal(err)
		}
		if a != nil {
			if err := a.Finish(st, apps); err != nil {
				t.Fatal(err)
			}
		}
		jm = jobs.New(st.DB, hub.New())
		s = New(st, slog.New(slog.NewTextHandler(io.Discard, nil)), Deps{DB: st.DB, Jobs: jm, DataDir: data,
			Apps: func() []string { return []string{"notes"} }, AppDir: func(id string) string { return filepath.Join(apps, id) },
			Compose: func(context.Context, string, ...string) error { return nil }, Restart: func() error { restarts <- true; return nil }})
		return a
	}
	boot()
	defer func() { st.DB.Close() }()
	write(filepath.Join(apps, "notes", "compose.yml"), "x")
	write(filepath.Join(apps, "notes", "data", "n.txt"), "alt")
	write(filepath.Join(data, "profiles", "1"), "Bild alt")
	st.DB.Exec(`INSERT INTO apps(id,version,installed_at) VALUES('notes','1.0',1)`)
	st.SetSetting("theme", "alt")
	if _, err := s.Save(Config{Target: Target{Type: "local", Path: filepath.Join(dir, "repo")}, Keep: Keep{Daily: 3}}); err != nil {
		t.Fatal(err)
	}
	ok := func(info jobs.Info, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		if got := wait(t, jm, info.ID); got.Status != "succeeded" {
			_, l, _ := jm.Get(info.ID)
			t.Fatalf("%+v\n%s", got, l)
		}
	}
	ok(s.Run("manual", "test"))
	snaps, err := s.Snapshots(context.Background(), false)
	if err != nil || len(snaps) != 1 || !snaps[0].System {
		t.Fatalf("%v %+v", err, snaps)
	}

	// something goes wrong
	st.SetSetting("theme", "kaputt")
	st.DB.Exec(`UPDATE apps SET version='2.0'`)
	write(filepath.Join(apps, "notes", "data", "n.txt"), "kaputt")
	write(filepath.Join(data, "profiles", "1"), "Bild kaputt")
	key := s.Key()

	// only aspectraOS: the app keeps its data and version
	ok(s.RestoreSystem(snaps[0].ID, false, "test"))
	<-restarts
	if boot() == nil {
		t.Fatal("nothing applied")
	}
	var ver string
	st.DB.QueryRow(`SELECT version FROM apps WHERE id='notes'`).Scan(&ver)
	if st.Setting("theme", "") != "alt" || read(filepath.Join(data, "profiles", "1")) != "Bild alt" || ver != "2.0" || read(filepath.Join(apps, "notes", "data", "n.txt")) != "kaputt" || s.Key() != key {
		t.Errorf("theme %q version %q", st.Setting("theme", ""), ver)
	}
	if boot() != nil {
		t.Error("applied twice")
	}

	// undo it with the restore point made on the way
	p := s.Points()
	if len(p) != 1 || p[0].Reason != "before-restore" {
		t.Fatalf("points %+v", p)
	}
	ok(s.Rollback(p[0].ID, "test"))
	<-restarts
	boot()
	if st.Setting("theme", "") != "kaputt" || read(filepath.Join(data, "profiles", "1")) != "Bild kaputt" {
		t.Errorf("undo: %q", st.Setting("theme", ""))
	}

	// everything, as on a new server: the app comes back with its old version
	os.RemoveAll(filepath.Join(apps, "notes"))
	st.DB.Exec(`DELETE FROM apps`)
	ok(s.RestoreSystem(snaps[0].ID, true, "test"))
	<-restarts
	boot()
	ver = ""
	st.DB.QueryRow(`SELECT version FROM apps WHERE id='notes'`).Scan(&ver)
	if ver != "1.0" || read(filepath.Join(apps, "notes", "data", "n.txt")) != "alt" || st.Setting("theme", "") != "alt" {
		t.Errorf("all: version %q data %q", ver, read(filepath.Join(apps, "notes", "data", "n.txt")))
	}

	// a backup from a newer version is refused before anything changes
	bad := filepath.Join(dir, "bad.db")
	st.DB.Exec("VACUUM INTO ?", bad)
	db, _ := sql.Open("sqlite", bad)
	db.Exec("PRAGMA user_version=999")
	db.Close()
	if err := store.Check(bad); err == nil || !strings.Contains(err.Error(), "neueren") {
		t.Errorf("newer database: %v", err)
	}
	// another key: connect to an existing backup
	st.SetSetting(keyKey, "ein-anderer-schluessel")
	if err := s.Connect(context.Background(), "falsch-falsch"); err == nil || !strings.Contains(err.Error(), "passt nicht") {
		t.Errorf("wrong key: %v", err)
	}
	if err := s.Connect(context.Background(), key); err != nil || s.Key() != key {
		t.Errorf("connect: %v", err)
	}
}

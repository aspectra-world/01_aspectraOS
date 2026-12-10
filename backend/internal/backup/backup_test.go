package backup

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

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
	if !e.f.has("init") || !e.f.has("forget --prune") {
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

	// restore one app; the current data is kept aside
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
	if len(old) != 1 {
		t.Error("previous data not kept")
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
	list, err := e.s.Snapshots(context.Background())
	if err != nil || len(list) != 2 || list[0].Short != "bbbb0000" || fmt.Sprint(list[0].Apps) != "[immich jellyfin]" {
		t.Errorf("%v %+v", err, list)
	}
}

func TestTargetsAndSecrets(t *testing.T) {
	e := setup(t)
	pub, err := e.s.Save(Config{Target: Target{Type: "webdav", URL: "https://cloud.example.de/remote.php/dav/files/robin", User: "robin", Secret: "app-pass"}})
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

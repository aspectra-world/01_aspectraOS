package backup

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aspectra.local/aspectrad/internal/agent"
	"aspectra.local/aspectrad/internal/docker"
	"aspectra.local/aspectrad/internal/hub"
	"aspectra.local/aspectrad/internal/jobs"
	"aspectra.local/aspectrad/internal/store"
)

func names(l []Entry) string {
	var n []string
	for _, e := range l {
		x := e.Name
		if e.Dir {
			x += "/"
		}
		n = append(n, x)
	}
	return strings.Join(n, ",")
}

// Second target, looking into a backup and fetching files, with real restic.
func TestCopyAndBrowseRealRestic(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("restic"); err != nil {
		t.Skip("restic not installed")
	}
	dir := t.TempDir()
	data := filepath.Join(dir, "data")
	st, err := store.Open(data)
	if err != nil {
		t.Fatal(err)
	}
	defer st.DB.Close()
	app := filepath.Join(data, "apps", "notes")
	os.MkdirAll(filepath.Join(app, "Ordner mit Ä", "tief"), 0o755)
	os.WriteFile(filepath.Join(app, "brief.txt"), []byte("lieber Test"), 0o644)
	os.WriteFile(filepath.Join(app, "leer.txt"), nil, 0o644)
	os.WriteFile(filepath.Join(app, "Ordner mit Ä", "tief", "x.txt"), []byte("tief unten"), 0o644)
	jm := jobs.New(st.DB, hub.New())
	s := New(st, slog.New(slog.NewTextHandler(io.Discard, nil)), Deps{DB: st.DB, Jobs: jm, DataDir: data,
		Apps: func() []string { return []string{"notes"} }, AppDir: func(id string) string { return filepath.Join(data, "apps", id) },
		Compose: func(context.Context, string, ...string) error { return nil }})
	now := time.Now()
	s.Now = func() time.Time { return now }
	first := Target{Type: "local", Path: filepath.Join(dir, "eins")}
	if _, err := s.Save(Config{Target: first, Keep: Keep{Daily: 3}, Copy: CopyTo{Enabled: true, Target: first}}); err == nil {
		t.Fatal("same place accepted twice")
	}
	if _, err := s.Save(Config{Target: first, Keep: Keep{Daily: 3}, Copy: CopyTo{Enabled: true, Weekly: true, Target: Target{Type: "local", Path: filepath.Join(dir, "zwei")}, Keep: Keep{Weekly: 2}}}); err != nil {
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
	count := func(second bool) int {
		t.Helper()
		l, err := s.Snapshots(context.Background(), second)
		if err != nil {
			t.Fatal(err)
		}
		return len(l)
	}
	ok(s.Run("manual", "test"))
	if x := s.State(); x.CopyError != "" || x.CopyOK == 0 || count(true) != 1 {
		t.Fatalf("%+v", x)
	}
	now = now.Add(24 * time.Hour)
	ok(s.Run("manual", "test"))
	if a, b := count(false), count(true); a != 2 && a != 1 || b != 1 { // same calendar day for restic: one is kept
		t.Errorf("weekly copy made daily: %d %d", a, b)
	}
	now = now.Add(7 * 24 * time.Hour)
	copied := s.State().CopyOK
	ok(s.Run("manual", "test"))
	if s.State().CopyOK == copied {
		t.Error("weekly copy did not happen")
	}

	list, _ := s.Snapshots(context.Background(), true)
	id := list[0].ID
	if !strings.HasPrefix(id, "2:") {
		t.Fatal(id)
	}
	ctx := context.Background()
	roots, _, err := s.Browse(ctx, id, "")
	if err != nil || len(roots) != 1 || roots[0].App != "notes" {
		t.Fatalf("%v %+v", err, roots)
	}
	_, l, err := s.Browse(ctx, id, app)
	if err != nil || names(l) != "Ordner mit Ä/,brief.txt,leer.txt" {
		t.Fatalf("%v %s", err, names(l))
	}
	get := func(p string, dir bool) (string, string, error) {
		var b bytes.Buffer
		name := ""
		err := s.Download(ctx, id, p, dir, &b, func(n string) { name = n })
		return name, b.String(), err
	}
	if n, b, err := get(filepath.Join(app, "brief.txt"), false); err != nil || n != "brief.txt" || b != "lieber Test" {
		t.Errorf("%v %q %q", err, n, b)
	}
	if n, b, err := get(filepath.Join(app, "leer.txt"), false); err != nil || n != "leer.txt" || b != "" {
		t.Errorf("empty file: %v %q %q", err, n, b)
	}
	n, b, err := get(filepath.Join(app, "Ordner mit Ä"), true)
	z, zerr := zip.NewReader(strings.NewReader(b), int64(len(b)))
	if err != nil || zerr != nil || n != "Ordner mit Ä.zip" {
		t.Fatalf("%v %v %q", err, zerr, n)
	}
	found := false
	for _, f := range z.File {
		found = found || strings.HasSuffix(f.Name, "tief/x.txt")
	}
	if !found {
		t.Error("file missing in zip")
	}
	// neither aspectraOS' own secrets nor anything beside the app
	for _, p := range []string{s.dbCopy(), app + "/../../secret.key", "/etc/shadow", data, app + "x"} {
		if n, _, err := get(p, false); err == nil || n != "" {
			t.Errorf("%s was handed out", p)
		}
	}
	os.WriteFile(filepath.Join(app, "brief.txt"), []byte("kaputt"), 0o644)
	ok(s.RestoreApp(id, "notes", "test")) // straight from the second target
	if b, _ := os.ReadFile(filepath.Join(app, "brief.txt")); string(b) != "lieber Test" {
		t.Errorf("%q", b)
	}
	// second target gone: the backup itself still succeeds
	c := s.Config()
	c.Copy.Weekly, c.Copy.Target.Path = false, "/proc/geht-nicht"
	if _, err := s.Save(c); err != nil {
		t.Fatal(err)
	}
	ok(s.Run("manual", "test"))
	if x := s.State(); x.CopyError == "" || x.LastError != "" {
		t.Errorf("%+v", x)
	}
}

func TestSecondTargetKeepsLoginsApart(t *testing.T) {
	e := setup(t)
	c := Config{Target: Target{Type: "s3", URL: "https://a.example", Bucket: "eins", User: "ua", Secret: "sa"},
		Copy: CopyTo{Target: Target{Type: "s3", URL: "https://b.example", Bucket: "zwei", User: "ub", Secret: "sb", Path: "x"}}}
	a, err1 := e.s.env(c)
	b, err2 := e.s.env(c.second())
	if err1 != nil || err2 != nil {
		t.Fatal(err1, err2)
	}
	if x := strings.Join(b, "\n"); strings.Contains(x, "AWS_") || !strings.Contains(x, "rclone:aos2:zwei/x") || strings.Contains(strings.Join(a, "\n"), "sb") {
		t.Errorf("%v\n%v", a, b)
	}
	c.Copy.Target = Target{Type: "rest", URL: "https://b.example:8000/", User: "u b", Secret: "p@s"}
	c.Copy.Target.URL = strings.TrimRight(c.Copy.Target.URL, "/")
	b, err := e.s.env(c.second())
	if err != nil || !strings.Contains(strings.Join(b, "\n"), "rest:https://u%20b:p%40s@b.example:8000/") {
		t.Errorf("%v %v", b, err)
	}
	// a masked password goes only where it was entered for
	if x := e.s.unmask(c, Target{Type: "rest", URL: "https://evil.example", User: "u b", Secret: mask}); x.Secret != "" {
		t.Error("password sent elsewhere")
	}
	if x := e.s.unmask(c, Target{Type: "rest", URL: c.Copy.Target.URL, User: "u b", Secret: mask}); x.Secret != "p@s" {
		t.Error("password not found")
	}
}

type noHosts struct{}

func (noHosts) Names() [][2]string { return nil }
func (noHosts) BackupList(context.Context, string) ([]agent.BackupContainer, error) {
	return nil, nil
}
func (noHosts) BackupStream(context.Context, string, string, bool, []string) (io.ReadCloser, error) {
	return nil, io.EOF
}
func (noHosts) RestoreStream(context.Context, string, string, io.Reader) (agent.RestoreResult, error) {
	return agent.RestoreResult{}, io.EOF
}

// With a real Docker engine: AOS_DOCKER_TEST=<aspectrad binary>, socket mounted.
// Creates and removes only aos-st-local-*.
func TestLocalContainersRealDocker(t *testing.T) {
	exe := os.Getenv("AOS_DOCKER_TEST")
	if exe == "" {
		t.Skip("AOS_DOCKER_TEST not set")
	}
	ctx := context.Background()
	dc := docker.New("/var/run/docker.sock")
	l := &Local{DC: dc, Rest: noHosts{}, Name: "Dieser Server", Key: func() string { return "k" }, Exe: exe}
	const name, vol = "aos-st-local-db", "aos-st-local-vol"
	raw := func(m, p string, q url.Values, body any) error { return dc.Raw(ctx, m, docker.V+p, q, body, nil) }
	clean := func() {
		raw("DELETE", "/containers/"+name, url.Values{"force": {"1"}}, nil)
		raw("DELETE", "/volumes/"+vol, nil, nil)
	}
	clean()
	defer clean()
	run := func(cmd string) {
		t.Helper()
		body := map[string]any{"Image": "alpine:3", "Cmd": []string{"sh", "-c", cmd}, "HostConfig": map[string]any{"Binds": []string{vol + ":/data"}}}
		if err := raw("POST", "/containers/create", url.Values{"name": {name}}, body); err != nil {
			t.Fatal(err)
		}
		if err := raw("POST", "/containers/"+name+"/start", nil, nil); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Second)
	}
	logs := func() string {
		time.Sleep(time.Second)
		out := ""
		dc.Logs(ctx, name, 10, false, func(_, line string) error { out += line + "\n"; return nil })
		return out
	}
	run("[ -f /data/x ] || echo gut > /data/x; cat /data/x; trap 'exit 0' TERM; while :; do sleep 1; done")
	list, err := l.BackupList(ctx, LocalID)
	if err != nil || !strings.Contains(strings.Join(func() (n []string) {
		for _, c := range list {
			n = append(n, c.Name)
		}
		return
	}(), ","), name) {
		t.Fatalf("%v %+v", err, list)
	}
	r, err := l.BackupStream(ctx, LocalID, name, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	tarball, err := io.ReadAll(r)
	r.Close()
	if err != nil || len(tarball) < 1024 {
		t.Fatalf("%v %d bytes", err, len(tarball))
	}
	clean() // container and volume lost
	res, err := l.RestoreStream(ctx, LocalID, name, bytes.NewReader(tarball))
	if err != nil || res.Error != "" {
		t.Fatalf("%v %+v", err, res)
	}
	if got := logs(); !strings.Contains(got, "gut") {
		t.Errorf("restored container says %q", got)
	}
	if imgs, _ := dc.Images(ctx); err == nil {
		n := 0
		for _, i := range imgs {
			for _, x := range i.RepoTags {
				if strings.HasPrefix(x, helperRepo+":") {
					n++
				}
			}
		}
		if n != 1 {
			t.Errorf("%d helper images", n)
		}
	}
	dc.RemoveImage(ctx, l.image)
}

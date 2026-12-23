package agent

import (
	"archive/tar"
	"bytes"
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"aspectra.local/aspectrad/internal/docker"
)

// backupEngine plays a Docker engine with one container "db" (a volume and
// folders that must never be touched) and records what it is asked to do.
func backupEngine(t *testing.T) (*Backup, func() string) {
	sock := filepath.Join(t.TempDir(), "d.sock")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var calls []string
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(r.URL.Path, "/v1.44")
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		calls = append(calls, r.Method+" "+p+" "+r.URL.RawQuery+" "+string(body))
		mu.Unlock()
		switch {
		case r.Method == "GET" && p == "/containers/db/json":
			io.WriteString(w, `{"Id":"dbdbdb","Name":"/db","Config":{"Image":"pg"},"State":{"Running":true},"Mounts":[
			  {"Type":"volume","Name":"dbvol","Source":"/var/lib/docker/volumes/dbvol/_data","Destination":"/data","RW":true},
			  {"Type":"bind","Source":"/etc","Destination":"/hostetc","RW":true},
			  {"Type":"bind","Source":"/var/run/docker.sock","Destination":"/var/run/docker.sock","RW":true},
			  {"Type":"bind","Source":"/srv/ro","Destination":"/ro","RW":false}]}`)
		case r.Method == "GET" && p == "/containers/json":
			io.WriteString(w, `[]`)
		case r.Method == "GET" && strings.HasSuffix(p, "/json") && !strings.Contains(p, "/gone/"):
			io.WriteString(w, `{"Id":"self","Image":"sha256:agent","Config":{"Image":"agent"}}`)
		case r.Method == "POST" && p == "/containers/create":
			io.WriteString(w, `{"Id":"helper1"}`)
		case r.Method == "POST" && strings.HasSuffix(p, "/wait"):
			io.WriteString(w, `{"StatusCode":0}`)
		case r.Method == "GET":
			w.WriteHeader(404)
			io.WriteString(w, `{"message":"not found"}`)
		default:
			w.WriteHeader(200)
		}
	})}
	go srv.Serve(l)
	t.Cleanup(func() { srv.Close() })
	return &Backup{DC: docker.New(sock), Self: "self", Secret: []byte("geheim")},
		func() string { mu.Lock(); defer mu.Unlock(); return strings.Join(calls, "\n") }
}

func backupTar(b *Backup, name string, signed bool, entries ...tar.Header) *bytes.Buffer {
	cfg := []byte(`{"format":1,"container":{"Name":"/` + name + `","Config":{"Image":"pg"},"State":{"Running":true}},"mounts":["/data"],"files":[]}`)
	sig := "falsch"
	if signed {
		sig = b.sign(cfg)
	}
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	put := func(h tar.Header, d []byte) { h.Size = int64(len(d)); tw.WriteHeader(&h); tw.Write(d) }
	put(tar.Header{Name: "container.json", Mode: 0o600}, cfg)
	put(tar.Header{Name: "container.sig", Mode: 0o600}, []byte(sig))
	for _, h := range entries {
		if h.Typeflag == 0 {
			h.Typeflag = tar.TypeReg
		}
		var d []byte
		if h.Typeflag == tar.TypeReg {
			d = []byte("x")
		}
		put(h, d)
	}
	tw.Close()
	return &buf
}

func TestBackupLeavesSystemFoldersAlone(t *testing.T) {
	b, _ := backupEngine(t)
	c, err := b.inspect(context.Background(), "db")
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range mountsOf(c) {
		if ok := m.Path == "/data"; ok != (m.Reason == "") {
			t.Errorf("%s: reason %q", m.Path, m.Reason)
		}
	}
}

func TestSystemSource(t *testing.T) {
	for p, want := range map[string]bool{"/": true, "/etc/": true, "/home": true, "/boot/efi": true, "/usr/lib/x": true, "/run/docker.sock": true,
		"/etc/pihole": false, "/home/anna/fotos": false, "/opt/app": false, "/srv/daten": false, "/volume1/docker": false, "/library": false} {
		if systemSource(p) != want {
			t.Errorf("%s: %v", p, !want)
		}
	}
}

func TestRestoreRefusesForgedBackups(t *testing.T) {
	b, calls := backupEngine(t)
	ctx := context.Background()
	// a missing container is only created from a configuration this agent signed
	if r := b.Restore(ctx, "gone", backupTar(b, "gone", false)); !strings.Contains(r.Error, "AGENT_ALLOW_RECREATE") {
		t.Errorf("unsigned: %+v", r)
	}
	if r := b.Restore(ctx, "gone", backupTar(b, "other", true)); !strings.Contains(r.Error, "anderen Container") {
		t.Errorf("other container: %+v", r)
	}
	if c := calls(); strings.Contains(c, "/containers/create") {
		t.Errorf("created something:\n%s", c)
	}
	for _, h := range []tar.Header{{Name: "m/0/../../etc/passwd"}, {Name: "etc/passwd"}, {Name: "m/0/l", Typeflag: tar.TypeLink, Linkname: "/etc/shadow"}} {
		if r := b.Restore(ctx, "db", backupTar(b, "db", true, tar.Header{Name: "m/0/ok"}, h)); !strings.Contains(r.Error, "ungültig") {
			t.Errorf("%s: %+v", h.Name, r)
		}
	}
	// after each failure the previous data was put back and nothing was finished
	if c := calls(); strings.Count(c, "undo") != 3 || strings.Contains(c, "finish") {
		t.Errorf("undo/finish:\n%.3000s", c)
	}
	// the helper only gets the container's own folder, no network and no socket
	if c := calls(); strings.Contains(c, "/hostetc") || strings.Contains(c, `docker.sock:`) || strings.Contains(c, "/etc:") || !strings.Contains(c, `"NetworkMode":"none"`) {
		t.Errorf("helper:\n%.3000s", c)
	}
}

func TestRestoreStep(t *testing.T) {
	root := t.TempDir()
	w := func(p, v string) {
		p = filepath.Join(root, p)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(v), 0o644)
	}
	run := func(step string) {
		t.Helper()
		w("step", step)
		if err := RestoreStep(root); err != nil {
			t.Fatal(step, err)
		}
	}
	list := func() string {
		var o []string
		ents, _ := os.ReadDir(filepath.Join(root, "m/0"))
		for _, e := range ents {
			b, _ := os.ReadFile(filepath.Join(root, "m/0", e.Name()))
			o = append(o, e.Name()+"="+string(b))
		}
		return strings.Join(o, ",")
	}
	w("m/0/a", "alt")
	w("m/0/b", "alt")
	run("prepare")
	w("m/0/a", "neu")
	run("undo")
	if list() != "a=alt,b=alt" {
		t.Errorf("undo: %s", list())
	}
	run("prepare")
	w("m/0/a", "neu")
	run("finish")
	if list() != "a=neu" {
		t.Errorf("finish: %s", list())
	}
}

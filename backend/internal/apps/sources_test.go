package apps

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"image"
	"image/png"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aspectra.local/aspectrad/internal/store"
)

type entry struct {
	name    string
	body    string
	symlink bool
}

func zipOf(t *testing.T, entries ...entry) []byte {
	t.Helper()
	var b bytes.Buffer
	zw := zip.NewWriter(&b)
	for _, e := range entries {
		h := &zip.FileHeader{Name: e.name, Method: zip.Deflate}
		if e.symlink {
			h.SetMode(fs.ModeSymlink | 0o777)
		} else {
			h.SetMode(0o644)
		}
		w, err := zw.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(e.body))
	}
	zw.Close()
	return b.Bytes()
}

func tgzOf(t *testing.T, entries ...entry) []byte {
	t.Helper()
	var b bytes.Buffer
	gz := gzip.NewWriter(&b)
	tw := tar.NewWriter(gz)
	for _, e := range entries {
		h := &tar.Header{Name: e.name, Mode: 0o644, Size: int64(len(e.body)), Typeflag: tar.TypeReg}
		if e.symlink {
			h = &tar.Header{Name: e.name, Linkname: e.body, Typeflag: tar.TypeSymlink}
		}
		tw.WriteHeader(h)
		if !e.symlink {
			tw.Write([]byte(e.body))
		}
	}
	tw.Close()
	gz.Close()
	return b.Bytes()
}

const nativeApp = `manifestVersion: 1
id: demo-app
name: Demo App
version: "1.2.3"
tagline: Eine Test-App
category: tools
icon: icon.svg
port: 8765
compose: compose.yml
`

const nativeCompose = `services:
  web:
    image: ghcr.io/example/demo:1.2.3
    volumes:
      - ${APP_DATA_DIR}/data:/data
    ports: ["8765:80"]
`

const casaCompose = `name: whoami
services:
  whoami:
    image: traefik/whoami:v1.10.1
    environment:
      PUID: $PUID
      PGID: $PGID
      TZ: $TZ
    volumes:
      - type: bind
        source: /DATA/AppData/$AppID/config
        target: /config
      - /DATA/Media:/media
      - /DATA:/DATA
      - /etc/localtime:/etc/localtime:ro
    ports:
      - target: 80
        published: "8099"
x-casaos:
  architectures: [amd64, arm64]
  main: whoami
  author: Example
  category: Network
  description:
    en_us: Tiny Go webserver that prints OS information.
  tagline:
    en_us: Who am I?
  title:
    en_us: Whoami
    de_de: Wer bin ich
  port_map: "8099"
  index: /
`

const urlIconCompose = `name: urlicon
services:
  web:
    image: nginx:1.27
x-casaos:
  title: {en_us: URL Icon}
  port_map: "8111"
  icon: ICONURL
`

const evilCompose = `name: evil
services:
  evil:
    image: alpine
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock
x-casaos:
  title: {en_us: Evil}
  port_map: "9000"
`

const clashApp = `manifestVersion: 1
id: jellyfin
name: Fake Jellyfin
version: "99"
category: media
icon: icon.svg
compose: compose.yml
`

func newSources(t *testing.T, srv *httptest.Server) (*Sources, *Manager) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.DB.Close() })
	m := &Manager{DataDir: filepath.Join(dir, "apps"), DB: st.DB}
	client := srv.Client()
	client.CheckRedirect = httpsOnlyRedirect
	s := &Sources{Manager: m, Store: st, Dir: filepath.Join(dir, "sources"), HTTP: client}
	base := &Catalog{Apps: map[string]*Manifest{"jellyfin": {ID: "jellyfin", Name: "Jellyfin", Version: "10"}}, Errors: map[string]string{}}
	s.Init(base)
	return s, m
}

func pngBytes() []byte {
	img := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	for i := range img.Pix {
		img.Pix[i] = 200
	}
	var b bytes.Buffer
	png.Encode(&b, img)
	return b.Bytes()
}

func serve(body func() []byte) *httptest.Server {
	return httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/slow.zip":
			time.Sleep(2 * time.Second)
		case "/redirect-http.zip":
			http.Redirect(w, r, "http://example.invalid/x.zip", http.StatusFound)
			return
		case "/icon.png":
			w.Write(pngBytes())
			return
		case "/missing.zip":
			http.NotFound(w, r)
			return
		}
		w.Write(body())
	}))
}

func TestNormalizeSourceURL(t *testing.T) {
	cases := map[string]string{
		"https://github.com/IceWhaleTech/CasaOS-AppStore":           "https://github.com/IceWhaleTech/CasaOS-AppStore/archive/HEAD.zip",
		"https://github.com/owner/repo.git":                         "https://github.com/owner/repo/archive/HEAD.zip",
		"https://github.com/owner/repo/tree/dev":                    "https://github.com/owner/repo/archive/refs/heads/dev.zip",
		"https://example.org/catalog.zip#frag":                      "https://example.org/catalog.zip",
		"  https://cdn.example.org/store/main.tar.gz?v=2  ":         "https://cdn.example.org/store/main.tar.gz?v=2",
		"https://github.com/owner/repo/archive/refs/heads/main.zip": "https://github.com/owner/repo/archive/refs/heads/main.zip",
	}
	for in, want := range cases {
		got, err := NormalizeSourceURL(in)
		if err != nil || got != want {
			t.Errorf("%q → %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"http://example.org/a.zip", "ftp://example.org/a.zip", "https://user:pass@example.org/a.zip", "file:///etc/passwd", "example.org/a.zip", ""} {
		if _, err := NormalizeSourceURL(in); err == nil {
			t.Errorf("%q accepted", in)
		}
	}
}

func TestSafeRel(t *testing.T) {
	for _, bad := range []string{"../x", "a/../../x", "/etc/passwd", `a\..\x`, "a/../b/../../c", "..", "x\x00y"} {
		if _, err := safeRel(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	for _, good := range []string{"repo-main/apps/x/app.yml", "./a/b.yml", "a//b.png"} {
		if _, err := safeRel(good); err != nil {
			t.Errorf("%q rejected: %v", good, err)
		}
	}
}

func extractBytes(t *testing.T, b []byte) (string, error) {
	t.Helper()
	dir := t.TempDir()
	f, _ := os.CreateTemp(dir, "a")
	f.Write(b)
	defer f.Close()
	dest := filepath.Join(dir, "out")
	return dest, extractArchive(f, int64(len(b)), dest)
}

func TestExtractRejectsTraversalAndSkipsLinks(t *testing.T) {
	if _, err := extractBytes(t, zipOf(t, entry{name: "ok/app.yml", body: "x"}, entry{name: "../../evil.yml", body: "x"})); !errors.Is(err, ErrUnsafePath) {
		t.Errorf("zip traversal: %v", err)
	}
	if _, err := extractBytes(t, tgzOf(t, entry{name: "/etc/cron.d/x.yml", body: "x"})); !errors.Is(err, ErrUnsafePath) {
		t.Errorf("tar absolute path: %v", err)
	}
	dest, err := extractBytes(t, zipOf(t,
		entry{name: "r/apps/a/app.yml", body: "x"},
		entry{name: "r/apps/a/compose.yml", body: "/etc/shadow", symlink: true},
		entry{name: "r/apps/a/run.sh", body: "rm -rf /"},
	))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(dest, "r/apps/a/compose.yml")); err == nil {
		t.Error("symlink was materialized")
	}
	if _, err := os.Stat(filepath.Join(dest, "r/apps/a/run.sh")); err == nil {
		t.Error("unneeded file extracted")
	}
	dest, err = extractBytes(t, tgzOf(t, entry{name: "r/apps/a/app.yml", body: "x"}, entry{name: "r/apps/a/icon.svg", body: "/etc/passwd", symlink: true}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(dest, "r/apps/a/icon.svg")); err == nil {
		t.Error("tar symlink was materialized")
	}
	if _, err := extractBytes(t, []byte("<html>not an archive</html>")); err == nil {
		t.Error("non-archive accepted")
	}
}

func TestCheckForeignCompose(t *testing.T) {
	bad := map[string]string{
		"socket":     "services: {a: {image: x, volumes: [\"/var/run/docker.sock:/s\"]}}",
		"privileged": "services: {a: {image: x, privileged: true}}",
		"pid":        "services: {a: {image: x, pid: host}}",
		"cap":        "services: {a: {image: x, cap_add: [SYS_ADMIN]}}",
		"seccomp":    "services: {a: {image: x, security_opt: [\"seccomp:unconfined\"]}}",
		"build":      "services: {a: {build: .}}",
		"hostpath":   "services: {a: {image: x, volumes: [\"/:/host\"]}}",
		"longbind":   "services: {a: {image: x, volumes: [{type: bind, source: /root, target: /r}]}}",
		"relative":   "services: {a: {image: x, volumes: [\"../../:/x\"]}}",
		"escape":     "services: {a: {image: x, volumes: [\"${APP_DATA_DIR}/../../etc:/x\"]}}",
		"include":    "include: [/etc/x.yml]\nservices: {a: {image: x}}",
		"secrets":    "services: {a: {image: x}}\nsecrets: {s: {file: /etc/shadow}}",
		"envfile":    "services: {a: {image: x, env_file: /etc/environment}}",
		"noimage":    "services: {a: {environment: {A: b}}}",
	}
	for name, c := range bad {
		if err := checkForeignCompose([]byte(c)); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	good := []string{
		nativeCompose,
		"services: {a: {image: x, network_mode: host, cap_add: [NET_ADMIN], volumes: [\"cache:/c\", \"/etc/localtime:/etc/localtime:ro\"]}}\nvolumes: {cache: {}}",
	}
	for _, c := range good {
		if err := checkForeignCompose([]byte(c)); err != nil {
			t.Errorf("rejected: %v\n%s", err, c)
		}
	}
}

func TestAddSourceImportsBothFormats(t *testing.T) {
	var srvURL string
	archive := func() []byte {
		return zipOf(t,
			entry{name: "store-main/Apps/UrlIcon/docker-compose.yml", body: strings.Replace(urlIconCompose, "ICONURL", srvURL+"/icon.png", 1)},
			entry{name: "store-main/apps/demo-app/app.yml", body: nativeApp},
			entry{name: "store-main/apps/demo-app/compose.yml", body: nativeCompose},
			entry{name: "store-main/apps/demo-app/icon.svg", body: "<svg xmlns='http://www.w3.org/2000/svg'/>"},
			entry{name: "store-main/apps/demo-app/README.md", body: "ignored"},
			entry{name: "store-main/apps/jellyfin/app.yml", body: clashApp},
			entry{name: "store-main/apps/jellyfin/compose.yml", body: nativeCompose},
			entry{name: "store-main/Apps/Whoami/docker-compose.yml", body: casaCompose},
			entry{name: "store-main/Apps/Whoami/icon.png", body: "\x89PNG fake"},
			entry{name: "store-main/Apps/Whoami/screenshot-1.png", body: "\x89PNG fake"},
			entry{name: "store-main/Apps/Evil/docker-compose.yml", body: evilCompose},
		)
	}
	srv := serve(archive)
	defer srv.Close()
	srvURL = srv.URL
	s, m := newSources(t, srv)

	src, err := s.Add(context.Background(), srv.URL+"/store.zip")
	if err != nil {
		t.Fatal(err)
	}
	if src.Format != "mixed" || src.Apps != 3 || src.Skipped != 2 {
		t.Errorf("source summary %+v", src)
	}
	cat := m.Cat()
	demo, ok := cat.Apps["demo-app"]
	if !ok || !demo.Unverified || demo.SourceID != src.ID || demo.SourceName == "" {
		t.Fatalf("demo-app not imported as unverified: %+v", demo)
	}
	if cat.Apps["jellyfin"].Name != "Jellyfin" || cat.Apps["jellyfin"].Unverified {
		t.Error("foreign source replaced a built-in app")
	}
	who, ok := cat.Apps["whoami"]
	if !ok {
		t.Fatalf("CasaOS app not converted; errors: %v", cat.Errors)
	}
	if who.Name != "Wer bin ich" || who.Port != 8099 || who.Category != "network" || who.Version != "v1.10.1" || who.Icon != "icon.png" || len(who.Screenshots) != 1 {
		t.Errorf("converted manifest: %+v", who)
	}
	if len(who.Env) != 2 || who.Env[0].Key != "PUID" {
		t.Errorf("PUID/PGID fields missing: %+v", who.Env)
	}
	compose, _ := os.ReadFile(filepath.Join(who.Dir(), "compose.yml"))
	if strings.Contains(string(compose), "/DATA") || strings.Contains(string(compose), "$AppID") || !strings.Contains(string(compose), "${APP_DATA_DIR}/config") || !strings.Contains(string(compose), "${APP_DATA_DIR}:${APP_DATA_DIR}") {
		t.Errorf("CasaOS paths not rewritten:\n%s", compose)
	}
	if _, err := os.Stat(filepath.Join(demo.Dir(), "README.md")); err == nil {
		t.Error("unreferenced files copied")
	}
	ui := cat.Apps["urlicon"]
	if ui == nil || ui.Icon != "icon.png" {
		t.Errorf("icon from URL not fetched: %+v", ui)
	} else if b, _ := os.ReadFile(filepath.Join(ui.Dir(), "icon.png")); !bytes.HasPrefix(b, []byte("\x89PNG")) {
		t.Error("fetched icon is not a re-encoded PNG")
	}
	if _, err := os.Stat(filepath.Join(ui.Dir(), iconURLFile)); err == nil {
		t.Error("icon URL marker left behind")
	}
	var evilErr string
	for k, v := range cat.Errors {
		if strings.HasSuffix(k, "/Evil") {
			evilErr = v
		}
	}
	if !strings.Contains(evilErr, "Docker-Socket") {
		t.Errorf("docker.sock app not reported: %v", cat.Errors)
	}

	// survives a restart: a fresh Sources on the same data rebuilds the catalog
	s2 := &Sources{Manager: m, Store: s.Store, Dir: s.Dir}
	m.SetCatalog(nil)
	s2.Init(&Catalog{Apps: map[string]*Manifest{}, Errors: map[string]string{}})
	if _, ok := m.Cat().Apps["whoami"]; !ok {
		t.Error("imported apps lost after restart")
	}

	if _, err := s.Add(context.Background(), srv.URL+"/store.zip"); err == nil {
		t.Error("duplicate source accepted")
	}

	// installed apps block removal
	m.DB.Exec(`INSERT INTO apps(id,version,installed_at) VALUES('whoami','v1',1)`)
	if err := s.Remove(src.ID); err == nil {
		t.Error("source with installed app removed")
	}
	m.DB.Exec(`DELETE FROM apps`)
	if err := s.Remove(src.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok := m.Cat().Apps["demo-app"]; ok {
		t.Error("apps of removed source still listed")
	}
	if _, err := os.Stat(filepath.Join(s.Dir, src.ID)); err == nil {
		t.Error("source folder not deleted")
	}
}

func TestAddSourceLimitsAndErrors(t *testing.T) {
	good := tgzOf(t,
		entry{name: "x/apps/demo-app/app.yml", body: nativeApp},
		entry{name: "x/apps/demo-app/compose.yml", body: nativeCompose},
	)
	payload := good
	srv := serve(func() []byte { return payload })
	defer srv.Close()
	s, m := newSources(t, srv)
	ctx := context.Background()

	if _, err := s.Add(ctx, strings.Replace(srv.URL, "https://", "http://", 1)+"/a.zip"); err == nil {
		t.Error("http accepted")
	}
	if _, err := s.Add(ctx, srv.URL+"/redirect-http.zip"); err == nil {
		t.Error("redirect to http followed")
	}
	if _, err := s.Add(ctx, srv.URL+"/missing.zip"); err == nil {
		t.Error("404 accepted")
	}
	oldTimeout := fetchTimeout
	fetchTimeout = 300 * time.Millisecond
	if _, err := s.Add(ctx, srv.URL+"/slow.zip"); err == nil || !strings.Contains(err.Error(), "Zeit") {
		t.Errorf("timeout: %v", err)
	}
	fetchTimeout = oldTimeout

	oldMax := maxArchiveBytes
	maxArchiveBytes = int64(len(good) - 1)
	if _, err := s.Add(ctx, srv.URL+"/big.tar.gz"); !errors.Is(err, ErrTooBig) {
		t.Errorf("size limit: %v", err)
	}
	maxArchiveBytes = oldMax

	payload = zipOf(t, entry{name: "README.md", body: "nothing here"})
	if _, err := s.Add(ctx, srv.URL+"/empty.zip"); err == nil {
		t.Error("archive without apps accepted")
	}
	if len(s.List()) != 0 {
		t.Errorf("failed imports left sources behind: %+v", s.List())
	}

	// tar.gz works, and a failed refresh keeps the previous import
	payload = good
	src, err := s.Add(ctx, srv.URL+"/good.tar.gz")
	if err != nil || src.Format != "aspectra" || src.Apps != 1 {
		t.Fatalf("tar.gz import: %+v %v", src, err)
	}
	payload = []byte("broken")
	if _, err := s.Refresh(ctx, src.ID); err == nil {
		t.Error("broken refresh succeeded")
	}
	if _, ok := m.Cat().Apps["demo-app"]; !ok {
		t.Error("failed refresh removed the previous apps")
	}
	if l := s.List(); len(l) != 1 || l[0].Error == "" {
		t.Errorf("refresh error not recorded: %+v", l)
	}
}

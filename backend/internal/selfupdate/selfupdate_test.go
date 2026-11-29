package selfupdate

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aspectra.local/aspectrad/internal/store"
)

func TestVerify(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	pubB := base64.StdEncoding.EncodeToString(pub)
	sum := strings.Repeat("ab", 32)
	sig := base64.StdEncoding.EncodeToString(ed25519.Sign(priv, SignMessage(sum)))
	if err := Verify(pubB, sum, sig); err != nil {
		t.Fatalf("valid signature rejected: %v", err)
	}
	if Verify(pubB, strings.Repeat("cd", 32), sig) == nil {
		t.Fatal("signature for other content accepted")
	}
	other, _, _ := ed25519.GenerateKey(rand.Reader)
	if Verify(base64.StdEncoding.EncodeToString(other), sum, sig) == nil {
		t.Fatal("signature from other key accepted")
	}
	if Verify("", sum, sig) == nil {
		t.Fatal("empty public key accepted")
	}
	// a raw signature over the bare hash (no domain prefix) must not verify
	raw := base64.StdEncoding.EncodeToString(ed25519.Sign(priv, []byte(sum)))
	if Verify(pubB, sum, raw) == nil {
		t.Fatal("signature without domain prefix accepted")
	}
}

func tgz(t *testing.T, entries map[string]string, extra ...*tar.Header) string {
	var b bytes.Buffer
	gz := gzip.NewWriter(&b)
	tw := tar.NewWriter(gz)
	for n, c := range entries {
		tw.WriteHeader(&tar.Header{Name: n, Mode: 0o755, Size: int64(len(c)), Typeflag: tar.TypeReg})
		tw.Write([]byte(c))
	}
	for _, h := range extra {
		tw.WriteHeader(h)
	}
	tw.Close()
	gz.Close()
	p := filepath.Join(t.TempDir(), "pkg.tar.gz")
	os.WriteFile(p, b.Bytes(), 0o600)
	return p
}

func TestExtract(t *testing.T) {
	stage := t.TempDir()
	if err := Extract(tgz(t, map[string]string{"VERSION": "1.2.3\n", "catalog/apps/x/app.yml": "id: x"}), stage); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(stage, "VERSION")); string(b) != "1.2.3\n" {
		t.Fatalf("VERSION = %q", b)
	}
	for name, pkg := range map[string]string{
		"traversal": tgz(t, map[string]string{"../../etc/evil": "x"}),
		"absolute":  tgz(t, map[string]string{"/etc/evil": "x"}),
		"symlink":   tgz(t, nil, &tar.Header{Name: "aspectrad", Typeflag: tar.TypeSymlink, Linkname: "/bin/sh"}),
	} {
		if err := Extract(pkg, t.TempDir()); err == nil {
			t.Errorf("%s: malicious package accepted", name)
		}
	}
}

func newService(t *testing.T, api string) *Service {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return &Service{Store: st, Version: "0.1.0", Managed: true, DataDir: t.TempDir(), APIBase: api, HTTP: http.DefaultClient}
}

func TestLatest(t *testing.T) {
	asset := AssetName()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/acme/os/releases" {
			http.NotFound(w, r)
			return
		}
		rel := func(tag string, pre, draft bool, assets ...string) string {
			as := []string{}
			for _, a := range assets {
				as = append(as, fmt.Sprintf(`{"name":%q,"url":"https://x/%s","size":10}`, a, a))
			}
			return fmt.Sprintf(`{"tag_name":%q,"prerelease":%v,"draft":%v,"assets":[%s]}`, tag, pre, draft, strings.Join(as, ","))
		}
		fmt.Fprintf(w, "[%s,%s,%s,%s,%s]",
			rel("v0.4.0", false, true, asset, asset+".sig"),  // draft
			rel("v0.3.0", true, false, asset, asset+".sig"),  // prerelease
			rel("v0.2.5", false, false, asset),               // unsigned
			rel("v0.2.0", false, false, asset, asset+".sig"), // ✓ stable
			rel("v0.1.0", false, false, asset, asset+".sig"))
	}))
	defer srv.Close()
	s := newService(t, srv.URL)
	if _, err := s.Latest(context.Background()); err == nil {
		t.Fatal("expected error without repository")
	}
	s.SaveConfig(Config{Repo: "acme/os", Channel: "stable"})
	r, err := s.Latest(context.Background())
	if err != nil || r == nil || r.Version != "0.2.0" {
		t.Fatalf("stable: got %+v, %v", r, err)
	}
	s.SaveConfig(Config{Repo: "acme/os", Channel: "beta"})
	if r, _ := s.Latest(context.Background()); r == nil || r.Version != "0.3.0" {
		t.Fatalf("beta: got %+v", r)
	}
	st := s.Check(context.Background())
	if !st.Update || st.CanInstall { // no public key built into the test binary
		t.Fatalf("status: %+v", st)
	}
	if (Config{Repo: "../evil", Channel: "stable"}).Validate() == nil {
		t.Fatal("invalid repo accepted")
	}
}

func swapFixture(t *testing.T) *Swap {
	root, stage := t.TempDir(), t.TempDir()
	os.MkdirAll(filepath.Join(root, "bin"), 0o755)
	os.WriteFile(filepath.Join(root, "bin", "aspectrad"), []byte("old"), 0o755)
	os.MkdirAll(filepath.Join(root, "catalog", "apps"), 0o755)
	os.WriteFile(filepath.Join(root, "catalog", "v"), []byte("old"), 0o644)
	os.WriteFile(filepath.Join(stage, "aspectrad"), []byte("new"), 0o755)
	os.MkdirAll(filepath.Join(stage, "catalog", "apps"), 0o755)
	os.WriteFile(filepath.Join(stage, "catalog", "v"), []byte("new"), 0o644)
	w := &Swap{Root: root, Stage: stage, From: "0.1.0", To: "0.2.0", Wait: 3 * time.Second, Restart: func() error { return nil }}
	// the "running" version is whatever binary is installed
	w.Health = func() (string, error) {
		b, _ := os.ReadFile(filepath.Join(root, "bin", "aspectrad"))
		return map[string]string{"old": "0.1.0", "new": "0.2.0"}[string(b)], nil
	}
	return w
}

func installed(w *Swap) (string, string) {
	b, _ := os.ReadFile(filepath.Join(w.Root, "bin", "aspectrad"))
	c, _ := os.ReadFile(filepath.Join(w.Root, "catalog", "v"))
	return string(b), string(c)
}

func TestSwapSuccess(t *testing.T) {
	w := swapFixture(t)
	if r := w.Run(); r.Status != "succeeded" {
		t.Fatalf("%+v", r)
	}
	if b, c := installed(w); b != "new" || c != "new" {
		t.Fatalf("installed %s/%s", b, c)
	}
}

func TestSwapRollback(t *testing.T) {
	w := swapFixture(t)
	healthy := w.Health
	w.Health = func() (string, error) { // new version never comes up
		v, _ := healthy()
		if v == "0.2.0" {
			return "", errors.New("connection refused")
		}
		return v, nil
	}
	r := w.Run()
	if r.Status != "rolled_back" || r.Recovery == "" {
		t.Fatalf("%+v", r)
	}
	if b, c := installed(w); b != "old" || c != "old" {
		t.Fatalf("after rollback installed %s/%s", b, c)
	}
}

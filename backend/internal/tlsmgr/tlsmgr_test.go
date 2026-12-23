package tlsmgr

import (
	"crypto/tls"
	"crypto/x509"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"aspectra.local/aspectrad/internal/store"
)

func newManager(t *testing.T) *Manager {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.DB.Close() })
	return &Manager{Store: st, Dir: filepath.Join(dir, "tls"), HTTPSPort: 443, Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Hosts: func() []string {
			return []string{"aspectra", "aspectra.local", "localhost", "127.0.0.1", "192.168.1.50"}
		}}
}

func TestLocalCAIsTrustedByBrowsersThatInstallIt(t *testing.T) {
	m := newManager(t)
	if _, err := m.GetCertificate(&tls.ClientHelloInfo{}); err == nil {
		t.Error("certificate while HTTPS is off")
	}
	st, err := m.Configure(Config{Mode: "local", Redirect: true})
	if err != nil {
		t.Fatal(err)
	}
	if st.Cert == nil || !strings.Contains(st.Cert.Issuer, "CA") || len(st.Cert.Names) != 5 {
		t.Fatalf("status %+v", st.Cert)
	}
	caPEM, err := m.CAPEM()
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(caPEM)

	// like aspectrad: a plain listener with only GetCertificate (httptest would add its own certificate)
	ln, err := tls.Listen("tcp", "127.0.0.1:0", m.TLSConfig())
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "ok") }), ErrorLog: nil}
	go srv.Serve(ln)
	defer srv.Close()
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	for _, host := range []string{"localhost", "127.0.0.1"} {
		c := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool}}}
		resp, err := c.Get("https://" + net.JoinHostPort(host, port) + "/")
		if err != nil {
			t.Fatalf("%s: %v", host, err)
		}
		resp.Body.Close()
	}
	// a browser without the CA does not trust it
	if _, err := (&http.Client{}).Get("https://localhost:" + port + "/"); err == nil {
		t.Error("trusted without the CA")
	}
	// keys stay private
	if fi, _ := os.Stat(filepath.Join(m.Dir, "ca-key.pem")); fi.Mode().Perm() != 0o600 {
		t.Errorf("ca key mode %v", fi.Mode())
	}

	// same CA and certificate after a restart; new address → new certificate under the same CA
	m2 := &Manager{Store: m.Store, Dir: m.Dir, HTTPSPort: 443, Log: m.Log, Hosts: m.Hosts}
	m2.Init()
	ca2, _ := m2.CAPEM()
	if string(ca2) != string(caPEM) {
		t.Error("CA changed on restart")
	}
	m2.Hosts = func() []string { return []string{"aspectra", "10.0.0.9"} }
	m2.Configure(Config{Mode: "local"})
	if names := m2.Status().Cert.Names; !strings.Contains(strings.Join(names, ","), "10.0.0.9") {
		t.Errorf("not re-issued for the new address: %v", names)
	}
}

func TestRedirectAndChallengeExceptions(t *testing.T) {
	m := newManager(t)
	m.HTTPSPort = 8443
	h := m.HTTPHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "app") }))
	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "http://aspectra.local"+path, nil))
		return w
	}
	if w := get("/"); w.Code != 200 {
		t.Errorf("redirect while off: %d", w.Code)
	}
	m.Configure(Config{Mode: "local", Redirect: true})
	if w := get("/apps?x=1"); w.Code != 200 {
		t.Errorf("redirect before the listener runs: %d", w.Code)
	}
	m.SetListening(true)
	if w := get("/apps?x=1"); w.Code != 308 || w.Header().Get("Location") != "https://aspectra.local:8443/apps?x=1" {
		t.Errorf("redirect: %d %s", w.Code, w.Header().Get("Location"))
	}
	if w := get("/api/tls/ca.crt"); w.Code != 200 {
		t.Errorf("CA download redirected: %d", w.Code)
	}
}

func TestConfigureAndUploadChecks(t *testing.T) {
	m := newManager(t)
	for _, c := range []Config{{Mode: "acme", Domain: "aspectra.local"}, {Mode: "acme", Domain: "not a domain"}, {Mode: "acme", Domain: "home.example.de", Email: "x"}, {Mode: "magic"}} {
		if _, err := m.Configure(c); err == nil {
			t.Errorf("accepted %+v", c)
		}
	}
	if _, err := m.Configure(Config{Mode: "custom"}); err == nil {
		t.Error("custom without upload")
	}
	if _, err := m.SetCustom("nonsense", "nonsense"); err == nil {
		t.Error("accepted garbage")
	}
	// a pair made by the local CA serves as an upload
	m.Configure(Config{Mode: "local"})
	certPEM, _ := os.ReadFile(filepath.Join(m.Dir, "local.pem"))
	keyPEM, _ := os.ReadFile(filepath.Join(m.Dir, "local-key.pem"))
	otherKey, _ := os.ReadFile(filepath.Join(m.Dir, "ca-key.pem"))
	if _, err := m.SetCustom(string(certPEM), string(otherKey)); err == nil {
		t.Error("accepted a key that does not match")
	}
	if ci, err := m.SetCustom(string(certPEM), string(keyPEM)); err != nil || ci.Subject != "aspectra" {
		t.Fatalf("upload: %v %+v", err, ci)
	}
	if st, err := m.Configure(Config{Mode: "custom"}); err != nil || st.Cert == nil {
		t.Errorf("custom: %v", err)
	}
	if _, err := m.Configure(Config{Mode: "local", Names: []string{"bad name!"}}); err == nil {
		t.Error("accepted an invalid extra name")
	}
	st, err := m.Configure(Config{Mode: "local", Names: []string{"Aspectra.Fritz.Box", "aspectra.fritz.box", " nas.lan "}})
	if err != nil || len(st.Names) != 2 || !strings.Contains(strings.Join(st.Cert.Names, ","), "aspectra.fritz.box") || !strings.Contains(strings.Join(st.Cert.Names, ","), "nas.lan") {
		t.Errorf("extra names: %v %+v", err, st)
	}
	if st, _ := m.Configure(Config{Mode: "off", Redirect: true}); st.Redirect {
		t.Error("redirect kept while off")
	}
}

func TestAppCert(t *testing.T) {
	m := newManager(t)
	c, k, err := m.AppCert() // HTTPS of aspectraOS is off: the local certificate
	if err != nil {
		t.Fatal(err)
	}
	pair, err := tls.X509KeyPair(c, k)
	if err != nil || len(pair.Certificate) != 2 {
		t.Fatal(err, len(pair.Certificate))
	}
	if again, _, _ := m.AppCert(); string(again) != string(c) {
		t.Error("a new certificate at every call restarts the apps for nothing")
	}
	if dir := os.Getenv("AOS_CERT_OUT"); dir != "" { // to try it with a real app
		os.WriteFile(filepath.Join(dir, "cert.pem"), c, 0o644)
		os.WriteFile(filepath.Join(dir, "key.pem"), k, 0o644)
	}
}

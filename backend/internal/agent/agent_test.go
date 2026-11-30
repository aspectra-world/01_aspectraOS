package agent

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAllowed(t *testing.T) {
	ok := []struct{ m, p, q string }{
		{"GET", "/v1.44/containers/json", "all=1"},
		{"GET", "/containers/abc123/json", ""},
		{"GET", "/v1.44/containers/web-1/logs", "follow=1&stdout=1&tail=300"},
		{"POST", "/v1.44/containers/abc/restart", ""},
		{"POST", "/v1.44/containers/abc/stop", "t=10"},
		{"GET", "/v1.44/version", ""},
	}
	for _, c := range ok {
		q, _ := url.ParseQuery(c.q)
		if !Allowed(c.m, c.p, q) {
			t.Errorf("%s %s?%s should be allowed", c.m, c.p, c.q)
		}
	}
	deny := []struct{ m, p, q string }{
		{"POST", "/v1.44/containers/abc/exec", ""},
		{"POST", "/v1.44/containers/create", ""},
		{"DELETE", "/v1.44/containers/abc", ""},
		{"POST", "/v1.44/images/create", "fromImage=evil"},
		{"POST", "/v1.44/build", ""},
		{"GET", "/v1.44/containers/abc/archive", "path=/etc/shadow"},
		{"GET", "/v1.44/containers/abc/export", ""},
		{"POST", "/v1.44/containers/abc/start", "detachKeys=x"},
		{"GET", "/v1.44/containers/../../json", ""},
		{"POST", "/swarm/init", ""},
		{"GET", "/v1.44/secrets", ""},
		{"GET", "/v1.44/containers/abc/attach/ws", ""},
	}
	for _, c := range deny {
		q, _ := url.ParseQuery(c.q)
		if Allowed(c.m, c.p, q) {
			t.Errorf("%s %s?%s must be denied", c.m, c.p, c.q)
		}
	}
}

func TestKeyRoundtrip(t *testing.T) {
	id, err := LoadIdentity(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	tok, fp, err := DecodeKey(EncodeKey(id.Token, id.Fingerprint))
	if err != nil || tok != id.Token || fp != id.Fingerprint {
		t.Fatalf("roundtrip: %v", err)
	}
	for _, bad := range []string{"", "aak1_", "aak1_!!!", "xyz", EncodeKey("short", id.Fingerprint)} {
		if _, _, err := DecodeKey(bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

// fake engine on a unix socket: records what reaches it
func fakeEngine(t *testing.T) (string, *[]string) {
	sock := filepath.Join(t.TempDir(), "d.sock")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	seen := &[]string{}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*seen = append(*seen, r.Method+" "+r.URL.Path+" auth="+r.Header.Get("Authorization"))
		io.WriteString(w, `[]`)
	})}
	go srv.Serve(l)
	t.Cleanup(func() { srv.Close() })
	return sock, seen
}

func TestServer(t *testing.T) {
	sock, seen := fakeEngine(t)
	s := &Server{Socket: sock, Token: func() string { return "secret" }, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()
	do := func(method, path, tok string) int {
		req, _ := http.NewRequestWithContext(context.Background(), method, ts.URL+path, strings.NewReader(`{"evil":1}`))
		if tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	if c := do("GET", "/v1.44/containers/json", ""); c != 401 {
		t.Fatalf("no token: %d", c)
	}
	if c := do("GET", "/v1.44/containers/json", "wrong"); c != 401 {
		t.Fatalf("wrong token: %d", c)
	}
	if c := do("POST", "/v1.44/containers/create", "secret"); c != 403 {
		t.Fatalf("create: %d", c)
	}
	if c := do("GET", "/v1.44/containers/json", "secret"); c != 200 {
		t.Fatalf("list: %d", c)
	}
	if c := do("POST", "/v1.44/containers/abc/restart", "secret"); c != 200 {
		t.Fatalf("restart: %d", c)
	}
	if len(*seen) != 2 {
		t.Fatalf("engine saw %v", *seen)
	}
	for _, l := range *seen {
		if !strings.HasSuffix(l, "auth=") {
			t.Fatalf("token leaked to engine: %s", l)
		}
	}
	// brute force lockout
	for range maxFails {
		do("GET", "/v1.44/version", "nope")
	}
	if c := do("GET", "/v1.44/version", "secret"); c != 429 {
		t.Fatalf("after %d failures: %d", maxFails, c)
	}
}

func TestIdentityPersists(t *testing.T) {
	d := t.TempDir()
	a, _ := LoadIdentity(d)
	b, _ := LoadIdentity(d)
	if a.Token != b.Token || a.Fingerprint != b.Fingerprint {
		t.Fatal("identity changed between starts")
	}
	if st, _ := os.Stat(filepath.Join(d, "key.pem")); st.Mode().Perm() != 0o600 {
		t.Fatalf("key.pem mode %v", st.Mode())
	}
	RotateToken(d)
	c, _ := LoadIdentity(d)
	if c.Token == a.Token || c.Fingerprint != a.Fingerprint {
		t.Fatal("rotate should change only the token")
	}
}

func TestStatsEndpoint(t *testing.T) {
	sock, seen := fakeEngine(t)
	s := &Server{Socket: sock, Token: func() string { return "secret" }, Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Stats: func() HostStats {
			st := HostStats{Network: false, Cores: 4}
			st.CPU, st.MemTotal, st.MemUsed = 12.5, 8<<30, 3<<30
			return st
		}}
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()
	get := func(tok string) (int, string) {
		req, _ := http.NewRequest("GET", ts.URL+"/aspectra/v1/stats", nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}
	if c, _ := get("wrong"); c != 401 {
		t.Errorf("stats without token: %d", c)
	}
	c, body := get("secret")
	if c != 200 || !strings.Contains(body, `"cpu":12.5`) || !strings.Contains(body, `"cores":4`) || !strings.Contains(body, `"network":false`) {
		t.Errorf("stats: %d %s", c, body)
	}
	if len(*seen) != 0 {
		t.Errorf("stats went to the engine: %v", *seen)
	}
	req, _ := http.NewRequest("GET", ts.URL+"/aspectra/v1/info", nil)
	req.Header.Set("Authorization", "Bearer secret")
	resp, _ := http.DefaultClient.Do(req)
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(b), `"stats"`) {
		t.Errorf("info does not announce stats: %s", b)
	}
}

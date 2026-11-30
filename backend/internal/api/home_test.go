package api

import (
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"aspectra.local/aspectrad/internal/home"
	"aspectra.local/aspectrad/internal/home/hafake"
)

const haToken = "api-test-token-0123456789abcdef"

func TestHomeAPIRolesAuditAndToken(t *testing.T) {
	ha := hafake.New(haToken)
	ha.Demo()
	hts := httptest.NewServer(ha)
	defer hts.Close()

	c, s := testServer(t)
	s.Home = home.New(home.Options{Store: s.Store})
	defer s.Home.Stop()
	// Handler() was built before Home was set: start a server with the routes
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()
	c.base = ts.URL

	if code, body := c.json("PUT", "/api/home/config", map[string]string{"url": hts.URL, "token": "wrong-token-0123456789"}); code != 502 || !strings.Contains(body["error"].(string), "Token") {
		t.Errorf("wrong token: %d %v", code, body)
	}
	if code, body := c.json("PUT", "/api/home/config", map[string]string{"url": hts.URL, "token": haToken}); code != 200 || body["configured"] != true {
		t.Fatalf("configure: %d %v", code, body)
	}
	deadline := time.Now().Add(5 * time.Second)
	for !s.Home.Status().Connected {
		if time.Now().After(deadline) {
			t.Fatal("not connected")
		}
		time.Sleep(10 * time.Millisecond)
	}
	_, st := c.do("GET", "/api/home/status", "", nil)
	if st["connected"] != true {
		t.Errorf("status %v", st)
	}

	code, o := c.do("GET", "/api/home/devices", "", nil)
	if code != 200 || len(o["devices"].([]any)) < 10 {
		t.Fatalf("devices: %d", code)
	}
	if code, _ := c.json("PUT", "/api/home/devices", map[string]any{"ids": []string{"a1b2c3d4e5f60718293a4b5c6d7e8f01", "a1b2c3d4e5f60718293a4b5c6d7e8f0b"}, "status": "added"}); code != 200 {
		t.Fatalf("add: %d", code)
	}
	if code, _ := c.json("PUT", "/api/home/devices", map[string]any{"ids": []string{"x/../y"}, "status": "added"}); code != 400 {
		t.Errorf("bad id: %d", code)
	}
	if code, body := c.json("POST", "/api/home/entities/light.stehlampe/call", map[string]any{"service": "turn_off"}); code != 200 {
		t.Errorf("call: %d %v", code, body)
	}
	if code, _ := c.json("POST", "/api/home/entities/light.stehlampe/call", map[string]any{"service": "turn_on", "data": map[string]any{"brightness_pct": 500}}); code != 400 {
		t.Errorf("invalid brightness: %d", code)
	}
	if code, _ := c.json("POST", "/api/home/entities/switch.fernseher/call", map[string]any{"service": "turn_on"}); code != 404 {
		t.Errorf("not added: %d", code)
	}
	req, _ := http.NewRequest("GET", ts.URL+"/api/home/camera/camera.gartenkamera/snapshot", nil)
	res, err := c.c.Do(req)
	if err != nil || res.StatusCode != 200 || res.Header.Get("Content-Type") != "image/jpeg" {
		t.Errorf("snapshot: %v %v", err, res)
	}
	res.Body.Close()

	// the audit log has the commands, nothing has the token
	entries, _ := s.Audit.List(50)
	found := false
	for _, e := range entries {
		if strings.Contains(e.Detail+e.Target, haToken) {
			t.Error("token in the audit log")
		}
		if e.Action == "home.control" && e.Target == "light.stehlampe" && e.Result == "ok" && e.Detail == "Stehlampe: turn_off" {
			found = true
		}
	}
	if !found {
		t.Errorf("command not audited: %+v", entries)
	}
	for _, p := range []string{"/api/home/status", "/api/home/devices"} {
		req, _ := http.NewRequest("GET", ts.URL+p, nil)
		res, _ := c.c.Do(req)
		b := make([]byte, 1<<20)
		n, _ := res.Body.Read(b)
		res.Body.Close()
		if strings.Contains(string(b[:n]), haToken) || strings.Contains(string(b[:n]), "secret-camera-token") {
			t.Errorf("%s leaks a token", p)
		}
	}

	// a regular user sees the added devices but cannot control or reconfigure
	if code, _ := c.json("POST", "/api/users", map[string]string{"username": "mia", "displayName": "Mia", "password": "another-long-password", "role": "user"}); code != 200 {
		t.Fatalf("create user: %d", code)
	}
	jar, _ := cookiejar.New(nil)
	u := &client{t: t, base: ts.URL, c: &http.Client{Jar: jar}}
	if code, _ := u.json("POST", "/api/auth/login", map[string]string{"username": "mia", "password": "another-long-password"}); code != 200 {
		t.Fatalf("login: %d", code)
	}
	if code, o := u.do("GET", "/api/home/devices", "", nil); code != 200 || len(o["devices"].([]any)) != 2 {
		t.Errorf("user devices: %d %v", code, len(o["devices"].([]any)))
	}
	for _, r := range []struct{ m, p string }{
		{"POST", "/api/home/entities/light.stehlampe/call"}, {"PUT", "/api/home/devices"}, {"PUT", "/api/home/config"}, {"DELETE", "/api/home/config"},
	} {
		if code, _ := u.json(r.m, r.p, map[string]any{"service": "turn_on"}); code != 403 {
			t.Errorf("user %s %s: %d", r.m, r.p, code)
		}
	}
	if code, _ := u.json("PUT", "/api/home/pins", []string{"a1b2c3d4e5f60718293a4b5c6d7e8f01"}); code != 200 {
		t.Errorf("user pins: %d", code)
	}
	if len(ha.Calls()) != 1 {
		t.Errorf("Home Assistant got %d calls, want 1", len(ha.Calls()))
	}
}

package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLocalOnlyAccess(t *testing.T) {
	c, s := testServer(t) // test client comes from 127.0.0.1
	h := s.Handler()
	visit := func(remote, path string) int {
		r := httptest.NewRequest("GET", path, nil)
		r.RemoteAddr = remote
		r.Header.Set("X-Forwarded-For", "192.168.1.5") // must not help
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	if code := visit("203.0.113.9:4000", "/api/health"); code != 200 {
		t.Fatalf("off: %d", code)
	}
	if code, body := c.json("PUT", "/api/remote", map[string]any{"localOnly": true, "extraNets": []string{"198.51.100.0/24"}}); code != 200 || body["localOnly"] != true {
		t.Fatalf("enable: %d %v", code, body)
	}
	for remote, want := range map[string]int{
		"203.0.113.9:4000":  403, // internet
		"192.168.178.20:1":  200, // home network
		"10.6.0.3:1":        200, // WireGuard on the router
		"100.101.1.2:1":     200, // Tailscale / CGNAT
		"[fd00::5]:1":       200, // IPv6 ULA
		"198.51.100.77:1":   200, // extra network
		"[2001:db8::1]:443": 403,
	} {
		if code := visit(remote, "/api/health"); code != want {
			t.Errorf("%s: %d, want %d", remote, code, want)
		}
	}
	if code := visit("203.0.113.9:4000", "/.well-known/acme-challenge/x"); code == 403 {
		t.Error("ACME challenge blocked")
	}
	for name, nets := range map[string][]string{"syntax": {"10.0.0"}, "huge": {"0.0.0.0/0"}, "huge6": {"::/0"}} {
		if code, _ := c.json("PUT", "/api/remote", map[string]any{"localOnly": true, "extraNets": nets}); code != 400 {
			t.Errorf("%s accepted: %d", name, code)
		}
	}
	_, st := c.do("GET", "/api/remote", "", nil)
	if st["clientAllowed"] != true || st["origin"] != "dieser Server" {
		t.Errorf("status %v", st)
	}
	// QR code for an address
	req, _ := http.NewRequest("GET", c.base+"/api/remote/qr?u="+"https://192.168.1.50/", nil)
	res, err := c.c.Do(req)
	if err != nil || res.StatusCode != 200 || res.Header.Get("Content-Type") != "image/png" {
		t.Errorf("qr: %v %v", err, res)
	}
	res.Body.Close()
	if code, _ := c.do("GET", "/api/remote/qr?u=javascript:alert(1)", "", nil); code != 400 {
		t.Errorf("qr for a non-URL: %d", code)
	}
}

func TestLocalOnlyRefusesToLockOutTheAdmin(t *testing.T) {
	_, s := testServer(t)
	r := httptest.NewRequest("PUT", "/api/remote", strings.NewReader(`{"localOnly":true,"extraNets":[]}`))
	r.RemoteAddr = "203.0.113.9:4000"
	w := httptest.NewRecorder()
	if err := s.putRemote(w, r, nil); err == nil || !strings.Contains(err.Error(), "aussperren") {
		t.Errorf("lock-out not refused: %v", err)
	}
	if s.remoteConfig().LocalOnly {
		t.Error("switched on anyway")
	}
}

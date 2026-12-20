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

// Behind a reverse proxy or tunnel in the home network every request arrives from a private
// address. "Only home network and VPN" must then judge the visitor the proxy names.
func TestLocalOnlyBehindAProxy(t *testing.T) {
	c, s := testServer(t)
	h := s.Handler()
	if code, body := c.json("PUT", "/api/remote", map[string]any{"localOnly": true, "extraNets": []string{}}); code != 200 {
		t.Fatalf("enable: %d %v", code, body)
	}
	visit := func(headers map[string]string) int {
		r := httptest.NewRequest("GET", "/api/health", nil)
		r.RemoteAddr = "10.10.102.14:5000" // the proxy / cloudflared in the home network
		for k, v := range headers {
			r.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	for name, x := range map[string]struct {
		headers map[string]string
		want    int
	}{
		"direct from the home network":       {nil, 200},
		"cloudflare tunnel, internet":        {map[string]string{"Cf-Connecting-Ip": "203.0.113.9", "Cf-Ray": "8f00-FRA"}, 403},
		"cloudflare without visitor address": {map[string]string{"Cf-Ray": "8f00-FRA"}, 403},
		"proxy, internet":                    {map[string]string{"X-Forwarded-For": "203.0.113.9"}, 403},
		"forged private entry in front":      {map[string]string{"X-Forwarded-For": "192.168.1.5, 203.0.113.9"}, 403},
		"two proxies, internet visitor":      {map[string]string{"X-Forwarded-For": "203.0.113.9, 10.10.102.20"}, 403},
		"proxy, home network":                {map[string]string{"X-Forwarded-For": "192.168.1.7"}, 200},
		"proxy, unreadable":                  {map[string]string{"X-Forwarded-For": "unknown"}, 403},
		"x-real-ip, internet":                {map[string]string{"X-Real-Ip": "203.0.113.9"}, 403},
		"forwarded, internet":                {map[string]string{"Forwarded": "for=203.0.113.9;proto=https"}, 403},
		"forwarded, ipv6 home":               {map[string]string{"Forwarded": `for="[fd00::1]:4711"`}, 200},
		"via only":                           {map[string]string{"Via": "1.1 proxy"}, 403},
	} {
		if code := visit(x.headers); code != x.want {
			t.Errorf("%s: %d, want %d", name, code, x.want)
		}
	}

	r := httptest.NewRequest("GET", "/api/remote", nil)
	r.RemoteAddr = "10.10.102.14:5000"
	r.Header.Set("X-Forwarded-For", "192.168.1.7")
	w := httptest.NewRecorder()
	if err := s.remoteStatus(w, r, nil); err != nil || !strings.Contains(w.Body.String(), `"proxied":true`) || !strings.Contains(w.Body.String(), `"clientIP":"192.168.1.7"`) {
		t.Errorf("status behind a proxy: %v %s", err, w.Body.String())
	}

	// switching it on through a tunnel from the internet would lock the admin out
	off := httptest.NewRequest("PUT", "/api/remote", strings.NewReader(`{"localOnly":true,"extraNets":[]}`))
	off.RemoteAddr = "10.10.102.14:5000"
	off.Header.Set("Cf-Connecting-Ip", "203.0.113.9")
	if err := s.putRemote(httptest.NewRecorder(), off, nil); err == nil || !strings.Contains(err.Error(), "203.0.113.9") {
		t.Errorf("lock-out through a tunnel not refused: %v", err)
	}
}

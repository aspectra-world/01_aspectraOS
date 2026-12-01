package api

import (
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"aspectra.local/aspectrad/internal/auth"
	"aspectra.local/aspectrad/internal/home"
	"aspectra.local/aspectrad/internal/home/hafake"
	"aspectra.local/aspectrad/internal/lists"
)

func totpNow(secret string) string {
	key, _ := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(secret)
	m := hmac.New(sha1.New, key)
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(time.Now().Unix()/30))
	m.Write(msg[:])
	sum := m.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	return fmt.Sprintf("%06d", (binary.BigEndian.Uint32(sum[off:off+4])&0x7fffffff)%1_000_000)
}

func TestTwoFactorLoginAPI(t *testing.T) {
	c, _ := testServer(t)
	_, setup := c.json("POST", "/api/auth/totp/setup", nil)
	secret, _ := setup["secret"].(string)
	if secret == "" || !strings.HasPrefix(setup["qr"].(string), "data:image/png;base64,") {
		t.Fatalf("setup %v", setup)
	}
	code, en := c.json("POST", "/api/auth/totp/enable", map[string]string{"code": totpNow(secret)})
	if code != 200 || len(en["codes"].([]any)) != 10 {
		t.Fatalf("enable %d %v", code, en)
	}
	c.json("POST", "/api/auth/logout", nil)
	var body map[string]any
	code, body = c.json("POST", "/api/auth/login", map[string]string{"username": "robin", "password": "correct-horse-battery"})
	if code != 200 || body["need"] != "totp" {
		t.Fatalf("login %d %v", code, body)
	}
	if code, _ := c.do("GET", "/api/auth/me", "", nil); code != 401 {
		t.Error("signed in with the password alone")
	}
	if code, _ := c.json("POST", "/api/auth/totp", map[string]string{"token": body["token"].(string), "code": "000000"}); code != 401 {
		t.Errorf("wrong code: %d", code)
	}
	if code, _ := c.json("POST", "/api/auth/totp", map[string]string{"token": body["token"].(string), "code": en["codes"].([]any)[0].(string)}); code != 200 {
		t.Errorf("recovery code: %d", code)
	}
	if _, me := c.do("GET", "/api/auth/me", "", nil); me["username"] != "robin" {
		t.Error("not signed in after the second step")
	}
}

func TestGuestLinkOnlyReachesItsDevices(t *testing.T) {
	ha := hafake.New(haToken)
	ha.Demo()
	hts := httptest.NewServer(ha)
	defer hts.Close()
	c, s := testServer(t)
	s.Home = home.New(home.Options{Store: s.Store})
	defer s.Home.Stop()
	s.Lists = lists.New(s.Store)
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()
	c.base = ts.URL
	c.json("PUT", "/api/home/config", map[string]string{"url": hts.URL, "token": haToken})
	for end := time.Now().Add(5 * time.Second); !s.Home.Status().Connected; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("not connected")
		}
	}
	c.json("PUT", "/api/home/devices", map[string]any{"ids": []string{"a1b2c3d4e5f60718293a4b5c6d7e8f01", "a1b2c3d4e5f60718293a4b5c6d7e8f03"}, "status": "added"})
	board := []map[string]any{{"id": "flur1", "name": "Flur", "dim": 0, "widgets": []map[string]any{
		{"id": "w1", "type": "device", "w": 1, "h": 1, "cfg": map[string]string{"id": "a1b2c3d4e5f60718293a4b5c6d7e8f01"}},
		{"id": "w2", "type": "containers", "w": 2, "h": 2, "cfg": map[string]string{}},
		{"id": "w3", "type": "list", "w": 2, "h": 2, "cfg": map[string]string{}},
	}}}
	if code, b := c.json("PUT", "/api/profile/wall", board); code != 200 {
		t.Fatalf("wall %d %v", code, b)
	}
	if code, _ := c.json("POST", "/api/guests", map[string]any{"name": "Babysitter", "kind": "wall", "board": "nope", "hours": 4}); code != 400 {
		t.Errorf("unknown board: %d", code)
	}
	code, g := c.json("POST", "/api/guests", map[string]any{"name": "Babysitter", "kind": "wall", "board": "flur1", "hours": 4})
	if code != 200 {
		t.Fatalf("create %d %v", code, g)
	}
	token := g["token"].(string)
	gid := g["guest"].(map[string]any)["id"].(string)

	jar, _ := cookiejar.New(nil)
	gc := &client{t: t, base: ts.URL, c: &http.Client{Jar: jar}}
	if code, _ := gc.json("POST", "/api/guest/login", map[string]string{"token": "falsch"}); code != 401 {
		t.Errorf("bad token: %d", code)
	}
	if code, _ := gc.json("POST", "/api/guest/login", map[string]string{"token": token}); code != 200 {
		t.Fatal("guest login")
	}
	u, _ := url.Parse(ts.URL)
	for _, ck := range jar.Cookies(u) {
		if ck.Name == auth.GuestCSRFCookie {
			gc.csrf = ck.Value
		}
	}
	if _, me := gc.do("GET", "/api/auth/me", "", nil); me["role"] != "guest" {
		t.Errorf("me %v", me)
	}
	_, ov := gc.do("GET", "/api/home/devices", "", nil)
	ds := ov["devices"].([]any)
	if len(ds) != 1 || ds[0].(map[string]any)["name"] != "Stehlampe" {
		t.Errorf("guest sees %v", ds)
	}
	if code, b := gc.json("POST", "/api/home/entities/light.stehlampe/call", map[string]any{"service": "turn_on"}); code != 200 {
		t.Errorf("allowed device: %d %v", code, b)
	}
	if code, _ := gc.json("POST", "/api/home/entities/switch.fernseher/call", map[string]any{"service": "turn_off"}); code != 403 {
		t.Errorf("other device: %d", code)
	}
	_, gb := gc.do("GET", "/api/guest/board", "", nil)
	if ws := gb["board"].(map[string]any)["widgets"].([]any); len(ws) != 2 {
		t.Errorf("containers widget not filtered: %v", ws)
	}
	if code, _ := gc.do("GET", "/api/lists", "", nil); code != 200 {
		t.Errorf("lists: %d", code)
	}
	for _, x := range []struct{ m, p string }{{"GET", "/api/users"}, {"GET", "/api/profile/wall"}, {"POST", "/api/lists"}, {"GET", "/api/home/pins"}, {"GET", "/api/guests"}} {
		if code, _ := gc.json(x.m, x.p, map[string]string{"name": "x", "kind": "shopping"}); code != 401 {
			t.Errorf("guest %s %s: %d", x.m, x.p, code)
		}
	}
	// a guest without CSRF token cannot change anything
	bad := &client{t: t, base: ts.URL, c: gc.c}
	if code, _ := bad.json("POST", "/api/home/entities/light.stehlampe/call", map[string]any{"service": "turn_off"}); code != 403 {
		t.Errorf("csrf: %d", code)
	}
	c.do("DELETE", "/api/guests/"+gid, "", nil)
	if code, _ := gc.do("GET", "/api/auth/me", "", nil); code != 401 {
		t.Errorf("withdrawn link still works: %d", code)
	}
	// in a browser with both sessions the guest header selects the guest
	both := &client{t: t, base: ts.URL, c: c.c, csrf: c.csrf}
	req, _ := http.NewRequest("GET", ts.URL+"/api/auth/me", nil)
	req.Header.Set("X-Aspectra-Guest", "1")
	if res, err := both.c.Do(req); err != nil || res.StatusCode != 401 {
		t.Errorf("guest header without guest session must not fall back to the admin")
	}
	// the admin's own session is untouched by the guest cookies
	if code, _ := c.do("GET", "/api/auth/me", "", nil); code != 200 {
		t.Error("admin signed out")
	}
}

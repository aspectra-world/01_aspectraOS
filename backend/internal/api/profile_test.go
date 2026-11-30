package api

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"aspectra.local/aspectrad/internal/audit"
	"aspectra.local/aspectrad/internal/auth"
	"aspectra.local/aspectrad/internal/store"
	"aspectra.local/aspectrad/internal/system"
)

type client struct {
	t    *testing.T
	base string
	c    *http.Client
	csrf string
}

func (c *client) do(method, path, ctype string, body io.Reader) (int, map[string]any) {
	c.t.Helper()
	req, _ := http.NewRequest(method, c.base+path, body)
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	req.Header.Set("X-CSRF-Token", c.csrf)
	res, err := c.c.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer res.Body.Close()
	for _, ck := range res.Cookies() {
		if ck.Name == auth.CSRFCookie {
			c.csrf = ck.Value
		}
	}
	out := map[string]any{}
	b, _ := io.ReadAll(res.Body)
	json.Unmarshal(b, &out)
	if res.Header.Get("Content-Type") == "image/jpeg" {
		out["_bytes"] = float64(len(b))
		out["_ctype"] = "image/jpeg"
	}
	return res.StatusCode, out
}

func (c *client) json(method, path string, v any) (int, map[string]any) {
	b, _ := json.Marshal(v)
	return c.do(method, path, "application/json", bytes.NewReader(b))
}

func testServer(t *testing.T) (*client, *Server) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.DB.Close() })
	s := &Server{Store: st, Auth: auth.New(st.DB, false), Audit: audit.New(st.DB), Host: &system.Host{Version: "test"}, DataDir: dir}
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(ts.Close)
	jar, _ := cookiejar.New(nil)
	c := &client{t: t, base: ts.URL, c: &http.Client{Jar: jar}}
	if code, body := c.json("POST", "/api/setup", map[string]string{"username": "robin", "displayName": "Robin", "password": "correct-horse-battery"}); code != 200 {
		t.Fatalf("setup: %d %v", code, body)
	}
	u, _ := url.Parse(ts.URL)
	for _, ck := range jar.Cookies(u) {
		if ck.Name == auth.CSRFCookie {
			c.csrf = ck.Value
		}
	}
	return c, s
}

func testPNG(w, h int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := range img.Pix {
		img.Pix[i] = byte(i)
	}
	img.Set(0, 0, color.RGBA{255, 0, 0, 255})
	var b bytes.Buffer
	png.Encode(&b, img)
	return b.Bytes()
}

func TestAvatarUploadValidatesAndReencodes(t *testing.T) {
	c, s := testServer(t)

	code, body := c.do("PUT", "/api/profile/avatar", "image/png", bytes.NewReader(testPNG(800, 600)))
	if code != 200 || body["avatar"].(float64) == 0 {
		t.Fatalf("upload: %d %v", code, body)
	}
	stored, err := os.ReadFile(filepath.Join(s.DataDir, "profiles", "1", "avatar.jpg"))
	if err != nil {
		t.Fatal(err)
	}
	cfg, format, _ := image.DecodeConfig(bytes.NewReader(stored))
	if format != "jpeg" || cfg.Width != avatarSize || cfg.Height != avatarSize {
		t.Errorf("stored %s %dx%d", format, cfg.Width, cfg.Height)
	}
	if _, me := c.do("GET", "/api/auth/me", "", nil); me["avatar"].(float64) == 0 {
		t.Error("avatar version missing in /auth/me")
	}
	if code, img := c.do("GET", "/api/users/1/avatar?v=1", "", nil); code != 200 || img["_ctype"] != "image/jpeg" {
		t.Errorf("serve avatar: %d", code)
	}

	// rejected inputs leave the current picture alone
	for name, b := range map[string][]byte{
		"html":  []byte("<html><script>alert(1)</script></html>"),
		"svg":   []byte(`<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"/>`),
		"tiny":  testPNG(8, 8),
		"empty": {},
	} {
		if code, _ := c.do("PUT", "/api/profile/avatar", "image/png", bytes.NewReader(b)); code != 400 {
			t.Errorf("%s: status %d, want 400", name, code)
		}
	}
	big := bytes.Repeat([]byte{0}, avatarMaxBytes+10)
	if code, body := c.do("PUT", "/api/profile/avatar", "image/png", bytes.NewReader(big)); code != 400 || !strings.Contains(body["error"].(string), "groß") {
		t.Errorf("oversized upload: %d %v", code, body)
	}
	if after, _ := os.ReadFile(filepath.Join(s.DataDir, "profiles", "1", "avatar.jpg")); !bytes.Equal(after, stored) {
		t.Error("rejected upload changed the stored picture")
	}

	// CSRF is enforced on uploads
	saved := c.csrf
	c.csrf = "wrong"
	if code, _ := c.do("PUT", "/api/profile/avatar", "image/png", bytes.NewReader(testPNG(100, 100))); code != 403 {
		t.Errorf("upload without CSRF token: %d", code)
	}
	c.csrf = saved

	if code, body := c.do("DELETE", "/api/profile/avatar", "", nil); code != 200 || body["avatar"].(float64) != 0 {
		t.Fatalf("delete: %d %v", code, body)
	}
	if code, _ := c.do("GET", "/api/users/1/avatar", "", nil); code != 404 {
		t.Errorf("deleted avatar still served: %d", code)
	}
}

func TestWallpaperAndPrefs(t *testing.T) {
	c, _ := testServer(t)

	code, p := c.do("GET", "/api/profile/prefs", "", nil)
	if code != 200 || p["wallpaper"] != "starfield" || p["accent"] != "bluebell" || p["dockSize"] != "md" {
		t.Fatalf("defaults: %d %v", code, p)
	}
	if p["dockPosition"] != "bottom" || p["dockStyle"] != "tile" || p["containerTiles"] != "full" || len(p["servers"].([]any)) != 1 {
		t.Errorf("new defaults: %v", p)
	}
	prefs := map[string]any{"wallpaper": "starfield", "accent": "#ff8800", "blur": 8, "dim": 30, "dockSize": "lg", "motion": "off",
		"dockPosition": "left", "dockStyle": "glass", "dockAutoHide": true, "dockLabels": true, "dockHidden": []string{"/smarthome", "/printing"},
		"servers": []string{"local", "hab12"}, "containerTiles": "buttons"}
	if code, p := c.json("PUT", "/api/profile/prefs", prefs); code != 200 || p["accent"] != "#ff8800" || p["dockPosition"] != "left" || len(p["dockHidden"].([]any)) != 2 {
		t.Fatalf("save: %d %v", code, p)
	}
	for name, mut := range map[string]func(m map[string]any){
		"blur":      func(m map[string]any) { m["blur"] = 99 },
		"dim":       func(m map[string]any) { m["dim"] = -1 },
		"dock":      func(m map[string]any) { m["dockSize"] = "xxl" },
		"accent":    func(m map[string]any) { m["accent"] = "red;background:url(x)" },
		"wallpaper": func(m map[string]any) { m["wallpaper"] = "../../etc" },
		"custom":    func(m map[string]any) { m["wallpaper"] = "custom" },
		"unknown":   func(m map[string]any) { m["css"] = "x" },
		"dockPos":   func(m map[string]any) { m["dockPosition"] = "top" },
		"dockStyle": func(m map[string]any) { m["dockStyle"] = "wobbly" },
		"hideSet":   func(m map[string]any) { m["dockHidden"] = []string{"/settings"} },
		"hidePath":  func(m map[string]any) { m["dockHidden"] = []string{"javascript:x"} },
		"server":    func(m map[string]any) { m["servers"] = []string{"../etc"} },
		"tiles":     func(m map[string]any) { m["containerTiles"] = "huge" },
		"section":   func(m map[string]any) { m["sections"] = []string{"servers", "evil"} },
		"fullscr":   func(m map[string]any) { m["fullscreen"] = []string{"/../x"} },
	} {
		m := map[string]any{}
		for k, v := range prefs {
			m[k] = v
		}
		mut(m)
		if code, _ := c.json("PUT", "/api/profile/prefs", m); code != 400 {
			t.Errorf("%s: status %d, want 400", name, code)
		}
	}

	code, p = c.do("PUT", "/api/profile/wallpaper", "image/png", bytes.NewReader(testPNG(3200, 1800)))
	if code != 200 || p["wallpaper"] != "custom" || p["customWallpaper"].(float64) == 0 {
		t.Fatalf("wallpaper upload: %d %v", code, p)
	}
	code, img := c.do("GET", "/api/profile/wallpaper", "", nil)
	if code != 200 || img["_ctype"] != "image/jpeg" {
		t.Fatalf("serve wallpaper: %d", code)
	}
	// the client cannot fake the version
	prefs["wallpaper"], prefs["customWallpaper"] = "custom", 1
	if code, p := c.json("PUT", "/api/profile/prefs", prefs); code != 200 || p["customWallpaper"].(float64) == 1 {
		t.Errorf("customWallpaper overwritten by client: %v", p)
	}
	if code, p := c.do("DELETE", "/api/profile/wallpaper", "", nil); code != 200 || p["wallpaper"] != "starfield" {
		t.Errorf("delete wallpaper: %d %v", code, p)
	}
}

func TestWallBoards(t *testing.T) {
	c, _ := testServer(t)
	if code, _ := c.do("GET", "/api/profile/wall", "", nil); code != 200 {
		t.Fatalf("get: %d", code)
	}
	good := []map[string]any{{"id": "flur", "name": "Flur", "dim": 5, "format": "ipad-air-11:portrait", "widgets": []map[string]any{
		{"id": "a1", "type": "clock", "w": 2, "h": 1, "cfg": map[string]string{}},
		{"id": "a2", "type": "device", "w": 1, "h": 1, "cfg": map[string]string{"id": "a1b2"}},
	}}}
	if code, body := c.json("PUT", "/api/profile/wall", good); code != 200 {
		t.Fatalf("put: %d %v", code, body)
	}
	bad := map[string]func(b map[string]any){
		"type": func(b map[string]any) { b["widgets"] = []map[string]any{{"id": "x", "type": "iframe", "w": 1, "h": 1}} },
		"size": func(b map[string]any) { b["widgets"] = []map[string]any{{"id": "x", "type": "clock", "w": 9, "h": 1}} },
		"name": func(b map[string]any) { b["name"] = "" },
		"id":   func(b map[string]any) { b["id"] = "../x" },
		"cfg": func(b map[string]any) {
			b["widgets"] = []map[string]any{{"id": "x", "type": "text", "w": 1, "h": 1, "cfg": map[string]string{"on-click": "x"}}}
		},
		"dim": func(b map[string]any) { b["dim"] = 999 },
	}
	for name, mut := range bad {
		b := map[string]any{"id": "flur", "name": "Flur", "dim": 0, "widgets": []map[string]any{}}
		mut(b)
		if code, _ := c.json("PUT", "/api/profile/wall", []map[string]any{b}); code != 400 {
			t.Errorf("%s: %d, want 400", name, code)
		}
	}
	_, out := c.do("GET", "/api/profile/wall", "", nil)
	_ = out
}

func TestHomeBoard(t *testing.T) {
	c, _ := testServer(t)
	if code, _ := c.do("GET", "/api/profile/home", "", nil); code != 200 {
		t.Fatalf("get: %d", code)
	}
	board := map[string]any{"name": "", "widgets": []map[string]any{
		{"id": "c1", "type": "clock", "w": 4, "h": 1, "cfg": map[string]string{"greeting": "1", "bg": "none"}},
		{"id": "s1", "type": "servers", "w": 4, "h": 1, "cfg": map[string]string{}},
		{"id": "p1", "type": "pinned", "w": 2, "h": 1, "cfg": map[string]string{}},
	}}
	if code, b := c.json("PUT", "/api/profile/home", board); code != 200 || b["id"] != "home" || b["name"] != "Homescreen" {
		t.Fatalf("put: %d %v", code, b)
	}
	board["widgets"] = []map[string]any{{"id": "x", "type": "iframe", "w": 1, "h": 1}}
	if code, _ := c.json("PUT", "/api/profile/home", board); code != 400 {
		t.Errorf("bad widget accepted: %d", code)
	}
	if _, b := c.do("GET", "/api/profile/home", "", nil); len(b["widgets"].([]any)) != 3 {
		t.Errorf("stored board %v", b)
	}
}

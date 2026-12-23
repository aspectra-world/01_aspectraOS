package api

import (
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"testing"

	"aspectra.local/aspectrad/internal/auth"
	"aspectra.local/aspectrad/internal/home"
	"aspectra.local/aspectrad/internal/photos"
)

// fakeImmich answers /api/users/me with the account that belongs to the key.
func fakeImmich(t *testing.T) *httptest.Server {
	accounts := map[string]string{"robin-key-0123456789abcdef": "Robin", "mia-key-0123456789abcdefgh": "Mia"}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/server/version":
			w.Write([]byte(`{"major":3,"minor":4,"patch":2}`))
		case "/api/users/me":
			name, ok := accounts[r.Header.Get("x-api-key")]
			if !ok {
				w.WriteHeader(401)
				return
			}
			json.NewEncoder(w).Encode(map[string]string{"name": name, "email": strings.ToLower(name) + "@example.org"})
		default:
			w.Write([]byte(`[]`))
		}
	}))
	t.Cleanup(ts.Close)
	return ts
}

func TestAppAccessAndPersonalImmich(t *testing.T) {
	immich := fakeImmich(t)
	admin, s := testServer(t)
	s.Photos = photos.New(s.Store, nil)
	s.Home = home.New(home.Options{Store: s.Store})
	defer s.Home.Stop()
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()
	admin.base = ts.URL

	if code, _ := admin.json("POST", "/api/users", map[string]string{"username": "mia", "displayName": "Mia", "password": "another-long-password", "role": "user"}); code != 200 {
		t.Fatalf("create user: %d", code)
	}
	jar, _ := cookiejar.New(nil)
	mia := &client{t: t, base: ts.URL, c: &http.Client{Jar: jar}}
	if code, _ := mia.json("POST", "/api/auth/login", map[string]string{"username": "mia", "password": "another-long-password"}); code != 200 {
		t.Fatal("login")
	}

	// shared mode (default): only administrators set the connection, everyone uses it
	if code, _ := mia.json("PUT", "/api/photos/config", map[string]string{"url": immich.URL, "apiKey": "mia-key-0123456789abcdefgh"}); code != 403 {
		t.Errorf("user set the shared connection: %d", code)
	}
	if code, st := admin.json("PUT", "/api/photos/config", map[string]string{"url": immich.URL, "apiKey": "robin-key-0123456789abcdef"}); code != 200 || st["user"] != "Robin" {
		t.Fatalf("admin config: %d %v", code, st)
	}
	if _, st := mia.do("GET", "/api/photos/status", "", nil); st["user"] != "Robin" || st["mode"] != "shared" {
		t.Errorf("shared status for user: %v", st)
	}

	// personal mode: everyone connects their own account and sees only that
	if code, body := admin.json("PUT", "/api/access", map[string]any{"apps": map[string]any{"photos": map[string]any{"who": "all"}}, "photosMode": "personal"}); code != 200 {
		t.Fatalf("put access: %d %v", code, body)
	}
	if _, st := mia.do("GET", "/api/photos/status", "", nil); st["configured"] != false {
		t.Errorf("user sees a connection before connecting: %v", st)
	}
	if _, st := admin.do("GET", "/api/photos/status", "", nil); st["user"] != "Robin" {
		t.Errorf("admin lost the connection when switching to personal: %v", st)
	}
	if code, st := mia.json("PUT", "/api/photos/config", map[string]string{"url": immich.URL, "apiKey": "mia-key-0123456789abcdefgh"}); code != 200 || st["user"] != "Mia" {
		t.Fatalf("own connection: %d %v", code, st)
	}
	if _, st := admin.do("GET", "/api/photos/status", "", nil); st["user"] == "Mia" {
		t.Error("admin sees the user's account")
	}
	if code, st := admin.json("PUT", "/api/photos/config", map[string]string{"url": immich.URL, "apiKey": "robin-key-0123456789abcdef"}); code != 200 || st["user"] != "Robin" {
		t.Errorf("admin own: %d %v", code, st)
	}
	if _, st := mia.do("GET", "/api/photos/status", "", nil); st["user"] != "Mia" {
		t.Errorf("user lost their account: %v", st)
	}
	// the task bar shows Photos to whoever has a connection; Home, Printing and Files are not set up here
	ready := func(c *client) map[string]any {
		_, me := c.do("GET", "/api/access/me", "", nil)
		r, _ := me["ready"].(map[string]any)
		return r
	}
	if r := ready(mia); r["photos"] != true || r["smarthome"] != false || r["printing"] != false || r["files"] != false {
		t.Errorf("ready with own connection: %v", r)
	}
	if code, _ := mia.do("DELETE", "/api/photos/config", "", nil); code != 200 {
		t.Errorf("disconnect own: %d", code)
	}
	if r := ready(mia); r["photos"] != false {
		t.Errorf("ready after disconnect: %v", r)
	}
	if r := ready(admin); r["photos"] != true {
		t.Errorf("admin ready: %v", r)
	}
	if _, st := admin.do("GET", "/api/photos/status", "", nil); st["user"] != "Robin" {
		t.Errorf("user's disconnect hit the admin: %v", st)
	}

	// access rules: Photos and aspectra Home only for chosen users
	if code, _ := admin.json("PUT", "/api/access", map[string]any{"apps": map[string]any{
		"photos": map[string]any{"who": "users", "users": []int{}}, "smarthome": map[string]any{"who": "admins"}}, "photosMode": "personal"}); code != 200 {
		t.Fatal("put access")
	}
	for _, p := range []string{"/api/photos/status", "/api/photos/albums", "/api/home/status", "/api/home/devices"} {
		if code, _ := mia.do("GET", p, "", nil); code != 403 {
			t.Errorf("blocked user %s: %d", p, code)
		}
		if code, _ := admin.do("GET", p, "", nil); code == 403 {
			t.Errorf("admin %s: 403", p)
		}
	}
	_, me := mia.do("GET", "/api/access/me", "", nil)
	if apps := me["apps"].(map[string]any); apps["photos"] != false || apps["smarthome"] != false || apps["printing"] != true {
		t.Errorf("access/me %v", me)
	}
	// Mia is user 2: give her Photos back
	if code, _ := admin.json("PUT", "/api/access", map[string]any{"apps": map[string]any{"photos": map[string]any{"who": "users", "users": []int{2}}}, "photosMode": "personal"}); code != 200 {
		t.Fatal("put access")
	}
	if code, _ := mia.do("GET", "/api/photos/status", "", nil); code != 200 {
		t.Errorf("chosen user: %d", code)
	}
	for name, body := range map[string]any{
		"path": map[string]any{"apps": map[string]any{"app:../x": map[string]any{"who": "all"}}, "photosMode": "shared"},
		"app":  map[string]any{"apps": map[string]any{"docker": map[string]any{"who": "all"}}, "photosMode": "shared"},
		"who":  map[string]any{"apps": map[string]any{"photos": map[string]any{"who": "everyone"}}, "photosMode": "shared"},
		"mode": map[string]any{"apps": map[string]any{}, "photosMode": "mixed"},
	} {
		if code, _ := admin.json("PUT", "/api/access", body); code != 400 {
			t.Errorf("%s accepted: %d", name, code)
		}
	}
	if code, _ := mia.json("PUT", "/api/access", map[string]any{"apps": map[string]any{}, "photosMode": "shared"}); code != 403 {
		t.Errorf("user changed access: %d", code)
	}
}

func TestStoreAppRules(t *testing.T) {
	_, s := testServer(t)
	who := func(id int64, role string) *auth.Session { return &auth.Session{User: &auth.User{ID: id, Role: role}} }
	r := accessRules{"app:immich": {Who: "users", Users: []int64{2}}, "app:pihole": {Who: "admins"}}
	for _, c := range []struct {
		u    *auth.Session
		app  string
		want bool
	}{{who(1, "admin"), "pihole", true}, {who(2, "user"), "pihole", false}, {who(2, "user"), "immich", true}, {who(3, "user"), "immich", false},
		{who(3, "user"), "jellyfin", true}, {nil, "jellyfin", false}, {&auth.Session{User: &auth.User{ID: 2}, Guest: &auth.Guest{}}, "immich", false}} {
		if got := s.appAllowed(c.u, r, c.app); got != c.want {
			t.Errorf("%+v %s: %v", c.u, c.app, got)
		}
	}
}

package api

import (
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"testing"

	"aspectra.local/aspectrad/internal/auth"
	"aspectra.local/aspectrad/internal/lists"
)

// A guest gets the household data of the widgets on their wall, and nothing else.
func TestGuestOnlyGetsWhatTheirWallShows(t *testing.T) {
	c, s := testServer(t)
	s.Lists = lists.New(s.Store)
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()
	c.base = ts.URL
	_, shop := c.json("POST", "/api/lists", map[string]string{"name": "Einkauf", "kind": "shopping"})
	_, secret := c.json("POST", "/api/lists", map[string]string{"name": "Geschenkideen", "kind": "notes"})
	shopID, secretID := shop["id"].(string), secret["id"].(string)
	board := []map[string]any{{"id": "flur1", "name": "Flur", "dim": 0, "widgets": []map[string]any{
		{"id": "w1", "type": "list", "w": 2, "h": 2, "cfg": map[string]string{"list": shopID}},
		{"id": "w2", "type": "waste", "w": 2, "h": 1, "cfg": map[string]string{}},
	}}}
	if code, b := c.json("PUT", "/api/profile/wall", board); code != 200 {
		t.Fatalf("wall %d %v", code, b)
	}
	code, g := c.json("POST", "/api/guests", map[string]any{"name": "Babysitter", "kind": "wall", "board": "flur1", "hours": 4})
	if code != 200 {
		t.Fatalf("create %d %v", code, g)
	}
	gc := guestClient(t, ts.URL, g["token"].(string))

	_, ls := gc.do("GET", "/api/lists", "", nil)
	if got := ls["lists"].([]any); len(got) != 1 || got[0].(map[string]any)["id"] != shopID {
		t.Errorf("guest sees lists %v", got)
	}
	if code, b := gc.json("POST", "/api/lists/"+shopID+"/items", map[string]string{"text": "Milch"}); code != 200 {
		t.Errorf("list on the wall: %d %v", code, b)
	}
	if code, _ := gc.json("POST", "/api/lists/"+secretID+"/items", map[string]string{"text": "x"}); code != 403 {
		t.Errorf("list not on the wall, add: %d", code)
	}
	if code, _ := gc.json("POST", "/api/lists/"+secretID+"/clear", nil); code != 403 {
		t.Errorf("list not on the wall, clear: %d", code)
	}
	// never meant for guests: parcels (tracking numbers) and the floor plan
	for _, p := range []string{"/api/parcels", "/api/home/floorplan"} {
		if code, _ := gc.do("GET", p, "", nil); code != 401 && code != 404 {
			t.Errorf("guest %s: %d", p, code)
		}
	}

	// the rules behind it, route by route
	var guest auth.Guest
	for _, x := range s.Auth.Guests() {
		guest = x
	}
	may := func(pattern, target, id string) bool {
		r := httptest.NewRequest("GET", target, nil)
		r.Pattern = pattern
		if id != "" {
			r.SetPathValue("id", id)
		}
		return s.guestMay(&guest, r)
	}
	for _, x := range []struct {
		pattern, target string
		want            bool
	}{
		{"GET /api/calendar/events", "/api/calendar/events?days=7", false}, // appointments: no calendar widget
		{"GET /api/calendar/events", "/api/calendar/events?days=7&kind=waste", true},
		{"GET /api/weather", "/api/weather", false},
		{"GET /api/chores", "/api/chores", false},
		{"POST /api/chores/{id}/done", "/api/chores/1/done", false},
		{"GET /api/meals", "/api/meals", false},
		{"GET /api/power/price", "/api/power/price", false},
		{"GET /api/transit/departures", "/api/transit/departures", false},
		{"GET /api/clock", "/api/clock", true},
		{"GET /api/auth/me", "/api/auth/me", true},
	} {
		if got := may(x.pattern, x.target, ""); got != x.want {
			t.Errorf("%s: %v, want %v", x.target, got, x.want)
		}
	}

	// a guest for chosen devices gets no household data at all
	dev := auth.Guest{Scope: auth.GuestScope{Kind: "devices", Devices: []string{"a1"}}}
	for _, p := range []string{"GET /api/lists", "GET /api/calendar/events", "GET /api/clock", "GET /api/weather"} {
		r := httptest.NewRequest("GET", "/x?kind=waste", nil)
		r.Pattern = p
		if s.guestMay(&dev, r) {
			t.Errorf("devices guest may %s", p)
		}
	}
}

func guestClient(t *testing.T, base, token string) *client {
	t.Helper()
	jar, _ := cookiejar.New(nil)
	gc := &client{t: t, base: base, c: &http.Client{Jar: jar}}
	if code, _ := gc.json("POST", "/api/guest/login", map[string]string{"token": token}); code != 200 {
		t.Fatal("guest login")
	}
	u, _ := url.Parse(base)
	for _, ck := range jar.Cookies(u) {
		if ck.Name == auth.GuestCSRFCookie {
			gc.csrf = ck.Value
		}
	}
	return gc
}

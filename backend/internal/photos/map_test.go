package photos

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aspectra.local/aspectrad/internal/store"
)

func TestMapTiles(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	asked := []string{}
	down := false
	var up *httptest.Server
	up = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.Path)
		switch {
		case down:
			http.Error(w, "x", 500)
		case r.URL.Path == "/planet":
			w.Write([]byte(`{"tiles":["` + up.URL + `/planet/v1/{z}/{x}/{y}.pbf"]}`))
		case strings.HasSuffix(r.URL.Path, "/0.pbf"):
			http.NotFound(w, r)
		default:
			w.Write([]byte("tile " + r.URL.Path))
		}
	}))
	defer up.Close()
	s := New(st, nil)
	s.Map = NewMapTiles(t.TempDir())
	s.Map.Earth, s.Map.Streets = up.URL+"/e/%d/%d/%d", up.URL
	get := func(layer, z, x, y string) (int, string) {
		w := httptest.NewRecorder()
		s.Tile(w, httptest.NewRequest("GET", "/", nil), layer, z, x, y)
		return w.Code, w.Body.String()
	}
	if c, b := get("earth", "3", "7", "7"); c != 200 || !strings.HasPrefix(b, "\xff\xd8") || len(asked) != 0 {
		t.Errorf("built-in tile: %d %v", c, asked)
	}
	if c, b := get("earth", "5", "3", "9"); c != 200 || b != "tile /e/5/9/3" {
		t.Errorf("%d %s", c, b)
	}
	if c, b := get("streets", "14", "8800", "5373"); c != 200 || b != "tile /planet/v1/14/8800/5373.pbf" {
		t.Errorf("%d %s", c, b)
	}
	if c, _ := get("streets", "2", "1", "0"); c != 204 {
		t.Errorf("empty tile: %d", c)
	}
	n := len(asked)
	down = true
	get("streets", "2", "1", "0")
	if c, b := get("streets", "14", "8800", "5373"); c != 200 || !strings.HasPrefix(b, "tile") || len(asked) != n {
		t.Errorf("not from the cache: %d %v", c, asked[n:])
	}
	p := filepath.Join(s.Map.Dir, "streets/14/8800_5373")
	old := time.Now().Add(-2 * mapKeep)
	os.Chtimes(p, old, old)
	if c, b := get("streets", "14", "8800", "5373"); c != 200 || !strings.HasPrefix(b, "tile") || len(asked) != n+1 {
		t.Errorf("old tile while the service is down: %d %v", c, asked[n:])
	}
	if c, _ := get("streets", "13", "1", "1"); c != 502 {
		t.Errorf("service down: %d", c)
	}
	for _, q := range [][4]string{{"earth", "9", "0", "0"}, {"streets", "1", "2", "0"}, {"streets", "1", "-1", "0"}, {"x", "0", "0", "0"}, {"streets", "1", "../1", "0"}} {
		if c, _ := get(q[0], q[1], q[2], q[3]); c != 404 {
			t.Errorf("%v: %d", q, c)
		}
	}
	s.SetMapOnline(false)
	if c, _ := get("streets", "14", "8800", "5373"); c != 404 {
		t.Errorf("switched off: %d", c)
	}
	if c, _ := get("earth", "0", "0", "0"); c != 200 {
		t.Errorf("built-in while switched off: %d", c)
	}
	s.Map.Max = 10
	s.Map.Prune()
	if _, err := os.Stat(p); err == nil {
		t.Error("cache over its limit keeps the oldest piece")
	}
}

func TestMarkers(t *testing.T) {
	st, _ := store.Open(filepath.Join(t.TempDir(), "t.db"))
	code := 200
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/map/markers" || r.Header.Get("x-api-key") != "k" {
			t.Errorf("%s", r.URL)
		}
		w.WriteHeader(code)
		w.Write([]byte(`[{"id":"3fa85f64-5717-4562-b3fc-2c963f66afa6","lat":52.5,"lon":13.4,"city":"Berlin","state":null,"country":"Germany"},
			{"id":"3fa85f64-5717-4562-b3fc-2c963f66afa7","lat":0,"lon":0,"city":null,"state":null,"country":null},{"id":"x","lat":1,"lon":1}]`))
	}))
	defer up.Close()
	st.SetSetting("photos.url", up.URL)
	st.SetSetting("photos.apikey", "k")
	s := New(st, nil)
	ms, err := s.Markers(context.Background())
	if err != nil || len(ms) != 1 || ms[0].City != "Berlin" {
		t.Errorf("%+v %v", ms, err)
	}
	code = 403
	if _, err := s.Markers(context.Background()); err != ErrMapRight {
		t.Errorf("%v", err)
	}
}

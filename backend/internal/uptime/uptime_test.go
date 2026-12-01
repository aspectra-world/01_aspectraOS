package uptime

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"aspectra.local/aspectrad/internal/events"
	"aspectra.local/aspectrad/internal/store"
)

func TestChecks(t *testing.T) {
	ok := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(401) }))
	defer ok.Close()
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(502) }))
	defer bad.Close()
	self := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer self.Close()
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	defer l.Close()
	ctx := context.Background()
	for _, c := range []struct {
		m    Monitor
		want string
	}{
		{Monitor{Target: ok.URL}, ""},
		{Monitor{Target: bad.URL}, "Status 502"},
		{Monitor{Target: self.URL}, "Zertifikat ungültig"},
		{Monitor{Target: self.URL, Insecure: true}, ""},
		{Monitor{Target: "tcp://" + l.Addr().String()}, ""},
		{Monitor{Target: "tcp://127.0.0.1:1"}, "keine Verbindung"},
	} {
		_, err := check(ctx, c.m)
		if (err == nil) != (c.want == "") || (err != nil && err.Error() != c.want) {
			t.Errorf("%s: %v", c.m.Target, err)
		}
	}
}

func TestDownUpEventsAndBars(t *testing.T) {
	st, _ := store.Open(filepath.Join(t.TempDir(), "db"))
	defer st.DB.Close()
	bus := events.New()
	var mu sync.Mutex
	var got []string
	bus.Subscribe(func(e events.Event) { mu.Lock(); got = append(got, e.Kind+":"+e.Title); mu.Unlock() })
	s := New(st, bus)
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	s.Now = func() time.Time { return now }
	fail := false
	s.Check = func(ctx context.Context, m Monitor) (int, error) {
		if fail {
			return 0, context.DeadlineExceeded
		}
		return 42, nil
	}
	if _, err := s.Save([]Monitor{{ID: "nextcl", Name: "Nextcloud", Target: "cloud.local"}}); err != nil {
		t.Fatal(err)
	}
	if s.Monitors()[0].Target != "https://cloud.local" {
		t.Error("scheme not added")
	}
	step := func(f bool, n int) {
		fail = f
		for i := 0; i < n; i++ {
			s.Round(context.Background())
			now = now.Add(time.Minute)
		}
	}
	step(false, 60)
	step(true, 1) // one hiccup: still up
	if !s.Status()[0].Up {
		t.Error("down after one failure")
	}
	step(true, 4)
	x := s.Status()[0]
	if x.Up || x.Uptime > 93 || x.Uptime < 91 {
		t.Errorf("status %+v", x)
	}
	step(false, 1)
	time.Sleep(50 * time.Millisecond)
	mu.Lock()
	all := strings.Join(got, "|")
	mu.Unlock()
	if all != "monitor.down:Nextcloud ist nicht erreichbar|monitor.up:Nextcloud ist wieder erreichbar" {
		t.Errorf("events %s", all)
	}
	x = s.Status()[0]
	if !x.Up || x.Latency != 42 || x.Bars[0] != -1 || x.Bars[47] < 0 {
		t.Errorf("bars %+v", x)
	}
	for name, m := range map[string]Monitor{"scheme": {ID: "aaaa", Name: "x", Target: "ftp://x"}, "port": {ID: "aaaa", Name: "x", Target: "tcp://x"}, "creds": {ID: "aaaa", Name: "x", Target: "https://a:b@x"}} {
		if _, err := s.Save([]Monitor{m}); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

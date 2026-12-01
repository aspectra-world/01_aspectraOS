package notify

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"log/slog"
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

type hit struct {
	method, path string
	header       http.Header
	body         []byte
}

func recorder(t *testing.T) (*httptest.Server, func() []hit) {
	var mu sync.Mutex
	var hits []hit
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		hits = append(hits, hit{r.Method, r.URL.Path, r.Header.Clone(), b})
		mu.Unlock()
	}))
	t.Cleanup(ts.Close)
	return ts, func() []hit { mu.Lock(); defer mu.Unlock(); return append([]hit{}, hits...) }
}

func newService(t *testing.T) *Service {
	st, err := store.Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.DB.Close() })
	return New(st, slog.New(slog.NewTextHandler(io.Discard, nil)))
}

func TestChannelsAndRules(t *testing.T) {
	s := newService(t)
	srv, hits := recorder(t)
	cfg := Config{Channels: []Channel{
		{ID: "n1", Type: "ntfy", Name: "Handy", Enabled: true, URL: srv.URL + "/", Topic: "haus", Token: "tk_secret"},
		{ID: "g1", Type: "gotify", Name: "Gotify", Enabled: true, URL: srv.URL, Token: "gotify-token"},
		{ID: "w1", Type: "webhook", Name: "Hook", Enabled: true, URL: srv.URL + "/hook", Token: "signing"},
		{ID: "off", Type: "webhook", Name: "Aus", Enabled: false, URL: srv.URL + "/off"},
	}, Events: map[string]bool{events.PrintFinished: true, events.UpdateSucceeded: false}, Motion: []string{"binary_sensor.garten_bewegung"}}
	pub, err := s.Save(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if pub.Channels[0].Token != "••••" || strings.Contains(pub.Channels[1].Token, "gotify") {
		t.Error("secrets in the public config")
	}
	// saving the public config back keeps the secrets
	if _, err := s.Save(pub); err != nil || s.Config().Channels[0].Token != "tk_secret" {
		t.Errorf("secret lost: %v", err)
	}

	s.Handle(events.Event{Kind: events.PrintFinished, Level: "success", Title: "Druck fertig: Boot", Body: "Boot ist fertig.", Key: "A1", At: time.Now()})
	s.Handle(events.Event{Kind: events.UpdateSucceeded, Level: "success", Title: "x", Key: "immich"}) // off
	s.Handle(events.Event{Kind: events.PrintFinished, Level: "success", Title: "again", Key: "A1"})   // cooldown
	h := hits()
	if len(h) != 3 {
		t.Fatalf("%d requests: %+v", len(h), h)
	}
	for _, x := range h {
		switch x.path {
		case "/haus":
			if x.header.Get("Title") != "Druck fertig: Boot" || x.header.Get("Authorization") != "Bearer tk_secret" || string(x.body) != "Boot ist fertig." {
				t.Errorf("ntfy %+v", x)
			}
		case "/message":
			if x.header.Get("X-Gotify-Key") != "gotify-token" || !strings.Contains(string(x.body), `"priority":2`) {
				t.Errorf("gotify %+v %s", x.header, x.body)
			}
		case "/hook":
			m := hmac.New(sha256.New, []byte("signing"))
			m.Write(x.body)
			if x.header.Get("X-Aspectra-Signature") != "sha256="+hex.EncodeToString(m.Sum(nil)) || !strings.Contains(string(x.body), `"event":"print.finished"`) {
				t.Errorf("webhook %+v %s", x.header, x.body)
			}
		default:
			t.Errorf("unexpected %s", x.path)
		}
	}

	// motion: only chosen sensors, with the camera picture as ntfy attachment
	s.Snapshot = func(ctx context.Context, sensor string) []byte { return []byte("\xff\xd8jpeg") }
	s.Handle(events.Event{Kind: events.Motion, Level: "warning", Key: "binary_sensor.flur", Title: "Bewegung"})
	s.Handle(events.Event{Kind: events.Motion, Level: "warning", Key: "binary_sensor.garten_bewegung", Title: "Bewegung: Garten", Body: "Bewegung erkannt"})
	var att *hit
	for _, x := range hits()[3:] {
		if x.path == "/haus" {
			att = &x
		}
	}
	if att == nil || att.method != "PUT" || att.header.Get("Filename") != "kamera.jpg" || att.header.Get("Message") != "Bewegung erkannt" || string(att.body) != "\xff\xd8jpeg" {
		t.Errorf("motion attachment %+v", att)
	}
	if n := len(hits()); n != 6 {
		t.Errorf("motion of an unchosen sensor sent: %d requests", n)
	}
}

func TestQuietHours(t *testing.T) {
	c := Config{}
	c.Quiet.From, c.Quiet.To = "22:00", "07:00"
	at := func(h, m int) time.Time { return time.Date(2026, 12, 1, h, m, 0, 0, time.Local) }
	for _, x := range []struct {
		t     time.Time
		quiet bool
	}{{at(23, 0), true}, {at(3, 0), true}, {at(7, 0), false}, {at(12, 0), false}, {at(21, 59), false}} {
		if quietNow(c, x.t) != x.quiet {
			t.Errorf("%v: %v", x.t, !x.quiet)
		}
	}
}

func TestValidation(t *testing.T) {
	s := newService(t)
	for name, ch := range map[string]Channel{
		"topic":  {ID: "a", Type: "ntfy", Name: "x", URL: "https://ntfy.sh", Topic: "a/../b"},
		"url":    {ID: "a", Type: "webhook", Name: "x", URL: "file:///etc/passwd"},
		"gotify": {ID: "a", Type: "gotify", Name: "x", URL: "https://g"},
		"mail":   {ID: "a", Type: "email", Name: "x", Host: "smtp", Port: 587, From: "a@b.de", To: "kein-empfänger"},
		"type":   {ID: "a", Type: "sms", Name: "x"},
	} {
		if _, err := s.Save(Config{Channels: []Channel{ch}}); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	bad := Config{Events: map[string]bool{"rm -rf": true}}
	if _, err := s.Save(bad); err == nil {
		t.Error("unknown event accepted")
	}
}

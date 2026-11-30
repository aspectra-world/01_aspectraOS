package home

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aspectra.local/aspectrad/internal/store"
)

// TestRealHomeAssistant runs against a real Home Assistant (e.g. the official
// container with the demo integration, see docs/TESTING.md). Skipped unless
// ASPECTRA_HA_URL and ASPECTRA_HA_TOKEN are set.
func TestRealHomeAssistant(t *testing.T) {
	url, tok := os.Getenv("ASPECTRA_HA_URL"), os.Getenv("ASPECTRA_HA_TOKEN")
	if url == "" || tok == "" {
		t.Skip("ASPECTRA_HA_URL / ASPECTRA_HA_TOKEN not set")
	}
	st, err := store.Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.DB.Close()
	h := &hubRec{}
	s := New(Options{Store: st, Hub: h})
	defer s.Stop()
	if _, err := s.Configure(context.Background(), url, tok); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(20 * time.Second)
	for !s.Status().Connected {
		if time.Now().After(deadline) {
			t.Fatalf("not connected: %+v", s.Status())
		}
		time.Sleep(50 * time.Millisecond)
	}
	o := s.Overview(true)
	kinds := map[string]int{}
	var light, cam *Device
	for i, d := range o.Devices {
		kinds[d.Kind]++
		switch {
		case d.Kind == "light" && light == nil:
			light = &o.Devices[i]
		case d.Kind == "camera" && cam == nil:
			cam = &o.Devices[i]
		}
	}
	t.Logf("HA %s: %d areas, %d devices, kinds %v", o.Status.Version, len(o.Areas), len(o.Devices), kinds)
	if os.Getenv("ASPECTRA_HA_DUMP") != "" {
		b, _ := json.MarshalIndent(o, "", "  ")
		os.WriteFile(os.Getenv("ASPECTRA_HA_DUMP"), b, 0o600)
	}
	if light == nil || len(o.Areas) == 0 {
		t.Fatal("the demo integration should have lights and areas")
	}
	s.Decide([]string{light.ID}, "added")
	e := light.Entities[0]
	svc := "turn_off"
	if e.State != "on" {
		svc = "turn_on"
	}
	if _, err := s.Call(context.Background(), e.ID, Command{Service: svc}); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"turn_on": "on", "turn_off": "off"}[svc]
	live := func() bool { return h.has(`"id":"`+e.ID+`","domain":"light"`) && h.has(`"state":"`+want+`"`) }
	for wait := time.Now().Add(10 * time.Second); time.Now().Before(wait) && !live(); {
		time.Sleep(50 * time.Millisecond)
	}
	if !live() {
		t.Errorf("no live state for %s after %s", e.ID, svc)
	}
	if cam != nil {
		s.Decide([]string{cam.ID}, "added")
		w := httptest.NewRecorder()
		if err := s.Camera(w, httptest.NewRequest("GET", "/", nil), cam.Entities[0].ID, false); err != nil || !strings.HasPrefix(w.Header().Get("Content-Type"), "image/") {
			t.Errorf("camera snapshot: %v %s", err, w.Header().Get("Content-Type"))
		}
		t.Logf("camera %s: %d bytes", cam.Entities[0].ID, w.Body.Len())
	}
}

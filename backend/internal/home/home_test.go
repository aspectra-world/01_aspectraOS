package home

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"aspectra.local/aspectrad/internal/home/hafake"
	"aspectra.local/aspectrad/internal/store"
)

const token = "test-token-0123456789abcdef"

type hubRec struct {
	mu     sync.Mutex
	events []string
}

func (h *hubRec) Publish(kind string, data any) {
	b, _ := json.Marshal(map[string]any{"type": kind, "data": data})
	h.mu.Lock()
	h.events = append(h.events, string(b))
	h.mu.Unlock()
}

func (h *hubRec) all() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]string(nil), h.events...)
}

func (h *hubRec) has(sub string) bool {
	for _, e := range h.all() {
		if strings.Contains(e, sub) {
			return true
		}
	}
	return false
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func setup(t *testing.T) (*Service, *hafake.Server, *hubRec, *httptest.Server) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	ha := hafake.New(token)
	ha.Demo()
	ts := httptest.NewServer(ha)
	h := &hubRec{}
	s := New(Options{Store: st, Hub: h})
	t.Cleanup(func() { s.Stop(); ts.Close(); st.DB.Close() })
	return s, ha, h, ts
}

func connect(t *testing.T, s *Service, url string) {
	t.Helper()
	if _, err := s.Configure(context.Background(), url+"/", token); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "connection", func() bool { return s.Status().Connected })
}

func find(o Overview, id string) *Device {
	for i := range o.Devices {
		if o.Devices[i].ID == id {
			return &o.Devices[i]
		}
	}
	return nil
}

func entityIDs(d *Device) []string {
	ids := []string{}
	for _, e := range d.Entities {
		ids = append(ids, e.ID)
	}
	return ids
}

const (
	lampID   = "a1b2c3d4e5f60718293a4b5c6d7e8f01"
	tvID     = "a1b2c3d4e5f60718293a4b5c6d7e8f03"
	climaID  = "a1b2c3d4e5f60718293a4b5c6d7e8f07"
	cameraID = "a1b2c3d4e5f60718293a4b5c6d7e8f0b"
	routerID = "a1b2c3d4e5f60718293a4b5c6d7e8f0d"
)

func TestConfigureChecksAddressAndToken(t *testing.T) {
	s, _, _, ts := setup(t)
	ctx := context.Background()
	for raw, want := range map[string]error{
		"ftp://x":                 ErrBadURL,
		"homeassistant.local":     ErrBadURL,
		"http://user:pw@ha:8123":  ErrBadURL,
		"http://127.0.0.1:1":      ErrUnreachable,
		ts.URL + "/api":           nil,
		ts.URL + "?x=1":           ErrBadURL,
		"https://ha.example/x#a1": ErrBadURL,
	} {
		_, err := s.Configure(ctx, raw, token)
		if want == nil && err != nil || want != nil && !errors.Is(err, want) {
			t.Errorf("%s: %v, want %v", raw, err, want)
		}
	}
	if _, err := s.Configure(ctx, ts.URL, "wrong-token-0123456789abcdef"); !errors.Is(err, ErrAuth) {
		t.Errorf("wrong token: %v", err)
	}
	if _, err := s.Configure(ctx, ts.URL, "short"); !errors.Is(err, ErrBadToken) {
		t.Errorf("short token: %v", err)
	}
	// an empty token keeps the stored one
	if _, err := s.Configure(ctx, ts.URL, ""); err != nil {
		t.Errorf("keep token: %v", err)
	}
	if got := s.Status(); got.URL != ts.URL || !got.Configured {
		t.Errorf("status %+v", got)
	}
}

func TestDiscoveryGroupsDevicesByRegistry(t *testing.T) {
	s, _, h, ts := setup(t)
	connect(t, s, ts.URL)
	o := s.Overview(true)
	if len(o.Areas) != 5 || o.Areas[0].Name != "Büro" {
		t.Errorf("areas %+v", o.Areas)
	}
	if o.Status.Version != "2026.11.3" {
		t.Errorf("version %q", o.Status.Version)
	}

	lamp := find(o, lampID)
	if lamp == nil || lamp.Kind != "light" || lamp.Area != "wohnzimmer" || lamp.Status != "new" || lamp.Manufacturer != "Philips" {
		t.Fatalf("lamp %+v", lamp)
	}
	tv := find(o, tvID)
	if tv == nil || tv.Kind != "switch" || tv.Power != "sensor.fernseher_power" || tv.Energy != "sensor.fernseher_energy" {
		t.Fatalf("plug %+v", tv)
	}
	if tv.Entities[0].ID != "switch.fernseher" || tv.Entities[1].Name != "Energie" {
		t.Errorf("plug entities %+v", tv.Entities)
	}
	clima := find(o, climaID)
	if clima == nil || clima.Kind != "sensor" || strings.Join(entityIDs(clima), ",") != "sensor.klima_buero_batterie,sensor.klima_buero_luftfeuchtigkeit,sensor.klima_buero_temperatur" {
		t.Errorf("sensors (without signal strength) %+v", clima)
	}
	if find(o, routerID) != nil || find(o, "sun.sun") != nil {
		t.Error("devices without anything to show are suggested")
	}
	scene := find(o, "scene.filmabend")
	if scene == nil || scene.Kind != "scene" || scene.Area != "wohnzimmer" || scene.Name != "Filmabend" {
		t.Errorf("scene %+v", scene)
	}
	cam := find(o, cameraID)
	if cam == nil || cam.Kind != "camera" || len(cam.Entities) != 2 {
		t.Fatalf("camera %+v", cam)
	}
	b, _ := json.Marshal(o)
	if strings.Contains(string(b), "secret-camera-token") || strings.Contains(string(b), token) {
		t.Error("a token reaches the overview")
	}
	for _, e := range h.all() {
		if strings.Contains(e, token) || strings.Contains(e, "secret-camera-token") {
			t.Error("a token reaches the hub")
		}
	}
	// only added devices for non-admins
	if len(s.Overview(false).Devices) != 0 {
		t.Error("suggestions visible to users")
	}
}

func TestAddIgnoreAndNewDevicesComeBack(t *testing.T) {
	s, ha, h, ts := setup(t)
	connect(t, s, ts.URL)
	if err := s.Decide([]string{lampID, tvID}, "added"); err != nil {
		t.Fatal(err)
	}
	if err := s.Decide([]string{climaID}, "ignored"); err != nil {
		t.Fatal(err)
	}
	o := s.Overview(true)
	if find(o, lampID).Status != "added" || find(o, climaID).Status != "ignored" || find(o, cameraID).Status != "new" {
		t.Error("decisions not applied")
	}
	if u := s.Overview(false); len(u.Devices) != 2 {
		t.Errorf("users see %d devices", len(u.Devices))
	}

	// a device paired later appears as a suggestion
	ha.AddDevice(hafake.Device{ID: "ffff0000ffff0000ffff0000ffff0001", Name: "Neue Lampe", AreaID: hafake.Str("kueche")},
		hafake.State{EntityID: "light.neue_lampe", State: "off", Attributes: map[string]any{"friendly_name": "Neue Lampe"}})
	waitFor(t, "new device", func() bool {
		d := find(s.Overview(true), "ffff0000ffff0000ffff0000ffff0001")
		return d != nil && d.Status == "new" && d.Area == "kueche" && d.Name == "Neue Lampe"
	})
	waitFor(t, "devices event", func() bool { return h.has(`"kind":"devices"`) })

	// back to suggestion
	s.Decide([]string{climaID}, "")
	if find(s.Overview(true), climaID).Status != "new" {
		t.Error("reset failed")
	}
	if s.Decide([]string{climaID}, "maybe") == nil {
		t.Error("unknown decision accepted")
	}
}

func TestLiveStatesOfAddedDevices(t *testing.T) {
	s, ha, h, ts := setup(t)
	connect(t, s, ts.URL)
	s.Decide([]string{tvID}, "added")

	st := ha.State("sensor.fernseher_power")
	st.State = "99.5"
	ha.SetState(st)
	waitFor(t, "state event", func() bool { return h.has(`"id":"sensor.fernseher_power"`) && h.has(`"state":"99.5"`) })
	if find(s.Overview(true), tvID).Entities[2].State != "99.5" {
		t.Error("overview not updated")
	}

	// devices that are not added stay quiet
	lamp := ha.State("light.deckenlicht")
	lamp.State = "off"
	ha.SetState(lamp)
	time.Sleep(100 * time.Millisecond)
	if h.has(`"id":"light.deckenlicht"`) {
		t.Error("state of a suggestion was published")
	}

	// Home Assistant restarts: aspectra Home reconnects
	ha.DropConnections()
	waitFor(t, "disconnect", func() bool { return !s.Status().Connected })
	waitFor(t, "reconnect", func() bool { return s.Status().Connected && ha.Subscribers() == 1 })
	st.State = "12.0"
	ha.SetState(st)
	waitFor(t, "state after reconnect", func() bool { return h.has(`"state":"12.0"`) })
}

func TestCommandsAreCheckedAndForwarded(t *testing.T) {
	s, ha, _, ts := setup(t)
	connect(t, s, ts.URL)
	ctx := context.Background()
	if _, err := s.Call(ctx, "light.stehlampe", Command{Service: "turn_on"}); !errors.Is(err, ErrNotAdded) {
		t.Errorf("not added: %v", err)
	}
	s.Decide([]string{lampID, tvID, "a1b2c3d4e5f60718293a4b5c6d7e8f08", "a1b2c3d4e5f60718293a4b5c6d7e8f09", "scene.filmabend", climaID}, "added")

	ok := []struct {
		entity string
		c      Command
	}{
		{"light.stehlampe", Command{"turn_on", map[string]any{"brightness_pct": 40.0, "hs_color": []any{200.0, 80.0}}}},
		{"light.stehlampe", Command{"turn_on", map[string]any{"color_temp_kelvin": 2700.0}}},
		{"switch.fernseher", Command{"toggle", nil}},
		{"cover.rollladen", Command{"set_cover_position", map[string]any{"position": 30.0}}},
		{"climate.thermostat", Command{"set_temperature", map[string]any{"temperature": 21.5}}},
		{"climate.thermostat", Command{"set_hvac_mode", map[string]any{"hvac_mode": "auto"}}},
		{"scene.filmabend", Command{"turn_on", nil}},
	}
	for _, c := range ok {
		if name, err := s.Call(ctx, c.entity, c.c); err != nil || name == "" {
			t.Errorf("%s %s: %q %v", c.entity, c.c.Service, name, err)
		}
	}
	calls := ha.Calls()
	if len(calls) != len(ok) || calls[0].Domain != "light" || calls[0].Data["brightness_pct"] != 40.0 || calls[0].Data["entity_id"] != "light.stehlampe" {
		t.Fatalf("calls %+v", calls)
	}
	if calls[3].Service != "set_cover_position" || calls[3].Data["position"] != 30.0 {
		t.Errorf("cover call %+v", calls[3])
	}
	waitFor(t, "lamp state", func() bool {
		return find(s.Overview(true), lampID).Entities[0].Attributes["color_mode"] == "color_temp"
	})

	bad := []struct {
		entity string
		c      Command
	}{
		{"light.stehlampe", Command{"delete", nil}},                                                  // unknown service
		{"light.stehlampe", Command{"turn_on", map[string]any{"brightness_pct": 140.0}}},             // range
		{"light.stehlampe", Command{"turn_on", map[string]any{"flash": "long"}}},                     // field
		{"light.stehlampe", Command{"turn_on", map[string]any{"hs_color": []any{400.0, 10.0}}}},      // colour
		{"switch.fernseher", Command{"turn_on", map[string]any{"entity_id": "lock.haustuer"}}},       // smuggled target
		{"climate.thermostat", Command{"set_hvac_mode", map[string]any{"hvac_mode": "cool"}}},        // mode it has not
		{"sensor.klima_buero_temperatur", Command{"turn_on", nil}},                                   // sensors are read-only
		{"cover.rollladen", Command{"set_cover_position", map[string]any{"position": "30; rm -rf"}}}, // type
	}
	for _, c := range bad {
		var inv *ErrInvalid
		if _, err := s.Call(ctx, c.entity, c.c); !errors.As(err, &inv) {
			t.Errorf("%s %v: %v, want invalid", c.entity, c.c, err)
		}
	}
	if len(ha.Calls()) != len(ok) {
		t.Error("an invalid command reached Home Assistant")
	}
}

func TestCameraProxy(t *testing.T) {
	s, _, _, ts := setup(t)
	connect(t, s, ts.URL)
	r := httptest.NewRequest("GET", "/api/home/camera/camera.gartenkamera/snapshot", nil)
	w := httptest.NewRecorder()
	if err := s.Camera(w, r, "camera.gartenkamera", false); !errors.Is(err, ErrNotAdded) {
		t.Fatalf("camera of a suggestion: %v", err)
	}
	s.Decide([]string{cameraID, tvID}, "added")
	if err := s.Camera(w, r, "camera.gartenkamera", false); err != nil {
		t.Fatal(err)
	}
	if w.Header().Get("Content-Type") != "image/jpeg" || w.Body.Len() < 500 || w.Body.Bytes()[0] != 0xFF {
		t.Errorf("snapshot: %s %d bytes", w.Header().Get("Content-Type"), w.Body.Len())
	}
	if err := s.Camera(httptest.NewRecorder(), r, "switch.fernseher", false); !errors.Is(err, ErrNotAdded) {
		t.Errorf("a switch as camera: %v", err)
	}

	// the live stream runs until the browser goes away
	ctx, cancel := context.WithTimeout(context.Background(), 1200*time.Millisecond)
	defer cancel()
	sr := httptest.NewRequest("GET", "/api/home/camera/camera.gartenkamera/stream", nil).WithContext(ctx)
	sw := httptest.NewRecorder()
	s.Camera(sw, sr, "camera.gartenkamera", true)
	if !strings.HasPrefix(sw.Header().Get("Content-Type"), "multipart/x-mixed-replace") || strings.Count(sw.Body.String(), "--frame") < 2 {
		t.Errorf("stream: %s, %d frames", sw.Header().Get("Content-Type"), strings.Count(sw.Body.String(), "--frame"))
	}
}

func TestPinsAndDisconnect(t *testing.T) {
	s, _, _, ts := setup(t)
	connect(t, s, ts.URL)
	if p, err := s.SetPins(1, []string{lampID, lampID, "scene.filmabend"}); err != nil || len(p) != 2 {
		t.Errorf("pins %v %v", p, err)
	}
	if _, err := s.SetPins(1, []string{"../x"}); err == nil {
		t.Error("bad id accepted")
	}
	if len(s.Pins(2)) != 0 || len(s.Pins(1)) != 2 {
		t.Error("pins are per user")
	}
	s.Disconnect()
	if st := s.Status(); st.Configured || st.Connected || len(s.Overview(true).Devices) != 0 {
		t.Errorf("after disconnect %+v", st)
	}
	if _, err := s.Call(context.Background(), "light.stehlampe", Command{Service: "turn_on"}); !errors.Is(err, ErrNotConnected) {
		t.Errorf("call after disconnect: %v", err)
	}
}

func TestReadOnlyAndConfirmOptions(t *testing.T) {
	s, ha, _, ts := setup(t)
	connect(t, s, ts.URL)
	s.Decide([]string{tvID}, "added")
	if err := s.SetOptions(tvID, DeviceOptions{ReadOnly: true, Confirm: true}); err != nil {
		t.Fatal(err)
	}
	if o := find(s.Overview(true), tvID).Options; !o.ReadOnly || !o.Confirm {
		t.Errorf("options %+v", o)
	}
	if _, err := s.Call(context.Background(), "switch.fernseher", Command{Service: "turn_off"}); !errors.Is(err, ErrReadOnly) {
		t.Errorf("read-only device switched: %v", err)
	}
	if len(ha.Calls()) != 0 {
		t.Error("command reached Home Assistant")
	}
	s.SetOptions(tvID, DeviceOptions{Confirm: true})
	if _, err := s.Call(context.Background(), "switch.fernseher", Command{Service: "turn_off"}); err != nil {
		t.Errorf("after read-only off: %v", err)
	}
}

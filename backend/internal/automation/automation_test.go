package automation

import (
	"context"
	"io"
	"log/slog"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"aspectra.local/aspectrad/internal/events"
	"aspectra.local/aspectrad/internal/home"
	"aspectra.local/aspectrad/internal/home/hafake"
	"aspectra.local/aspectrad/internal/store"
)

type rec struct {
	mu   sync.Mutex
	logs []string
}

func (r *rec) add(s string) { r.mu.Lock(); r.logs = append(r.logs, s); r.mu.Unlock() }
func (r *rec) all() string  { r.mu.Lock(); defer r.mu.Unlock(); return strings.Join(r.logs, "|") }

func waitFor(t *testing.T, what string, f func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); !f(); {
		if time.Now().After(end) {
			t.Fatalf("timed out: %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func setup(t *testing.T) (*Engine, *hafake.Server, *rec) {
	st, err := store.Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.DB.Close() })
	ha := hafake.New("automation-test-token-0123456789")
	ha.Demo()
	ts := httptest.NewServer(ha)
	t.Cleanup(ts.Close)
	hm := home.New(home.Options{Store: st})
	t.Cleanup(hm.Stop)
	if _, err := hm.Configure(context.Background(), ts.URL, "automation-test-token-0123456789"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "ha", func() bool { return hm.Status().Connected })
	hm.Decide([]string{"a1b2c3d4e5f60718293a4b5c6d7e8f05", "a1b2c3d4e5f60718293a4b5c6d7e8f01"}, "added") // Schreibtisch plug, Stehlampe
	r := &rec{}
	e := New(st, slog.New(slog.NewTextHandler(io.Discard, nil)), Deps{
		Home:      hm,
		Notify:    func(level, title, body string) error { r.add("notify:" + title + ":" + body); return nil },
		Container: func(ctx context.Context, name, op string) error { r.add("container:" + op + ":" + name); return nil },
		Wall:      func(a string) { r.add("wall:" + a) },
	})
	return e, ha, r
}

func TestPrintCooledSwitchesPlugOffAndNotifies(t *testing.T) {
	e, ha, r := setup(t)
	rules := []Rule{{ID: "druck", Name: "Drucker aus", Enabled: true,
		Trigger: Trigger{Type: "event", Event: events.PrintCooled, Key: "Bambu Lab A1"},
		Actions: []Action{{Type: "home", Entity: "switch.schreibtisch", Service: "turn_off"}, {Type: "notify", Title: "Fertig", Body: "{title} – Steckdose aus"}}}}
	if err := e.Save(rules); err != nil {
		t.Fatal(err)
	}
	e.Handle(events.Event{Kind: events.PrintCooled, Key: "anderer Drucker", Title: "x"})
	e.Handle(events.Event{Kind: events.PrintCooled, Key: "bambu lab a1", Title: "Drucker abgekühlt: A1"})
	waitFor(t, "notify", func() bool {
		return strings.Contains(r.all(), "notify:Fertig:Drucker abgekühlt: A1 – Steckdose aus")
	})
	if ha.State("switch.schreibtisch").State != "off" {
		t.Error("plug not switched off")
	}
	if strings.Count(r.all(), "notify") != 1 {
		t.Errorf("filter by printer: %s", r.all())
	}
	waitFor(t, "run recorded", func() bool { return e.Runs()["druck"].Result == "ok" })
}

func TestTimeTriggerWithWeekdayOnce(t *testing.T) {
	e, _, r := setup(t)
	now := time.Date(2026, 12, 1, 23, 0, 10, 0, time.Local) // Tuesday
	e.Now = func() time.Time { return now }
	e.Save([]Rule{
		{ID: "nacht", Name: "Nacht", Enabled: true, Trigger: Trigger{Type: "time", At: "23:00", Days: []int{2}}, Actions: []Action{{Type: "wall", Wall: "dim"}}},
		{ID: "wochenende", Name: "Wochenende", Enabled: true, Trigger: Trigger{Type: "time", At: "23:00", Days: []int{0, 6}}, Actions: []Action{{Type: "wall", Wall: "wake"}}},
		{ID: "aus", Name: "Aus", Enabled: false, Trigger: Trigger{Type: "time", At: "23:00"}, Actions: []Action{{Type: "wall", Wall: "wake"}}},
	})
	e.tick()
	e.tick() // same minute: no second run
	waitFor(t, "dim", func() bool { return strings.Contains(r.all(), "wall:dim") })
	time.Sleep(50 * time.Millisecond)
	if r.all() != "wall:dim" {
		t.Errorf("runs: %s", r.all())
	}
}

func TestStateTriggerConditionsAndWait(t *testing.T) {
	e, ha, r := setup(t)
	e.Save([]Rule{{ID: "licht", Name: "Licht", Enabled: true,
		Trigger:    Trigger{Type: "state", Entity: "binary_sensor.haustuer", To: "on"},
		Conditions: []Condition{{Type: "state", Entity: "light.stehlampe", State: "off"}},
		Actions:    []Action{{Type: "home", Entity: "light.stehlampe", Service: "turn_on", Data: map[string]any{"brightness_pct": 30.0}}, {Type: "wait", Seconds: 1}, {Type: "container", Container: "jellyfin", Op: "restart"}}}})
	// lamp is on: condition fails
	e.Handle(events.Event{Kind: events.HomeState, Key: "binary_sensor.haustuer", Data: map[string]string{"to": "on"}})
	waitFor(t, "skipped", func() bool { return e.Runs()["licht"].Result == "Bedingung nicht erfüllt" })
	st := ha.State("light.stehlampe")
	st.State = "off"
	ha.SetState(st)
	time.Sleep(100 * time.Millisecond)
	e.Handle(events.Event{Kind: events.HomeState, Key: "binary_sensor.haustuer", Data: map[string]string{"to": "off"}}) // wrong value
	e.Handle(events.Event{Kind: events.HomeState, Key: "binary_sensor.haustuer", Data: map[string]string{"to": "on"}})
	waitFor(t, "container after wait", func() bool { return strings.Contains(r.all(), "container:restart:jellyfin") })
	if ha.State("light.stehlampe").State != "on" {
		t.Error("lamp not switched on")
	}
}

func TestValidation(t *testing.T) {
	e, _, _ := setup(t)
	bad := map[string]Rule{
		"time":   {ID: "a", Name: "x", Trigger: Trigger{Type: "time", At: "25:00"}, Actions: []Action{{Type: "wall", Wall: "dim"}}},
		"event":  {ID: "a", Name: "x", Trigger: Trigger{Type: "event", Event: "rm"}, Actions: []Action{{Type: "wall", Wall: "dim"}}},
		"none":   {ID: "a", Name: "x", Trigger: Trigger{Type: "time", At: "10:00"}},
		"entity": {ID: "a", Name: "x", Trigger: Trigger{Type: "time", At: "10:00"}, Actions: []Action{{Type: "home", Entity: "../x", Service: "turn_on"}}},
		"ctr":    {ID: "a", Name: "x", Trigger: Trigger{Type: "time", At: "10:00"}, Actions: []Action{{Type: "container", Container: "x", Op: "rm"}}},
		"wait":   {ID: "a", Name: "x", Trigger: Trigger{Type: "time", At: "10:00"}, Actions: []Action{{Type: "wait", Seconds: 99999}}},
		"update": {ID: "a", Name: "x", Trigger: Trigger{Type: "time", At: "03:00"}, Actions: []Action{{Type: "containers_update"}}},
		"target": {ID: "a", Name: "x", Trigger: Trigger{Type: "time", At: "03:00"}, Actions: []Action{{Type: "containers_update", Targets: []string{"../etc"}}}},
	}
	for name, r := range bad {
		if e.Save([]Rule{r}) == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

func TestHouseholdConditions(t *testing.T) {
	e, _, r := setup(t)
	home, price := 0, 25.0
	e.Deps.AtHome = func() int { return home }
	e.Deps.PriceNow = func() (float64, bool) { return price, true }
	e.Save([]Rule{{ID: "waesche", Name: "Wäsche", Enabled: true, Trigger: Trigger{Type: "event", Event: events.PriceCheapest},
		Conditions: []Condition{{Type: "nobody_home"}, {Type: "price_below", Ct: 20}}, Actions: []Action{{Type: "wall", Wall: "dim"}}}})
	e.Handle(events.Event{Kind: events.PriceCheapest})
	waitFor(t, "skipped", func() bool { return e.Runs()["waesche"].Result != "" })
	price = 15
	home = 1
	e.Handle(events.Event{Kind: events.PriceCheapest})
	time.Sleep(100 * time.Millisecond)
	home = 0
	e.Handle(events.Event{Kind: events.PriceCheapest})
	waitFor(t, "ran", func() bool { return strings.Contains(r.all(), "wall:dim") })
	if strings.Count(r.all(), "wall:dim") != 1 {
		t.Errorf("runs %s", r.all())
	}
	if e.Save([]Rule{{ID: "x", Name: "x", Trigger: Trigger{Type: "time", At: "10:00"}, Conditions: []Condition{{Type: "price_below"}}, Actions: []Action{{Type: "wall", Wall: "dim"}}}}) == nil {
		t.Error("price_below without limit accepted")
	}
}

func TestNightlyContainerUpdate(t *testing.T) {
	e, _, _ := setup(t)
	var checked int
	var got []string
	var all bool
	e.Deps.CheckUpdates = func(context.Context) error { checked++; return nil }
	e.Deps.UpdateContainers = func(_ context.Context, a bool, ts []string) (string, error) {
		all, got = a, ts
		return "1 von 1 aktualisiert", nil
	}
	at := time.Date(2026, 12, 21, 3, 0, 0, 0, time.Local)
	e.Now = func() time.Time { return at }
	if err := e.Save([]Rule{{ID: "nacht", Name: "Nachts aktualisieren", Enabled: true, Trigger: Trigger{Type: "time", At: "03:00"},
		Actions: []Action{{Type: "updates_check"}, {Type: "containers_update", Targets: []string{"local/web", "nas01/jellyfin"}}}}}); err != nil {
		t.Fatal(err)
	}
	e.tick()
	waitFor(t, "ran", func() bool { return e.Runs()["nacht"].Result != "" })
	if r := e.Runs()["nacht"].Result; r != "ok" || checked != 1 || all || strings.Join(got, ",") != "local/web,nas01/jellyfin" {
		t.Fatalf("result %q checked %d all %v targets %v", r, checked, all, got)
	}
}

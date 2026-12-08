package household

import (
	"context"
	"encoding/json"
	"fmt"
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

type rec struct {
	mu  sync.Mutex
	evs []events.Event
	hub []string
}

func (r *rec) Publish(typ string, data any) {
	r.mu.Lock()
	b, _ := json.Marshal(data)
	r.hub = append(r.hub, typ+string(b))
	r.mu.Unlock()
}
func (r *rec) kinds() string {
	time.Sleep(30 * time.Millisecond)
	r.mu.Lock()
	defer r.mu.Unlock()
	var k []string
	for _, e := range r.evs {
		k = append(k, e.Kind)
	}
	return strings.Join(k, ",")
}

func newStore(t *testing.T) *store.Store {
	st, err := store.Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.DB.Close() })
	return st
}

func busRec() (*events.Bus, *rec) {
	b, r := events.New(), &rec{}
	b.Subscribe(func(e events.Event) { r.mu.Lock(); r.evs = append(r.evs, e); r.mu.Unlock() })
	return b, r
}

func state(key, from, to string) events.Event {
	return events.Event{Kind: events.HomeState, Key: key, Data: map[string]string{"from": from, "to": to, "name": "Robin"}}
}

func TestDoorbell(t *testing.T) {
	bus, r := busRec()
	d := &Doorbell{St: newStore(t), Hub: r, Bus: bus, Name: func(string) string { return "Haustür" }}
	if _, err := d.Save(DoorbellConfig{Entity: "light.flur"}); err == nil {
		t.Error("light accepted as doorbell")
	}
	d.Save(DoorbellConfig{Entity: "binary_sensor.klingel", Camera: "camera.tuer", Seconds: 45})
	d.Handle(state("binary_sensor.klingel", "off", "on"))
	d.Handle(state("binary_sensor.klingel", "on", "off"))
	d.Handle(state("binary_sensor.klingel", "off", "on")) // within 10 s: one ring
	if k := r.kinds(); k != "home.doorbell" || len(r.hub) != 1 || !strings.Contains(r.hub[0], `"camera":"camera.tuer"`) || !strings.Contains(r.hub[0], `"seconds":45`) {
		t.Errorf("%s %v", k, r.hub)
	}
	d.last = time.Time{}
	d.Save(DoorbellConfig{Entity: "event.klingel_ding", Camera: "camera.tuer"})
	d.Handle(state("event.klingel_ding", "", "2026-12-03T10:00:00Z")) // first state after start: no ring
	d.Handle(state("event.klingel_ding", "2026-12-03T10:00:00Z", "2026-12-03T10:05:00Z"))
	if k := r.kinds(); k != "home.doorbell,home.doorbell" {
		t.Errorf("event entity: %s", k)
	}
}

func TestPresence(t *testing.T) {
	bus, r := busRec()
	n := 1
	p := &Presence{Count: func() int { return n }, Bus: bus}
	p.Handle(state("person.robin", "", "home")) // first look: no event
	n = 0
	p.Handle(state("person.robin", "home", "not_home"))
	n = 1
	p.Handle(state("person.anna", "not_home", "home"))
	n = 2
	p.Handle(state("person.robin", "not_home", "home"))
	if k := r.kinds(); k != "presence.left,presence.arrived" {
		t.Errorf("%s", k)
	}
}

func TestChoresAndMeals(t *testing.T) {
	st := newStore(t)
	now := time.Date(2026, 12, 3, 9, 0, 0, 0, time.Local) // Thursday
	c := &Chores{St: st, Now: func() time.Time { return now }}
	if err := c.Save([]Chore{{Title: "Müll rausbringen", Every: 7, Points: 2}, {Title: "Blumen gießen", Days: []int{4}, Points: 1}, {Title: "Bad putzen", Days: []int{6}}}); err != nil {
		t.Fatal(err)
	}
	l, _ := c.List()
	due := map[string]bool{}
	for _, x := range l {
		due[x.Title] = x.Due
	}
	if !due["Müll rausbringen"] || !due["Blumen gießen"] || due["Bad putzen"] {
		t.Errorf("due %v", due)
	}
	id := l[0].ID
	c.MarkDone(id, "Robin", false)
	now = now.Add(3 * 24 * time.Hour)
	l, scores := c.List()
	for _, x := range l {
		if x.ID == id && x.Due {
			t.Error("weekly chore due after 3 days")
		}
	}
	if scores["Robin"] == 0 {
		t.Errorf("scores %v", scores)
	}
	now = now.Add(6 * 24 * time.Hour) // 9 days after
	l, _ = c.List()
	for _, x := range l {
		if x.ID == id && (!x.Due || x.Overdue != 2) {
			t.Errorf("overdue %+v", x)
		}
	}
	c.MarkDone(id, "Anna", false)
	c.MarkDone(id, "", true) // undo
	l, _ = c.List()
	for _, x := range l {
		if x.ID == id && x.LastBy != "Robin" {
			t.Errorf("undo %+v", x)
		}
	}
	m := &Meals{St: st, Now: func() time.Time { return now }}
	if err := m.Set(Meal{Date: "2026-12-12", Dinner: "Lasagne"}); err != nil {
		t.Fatal(err)
	}
	if err := m.Set(Meal{Date: "morgen"}); err == nil {
		t.Error("bad date")
	}
	days := m.Days(time.Date(2026, 12, 12, 0, 0, 0, 0, time.Local), 2)
	if len(days) != 2 || days[0].Dinner != "Lasagne" || days[1].Date != "2026-12-13" {
		t.Errorf("%+v", days)
	}
}

func TestPrices(t *testing.T) {
	loc, _ := time.LoadLocation("Europe/Berlin")
	day := time.Date(2026, 12, 3, 0, 0, 0, 0, loc)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/gql" {
			if r.Header.Get("Authorization") != "Bearer tok" {
				w.WriteHeader(401)
				return
			}
			fmt.Fprintf(w, `{"data":{"viewer":{"homes":[{"currentSubscription":{"priceInfo":{"today":[{"total":0.31,"startsAt":"%s"},{"total":0.22,"startsAt":"%s"}],"tomorrow":[]}}}]}}}`,
				day.Add(13*time.Hour).Format(time.RFC3339), day.Add(14*time.Hour).Format(time.RFC3339))
			return
		}
		// 15-minute exchange prices: 100 €/MWh, except 40 €/MWh from 14:00 to 15:00
		var data []string
		for i := 0; i < 96; i++ {
			st := day.Add(time.Duration(i) * 15 * time.Minute)
			p := 100.0
			if st.Hour() == 14 {
				p = 40
			}
			data = append(data, fmt.Sprintf(`{"start_timestamp":%d,"end_timestamp":%d,"marketprice":%g}`, st.UnixMilli(), st.Add(15*time.Minute).UnixMilli(), p))
		}
		fmt.Fprintf(w, `{"data":[%s]}`, strings.Join(data, ","))
	}))
	defer srv.Close()
	awattarAPI["awattar-de"], tibberAPI = srv.URL+"/awattar", srv.URL+"/gql"
	bus, r := busRec()
	now := day.Add(13*time.Hour + 10*time.Minute)
	p := &Price{St: newStore(t), Bus: bus, Now: func() time.Time { return now }}
	if _, err := p.Save(PriceConfig{Provider: "tibber"}); err == nil {
		t.Error("tibber without token")
	}
	p.Save(PriceConfig{Provider: "awattar-de", Surcharge: 20, VAT: 19})
	p.Refresh(context.Background(), true)
	v := p.View()
	// (10 + 20) × 1.19 = 35.7; cheap hour (4 + 20) × 1.19 = 28.56
	if v.Now == nil || v.Now.Ct != 35.7 || len(v.Slots) != 24 || v.Cheapest == nil || v.Cheapest.Ct != 28.56 || v.Cheapest.Start.In(loc).Hour() != 14 {
		t.Fatalf("%+v %+v", v.Now, v.Cheapest)
	}
	if ct, ok := p.CurrentCt(); !ok || ct != 35.7 {
		t.Error(ct)
	}
	now = day.Add(14*time.Hour + time.Minute)
	p.tick()
	p.tick()
	if k := r.kinds(); k != "price.cheapest" {
		t.Errorf("events %s", k)
	}
	pub, _ := p.Save(PriceConfig{Provider: "tibber", Token: "tok"})
	if pub.Token != mask {
		t.Error("token visible")
	}
	now = day.Add(14*time.Hour + 30*time.Minute)
	p.Refresh(context.Background(), true)
	if v := p.View(); v.Now == nil || v.Now.Ct != 22 || v.Error != "" {
		t.Errorf("tibber %+v %s", v.Now, v.Error)
	}
}

func TestTransit(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/locations":
			w.Write([]byte(`[{"type":"stop","id":"8000207","name":"Köln Hbf"},{"type":"location","id":"x","name":"Dom"}]`))
		case "/stops/8000207/departures":
			w.Write([]byte(`{"departures":[{"when":"2026-12-03T10:05:00+01:00","plannedWhen":"2026-12-03T10:02:00+01:00","delay":180,"platform":"4","direction":"Bonn","line":{"name":"RE 5","product":"regional"}},
			{"when":null,"plannedWhen":"2026-12-03T10:10:00+01:00","delay":null,"cancelled":true,"direction":"Düsseldorf","line":{"name":"S 11","product":"suburban"}}]}`))
		}
	}))
	defer srv.Close()
	tr := &Transit{St: newStore(t)}
	if _, err := tr.Search(context.Background(), "Köln"); err == nil || !strings.Contains(err.Error(), "Fahrplan-Dienst") {
		t.Errorf("not set up: %v", err)
	}
	if tr.SetAPI("ftp://x") == nil {
		t.Error("bad address accepted")
	}
	tr.SetAPI(srv.URL + "/")
	stops, err := tr.Search(context.Background(), "Köln")
	if err != nil || len(stops) != 1 || stops[0].ID != "8000207" {
		t.Fatalf("%v %+v", err, stops)
	}
	deps, err := tr.Departures(context.Background(), "8000207")
	if err != nil || len(deps) != 2 || deps[0].Delay != 180 || deps[0].Line != "RE 5" || !deps[1].Cancelled || deps[1].When.IsZero() {
		t.Fatalf("%v %+v", err, deps)
	}
	if _, err := tr.Departures(context.Background(), "../x"); err == nil {
		t.Error("bad stop id")
	}
}

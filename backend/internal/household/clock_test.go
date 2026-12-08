package household

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"aspectra.local/aspectrad/internal/events"
)

func TestTimerRingsAndStops(t *testing.T) {
	now := time.Date(2026, 12, 7, 18, 0, 0, 0, time.Local)
	r := &rec{}
	bus := events.New()
	bus.Subscribe(func(e events.Event) { r.mu.Lock(); r.evs = append(r.evs, e); r.mu.Unlock() })
	c := &Clock{St: newStore(t), Hub: r, Bus: bus, Now: func() time.Time { return now }}
	tm, err := c.StartTimer("Nudeln", 600, "robin")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.StartTimer("x", 0, "robin"); err == nil {
		t.Fatal("0 s accepted")
	}
	c.tick()
	if c.State().Timers[0].Ringing {
		t.Fatal("rings too early")
	}
	c.TimerAction(tm.ID, "pause")
	now = now.Add(20 * time.Minute)
	c.tick()
	if s := c.State().Timers[0]; s.Ringing || s.Left != 600_000 {
		t.Fatalf("paused timer: %+v", s)
	}
	c.TimerAction(tm.ID, "resume")
	now = now.Add(601 * time.Second)
	c.tick()
	if !c.State().Timers[0].Ringing || r.kinds() != events.TimerDone {
		t.Fatalf("not ringing: %+v %s", c.State().Timers, r.kinds())
	}
	c.TimerAction(tm.ID, "add")
	if s := c.State().Timers[0]; s.Ringing {
		t.Fatal("+1 min keeps ringing")
	}
	c.TimerAction(tm.ID, "stop")
	if len(c.State().Timers) != 0 {
		t.Fatal("stop did not remove")
	}
}

func TestAlarmRingsOnItsDays(t *testing.T) {
	now := time.Date(2026, 12, 7, 6, 29, 0, 0, time.Local) // Monday
	r := &rec{}
	c := &Clock{St: newStore(t), Hub: r, Now: func() time.Time { return now }}
	if _, err := c.SaveAlarms([]Alarm{{At: "6:30", Enabled: true}}); err == nil {
		t.Fatal("bad time accepted")
	}
	al, err := c.SaveAlarms([]Alarm{{At: "06:30", Days: []int{1, 2, 3, 4, 5}, Enabled: true, Label: "Arbeit"}, {At: "06:30", Days: []int{0}, Enabled: true}})
	if err != nil {
		t.Fatal(err)
	}
	c.tick()
	if c.State().Alarms[0].Ringing {
		t.Fatal("too early")
	}
	now = now.Add(time.Minute)
	c.tick()
	s := c.State().Alarms
	if !s[0].Ringing || s[1].Ringing {
		t.Fatalf("weekday alarm: %+v", s)
	}
	c.AlarmAction(al[0].ID, "snooze")
	now = now.Add(5 * time.Minute)
	c.tick()
	if c.State().Alarms[0].Ringing {
		t.Fatal("rings during snooze")
	}
	now = now.Add(5 * time.Minute)
	c.tick()
	if !c.State().Alarms[0].Ringing {
		t.Fatal("snooze did not ring again")
	}
	c.AlarmAction(al[0].ID, "stop")
	if a := c.State().Alarms[0]; a.Ringing || !a.Enabled {
		t.Fatalf("stop: %+v", a)
	}
	// a one-off alarm switches itself off after stopping
	one, _ := c.SaveAlarms([]Alarm{{At: "07:00", Enabled: true}})
	now = time.Date(2026, 12, 7, 7, 0, 10, 0, time.Local)
	c.tick()
	c.AlarmAction(one[0].ID, "stop")
	if c.State().Alarms[0].Enabled {
		t.Fatal("one-off alarm still on")
	}
}

func TestFindCodesAndCarrier(t *testing.T) {
	for code, want := range map[string]string{"1Z999AA10123456784": "ups", "00340434161234567890": "dhl", "JJD000390006930042": "dhl",
		"TBA123456789012": "amazon", "01234567890123": "dpd", "H1234567890123456789": "hermes", "12345678901": "gls", "RR123456785DE": "dhl"} {
		if g := GuessCarrier(code); g != want {
			t.Errorf("%s: %s, want %s", code, g, want)
		}
	}
	mail := "Hallo Robin,\nIhre Bestellung 302-1234567-1234567 ist unterwegs. Sendungsnummer: 0034 0434 1612 3456 7890? Nein: JJD000390006930042.\nTel 0221123456"
	got := FindCodes(mail)
	if len(got) == 0 || got[0] != "JJD000390006930042" {
		t.Fatalf("codes: %v", got)
	}
	if got := FindCodes(" 0034 0434 1612 3456 7890 "); len(got) != 1 || got[0] != "00340434161234567890" {
		t.Fatalf("spaced code: %v", got)
	}
}

func TestParcelsWithDHL(t *testing.T) {
	status := "transit"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("DHL-API-Key") != "testkey123" {
			w.WriteHeader(401)
			return
		}
		desc := "Die Sendung wird zum Empfänger transportiert."
		if status == "out" {
			status, desc = "transit", "Die Sendung wurde in das Zustellfahrzeug geladen."
		}
		w.Write([]byte(`{"shipments":[{"status":{"statusCode":"` + status + `","description":"` + desc + `","location":{"address":{"addressLocality":"Köln"}}},
			"estimatedTimeOfDelivery":"2026-12-08","events":[{"timestamp":"2026-12-07T08:00:00","description":"` + desc + `"}]}]}`))
	}))
	defer srv.Close()
	r := &rec{}
	bus := events.New()
	bus.Subscribe(func(e events.Event) { r.mu.Lock(); r.evs = append(r.evs, e); r.mu.Unlock() })
	p := &Parcels{St: newStore(t), Hub: r, Bus: bus, DHLBase: srv.URL, NoFetch: true}
	if err := p.SaveConfig(ParcelConfig{DHLKey: "testkey123"}); err != nil {
		t.Fatal(err)
	}
	if err := p.SaveConfig(ParcelConfig{DHLKey: "bad key!"}); err == nil {
		t.Fatal("bad key accepted")
	}
	x, err := p.Add("0034 0434 1612 3456 7890", "Schuhe", "", "robin")
	if err != nil || x.Carrier != "dhl" {
		t.Fatalf("%v %+v", err, x)
	}
	if _, err := p.Add("00340434161234567890", "", "", "robin"); err == nil {
		t.Fatal("duplicate accepted")
	}
	ctx := context.Background()
	p.RefreshOne(ctx, x.ID)
	l := p.List()
	if l[0].Status != "transit" || l[0].Location != "Köln" || len(l[0].Events) != 1 || l[0].Source != "dhl" {
		t.Fatalf("%+v", l[0])
	}
	status = "out"
	p.Refresh(ctx)
	if p.List()[0].Status != "out" {
		t.Fatal("not out for delivery")
	}
	status = "delivered"
	p.Refresh(ctx)
	if p.List()[0].Delivered == 0 || !strings.Contains(r.kinds(), events.ParcelDelivered) || !strings.Contains(r.kinds(), events.ParcelOut) {
		t.Fatalf("delivered: %+v %s", p.List()[0], r.kinds())
	}
	if pc := p.PublicConfig(); !pc["dhl"] || pc["track17"] {
		t.Fatal(pc)
	}
}

func TestParcels17Track(t *testing.T) {
	calls := []string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.URL.Path)
		if r.Header.Get("17token") != "k17token-abc" {
			w.WriteHeader(401)
			return
		}
		if strings.HasSuffix(r.URL.Path, "register") {
			w.Write([]byte(`{"code":0,"data":{"accepted":[{"number":"X"}]}}`))
			return
		}
		w.Write([]byte(`{"code":0,"data":{"accepted":[{"number":"X","track_info":{"latest_status":{"status":"AvailableForPickup"},
			"latest_event":{"time_iso":"2026-12-07T10:00:00+01:00","description":"Im Paketshop abholbereit","location":"Bonn"},
			"tracking":{"providers":[{"events":[{"time_iso":"2026-12-07T10:00:00+01:00","description":"Im Paketshop abholbereit"}]}]}}}]}}`))
	}))
	defer srv.Close()
	p := &Parcels{St: newStore(t), T17Base: srv.URL, NoFetch: true}
	p.SaveConfig(ParcelConfig{Track17Key: "k17token-abc"})
	x, _ := p.Add("01234567890123", "", "", "robin")
	p.RefreshOne(context.Background(), x.ID)
	p.RefreshOne(context.Background(), x.ID)
	l := p.List()
	if l[0].Status != "pickup" || l[0].Source != "17track" || l[0].Events[0].At == 0 {
		t.Fatalf("%+v", l[0])
	}
	reg := 0
	for _, c := range calls {
		if strings.HasSuffix(c, "register") {
			reg++
		}
	}
	if reg != 1 {
		t.Fatalf("registered %d times (%v)", reg, calls)
	}
}

func TestParcelsWithoutKey(t *testing.T) {
	p := &Parcels{St: newStore(t), NoFetch: true}
	x, err := p.Add("1Z999AA10123456784", "Kabel", "", "robin")
	if err != nil {
		t.Fatal(err)
	}
	p.RefreshOne(context.Background(), x.ID)
	l := p.List()
	if l[0].Status != "unknown" || l[0].Error != "" || !strings.Contains(l[0].URL, "ups.com") {
		t.Fatalf("%+v", l[0])
	}
	if _, err := p.Add("abc", "", "", ""); err == nil {
		t.Fatal("short code accepted")
	}
}

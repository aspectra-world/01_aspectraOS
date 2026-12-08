// Package household: doorbell pop-up, who is home, chores, meal plan,
// electricity prices and public transport departures for the wall tablet.
package household

import (
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"sync"
	"time"

	"aspectra.local/aspectrad/internal/events"
	"aspectra.local/aspectrad/internal/store"
)

type Publisher interface{ Publish(typ string, data any) }

// DoorbellConfig: which entity rings and which camera shows who is there.
type DoorbellConfig struct {
	Entity  string `json:"entity"` // binary_sensor.* (on = ringing), event.* / button.* / input_button.* (new state = press)
	Camera  string `json:"camera"`
	Seconds int    `json:"seconds"` // how long the pop-up stays
}

type Doorbell struct {
	St   *store.Store
	Hub  Publisher
	Bus  *events.Bus
	Name func(entity string) string
	mu   sync.Mutex
	last time.Time
}

var entityRe = regexp.MustCompile(`^[a-z_]+\.[a-z0-9_]+$`)

func (d *Doorbell) Config() DoorbellConfig {
	c := DoorbellConfig{Seconds: 60}
	json.Unmarshal([]byte(d.St.Setting("doorbell", "")), &c)
	return c
}

func (d *Doorbell) Save(c DoorbellConfig) (DoorbellConfig, error) {
	if c.Entity != "" {
		dom, _, _ := strings.Cut(c.Entity, ".")
		if !entityRe.MatchString(c.Entity) || !map[string]bool{"binary_sensor": true, "event": true, "button": true, "input_button": true}[dom] {
			return c, errors.New("Klingel: Binärsensor, Ereignis- oder Tasten-Entität wählen")
		}
	}
	if c.Camera != "" && (!entityRe.MatchString(c.Camera) || !strings.HasPrefix(c.Camera, "camera.")) {
		return c, errors.New("Ungültige Kamera")
	}
	if c.Seconds < 10 || c.Seconds > 600 {
		c.Seconds = 60
	}
	b, _ := json.Marshal(c)
	return c, d.St.SetSetting("doorbell", string(b))
}

// Handle reacts to Home Assistant state changes (bus listener).
func (d *Doorbell) Handle(ev events.Event) {
	if ev.Kind != events.HomeState {
		return
	}
	c := d.Config()
	if c.Entity == "" || ev.Key != c.Entity {
		return
	}
	from, to := ev.Data["from"], ev.Data["to"]
	ring := false
	if strings.HasPrefix(c.Entity, "binary_sensor.") {
		ring = to == "on"
	} else { // event/button entities: the state is the time of the last press
		ring = from != "" && to != "" && to != "unavailable" && to != "unknown"
	}
	if !ring {
		return
	}
	d.mu.Lock()
	if time.Since(d.last) < 10*time.Second {
		d.mu.Unlock()
		return
	}
	d.last = time.Now()
	d.mu.Unlock()
	name := "Haustür"
	if d.Name != nil {
		if n := d.Name(c.Entity); n != "" {
			name = n
		}
	}
	if d.Hub != nil {
		d.Hub.Publish("doorbell", map[string]any{"camera": c.Camera, "name": name, "seconds": c.Seconds, "at": time.Now().Unix()})
	}
	if d.Bus != nil {
		d.Bus.Publish(events.Event{Kind: events.Doorbell, Level: "warning", Title: "Es klingelt: " + name, Body: "Jemand steht vor der Tür.", Key: c.Entity,
			Data: map[string]string{"camera": c.Camera}})
	}
}

// Presence reports when the first person comes home and when the last one leaves.
type Presence struct {
	Count func() int
	Bus   *events.Bus
	mu    sync.Mutex
	seen  bool
	home  int
}

func (p *Presence) Handle(ev events.Event) {
	if ev.Kind != events.HomeState || !strings.HasPrefix(ev.Key, "person.") || p.Count == nil {
		return
	}
	n := p.Count()
	p.mu.Lock()
	before, seen := p.home, p.seen
	p.home, p.seen = n, true
	p.mu.Unlock()
	if !seen || p.Bus == nil {
		return
	}
	who := ev.Data["name"]
	if who == "" {
		who = strings.TrimPrefix(ev.Key, "person.")
	}
	switch {
	case before == 0 && n > 0:
		p.Bus.Publish(events.Event{Kind: events.PresenceArrived, Level: "info", Title: who + " ist nach Hause gekommen", Key: ev.Key})
	case before > 0 && n == 0:
		p.Bus.Publish(events.Event{Kind: events.PresenceLeft, Level: "info", Title: "Alle sind unterwegs", Body: who + " ist als Letzte(r) gegangen.", Key: ev.Key})
	}
}

// Package automation runs the household's simple rules: when something
// happens (a time, an event, a smart home change), if conditions hold, do
// actions (switch a device, notify, start/stop a container, dim the wall
// tablet, wait). Rules are kept on the server and run there.
package automation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"sync"
	"time"

	"aspectra.local/aspectrad/internal/events"
	"aspectra.local/aspectrad/internal/home"
	"aspectra.local/aspectrad/internal/store"
)

type Trigger struct {
	Type   string `json:"type"`             // time | event | state
	At     string `json:"at,omitempty"`     // time: "HH:MM"
	Days   []int  `json:"days,omitempty"`   // time: 0=Sunday … 6, empty = every day
	Event  string `json:"event,omitempty"`  // event: events.* kind
	Key    string `json:"key,omitempty"`    // event: only for this printer / container / sensor ("" = any)
	Entity string `json:"entity,omitempty"` // state
	To     string `json:"to,omitempty"`     // state: new value ("" = any change)
}

type Condition struct {
	Type   string  `json:"type"` // state | time | anyone_home | nobody_home | price_below
	Entity string  `json:"entity,omitempty"`
	Ct     float64 `json:"ct,omitempty"` // price_below: ct/kWh
	State  string  `json:"state,omitempty"`
	After  string  `json:"after,omitempty"`
	Before string  `json:"before,omitempty"`
}

type Action struct {
	Type      string         `json:"type"` // home | notify | container | wall | wait | updates_check | containers_update
	Entity    string         `json:"entity,omitempty"`
	Service   string         `json:"service,omitempty"`
	Data      map[string]any `json:"data,omitempty"`
	Title     string         `json:"title,omitempty"`
	Body      string         `json:"body,omitempty"`
	Container string         `json:"container,omitempty"`
	Op        string         `json:"op,omitempty"`   // start | stop | restart
	Wall      string         `json:"wall,omitempty"` // dim | wake
	Seconds   int            `json:"seconds,omitempty"`
	// containers_update: all with an update, or only these ("local/<name>", "<host id>/<name>")
	All     bool     `json:"all,omitempty"`
	Targets []string `json:"targets,omitempty"`
}

type Rule struct {
	ID         string      `json:"id"`
	Name       string      `json:"name"`
	Enabled    bool        `json:"enabled"`
	Trigger    Trigger     `json:"trigger"`
	Conditions []Condition `json:"conditions"`
	Actions    []Action    `json:"actions"`
}

type Run struct {
	At     int64  `json:"at"`
	Result string `json:"result"` // ok or the error
}

// What the actions use; the daemon passes its services.
type Deps struct {
	Home      *home.Service
	Notify    func(level, title, body string) error
	Container func(ctx context.Context, name, op string) error
	Wall      func(action string)
	Audit     func(action, target string, err error, detail string)
	AtHome    func() int             // people at home (Home Assistant persons)
	PriceNow  func() (float64, bool) // electricity price now, ct/kWh
	// updates: check for new images; update containers (returns a short summary)
	CheckUpdates     func(ctx context.Context) error
	UpdateContainers func(ctx context.Context, all bool, targets []string) (string, error)
}

type Engine struct {
	Store *store.Store
	Log   *slog.Logger
	Deps  Deps
	Now   func() time.Time // tests

	mu      sync.Mutex
	running map[string]bool
	fired   map[string]string // rule → minute it last fired (time triggers)
	runs    map[string]Run
}

func New(st *store.Store, log *slog.Logger, d Deps) *Engine {
	return &Engine{Store: st, Log: log, Deps: d, Now: time.Now, running: map[string]bool{}, fired: map[string]string{}, runs: map[string]Run{}}
}

func (e *Engine) Rules() []Rule {
	rs := []Rule{}
	json.Unmarshal([]byte(e.Store.Setting("automations", "[]")), &rs)
	for i := range rs { // the UI expects lists, never null
		if rs[i].Conditions == nil {
			rs[i].Conditions = []Condition{}
		}
		if rs[i].Actions == nil {
			rs[i].Actions = []Action{}
		}
		if rs[i].Trigger.Days == nil {
			rs[i].Trigger.Days = []int{}
		}
	}
	return rs
}

func (e *Engine) Runs() map[string]Run {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := map[string]Run{}
	for k, v := range e.runs {
		out[k] = v
	}
	return out
}

var (
	idRe      = regexp.MustCompile(`^[a-z0-9]{1,24}$`)
	hhmm      = regexp.MustCompile(`^([01]\d|2[0-3]):[0-5]\d$`)
	entityRe  = regexp.MustCompile(`^[a-z_]+\.[a-z0-9_]{1,200}$`)
	serviceRe = regexp.MustCompile(`^[a-z_]{1,40}$`)
	ctrRe     = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,127}$`)
	targetRe  = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}/[a-zA-Z0-9][a-zA-Z0-9_.-]{0,127}$`)
	eventKind = map[string]bool{events.PrintFinished: true, events.PrintFailed: true, events.PrintCooled: true, events.ContainerDied: true,
		events.ContainerUnhealthy: true, events.DiskFull: true, events.UpdateFailed: true, events.UpdateSucceeded: true, events.HostOffline: true,
		events.HostOnline: true, events.BackupFailed: true, events.BackupSucceeded: true, events.Motion: true, events.MonitorDown: true, events.MonitorUp: true,
		events.DiskHealth: true, events.UPSOnBattery: true, events.UPSLowBattery: true, events.UPSOnline: true, events.Doorbell: true,
		events.PresenceArrived: true, events.PresenceLeft: true, events.PriceCheapest: true, events.CleanupDone: true,
		events.TimerDone: true, events.AlarmRing: true, events.ParcelOut: true, events.ParcelDelivered: true, events.VMProblem: true, events.PrintMaintenance: true}
)

func validate(rs []Rule) error {
	if len(rs) > 50 {
		return errors.New("Höchstens 50 Automationen")
	}
	seen := map[string]bool{}
	for _, r := range rs {
		if !idRe.MatchString(r.ID) || seen[r.ID] {
			return errors.New("ungültige Automation")
		}
		seen[r.ID] = true
		if n := len([]rune(r.Name)); n == 0 || n > 60 {
			return errors.New("Name: 1–60 Zeichen")
		}
		t := r.Trigger
		switch t.Type {
		case "time":
			if !hhmm.MatchString(t.At) || len(t.Days) > 7 {
				return fmt.Errorf("„%s“: Uhrzeit als HH:MM angeben", r.Name)
			}
			for _, d := range t.Days {
				if d < 0 || d > 6 {
					return errors.New("ungültiger Wochentag")
				}
			}
		case "event":
			if !eventKind[t.Event] || len(t.Key) > 200 {
				return fmt.Errorf("„%s“: unbekanntes Ereignis", r.Name)
			}
		case "state":
			if !entityRe.MatchString(t.Entity) || len(t.To) > 100 {
				return fmt.Errorf("„%s“: Gerät wählen", r.Name)
			}
		default:
			return fmt.Errorf("„%s“: Auslöser wählen", r.Name)
		}
		if len(r.Conditions) > 10 || len(r.Actions) == 0 || len(r.Actions) > 10 {
			return fmt.Errorf("„%s“: 1–10 Aktionen", r.Name)
		}
		for _, c := range r.Conditions {
			switch c.Type {
			case "state":
				if !entityRe.MatchString(c.Entity) || len(c.State) > 100 {
					return errors.New("ungültige Bedingung")
				}
			case "time":
				if !hhmm.MatchString(c.After) || !hhmm.MatchString(c.Before) {
					return errors.New("Zeitfenster als HH:MM angeben")
				}
			case "anyone_home", "nobody_home":
			case "price_below":
				if c.Ct <= 0 || c.Ct > 200 {
					return errors.New("Strompreis-Grenze: 0–200 ct/kWh")
				}
			default:
				return errors.New("ungültige Bedingung")
			}
		}
		for _, a := range r.Actions {
			switch a.Type {
			case "home":
				if !entityRe.MatchString(a.Entity) || !serviceRe.MatchString(a.Service) {
					return errors.New("Aktion: Gerät und Befehl wählen")
				}
			case "notify":
				if a.Title == "" || len(a.Title) > 200 || len(a.Body) > 1000 {
					return errors.New("Aktion: Titel der Benachrichtigung angeben")
				}
			case "container":
				if !ctrRe.MatchString(a.Container) || (a.Op != "start" && a.Op != "stop" && a.Op != "restart") {
					return errors.New("Aktion: Container und Aktion wählen")
				}
			case "wall":
				if a.Wall != "dim" && a.Wall != "wake" {
					return errors.New("Aktion: Wandtablet abdunkeln oder wecken")
				}
			case "wait":
				if a.Seconds < 1 || a.Seconds > 3600 {
					return errors.New("Warten: 1 Sekunde bis 1 Stunde")
				}
			case "updates_check":
			case "containers_update":
				if !a.All && len(a.Targets) == 0 {
					return errors.New("Aktion: Container zum Aktualisieren wählen")
				}
				if len(a.Targets) > 200 {
					return errors.New("Aktion: zu viele Container")
				}
				for _, t := range a.Targets {
					if !targetRe.MatchString(t) {
						return errors.New("Aktion: ungültiger Container")
					}
				}
			default:
				return errors.New("unbekannte Aktion")
			}
		}
	}
	return nil
}

func (e *Engine) Save(rs []Rule) error {
	if rs == nil {
		rs = []Rule{}
	}
	for i := range rs {
		if rs[i].Conditions == nil {
			rs[i].Conditions = []Condition{}
		}
	}
	if err := validate(rs); err != nil {
		return err
	}
	b, _ := json.Marshal(rs)
	return e.Store.SetSetting("automations", string(b))
}

// Start checks time triggers every 20 s (each fires once per minute).
func (e *Engine) Start(ctx context.Context) {
	go func() {
		t := time.NewTicker(20 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				e.tick()
			}
		}
	}()
}

func (e *Engine) tick() {
	now := e.Now()
	minute := now.Format("2006-01-02 15:04")
	for _, r := range e.Rules() {
		if !r.Enabled || r.Trigger.Type != "time" || r.Trigger.At != now.Format("15:04") {
			continue
		}
		if len(r.Trigger.Days) > 0 && !containsInt(r.Trigger.Days, int(now.Weekday())) {
			continue
		}
		e.mu.Lock()
		done := e.fired[r.ID] == minute
		e.fired[r.ID] = minute
		e.mu.Unlock()
		if !done {
			e.start(r, events.Event{Kind: "time", Title: r.Name})
		}
	}
}

// Handle is the bus listener for event and state triggers.
func (e *Engine) Handle(ev events.Event) {
	for _, r := range e.Rules() {
		if !r.Enabled {
			continue
		}
		t := r.Trigger
		switch {
		case t.Type == "event" && ev.Kind == t.Event && (t.Key == "" || strings.EqualFold(t.Key, ev.Key)):
		case t.Type == "state" && ev.Kind == events.HomeState && ev.Key == t.Entity && (t.To == "" || ev.Data["to"] == t.To):
		default:
			continue
		}
		e.start(r, ev)
	}
}

// RunNow runs a rule by hand (test button), conditions included.
func (e *Engine) RunNow(id string) error {
	for _, r := range e.Rules() {
		if r.ID == id {
			e.start(r, events.Event{Kind: "manual", Title: r.Name})
			return nil
		}
	}
	return errors.New("Automation nicht gefunden")
}

func (e *Engine) start(r Rule, ev events.Event) {
	e.mu.Lock()
	if e.running[r.ID] {
		e.mu.Unlock()
		return // still busy (e.g. waiting): no second run on top
	}
	e.running[r.ID] = true
	e.mu.Unlock()
	go func() {
		err := e.run(r, ev)
		res := "ok"
		if err != nil {
			res = err.Error()
			if err == errSkipped {
				res = "Bedingung nicht erfüllt"
			}
		}
		e.mu.Lock()
		delete(e.running, r.ID)
		e.runs[r.ID] = Run{At: e.Now().Unix(), Result: res}
		e.mu.Unlock()
		if err != errSkipped && e.Deps.Audit != nil {
			e.Deps.Audit("automation.run", r.Name, err, ev.Kind)
		}
	}()
}

var errSkipped = errors.New("skipped")

func (e *Engine) conditions(r Rule) bool {
	now := e.Now().Format("15:04")
	for _, c := range r.Conditions {
		switch c.Type {
		case "state":
			if e.Deps.Home == nil || e.Deps.Home.StateOf(c.Entity) != c.State {
				return false
			}
		case "time":
			in := now >= c.After && now < c.Before
			if c.After > c.Before { // over midnight
				in = now >= c.After || now < c.Before
			}
			if !in {
				return false
			}
		case "anyone_home", "nobody_home":
			if e.Deps.AtHome == nil || (e.Deps.AtHome() > 0) != (c.Type == "anyone_home") {
				return false
			}
		case "price_below":
			ct, ok := 0.0, false
			if e.Deps.PriceNow != nil {
				ct, ok = e.Deps.PriceNow()
			}
			if !ok || ct >= c.Ct {
				return false
			}
		}
	}
	return true
}

func fill(s string, ev events.Event) string {
	return strings.NewReplacer("{title}", ev.Title, "{body}", ev.Body, "{key}", ev.Key).Replace(s)
}

func (e *Engine) run(r Rule, ev events.Event) error {
	if !e.conditions(r) {
		return errSkipped
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Hour)
	defer cancel()
	for i, a := range r.Actions {
		var err error
		switch a.Type {
		case "home":
			if e.Deps.Home == nil {
				err = errors.New("aspectra Home ist nicht eingerichtet")
			} else {
				_, err = e.Deps.Home.Call(ctx, a.Entity, home.Command{Service: a.Service, Data: a.Data})
			}
		case "notify":
			err = e.Deps.Notify("info", fill(a.Title, ev), fill(a.Body, ev))
		case "container":
			err = e.Deps.Container(ctx, a.Container, a.Op)
		case "wall":
			e.Deps.Wall(a.Wall)
		case "wait":
			select {
			case <-time.After(time.Duration(a.Seconds) * time.Second):
			case <-ctx.Done():
				err = ctx.Err()
			}
		case "updates_check":
			if e.Deps.CheckUpdates == nil {
				err = errors.New("Update-Prüfung nicht verfügbar")
			} else {
				err = e.Deps.CheckUpdates(ctx)
			}
		case "containers_update":
			if e.Deps.UpdateContainers == nil {
				err = errors.New("Container-Updates nicht verfügbar")
			} else {
				var sum string
				sum, err = e.Deps.UpdateContainers(ctx, a.All, a.Targets)
				if err == nil && e.Deps.Audit != nil {
					e.Deps.Audit("containers.update", r.Name, nil, sum)
				}
			}
		}
		if err != nil {
			return fmt.Errorf("Schritt %d: %v", i+1, err)
		}
	}
	return nil
}

func containsInt(l []int, x int) bool {
	for _, v := range l {
		if v == x {
			return true
		}
	}
	return false
}

package household

// Timers and alarms for the wall tablet. They live on the server, so every
// tablet shows the same timers and rings at the same moment; whoever stops it
// on one tablet stops it everywhere.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"aspectra.local/aspectrad/internal/events"
	"aspectra.local/aspectrad/internal/store"
)

type Timer struct {
	ID      string `json:"id"`
	Label   string `json:"label"`
	Seconds int    `json:"seconds"` // full length
	Ends    int64  `json:"ends"`    // unix ms; 0 while paused
	Left    int64  `json:"left"`    // ms left while paused
	Ringing bool   `json:"ringing"`
	By      string `json:"by"`
}

type Alarm struct {
	ID      string `json:"id"`
	Label   string `json:"label"`
	At      string `json:"at"`   // HH:MM
	Days    []int  `json:"days"` // 0 = Sunday; empty = once
	Enabled bool   `json:"enabled"`
	Sound   string `json:"sound"` // chime | beep | soft
	// state
	Ringing bool  `json:"ringing"`
	Snooze  int64 `json:"snooze"` // unix ms of the snoozed ring, 0 = none
	Last    int64 `json:"last"`   // unix s of the last scheduled ring (once per minute)
	RingAt  int64 `json:"ringAt"` // unix s the current ringing started
}

type clockState struct {
	Timers []Timer `json:"timers"`
	Alarms []Alarm `json:"alarms"`
}

type Clock struct {
	St  *store.Store
	Hub Publisher
	Bus *events.Bus
	Now func() time.Time
	mu  sync.Mutex
}

func (c *Clock) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

func (c *Clock) load() clockState {
	s := clockState{}
	json.Unmarshal([]byte(c.St.Setting("clock", "{}")), &s)
	if s.Timers == nil {
		s.Timers = []Timer{}
	}
	if s.Alarms == nil {
		s.Alarms = []Alarm{}
	}
	return s
}

func (c *Clock) save(s clockState) error {
	b, _ := json.Marshal(s)
	if err := c.St.SetSetting("clock", string(b)); err != nil {
		return err
	}
	if c.Hub != nil {
		c.Hub.Publish("clock", s)
	}
	return nil
}

// State returns all timers and alarms.
func (c *Clock) State() clockState {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.load()
}

func newID() string {
	b := make([]byte, 6)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func cleanLabel(s string) string {
	s = strings.TrimSpace(strings.NewReplacer("\n", " ", "\r", " ").Replace(s))
	if r := []rune(s); len(r) > 40 {
		s = string(r[:40])
	}
	return s
}

// StartTimer adds a running timer.
func (c *Clock) StartTimer(label string, seconds int, by string) (Timer, error) {
	if seconds < 1 || seconds > 24*3600 {
		return Timer{}, errors.New("Dauer: 1 Sekunde bis 24 Stunden")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	s := c.load()
	if len(s.Timers) >= 20 {
		return Timer{}, errors.New("Höchstens 20 Timer")
	}
	t := Timer{ID: newID(), Label: cleanLabel(label), Seconds: seconds, Ends: c.now().UnixMilli() + int64(seconds)*1000, By: by}
	s.Timers = append(s.Timers, t)
	return t, c.save(s)
}

// TimerAction: pause, resume, add (60 s), stop (removes it, also when ringing).
func (c *Clock) TimerAction(id, action string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := c.load()
	i := slices.IndexFunc(s.Timers, func(t Timer) bool { return t.ID == id })
	if i < 0 {
		return errors.New("Timer nicht gefunden")
	}
	t, now := &s.Timers[i], c.now().UnixMilli()
	switch action {
	case "stop":
		s.Timers = slices.Delete(s.Timers, i, i+1)
	case "pause":
		if t.Ends > 0 && !t.Ringing {
			t.Left, t.Ends = max(t.Ends-now, 0), 0
		}
	case "resume":
		if t.Ends == 0 {
			t.Ends, t.Left = now+t.Left, 0
		}
	case "add":
		if t.Ringing {
			t.Ringing, t.Ends = false, now+60_000
		} else if t.Ends > 0 {
			t.Ends += 60_000
		} else {
			t.Left += 60_000
		}
		t.Seconds += 60
	default:
		return errors.New("unbekannte Aktion")
	}
	return c.save(s)
}

var hhmmRe = regexp.MustCompile(`^([01]\d|2[0-3]):[0-5]\d$`).MatchString

// SaveAlarms replaces the alarm list (the ringing state of kept alarms stays).
func (c *Clock) SaveAlarms(in []Alarm) ([]Alarm, error) {
	if len(in) > 20 {
		return nil, errors.New("Höchstens 20 Wecker")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	s := c.load()
	old := map[string]Alarm{}
	for _, a := range s.Alarms {
		old[a.ID] = a
	}
	out := make([]Alarm, 0, len(in))
	for _, a := range in {
		if !hhmmRe(a.At) {
			return nil, errors.New("Weckzeit als HH:MM angeben")
		}
		for _, d := range a.Days {
			if d < 0 || d > 6 {
				return nil, errors.New("Ungültiger Wochentag")
			}
		}
		if a.Sound != "beep" && a.Sound != "soft" {
			a.Sound = "chime"
		}
		if a.ID == "" {
			a.ID = newID()
		}
		a.Label = cleanLabel(a.Label)
		slices.Sort(a.Days)
		a.Days = slices.Compact(a.Days)
		if o, ok := old[a.ID]; ok && a.Enabled {
			a.Ringing, a.Snooze, a.Last, a.RingAt = o.Ringing, o.Snooze, o.Last, o.RingAt
		} else {
			a.Ringing, a.Snooze = false, 0
			a.Last = o.Last
		}
		out = append(out, a)
	}
	s.Alarms = out
	return out, c.save(s)
}

// AlarmAction: stop or snooze (9 minutes) a ringing alarm.
func (c *Clock) AlarmAction(id, action string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := c.load()
	i := slices.IndexFunc(s.Alarms, func(a Alarm) bool { return a.ID == id })
	if i < 0 {
		return errors.New("Wecker nicht gefunden")
	}
	a := &s.Alarms[i]
	switch action {
	case "stop":
		a.Ringing, a.Snooze = false, 0
		if len(a.Days) == 0 {
			a.Enabled = false // one-off alarm is done
		}
	case "snooze":
		a.Ringing, a.Snooze = false, c.now().Add(9*time.Minute).UnixMilli()
	default:
		return errors.New("unbekannte Aktion")
	}
	return c.save(s)
}

// tick rings timers that ran out and alarms whose time came.
func (c *Clock) tick() {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := c.load()
	now := c.now()
	ms := now.UnixMilli()
	changed := false
	var rang []events.Event
	for i := range s.Timers {
		t := &s.Timers[i]
		if !t.Ringing && t.Ends > 0 && t.Ends <= ms {
			t.Ringing, changed = true, true
			title := "Timer abgelaufen"
			if t.Label != "" {
				title = t.Label + " – Timer abgelaufen"
			}
			rang = append(rang, events.Event{Kind: events.TimerDone, Level: "info", Title: title, Body: "Der Timer ist abgelaufen.", Key: t.ID})
		}
		// a timer nobody stops rings for 10 minutes, then it goes away
		if t.Ringing && t.Ends > 0 && ms-t.Ends > 10*60_000 {
			t.Ends, changed = -1, true
		}
	}
	s.Timers = slices.DeleteFunc(s.Timers, func(t Timer) bool { return t.Ends < 0 })
	hm := now.Format("15:04")
	for i := range s.Alarms {
		a := &s.Alarms[i]
		if !a.Enabled {
			continue
		}
		due := false
		if a.Snooze > 0 && a.Snooze <= ms {
			due, a.Snooze = true, 0
		}
		if a.At == hm && now.Unix()-a.Last >= 60 && (len(a.Days) == 0 || slices.Contains(a.Days, int(now.Weekday()))) {
			due, a.Last = true, now.Unix()
		}
		if due && !a.Ringing {
			a.Ringing, a.RingAt, changed = true, now.Unix(), true
			title := "Wecker " + a.At
			if a.Label != "" {
				title = a.Label + " – " + a.At
			}
			rang = append(rang, events.Event{Kind: events.AlarmRing, Level: "info", Title: title, Body: "Der Wecker klingelt.", Key: a.ID})
		}
		// rings for 15 minutes at most
		if a.Ringing && now.Unix()-a.RingAt > 15*60 {
			a.Ringing, changed = false, true
			if len(a.Days) == 0 {
				a.Enabled = false
			}
		}
	}
	if changed {
		c.save(s)
	}
	if c.Bus != nil {
		for _, e := range rang {
			c.Bus.Publish(e)
		}
	}
}

func (c *Clock) Start(ctx context.Context) {
	go func() {
		t := time.NewTicker(time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				c.tick()
			}
		}
	}()
}

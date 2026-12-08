package household

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"aspectra.local/aspectrad/internal/store"
)

// Chore: a recurring household task (every n days, or on chosen weekdays).
type Chore struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Every    int    `json:"every"` // days; ignored when Days is set
	Days     []int  `json:"days"`  // 0 = Sunday
	Assignee string `json:"assignee"`
	Points   int    `json:"points"`
	LastDone int64  `json:"lastDone"`
	LastBy   string `json:"lastBy"`
	// computed
	Due       bool `json:"due"`
	Overdue   int  `json:"overdue"` // days late
	DoneToday bool `json:"doneToday"`
}

type stored struct {
	Chore
	PrevDone int64  `json:"prevDone"`
	PrevBy   string `json:"prevBy"`
}

type Done struct {
	Chore  string `json:"chore"`
	By     string `json:"by"`
	At     int64  `json:"at"`
	Points int    `json:"points"`
}

type Chores struct {
	St  *store.Store
	Now func() time.Time
	mu  sync.Mutex
}

func (c *Chores) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

func (c *Chores) load() []stored {
	var out []stored
	json.Unmarshal([]byte(c.St.Setting("chores", "[]")), &out)
	return out
}

func (c *Chores) save(l []stored) error {
	b, _ := json.Marshal(l)
	return c.St.SetSetting("chores", string(b))
}

func dayStart(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, t.Location())
}

func (c *Chores) judge(s stored) Chore {
	ch := s.Chore
	today := dayStart(c.now())
	last := time.Time{}
	if ch.LastDone > 0 {
		last = dayStart(time.Unix(ch.LastDone, 0).In(today.Location()))
	}
	ch.DoneToday = !last.IsZero() && last.Equal(today)
	if len(ch.Days) > 0 {
		ch.Due = slices.Contains(ch.Days, int(today.Weekday())) && !ch.DoneToday
		return ch
	}
	if last.IsZero() {
		ch.Due = true
		return ch
	}
	next := last.AddDate(0, 0, max(ch.Every, 1))
	if !today.Before(next) {
		ch.Due = true
		ch.Overdue = int(today.Sub(next).Hours() / 24)
	}
	return ch
}

// List returns the chores (due first) and this week's points per person.
func (c *Chores) List() ([]Chore, map[string]int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := []Chore{}
	for _, s := range c.load() {
		out = append(out, c.judge(s))
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Due != out[j].Due {
			return out[i].Due
		}
		return out[i].Overdue > out[j].Overdue
	})
	return out, c.scores()
}

func (c *Chores) log() []Done {
	var l []Done
	json.Unmarshal([]byte(c.St.Setting("chores.log", "[]")), &l)
	return l
}

func (c *Chores) scores() map[string]int {
	week := dayStart(c.now())
	week = week.AddDate(0, 0, -((int(week.Weekday()) + 6) % 7)) // Monday
	out := map[string]int{}
	for _, d := range c.log() {
		if d.At >= week.Unix() && d.By != "" {
			out[d.By] += d.Points
		}
	}
	return out
}

// Save replaces the chore list (keeping what was done).
func (c *Chores) Save(in []Chore) error {
	if len(in) > 100 {
		return errors.New("Höchstens 100 Aufgaben")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	old := map[string]stored{}
	for _, s := range c.load() {
		old[s.ID] = s
	}
	out := []stored{}
	for _, x := range in {
		x.Title = strings.TrimSpace(x.Title)
		if x.Title == "" || len([]rune(x.Title)) > 60 || len([]rune(x.Assignee)) > 30 {
			return errors.New("Aufgabe: Titel 1–60 Zeichen")
		}
		if x.Every < 1 || x.Every > 365 {
			x.Every = 7
		}
		for _, d := range x.Days {
			if d < 0 || d > 6 {
				return errors.New("Ungültiger Wochentag")
			}
		}
		if x.Points < 0 || x.Points > 100 {
			x.Points = 1
		}
		if x.ID == "" {
			b := make([]byte, 5)
			rand.Read(b)
			x.ID = hex.EncodeToString(b)
		}
		s := stored{Chore: Chore{ID: x.ID, Title: x.Title, Every: x.Every, Days: x.Days, Assignee: strings.TrimSpace(x.Assignee), Points: x.Points}}
		if o, ok := old[x.ID]; ok {
			s.LastDone, s.LastBy, s.PrevDone, s.PrevBy = o.LastDone, o.LastBy, o.PrevDone, o.PrevBy
		}
		if s.Days == nil {
			s.Days = []int{}
		}
		out = append(out, s)
	}
	return c.save(out)
}

// MarkDone checks a chore off (by: who did it); undo restores the previous state.
func (c *Chores) MarkDone(id, by string, undo bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	l := c.load()
	i := slices.IndexFunc(l, func(s stored) bool { return s.ID == id })
	if i < 0 {
		return errors.New("Aufgabe nicht gefunden")
	}
	by = strings.TrimSpace(by)
	if len([]rune(by)) > 30 {
		by = string([]rune(by)[:30])
	}
	log := c.log()
	now := c.now()
	if undo {
		l[i].LastDone, l[i].LastBy = l[i].PrevDone, l[i].PrevBy
		for j := len(log) - 1; j >= 0; j-- {
			if log[j].Chore == id {
				log = slices.Delete(log, j, j+1)
				break
			}
		}
	} else {
		l[i].PrevDone, l[i].PrevBy = l[i].LastDone, l[i].LastBy
		l[i].LastDone, l[i].LastBy = now.Unix(), by
		log = append(log, Done{Chore: id, By: by, At: now.Unix(), Points: l[i].Points})
	}
	cut := now.AddDate(0, 0, -60).Unix()
	log = slices.DeleteFunc(log, func(d Done) bool { return d.At < cut })
	b, _ := json.Marshal(log)
	c.St.SetSetting("chores.log", string(b))
	return c.save(l)
}

// Meals: what is cooked on which day.
type Meal struct {
	Date   string `json:"date"` // YYYY-MM-DD
	Lunch  string `json:"lunch"`
	Dinner string `json:"dinner"`
}

type Meals struct {
	St  *store.Store
	Now func() time.Time
	mu  sync.Mutex
}

func (m *Meals) all() map[string]Meal {
	out := map[string]Meal{}
	json.Unmarshal([]byte(m.St.Setting("meals", "{}")), &out)
	return out
}

// Week returns n days from a date (empty days included).
func (m *Meals) Days(from time.Time, n int) []Meal {
	all := m.all()
	out := []Meal{}
	for i := 0; i < n; i++ {
		d := from.AddDate(0, 0, i).Format("2006-01-02")
		x := all[d]
		x.Date = d
		out = append(out, x)
	}
	return out
}

func (m *Meals) Set(x Meal) error {
	if _, err := time.Parse("2006-01-02", x.Date); err != nil || len([]rune(x.Lunch)) > 80 || len([]rune(x.Dinner)) > 80 {
		return errors.New("Ungültiges Datum oder zu langer Text")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	all := m.all()
	x.Lunch, x.Dinner = strings.TrimSpace(x.Lunch), strings.TrimSpace(x.Dinner)
	if x.Lunch == "" && x.Dinner == "" {
		delete(all, x.Date)
	} else {
		all[x.Date] = x
	}
	now := time.Now()
	if m.Now != nil {
		now = m.Now()
	}
	for k := range all { // keep two months back
		if kt, err := time.Parse("2006-01-02", k); err == nil && kt.Before(now.AddDate(0, -2, 0)) {
			delete(all, k)
		}
	}
	b, _ := json.Marshal(all)
	return m.St.SetSetting("meals", string(b))
}

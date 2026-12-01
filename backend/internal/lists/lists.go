// Package lists holds the household's shared shopping lists and notes, shown
// on the wall tablet and in the phone shell. Every change is broadcast so all
// screens update at once.
package lists

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"aspectra.local/aspectrad/internal/store"
)

const settingKey = "lists"

type Item struct {
	ID   string `json:"id"`
	Text string `json:"text"`
	Done bool   `json:"done"`
	By   string `json:"by,omitempty"`
	At   int64  `json:"at"`
}

type List struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Kind    string `json:"kind"` // shopping | notes
	Note    string `json:"note,omitempty"`
	Items   []Item `json:"items"`
	Updated int64  `json:"updated"`
}

type Service struct {
	st       *store.Store
	mu       sync.Mutex
	OnChange func(List, bool) // list, deleted
	Now      func() time.Time
}

var ErrNotFound = errors.New("Liste nicht gefunden")

func New(st *store.Store) *Service { return &Service{st: st, Now: time.Now} }

func newID() string {
	b := make([]byte, 6)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func (s *Service) load() []List {
	raw := s.st.Setting(settingKey, "")
	if raw == "" {
		return []List{{ID: "einkauf", Name: "Einkaufsliste", Kind: "shopping", Items: []Item{}}, {ID: "notizen", Name: "Notizen", Kind: "notes", Items: []Item{}}}
	}
	var out []List
	json.Unmarshal([]byte(raw), &out)
	return out
}

func (s *Service) All() []List {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.load()
}

func clean(s string, max int) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" || len([]rune(s)) > max {
		return "", errors.New("Text: 1–" + itoa(max) + " Zeichen")
	}
	return s, nil
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

// change loads, edits one list (fn) and saves.
func (s *Service) change(id string, fn func(*List) error) (List, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	all := s.load()
	i := slices.IndexFunc(all, func(l List) bool { return l.ID == id })
	if i < 0 {
		return List{}, ErrNotFound
	}
	if err := fn(&all[i]); err != nil {
		return List{}, err
	}
	all[i].Updated = s.Now().Unix()
	if err := s.save(all); err != nil {
		return List{}, err
	}
	if s.OnChange != nil {
		s.OnChange(all[i], false)
	}
	return all[i], nil
}

func (s *Service) save(all []List) error {
	b, _ := json.Marshal(all)
	return s.st.SetSetting(settingKey, string(b))
}

func (s *Service) Create(name, kind string) (List, error) {
	name, err := clean(name, 40)
	if err != nil {
		return List{}, err
	}
	if kind != "shopping" && kind != "notes" {
		return List{}, errors.New("Ungültige Art")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	all := s.load()
	if len(all) >= 20 {
		return List{}, errors.New("Höchstens 20 Listen")
	}
	l := List{ID: newID(), Name: name, Kind: kind, Items: []Item{}, Updated: s.Now().Unix()}
	if err := s.save(append(all, l)); err != nil {
		return List{}, err
	}
	if s.OnChange != nil {
		s.OnChange(l, false)
	}
	return l, nil
}

func (s *Service) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	all := s.load()
	i := slices.IndexFunc(all, func(l List) bool { return l.ID == id })
	if i < 0 {
		return ErrNotFound
	}
	l := all[i]
	if err := s.save(slices.Delete(all, i, i+1)); err != nil {
		return err
	}
	if s.OnChange != nil {
		s.OnChange(l, true)
	}
	return nil
}

// Update renames a list and/or sets its note (nil = unchanged).
func (s *Service) Update(id string, name, note *string) (List, error) {
	return s.change(id, func(l *List) error {
		if name != nil {
			n, err := clean(*name, 40)
			if err != nil {
				return err
			}
			l.Name = n
		}
		if note != nil {
			if len([]rune(*note)) > 5000 {
				return errors.New("Notiz: höchstens 5000 Zeichen")
			}
			l.Note = *note
		}
		return nil
	})
}

func (s *Service) AddItem(id, text, by string) (List, error) {
	text, err := clean(text, 120)
	if err != nil {
		return List{}, err
	}
	return s.change(id, func(l *List) error {
		if len(l.Items) >= 200 {
			return errors.New("Höchstens 200 Einträge")
		}
		// the same thing again: bring it back instead of a duplicate
		for i, it := range l.Items {
			if strings.EqualFold(it.Text, text) {
				l.Items[i].Done, l.Items[i].At = false, s.Now().Unix()
				return nil
			}
		}
		l.Items = append(l.Items, Item{ID: newID(), Text: text, By: by, At: s.Now().Unix()})
		return nil
	})
}

func (s *Service) SetItem(id, item string, text *string, done *bool) (List, error) {
	return s.change(id, func(l *List) error {
		i := slices.IndexFunc(l.Items, func(x Item) bool { return x.ID == item })
		if i < 0 {
			return ErrNotFound
		}
		if text != nil {
			t, err := clean(*text, 120)
			if err != nil {
				return err
			}
			l.Items[i].Text = t
		}
		if done != nil {
			l.Items[i].Done = *done
		}
		return nil
	})
}

func (s *Service) RemoveItem(id, item string) (List, error) {
	return s.change(id, func(l *List) error {
		l.Items = slices.DeleteFunc(l.Items, func(x Item) bool { return x.ID == item })
		return nil
	})
}

func (s *Service) ClearDone(id string) (List, error) {
	return s.change(id, func(l *List) error {
		l.Items = slices.DeleteFunc(l.Items, func(x Item) bool { return x.Done })
		return nil
	})
}

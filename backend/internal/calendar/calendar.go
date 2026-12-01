package calendar

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"aspectra.local/aspectrad/internal/store"
)

const settingKey = "calendar.sources"
const mask = "••••"

// Source is an iCal subscription. URL and password may carry secrets
// (Google's private address, Nextcloud app passwords); they stay on the server.
type Source struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Kind     string `json:"kind"` // calendar | waste
	URL      string `json:"url"`
	User     string `json:"user,omitempty"`
	Password string `json:"password,omitempty"`
	Color    string `json:"color,omitempty"`
}

type cached struct {
	at  time.Time
	evs []vevent
	err error
}

type Service struct {
	st    *store.Store
	hc    *http.Client
	mu    sync.Mutex
	cache map[string]cached
	TTL   time.Duration
	Local *time.Location
}

func New(st *store.Store) *Service {
	return &Service{st: st, hc: &http.Client{Timeout: 20 * time.Second}, cache: map[string]cached{}, TTL: 15 * time.Minute, Local: time.Local}
}

func (s *Service) Sources() []Source {
	var out []Source
	json.Unmarshal([]byte(s.st.Setting(settingKey, "[]")), &out)
	return out
}

// maskURL keeps scheme and host and hides the rest.
func maskURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return mask
	}
	return u.Scheme + "://" + u.Host + "/" + mask
}

func (s *Service) Public() []Source {
	out := s.Sources()
	for i := range out {
		out[i].URL = maskURL(out[i].URL)
		if out[i].Password != "" {
			out[i].Password = mask
		}
	}
	return out
}

var (
	idRe    = regexp.MustCompile(`^[a-z0-9]{4,16}$`)
	colorRe = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
)

func (s *Service) Save(in []Source) ([]Source, error) {
	old := map[string]Source{}
	for _, x := range s.Sources() {
		old[x.ID] = x
	}
	if len(in) > 20 {
		return nil, errors.New("Höchstens 20 Kalender")
	}
	seen := map[string]bool{}
	for i := range in {
		x := &in[i]
		x.Name = strings.TrimSpace(x.Name)
		x.URL = strings.TrimSpace(x.URL)
		if !idRe.MatchString(x.ID) || seen[x.ID] {
			return nil, errors.New("Ungültige ID")
		}
		seen[x.ID] = true
		if x.Name == "" || len([]rune(x.Name)) > 40 {
			return nil, errors.New("Name: 1–40 Zeichen")
		}
		if x.Kind != "calendar" && x.Kind != "waste" {
			return nil, errors.New("Ungültige Art")
		}
		if x.Color != "" && !colorRe.MatchString(x.Color) {
			return nil, errors.New("Ungültige Farbe")
		}
		if o, ok := old[x.ID]; ok {
			if x.URL == maskURL(o.URL) {
				x.URL = o.URL
			}
			if x.Password == mask {
				x.Password = o.Password
			}
		}
		if strings.HasPrefix(x.URL, "webcal://") {
			x.URL = "https://" + strings.TrimPrefix(x.URL, "webcal://")
		}
		u, err := url.Parse(x.URL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
			return nil, fmt.Errorf("„%s“: Adresse muss mit https:// oder webcal:// beginnen", x.Name)
		}
	}
	b, _ := json.Marshal(in)
	if err := s.st.SetSetting(settingKey, string(b)); err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.cache = map[string]cached{}
	s.mu.Unlock()
	return s.Public(), nil
}

func (s *Service) fetch(ctx context.Context, src Source) ([]vevent, error) {
	s.mu.Lock()
	c, ok := s.cache[src.ID]
	s.mu.Unlock()
	if ok && time.Since(c.at) < s.TTL {
		return c.evs, c.err
	}
	req, err := http.NewRequestWithContext(ctx, "GET", src.URL, nil)
	if err != nil {
		return nil, err
	}
	if src.User != "" {
		req.SetBasicAuth(src.User, src.Password)
	}
	req.Header.Set("Accept", "text/calendar")
	req.Header.Set("User-Agent", "aspectraOS")
	var evs []vevent
	resp, err := s.hc.Do(req)
	if err != nil {
		err = errors.New("nicht erreichbar")
	} else {
		defer resp.Body.Close()
		switch {
		case resp.StatusCode == 401 || resp.StatusCode == 403:
			err = errors.New("Zugang abgelehnt")
		case resp.StatusCode != 200:
			err = fmt.Errorf("Status %d", resp.StatusCode)
		default:
			evs = parseICS(io.LimitReader(resp.Body, 8<<20), s.Local)
		}
	}
	if err != nil && ok && c.err == nil {
		evs, err = c.evs, nil // keep the last good copy when the server hiccups
	}
	s.mu.Lock()
	s.cache[src.ID] = cached{time.Now(), evs, err}
	s.mu.Unlock()
	return evs, err
}

type Problem struct {
	Source string `json:"source"`
	Error  string `json:"error"`
}

// Events of all sources (or one kind) in [from, to), sorted by start.
func (s *Service) Events(ctx context.Context, kind string, from, to time.Time) ([]Event, []Problem) {
	var out []Event
	var problems []Problem
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, src := range s.Sources() {
		if kind != "" && src.Kind != kind {
			continue
		}
		wg.Add(1)
		go func(src Source) {
			defer wg.Done()
			evs, err := s.fetch(ctx, src)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				problems = append(problems, Problem{src.Name, err.Error()})
				return
			}
			for _, e := range expand(evs, from, to) {
				e.Source, e.Color = src.Name, src.Color
				if src.Kind == "waste" {
					e.Waste = WasteKind(e.Title)
					if e.Waste == "" {
						e.Waste = "other"
					}
				}
				out = append(out, e)
			}
		}(src)
	}
	wg.Wait()
	slices.SortFunc(out, func(a, b Event) int {
		if c := a.Start.Compare(b.Start); c != 0 {
			return c
		}
		return strings.Compare(a.Title, b.Title)
	})
	return out, problems
}

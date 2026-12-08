package household

// Departures from a stop via a transport.rest-compatible service (FPTF over
// HAFAS): the public one for Berlin/Brandenburg, or your own instance (e.g.
// db-rest). The address is set under Settings → Zuhause; only the stop's
// name or ID goes out.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"aspectra.local/aspectrad/internal/store"
)

type Stop struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type Departure struct {
	Line      string    `json:"line"`
	Product   string    `json:"product"` // bus | tram | subway | suburban | regional | regionalExpress | national | nationalExpress | ferry | taxi
	Direction string    `json:"direction"`
	When      time.Time `json:"when"`
	Planned   time.Time `json:"planned"`
	Delay     int       `json:"delay"` // seconds
	Platform  string    `json:"platform,omitempty"`
	Cancelled bool      `json:"cancelled"`
}

type Transit struct {
	St    *store.Store
	HTTP  *http.Client
	mu    sync.Mutex
	cache map[string]cachedDeps
}

type cachedDeps struct {
	at   time.Time
	deps []Departure
	err  error
}

var stopIDRe = regexp.MustCompile(`^[0-9]{1,12}$`)

func (t *Transit) client() *http.Client {
	if t.HTTP != nil {
		return t.HTTP
	}
	return &http.Client{Timeout: 15 * time.Second}
}

// API: the configured service address ("" = not set up).
func (t *Transit) API() string { return t.St.Setting("transit.api", "") }

var Presets = map[string]string{"vbb": "https://v6.vbb.transport.rest", "bvg": "https://v6.bvg.transport.rest"}

func (t *Transit) SetAPI(raw string) error {
	raw = strings.TrimRight(strings.TrimSpace(raw), "/")
	if raw != "" {
		u, err := url.Parse(raw)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil || u.RawQuery != "" {
			return errors.New("Adresse wie https://v6.vbb.transport.rest")
		}
	}
	t.mu.Lock()
	t.cache = nil
	t.mu.Unlock()
	return t.St.SetSetting("transit.api", raw)
}

func (t *Transit) get(ctx context.Context, path string, q url.Values, out any) error {
	api := t.API()
	if api == "" {
		return errors.New("Noch kein Fahrplan-Dienst eingestellt (Einstellungen → Zuhause)")
	}
	req, _ := http.NewRequestWithContext(ctx, "GET", api+path+"?"+q.Encode(), nil)
	req.Header.Set("User-Agent", "aspectraOS")
	resp, err := t.client().Do(req)
	if err != nil {
		return errors.New("Fahrplan-Dienst nicht erreichbar")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("Fahrplan-Dienst: Antwort %d", resp.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(out)
}

// Search finds stops by name.
func (t *Transit) Search(ctx context.Context, q string) ([]Stop, error) {
	if len([]rune(q)) < 2 || len(q) > 80 {
		return []Stop{}, nil
	}
	var raw []struct {
		Type string `json:"type"`
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	if err := t.get(ctx, "/locations", url.Values{"query": {q}, "results": {"8"}, "poi": {"false"}, "addresses": {"false"}}, &raw); err != nil {
		return nil, err
	}
	out := []Stop{}
	for _, r := range raw {
		if (r.Type == "stop" || r.Type == "station") && stopIDRe.MatchString(r.ID) {
			out = append(out, Stop{ID: r.ID, Name: r.Name})
		}
	}
	return out, nil
}

// Departures of a stop in the next hour (cached for 30 seconds).
func (t *Transit) Departures(ctx context.Context, stop string) ([]Departure, error) {
	if !stopIDRe.MatchString(stop) {
		return nil, errors.New("Ungültige Haltestelle")
	}
	t.mu.Lock()
	if t.cache == nil {
		t.cache = map[string]cachedDeps{}
	}
	c, ok := t.cache[stop]
	t.mu.Unlock()
	if ok && time.Since(c.at) < 30*time.Second {
		return c.deps, c.err
	}
	var raw struct {
		Departures []struct {
			When        *time.Time `json:"when"`
			PlannedWhen time.Time  `json:"plannedWhen"`
			Delay       *int       `json:"delay"`
			Platform    string     `json:"platform"`
			Direction   string     `json:"direction"`
			Cancelled   bool       `json:"cancelled"`
			Line        struct {
				Name    string `json:"name"`
				Product string `json:"product"`
			} `json:"line"`
		} `json:"departures"`
	}
	err := t.get(ctx, "/stops/"+stop+"/departures", url.Values{"duration": {"90"}, "results": {"30"}, "remarks": {"false"}}, &raw)
	deps := []Departure{}
	for _, d := range raw.Departures {
		x := Departure{Line: d.Line.Name, Product: d.Line.Product, Direction: d.Direction, Planned: d.PlannedWhen, When: d.PlannedWhen, Platform: d.Platform, Cancelled: d.Cancelled}
		if d.When != nil {
			x.When = *d.When
		}
		if d.Delay != nil {
			x.Delay = *d.Delay
		}
		deps = append(deps, x)
	}
	if err != nil && ok && c.err == nil {
		deps, err = c.deps, nil // keep the last good list
	}
	t.mu.Lock()
	t.cache[stop] = cachedDeps{time.Now(), deps, err}
	t.mu.Unlock()
	return deps, err
}

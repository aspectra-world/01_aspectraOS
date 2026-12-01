package home

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// EnergyDay is the consumption of one local calendar day.
type EnergyDay struct {
	Date string  `json:"date"` // YYYY-MM-DD
	KWh  float64 `json:"kwh"`
}

type EnergySeries struct {
	Entity string      `json:"entity"`
	Name   string      `json:"name"`
	Days   []EnergyDay `json:"days"`
}

// Energy returns the daily consumption of added energy meters (device class
// energy, kWh or Wh) for the last `days` days, from Home Assistant's history.
// Meter resets (new device, overflow) are skipped: only increases count.
func (s *Service) Energy(ctx context.Context, entities []string, days int, now time.Time) ([]EnergySeries, error) {
	if days < 1 || days > 62 {
		return nil, &ErrInvalid{"days: 1–62"}
	}
	c := s.config()
	if c.URL == "" {
		return nil, ErrUnreachable
	}
	type meter struct{ id, name, unit string }
	var ms []meter
	s.mu.Lock()
	for _, id := range entities {
		d, e, ok := s.addedEntity(id)
		st := s.states[id]
		unit, _ := st.Attributes["unit_of_measurement"].(string)
		if !ok || e.Domain != "sensor" || st.Attributes["device_class"] != "energy" || (unit != "kWh" && unit != "Wh") {
			s.mu.Unlock()
			return nil, ErrNotAdded
		}
		ms = append(ms, meter{id, d.Name, unit}) // one meter per device: the device name says what it measures
	}
	s.mu.Unlock()
	if len(ms) == 0 || len(ms) > 8 {
		return nil, &ErrInvalid{"1–8 Zähler"}
	}
	loc := now.Location()
	y, m, dd := now.Date()
	start := time.Date(y, m, dd-days+1, 0, 0, 0, 0, loc)
	q := url.Values{}
	ids := make([]string, len(ms))
	for i, x := range ms {
		ids[i] = x.id
	}
	q.Set("filter_entity_id", strings.Join(ids, ","))
	q.Set("end_time", now.UTC().Format(time.RFC3339))
	// one day before the window: the first day needs a starting value
	path := "/api/history/period/" + url.PathEscape(start.AddDate(0, 0, -1).UTC().Format(time.RFC3339)) + "?" + q.Encode() + "&minimal_response&no_attributes"
	resp, err := s.rest(ctx, c, "GET", path, nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var hist [][]struct {
		EntityID    string    `json:"entity_id"`
		State       string    `json:"state"`
		LastChanged time.Time `json:"last_changed"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<20)).Decode(&hist); err != nil {
		return nil, errors.New("home assistant: unreadable history")
	}
	byID := map[string]int{}
	for i, h := range hist {
		if len(h) > 0 {
			byID[h[0].EntityID] = i
		}
	}
	out := []EnergySeries{}
	for _, x := range ms {
		sum := map[string]float64{}
		if i, ok := byID[x.id]; ok {
			prev := math.NaN()
			for _, p := range hist[i] {
				v, err := strconv.ParseFloat(p.State, 64)
				if err != nil {
					continue // unavailable / unknown
				}
				if x.unit == "Wh" {
					v /= 1000
				}
				if !math.IsNaN(prev) && v > prev && !p.LastChanged.Before(start) {
					sum[p.LastChanged.In(loc).Format("2006-01-02")] += v - prev
				}
				prev = v
			}
		}
		ser := EnergySeries{Entity: x.id, Name: x.name}
		for d := start; !d.After(now); d = d.AddDate(0, 0, 1) {
			k := d.Format("2006-01-02")
			ser.Days = append(ser.Days, EnergyDay{k, math.Round(sum[k]*1000) / 1000})
		}
		out = append(out, ser)
	}
	return out, nil
}

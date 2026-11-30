// Package weather fetches forecasts and place names from Open-Meteo (free,
// no key) for the weather widget. The browser only talks to aspectrad; Open-Meteo
// gets the place name or coordinates rounded to about 1 km, nothing else.
package weather

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

type Service struct {
	HTTP        *http.Client
	ForecastURL string // https://api.open-meteo.com/v1/forecast
	GeocodeURL  string // https://geocoding-api.open-meteo.com/v1/search

	mu    sync.Mutex
	cache map[string]cached
}

type cached struct {
	at   time.Time
	data json.RawMessage
}

func New() *Service {
	return &Service{HTTP: &http.Client{Timeout: 10 * time.Second},
		ForecastURL: "https://api.open-meteo.com/v1/forecast", GeocodeURL: "https://geocoding-api.open-meteo.com/v1/search", cache: map[string]cached{}}
}

var ErrBadPlace = errors.New("ungültiger Ort")

// round to two decimals (about 1 km)
func round(f float64) float64 { return math.Round(f*100) / 100 }

func (s *Service) get(ctx context.Context, u string, out any) error {
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "aspectraOS")
	resp, err := s.HTTP.Do(req)
	if err != nil {
		return errors.New("Wetterdienst nicht erreichbar")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("Wetterdienst antwortet mit %d", resp.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(out)
}

// Forecast for a place: current values, the next 24 hours and 6 days.
func (s *Service) Forecast(ctx context.Context, lat, lon float64) (json.RawMessage, error) {
	if math.IsNaN(lat) || math.IsNaN(lon) || lat < -90 || lat > 90 || lon < -180 || lon > 180 {
		return nil, ErrBadPlace
	}
	lat, lon = round(lat), round(lon)
	key := fmt.Sprintf("%.2f,%.2f", lat, lon)
	s.mu.Lock()
	if c, ok := s.cache[key]; ok && time.Since(c.at) < 10*time.Minute {
		s.mu.Unlock()
		return c.data, nil
	}
	s.mu.Unlock()
	q := url.Values{
		"latitude": {fmt.Sprintf("%.2f", lat)}, "longitude": {fmt.Sprintf("%.2f", lon)}, "timezone": {"auto"}, "forecast_days": {"6"},
		"current": {"temperature_2m,apparent_temperature,relative_humidity_2m,weather_code,wind_speed_10m,is_day,precipitation"},
		"hourly":  {"temperature_2m,weather_code,precipitation_probability,is_day"},
		"daily":   {"weather_code,temperature_2m_max,temperature_2m_min,precipitation_probability_max,sunrise,sunset"},
	}
	var raw json.RawMessage
	if err := s.get(ctx, s.ForecastURL+"?"+q.Encode(), &raw); err != nil {
		return nil, err
	}
	s.mu.Lock()
	if len(s.cache) > 200 {
		s.cache = map[string]cached{}
	}
	s.cache[key] = cached{time.Now(), raw}
	s.mu.Unlock()
	return raw, nil
}

type Place struct {
	Name    string  `json:"name"`
	Region  string  `json:"region,omitempty"`
	Country string  `json:"country,omitempty"`
	Lat     float64 `json:"lat"`
	Lon     float64 `json:"lon"`
}

// Search finds places by name (German names first).
func (s *Service) Search(ctx context.Context, q string) ([]Place, error) {
	q = strings.TrimSpace(q)
	if len([]rune(q)) < 2 || len(q) > 80 {
		return []Place{}, nil
	}
	var res struct {
		Results []struct {
			Name      string  `json:"name"`
			Admin1    string  `json:"admin1"`
			Country   string  `json:"country"`
			Latitude  float64 `json:"latitude"`
			Longitude float64 `json:"longitude"`
		} `json:"results"`
	}
	if err := s.get(ctx, s.GeocodeURL+"?"+url.Values{"name": {q}, "count": {"6"}, "language": {"de"}, "format": {"json"}}.Encode(), &res); err != nil {
		return nil, err
	}
	out := []Place{}
	for _, r := range res.Results {
		out = append(out, Place{Name: r.Name, Region: r.Admin1, Country: r.Country, Lat: round(r.Latitude), Lon: round(r.Longitude)})
	}
	return out, nil
}

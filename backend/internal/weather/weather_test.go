package weather

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestForecastRoundsAndCaches(t *testing.T) {
	var calls atomic.Int32
	var gotQuery string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		gotQuery = r.URL.RawQuery
		w.Write([]byte(`{"current":{"temperature_2m":12.3,"weather_code":3}}`))
	}))
	defer ts.Close()
	s := New()
	s.ForecastURL = ts.URL
	ctx := context.Background()
	for i := 0; i < 3; i++ {
		if _, err := s.Forecast(ctx, 52.520008, 13.404954); err != nil {
			t.Fatal(err)
		}
	}
	if calls.Load() != 1 {
		t.Errorf("not cached: %d calls", calls.Load())
	}
	if !strings.Contains(gotQuery, "latitude=52.52") || !strings.Contains(gotQuery, "longitude=13.40") || strings.Contains(gotQuery, "52.520008") {
		t.Errorf("coordinates not rounded: %s", gotQuery)
	}
	for _, c := range [][2]float64{{91, 0}, {0, 181}, {-91, 0}} {
		if _, err := s.Forecast(ctx, c[0], c[1]); err != ErrBadPlace {
			t.Errorf("%v accepted", c)
		}
	}
}

func TestSearch(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("name") != "Köln" || r.URL.Query().Get("language") != "de" {
			t.Errorf("query %s", r.URL.RawQuery)
		}
		w.Write([]byte(`{"results":[{"name":"Köln","admin1":"Nordrhein-Westfalen","country":"Deutschland","latitude":50.93333,"longitude":6.95}]}`))
	}))
	defer ts.Close()
	s := New()
	s.GeocodeURL = ts.URL
	p, err := s.Search(context.Background(), "Köln")
	if err != nil || len(p) != 1 || p[0].Lat != 50.93 || p[0].Region != "Nordrhein-Westfalen" {
		t.Errorf("%v %+v", err, p)
	}
	if p, _ := s.Search(context.Background(), "K"); len(p) != 0 {
		t.Error("one letter searched")
	}
}

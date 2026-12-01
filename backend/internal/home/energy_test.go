package home

import (
	"context"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"aspectra.local/aspectrad/internal/home/hafake"
	"aspectra.local/aspectrad/internal/store"
)

func TestEnergyPerDay(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.DB.Close()
	ha := hafake.New("energy-test-token-0123456789abcdef")
	ha.Demo()
	ts := httptest.NewServer(ha)
	defer ts.Close()
	hm := New(Options{Store: st})
	defer hm.Stop()
	if _, err := hm.Configure(context.Background(), ts.URL, "energy-test-token-0123456789abcdef"); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(5 * time.Second); !hm.Status().Connected; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("not connected")
		}
	}
	if _, err := hm.Energy(context.Background(), []string{"sensor.fernseher_energy"}, 7, time.Now()); err != ErrNotAdded {
		t.Fatalf("not added device: %v", err)
	}
	hm.Decide([]string{"a1b2c3d4e5f60718293a4b5c6d7e8f03"}, "added") // Fernseher plug
	if _, err := hm.Energy(context.Background(), []string{"sensor.fernseher_power"}, 7, time.Now()); err != ErrNotAdded {
		t.Errorf("power sensor accepted: %v", err)
	}
	now := time.Now()
	ser, err := hm.Energy(context.Background(), []string{"sensor.fernseher_energy"}, 7, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(ser) != 1 || len(ser[0].Days) != 7 || ser[0].Name != "Fernseher" || ser[0].Days[6].Date != now.Format("2006-01-02") {
		t.Fatalf("%+v", ser)
	}
	full := ser[0].Days[3].KWh // a complete day in the middle
	if full < 0.3 || full > 5 {
		t.Errorf("implausible day: %v", full)
	}
	if _, err := hm.Energy(context.Background(), []string{"sensor.fernseher_energy"}, 100, now); err == nil {
		t.Error("100 days accepted")
	}
}

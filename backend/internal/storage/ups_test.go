package storage

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"aspectra.local/aspectrad/internal/events"
	"aspectra.local/aspectrad/internal/store"
)

func TestUPSPowerCut(t *testing.T) {
	dir := t.TempDir()
	st, _ := store.Open(filepath.Join(dir, "db"))
	defer st.DB.Close()
	var mu sync.Mutex
	status := "OL CHRG"
	runtime := "1800"
	var evs []events.Event
	var off, hostsOff []string
	bus := events.New()
	bus.Subscribe(func(e events.Event) { mu.Lock(); evs = append(evs, e); mu.Unlock() })
	now := time.Date(2026, 12, 3, 20, 0, 0, 0, time.UTC)
	u := &UPS{St: st, Etc: filepath.Join(dir, "etc"), Bus: bus, Now: func() time.Time { return now },
		Run: func(ctx context.Context, _ time.Duration, name string, args ...string) (string, error) {
			mu.Lock()
			defer mu.Unlock()
			if name != "upsc" {
				return "", nil
			}
			if status == "" {
				return "Error: Connection failure: Connection refused", errors.New("exit 1")
			}
			return "battery.charge: 87\nbattery.runtime: " + runtime + "\ndevice.mfr: APC\ndevice.model: Back-UPS ES 700\nups.load: 21\nups.status: " + status + "\ninput.voltage: 231.0\n", nil
		},
		Poweroff: func() error { mu.Lock(); off = append(off, "server"); mu.Unlock(); return nil },
		HostOff: func(ctx context.Context, h string) error {
			mu.Lock()
			hostsOff = append(hostsOff, h)
			mu.Unlock()
			return nil
		},
	}
	if _, err := u.Save(context.Background(), UPSConfig{Mode: "usb", Driver: "evil-driver"}); err == nil {
		t.Error("unknown driver accepted")
	}
	if _, err := u.Save(context.Background(), UPSConfig{Mode: "usb", Driver: "usbhid-ups", AfterMin: 5, MinRuntime: 300, Hosts: []string{"nas"}}); err != nil {
		t.Fatal(err)
	}
	conf, _ := os.ReadFile(filepath.Join(dir, "etc/nut/ups.conf"))
	if !strings.Contains(string(conf), "driver = usbhid-ups") {
		t.Errorf("ups.conf %s", conf)
	}
	step := func(s string, d time.Duration) {
		mu.Lock()
		status = s
		mu.Unlock()
		now = now.Add(d)
		u.Poll(context.Background())
	}
	step("OL CHRG", 0)
	if x := u.Status(); x.Status != "online" || *x.Charge != 87 || x.Model != "APC Back-UPS ES 700" || *x.Voltage != 231 {
		t.Fatalf("%+v", x)
	}
	step("OB DISCHRG", 5*time.Second) // power cut
	step("OB DISCHRG", 2*time.Minute)
	step("OL CHRG", 5*time.Second) // back
	step("OB DISCHRG", time.Minute)
	step("OB DISCHRG", 4*time.Minute)
	if u.Status().ShuttingDown {
		t.Fatal("shut down too early (only 4 minutes)")
	}
	step("OB DISCHRG", time.Minute+time.Second) // 5 minutes on battery
	if !u.Status().ShuttingDown {
		t.Fatal("no shutdown after 5 minutes")
	}
	time.Sleep(5200 * time.Millisecond)
	mu.Lock()
	kinds := []string{}
	for _, e := range evs {
		kinds = append(kinds, e.Kind)
	}
	got := strings.Join(kinds, ",")
	gotOff, gotHosts := strings.Join(off, ","), strings.Join(hostsOff, ",")
	mu.Unlock()
	if got != "ups.onbattery,ups.online,ups.onbattery,ups.lowbattery" {
		t.Errorf("events %s", got)
	}
	if gotOff != "server" || gotHosts != "nas" {
		t.Errorf("shutdown: server %q hosts %q", gotOff, gotHosts)
	}
	// low runtime shuts down at once; an unreachable UPS shows its error
	u.Save(context.Background(), UPSConfig{Mode: "remote", Host: "192.168.1.5", Name: "ups", AfterMin: 0, MinRuntime: 300})
	mu.Lock()
	runtime = "120"
	mu.Unlock()
	step("OB DISCHRG", time.Second)
	if !u.Status().ShuttingDown {
		t.Error("2 minutes runtime left: no shutdown")
	}
	u.Save(context.Background(), UPSConfig{Mode: "remote", Host: "192.168.1.5", Name: "ups"})
	step("", time.Second)
	if x := u.Status(); x.Reachable || !strings.Contains(x.Error, "Connection refused") {
		t.Errorf("unreachable %+v", x)
	}
}

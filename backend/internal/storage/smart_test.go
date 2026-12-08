package storage

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"aspectra.local/aspectrad/internal/events"
	"aspectra.local/aspectrad/internal/system"
)

const hddOK = `{"model_name":"WDC WD40EFRX","serial_number":"WD-1","rotation_rate":5400,"device":{"protocol":"ATA"},
"smart_support":{"available":true,"enabled":true},"smart_status":{"passed":true},"temperature":{"current":34},"power_on_time":{"hours":21000},
"ata_smart_attributes":{"table":[{"id":5,"name":"Reallocated_Sector_Ct","value":200,"raw":{"value":0}},{"id":197,"name":"Current_Pending_Sector","value":200,"raw":{"value":0}}]}}`

const hddBad = `{"model_name":"ST2000DM","rotation_rate":7200,"device":{"protocol":"ATA"},"smart_support":{"available":true},"smart_status":{"passed":true},
"temperature":{"current":41},"ata_smart_attributes":{"table":[{"id":5,"name":"Reallocated_Sector_Ct","value":100,"raw":{"value":24}},{"id":197,"name":"Current_Pending_Sector","value":100,"raw":{"value":3}}]}}`

const nvmeWorn = `{"model_name":"Samsung SSD 970","device":{"protocol":"NVMe"},"smart_support":{"available":true},"smart_status":{"passed":true},
"temperature":{"current":45},"nvme_smart_health_information_log":{"critical_warning":0,"percentage_used":93,"media_errors":0,"available_spare":100,"available_spare_threshold":10}}`

const failing = `{"model_name":"Old","rotation_rate":7200,"device":{"protocol":"ATA"},"smart_support":{"available":true},"smart_status":{"passed":false},
"ata_smart_attributes":{"table":[{"id":5,"name":"Reallocated_Sector_Ct","value":5,"when_failed":"now","raw":{"value":4000}}]}}`

const usbBridge = `{"device":{"protocol":"ATA"},"smartctl":{"exit_status":1},"messages":[{"string":"Unknown USB bridge","severity":"error"}]}`

func TestParseSmart(t *testing.T) {
	for name, c := range map[string]struct {
		in, state, reason string
	}{
		"hdd ok":  {hddOK, "ok", ""},
		"hdd bad": {hddBad, "warning", "24 defekte Sektoren"},
		"nvme":    {nvmeWorn, "warning", "93 %"},
		"failing": {failing, "failing", "Ausfall droht"},
		"usb":     {usbBridge, "unsupported", "USB"},
		"garbage": {"smartctl: not found", "unsupported", ""},
	} {
		h := ParseSmart("sda", []byte(c.in))
		if h.State != c.state || !strings.Contains(strings.Join(h.Reasons, "|"), c.reason) {
			t.Errorf("%s: %s %v", name, h.State, h.Reasons)
		}
	}
	h := ParseSmart("sda", []byte(hddOK))
	if h.Kind != "hdd" || *h.Temperature != 34 || *h.PowerOnHours != 21000 || h.Model != "WDC WD40EFRX" {
		t.Errorf("%+v", h)
	}
	if h := ParseSmart("nvme0n1", []byte(nvmeWorn)); h.Kind != "nvme" || *h.Wear != 93 {
		t.Errorf("nvme %+v", h)
	}
}

func TestSMARTEventsOnlyWhenWorse(t *testing.T) {
	out := map[string]string{"/dev/sda": hddOK, "/dev/sdb": hddOK}
	var mu sync.Mutex
	bus := events.New()
	var got []events.Event
	bus.Subscribe(func(e events.Event) { mu.Lock(); got = append(got, e); mu.Unlock() })
	s := &SMART{Bus: bus,
		Run: func(ctx context.Context, _ time.Duration, name string, args ...string) (string, error) {
			mu.Lock()
			defer mu.Unlock()
			return out[args[len(args)-1]], nil
		},
		Disks: func(context.Context) ([]system.Disk, error) {
			return []system.Disk{{Name: "sda", Type: "disk"}, {Name: "sdb", Type: "disk"}, {Name: "sr0", Type: "rom"}}, nil
		}}
	s.Check(context.Background())
	mu.Lock()
	out["/dev/sdb"] = hddBad
	mu.Unlock()
	s.Check(context.Background())
	s.Check(context.Background()) // still bad: no second message
	mu.Lock()
	out["/dev/sdb"] = failing
	mu.Unlock()
	s.Check(context.Background())
	time.Sleep(50 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	if len(got) != 2 || got[0].Level != "warning" || got[1].Level != "error" || got[1].Key != "sdb" {
		t.Errorf("events %+v", got)
	}
	if r := s.Results(); len(r) != 2 || r[1].State != "failing" {
		t.Errorf("results %+v", r)
	}
}

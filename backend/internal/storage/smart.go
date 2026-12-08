// Package storage watches the disks (SMART health), shares folders over the
// network (SMB/NFS) and talks to a UPS (NUT).
package storage

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"time"

	"aspectra.local/aspectrad/internal/events"
	"aspectra.local/aspectrad/internal/system"
)

type Runner func(ctx context.Context, timeout time.Duration, name string, args ...string) (string, error)

// Health of one disk as smartctl reports it.
type Health struct {
	Disk         string   `json:"disk"`
	Model        string   `json:"model"`
	Serial       string   `json:"serial,omitempty"`
	Kind         string   `json:"kind"`  // hdd | ssd | nvme | ""
	State        string   `json:"state"` // ok | warning | failing | unsupported
	Reasons      []string `json:"reasons"`
	Temperature  *int     `json:"temperature,omitempty"`
	PowerOnHours *int     `json:"powerOnHours,omitempty"`
	Wear         *int     `json:"wear,omitempty"` // SSD/NVMe: percent of rated life used
	Checked      int64    `json:"checked"`
}

type smartJSON struct {
	ModelName    string `json:"model_name"`
	ModelFamily  string `json:"model_family"`
	SerialNumber string `json:"serial_number"`
	RotationRate *int   `json:"rotation_rate"`
	Device       struct {
		Protocol string `json:"protocol"`
	} `json:"device"`
	SmartSupport *struct {
		Available bool `json:"available"`
		Enabled   bool `json:"enabled"`
	} `json:"smart_support"`
	SmartStatus *struct {
		Passed bool `json:"passed"`
	} `json:"smart_status"`
	Temperature *struct {
		Current int `json:"current"`
	} `json:"temperature"`
	PowerOnTime *struct {
		Hours int `json:"hours"`
	} `json:"power_on_time"`
	ATA *struct {
		Table []struct {
			ID         int    `json:"id"`
			Name       string `json:"name"`
			Value      int    `json:"value"`
			WhenFailed string `json:"when_failed"`
			Raw        struct {
				Value int64 `json:"value"`
			} `json:"raw"`
		} `json:"table"`
	} `json:"ata_smart_attributes"`
	NVMe *struct {
		CriticalWarning int   `json:"critical_warning"`
		PercentageUsed  int   `json:"percentage_used"`
		MediaErrors     int64 `json:"media_errors"`
		AvailableSpare  int   `json:"available_spare"`
		SpareThreshold  int   `json:"available_spare_threshold"`
	} `json:"nvme_smart_health_information_log"`
	Messages []struct {
		String   string `json:"string"`
		Severity string `json:"severity"`
	} `json:"messages"`
}

// ParseSmart judges smartctl's JSON output.
func ParseSmart(disk string, out []byte) Health {
	h := Health{Disk: disk, State: "ok", Reasons: []string{}, Checked: time.Now().Unix()}
	var j smartJSON
	if err := json.Unmarshal(out, &j); err != nil {
		h.State, h.Reasons = "unsupported", []string{"Keine SMART-Daten"}
		return h
	}
	h.Model, h.Serial = strings.TrimSpace(j.ModelName), j.SerialNumber
	switch {
	case j.Device.Protocol == "NVMe":
		h.Kind = "nvme"
	case j.RotationRate != nil && *j.RotationRate == 0:
		h.Kind = "ssd"
	case j.RotationRate != nil:
		h.Kind = "hdd"
	}
	if j.SmartStatus == nil || (j.SmartSupport != nil && !j.SmartSupport.Available) {
		h.State, h.Reasons = "unsupported", []string{"Das Laufwerk (oder sein USB-Adapter) liefert keine SMART-Daten"}
		return h
	}
	if j.Temperature != nil && j.Temperature.Current > 0 {
		t := j.Temperature.Current
		h.Temperature = &t
	}
	if j.PowerOnTime != nil {
		p := j.PowerOnTime.Hours
		h.PowerOnHours = &p
	}
	warn := func(r string) {
		h.Reasons = append(h.Reasons, r)
		if h.State == "ok" {
			h.State = "warning"
		}
	}
	fail := func(r string) { h.Reasons = append(h.Reasons, r); h.State = "failing" }
	if !j.SmartStatus.Passed {
		fail("Selbsttest der Festplatte meldet: Ausfall droht – Daten sichern und Platte tauschen")
	}
	if j.ATA != nil {
		for _, a := range j.ATA.Table {
			if a.WhenFailed == "now" {
				fail(fmt.Sprintf("Wert „%s“ ist unter die Grenze gefallen", a.Name))
			}
			switch a.ID {
			case 5:
				if a.Raw.Value > 0 {
					warn(fmt.Sprintf("%d defekte Sektoren wurden ersetzt", a.Raw.Value))
				}
			case 197:
				if a.Raw.Value > 0 {
					warn(fmt.Sprintf("%d Sektoren warten auf Ersatz", a.Raw.Value))
				}
			case 198:
				if a.Raw.Value > 0 {
					warn(fmt.Sprintf("%d Sektoren nicht lesbar", a.Raw.Value))
				}
			case 231, 233, 177, 202: // SSD life left (normalized value)
				if h.Kind == "ssd" && a.Value > 0 && a.Value <= 100 && h.Wear == nil {
					w := 100 - a.Value
					h.Wear = &w
				}
			}
		}
	}
	if n := j.NVMe; n != nil {
		w := n.PercentageUsed
		h.Wear = &w
		if n.CriticalWarning != 0 {
			fail("Die NVMe-SSD meldet eine kritische Warnung")
		}
		if n.MediaErrors > 0 {
			warn(fmt.Sprintf("%d Lesefehler", n.MediaErrors))
		}
		if n.SpareThreshold > 0 && n.AvailableSpare < n.SpareThreshold {
			fail("Reserve der SSD aufgebraucht")
		}
	}
	if h.Wear != nil && *h.Wear >= 90 {
		warn(fmt.Sprintf("SSD zu %d %% abgenutzt", *h.Wear))
	}
	if h.Temperature != nil && *h.Temperature >= 60 {
		warn(fmt.Sprintf("Sehr warm: %d °C", *h.Temperature))
	}
	return h
}

// SMART checks all disks now and then and remembers the result.
type SMART struct {
	Run   Runner
	Disks func(ctx context.Context) ([]system.Disk, error)
	Bus   *events.Bus
	Log   *slog.Logger
	mu    sync.Mutex
	last  map[string]Health
}

func Installed() bool { _, err := exec.LookPath("smartctl"); return err == nil }

func (s *SMART) Results() []Health {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []Health{}
	for _, h := range s.last {
		out = append(out, h)
	}
	slices.SortFunc(out, func(a, b Health) int { return strings.Compare(a.Disk, b.Disk) })
	return out
}

// Check runs smartctl for every whole disk and reports disks that got worse.
func (s *SMART) Check(ctx context.Context) []Health {
	disks, err := s.Disks(ctx)
	if err != nil {
		return s.Results()
	}
	now := map[string]Health{}
	for _, d := range disks {
		if d.Type != "disk" || strings.HasPrefix(d.Name, "sr") {
			continue
		}
		out, _ := s.Run(ctx, time.Minute, "smartctl", "--json=c", "-a", "/dev/"+d.Name) // non-zero exit on warnings: the JSON tells
		h := ParseSmart(d.Name, []byte(out))
		if h.Model == "" {
			h.Model = d.Model
		}
		now[d.Name] = h
	}
	s.mu.Lock()
	before := s.last
	s.last = now
	s.mu.Unlock()
	rank := map[string]int{"unsupported": 0, "ok": 0, "warning": 1, "failing": 2}
	for name, h := range now {
		was, seen := before[name]
		if rank[h.State] > 0 && (!seen || rank[h.State] > rank[was.State]) && s.Bus != nil {
			lvl := "warning"
			title := "Festplatte " + name + " meldet Probleme"
			if h.State == "failing" {
				lvl, title = "error", "Festplatte "+name+" fällt bald aus"
			}
			s.Bus.Publish(events.Event{Kind: events.DiskHealth, Level: lvl, Title: title, Body: strings.Join(h.Reasons, "; "), Key: name})
		}
	}
	return s.Results()
}

// Start checks a minute after start and then every 6 hours.
func (s *SMART) Start(ctx context.Context) {
	go func() {
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Minute):
		}
		t := time.NewTicker(6 * time.Hour)
		defer t.Stop()
		for {
			if Installed() {
				s.Check(ctx)
			}
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	}()
}

package printing

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// The printer's plug in Home Assistant: its energy meter (kWh, counting up) is
// read at the start and end of each print, its switch turns the printer on and
// off, and "auto-off" switches it off after a finished print once the nozzle
// is cool. Address and token stay on this server.

type HAConfig struct {
	URL   string `json:"url"`
	Token string `json:"token,omitempty"`
}

type EnergySettings struct {
	Entity      string   `json:"entity"`      // sensor.drucker_steckdose_energy
	CentsPerKWh *float64 `json:"centsPerKWh"` // nil: kWh only
	PowerSwitch *string  `json:"powerSwitch"` // switch.drucker_steckdose
}

// HAError problems: unreachable, auth, not-found, not-energy, not-switch, not-connected.
type HAError struct{ Problem string }

func (e *HAError) Error() string { return e.Problem }

type homeAssistant struct {
	s  *Service
	hc *http.Client
}

// config: Printing's own connection, else the one aspectra Home already has.
func (h *homeAssistant) config() *HAConfig {
	if c := h.own(); c != nil {
		return c
	}
	if h.s.SharedHA != nil {
		if url, token := h.s.SharedHA(); url != "" && token != "" {
			return &HAConfig{URL: url, Token: token}
		}
	}
	return nil
}

func (h *homeAssistant) own() *HAConfig {
	var c HAConfig
	if !getSetting(h.s.db, "ha", &c) || c.URL == "" || c.Token == "" {
		return nil
	}
	return &c
}

// source: "own", "home" (aspectra Home's connection) or "".
func (h *homeAssistant) source() string {
	if h.own() != nil {
		return "own"
	}
	if h.config() != nil {
		return "home"
	}
	return ""
}

func (h *homeAssistant) call(cfg *HAConfig, method, path string, body any) (map[string]any, error) {
	if cfg == nil {
		return nil, &HAError{"not-connected"}
	}
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(mustJSON(body))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(cfg.URL, "/")+path, rd)
	if err != nil {
		return nil, &HAError{"unreachable"}
	}
	req.Header.Set("Authorization", "Bearer "+cfg.Token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := h.hc.Do(req)
	if err != nil {
		return nil, &HAError{"unreachable"}
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == 401 || resp.StatusCode == 403:
		return nil, &HAError{"auth"}
	case resp.StatusCode == 404:
		return nil, &HAError{"not-found"}
	case resp.StatusCode >= 300:
		return nil, &HAError{"unreachable"}
	}
	var out map[string]any
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	json.Unmarshal(b, &out)
	return out, nil
}

var energyUnits = map[string]float64{"Wh": 0.001, "kWh": 1, "MWh": 1000}

func (h *homeAssistant) readMeter(entity string) (float64, error) {
	st, err := h.call(h.config(), "GET", "/api/states/"+url.PathEscape(entity), nil)
	if err != nil {
		return 0, err
	}
	attrs, _ := st["attributes"].(map[string]any)
	factor, ok := energyUnits[str(attrs["unit_of_measurement"])]
	v, perr := strconv.ParseFloat(str(st["state"]), 64)
	if !ok || perr != nil {
		return 0, &HAError{"not-energy"}
	}
	return v * factor, nil
}

// readSwitch: nil while Home Assistant cannot reach the plug ("unavailable").
func (h *homeAssistant) readSwitch(entity string) (*bool, error) {
	st, err := h.call(h.config(), "GET", "/api/states/"+url.PathEscape(entity), nil)
	if err != nil {
		return nil, err
	}
	switch str(st["state"]) {
	case "on", "off":
		on := str(st["state"]) == "on"
		return &on, nil
	case "unavailable", "unknown":
		return nil, nil
	}
	return nil, &HAError{"not-switch"}
}

func (h *homeAssistant) setSwitch(entity string, on bool) error {
	svc := "turn_off"
	if on {
		svc = "turn_on"
	}
	_, err := h.call(h.config(), "POST", "/api/services/switch/"+svc, map[string]string{"entity_id": entity})
	return err
}

// testConnection checks address and token with HA's API root.
func (h *homeAssistant) test(cfg HAConfig) error {
	_, err := h.call(&cfg, "GET", "/api/", nil)
	return err
}

func (s *Service) energySettings() *EnergySettings {
	var e EnergySettings
	if !getSetting(s.db, "energy", &e) || e.Entity == "" {
		return nil
	}
	return &e
}

// energyConfig: the plug settings, only when Home Assistant is connected too.
func (s *Service) energyConfig() *EnergySettings {
	if s.ha.config() == nil {
		return nil
	}
	return s.energySettings()
}

var (
	sensorRe = regexp.MustCompile(`^sensor\.[a-z0-9_]+$`)
	switchRe = regexp.MustCompile(`^switch\.[a-z0-9_]+$`)
)

// ---------- auto-off ----------

const coolNozzle = 50 // below this the hotend may lose its fan

var busyStates = map[string]bool{"RUNNING": true, "PAUSE": true, "PREPARE": true, "SLICING": true}

// powerOffBlocked: why the printer may not be switched off now ("printing", "hot"), "" when it may.
func (s *Service) powerOffBlocked() string {
	hot := false
	for _, p := range s.Printers.List() {
		sn := s.Printers.Snapshot(p.ID)
		if sn == nil || sn.Status == nil {
			continue
		}
		if busyStates[sn.Status.State] {
			return "printing"
		}
		if sn.Status.Nozzle != nil && *sn.Status.Nozzle > coolNozzle {
			hot = true
		}
	}
	if hot {
		return "hot"
	}
	return ""
}

type AutoOffView struct {
	Enabled bool    `json:"enabled"`
	Waiting bool    `json:"waiting"` // a print finished; off as soon as the nozzle is cool
	Problem *string `json:"problem"`
}

type autoOff struct {
	s         *Service
	mu        sync.Mutex
	lastState map[int64]string
	waiting   bool
	switching bool
	problem   string
}

func (a *autoOff) enabled() bool {
	var on bool
	getSetting(a.s.db, "power.autoOff", &on)
	return on
}

func (a *autoOff) view() AutoOffView {
	a.mu.Lock()
	defer a.mu.Unlock()
	v := AutoOffView{Enabled: a.enabled(), Waiting: a.waiting}
	if a.problem != "" {
		p := a.problem
		v.Problem = &p
	}
	return v
}

func (a *autoOff) setEnabled(on bool) {
	setSetting(a.s.db, "power.autoOff", on)
	if !on {
		a.mu.Lock()
		a.waiting = false
		a.mu.Unlock()
	}
}

// observe: a finished print (not a failed or cancelled one) arms it; a new print disarms it.
func (a *autoOff) observe(id int64, snap Snapshot) {
	if snap.Status == nil {
		return
	}
	state := snap.Status.State
	a.mu.Lock()
	before, seen := a.lastState[id]
	a.lastState[id] = state
	if !a.enabled() {
		a.waiting = false
		a.mu.Unlock()
		return
	}
	if busyStates[state] {
		a.waiting = false
	} else if state == "FINISH" && seen && busyStates[before] {
		a.waiting, a.problem = true, ""
	}
	go_ := a.waiting && !a.switching
	if go_ {
		a.switching = true
	}
	a.mu.Unlock()
	if !go_ {
		return
	}
	if a.s.powerOffBlocked() != "" {
		a.mu.Lock()
		a.switching = false
		a.mu.Unlock()
		return
	}
	go func() {
		cfg := a.s.energyConfig()
		problem := ""
		if cfg == nil || cfg.PowerSwitch == nil {
			problem = "no-switch"
		} else if err := a.s.ha.setSwitch(*cfg.PowerSwitch, false); err != nil {
			problem = err.Error()
			a.s.log.Warn("could not switch the printer off after the print", "err", err)
		} else {
			a.s.log.Info("printer switched off after the print")
		}
		a.mu.Lock()
		// one try per print: a plug that does not answer is not asked every report
		a.waiting, a.switching, a.problem = false, false, problem
		a.mu.Unlock()
	}()
}

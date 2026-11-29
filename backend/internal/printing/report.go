package printing

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

// What a Bambu Lab printer reports over MQTT (topic device/<serial>/report). It
// sends one full state after a "pushall" and partial updates afterwards;
// mergeReport keeps a full picture.

type obj = map[string]any

func isObj(v any) (obj, bool) { o, ok := v.(obj); return o, ok }

func str(v any) string { s, _ := v.(string); return s }

func num(v any) *float64 {
	f, ok := v.(float64)
	if !ok || math.IsNaN(f) || math.IsInf(f, 0) {
		return nil
	}
	return &f
}

// mergeReport deep-merges a partial "print" message into the known state. Lists
// of objects with an "id" (AMS units, trays) are merged by id, so a delta for
// one tray does not wipe the others; an empty list replaces the old one.
func mergeReport(state, update obj) obj {
	next := obj{}
	for k, v := range state {
		next[k] = v
	}
	for key, value := range update {
		before := next[key]
		if list, ok := value.([]any); ok && len(list) > 0 && allWithID(list) {
			if old, ok := before.([]any); ok {
				merged := append([]any{}, old...)
				for _, item := range list {
					it := item.(obj)
					idx := -1
					for i, e := range merged {
						if eo, ok := isObj(e); ok && fmt.Sprint(eo["id"]) == fmt.Sprint(it["id"]) {
							idx = i
							break
						}
					}
					if idx == -1 {
						merged = append(merged, it)
					} else {
						eo, _ := isObj(merged[idx])
						merged[idx] = mergeReport(eo, it)
					}
				}
				next[key] = merged
				continue
			}
		}
		if vo, ok := isObj(value); ok {
			if bo, ok := isObj(before); ok {
				next[key] = mergeReport(bo, vo)
				continue
			}
		}
		next[key] = value
	}
	return next
}

func allWithID(list []any) bool {
	for _, item := range list {
		o, ok := isObj(item)
		if !ok {
			return false
		}
		if _, has := o["id"]; !has {
			return false
		}
	}
	return true
}

// Tray is one AMS slot or the external spool holder.
type Tray struct {
	Slot     string   `json:"slot"` // "0-2" = AMS 0 slot 2, "ext" = external holder
	Empty    bool     `json:"empty"`
	Material string   `json:"material"`
	Color    string   `json:"color"` // #rrggbb
	Brand    string   `json:"brand"`
	Remain   *float64 `json:"remain"` // percent; nil without RFID
	UUID     *string  `json:"uuid"`
	TagUID   *string  `json:"tagUid"`
	WeightG  *float64 `json:"weightG"`
}

var zeros = regexp.MustCompile(`^0+$`)
var hex6 = regexp.MustCompile(`^[0-9a-fA-F]{6}`)

func realID(v any) *string {
	s := str(v)
	if s == "" || zeros.MatchString(s) {
		return nil
	}
	return &s
}

func toTray(slot string, raw obj) Tray {
	material := str(raw["tray_type"])
	color := str(raw["tray_color"])
	t := Tray{Slot: slot, Empty: material == "", Material: material, Brand: str(raw["tray_sub_brands"]), UUID: realID(raw["tray_uuid"]), TagUID: realID(raw["tag_uid"])}
	if hex6.MatchString(color) {
		t.Color = "#" + strings.ToLower(color[:6])
	} else {
		t.Color = "#808080"
	}
	if r := num(raw["remain"]); r != nil && *r >= 0 && *r <= 100 && material != "" {
		t.Remain = r
	}
	if w, err := strconv.ParseFloat(str(raw["tray_weight"]), 64); err == nil && w > 0 {
		t.WeightG = &w
	}
	return t
}

func parseTrays(p obj) []Tray {
	trays := []Tray{}
	if ams, ok := isObj(p["ams"]); ok {
		units, _ := ams["ams"].([]any)
		for _, u := range units {
			unit, ok := isObj(u)
			if !ok {
				continue
			}
			list, _ := unit["tray"].([]any)
			for _, tr := range list {
				if t, ok := isObj(tr); ok {
					trays = append(trays, toTray(fmt.Sprintf("%s-%s", idStr(unit["id"]), idStr(t["id"])), t))
				}
			}
		}
	}
	if vt, ok := isObj(p["vt_tray"]); ok {
		trays = append(trays, toTray("ext", vt))
	} else if vs, ok := p["vir_slot"].([]any); ok && len(vs) > 0 { // P2S/H2: external holder(s)
		if vt, ok := isObj(vs[0]); ok {
			trays = append(trays, toTray("ext", vt))
		}
	}
	return trays
}

func idStr(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case float64:
		return strconv.Itoa(int(x))
	}
	return ""
}

// Status is the printer's state as the pages use it.
type Status struct {
	State            string   `json:"state"` // IDLE, PREPARE, RUNNING, PAUSE, FINISH, FAILED …
	Progress         *float64 `json:"progress"`
	RemainingMinutes *float64 `json:"remainingMinutes"`
	Job              string   `json:"job"`
	File             string   `json:"file"`
	Layer            *float64 `json:"layer"`
	TotalLayers      *float64 `json:"totalLayers"`
	Nozzle           *float64 `json:"nozzle"`
	NozzleTarget     *float64 `json:"nozzleTarget"`
	Bed              *float64 `json:"bed"`
	BedTarget        *float64 `json:"bedTarget"`
	Speed            *float64 `json:"speed"` // 1 silent … 4 ludicrous
	Light            *bool    `json:"light"`
	Fan              *float64 `json:"fan"` // part cooling, percent
	WiFi             string   `json:"wifi"`
	Chamber          *float64 `json:"chamber"` // P2S/X1/H2: chamber temperature
	// Camera: "rtsp" (P2S/X1/H2: RTSPS on 322), "disabled" (LAN liveview off), "" (A1/P1: port 6000)
	Camera string   `json:"camera"`
	Errors []string `json:"errors"` // HMS codes "0300_0100_0001_0007"
}

func hex8(v any) string {
	f, ok := v.(float64)
	if !ok {
		return ""
	}
	return fmt.Sprintf("%08X", uint32(int64(f)))
}

// parseErrors reads the HMS list plus print_error as the codes Bambu shows.
func parseErrors(p obj) []string {
	codes := []string{}
	list, _ := p["hms"].([]any)
	for _, item := range list {
		o, ok := isObj(item)
		if !ok {
			continue
		}
		attr, code := hex8(o["attr"]), hex8(o["code"])
		if attr != "" && code != "" {
			codes = append(codes, attr[:4]+"_"+attr[4:]+"_"+code[:4]+"_"+code[4:])
		}
	}
	if e := hex8(p["print_error"]); e != "" && e != "00000000" {
		codes = append(codes, e[:4]+"_"+e[4:])
	}
	return codes
}

func parseStatus(p obj) Status {
	s := Status{
		State: str(p["gcode_state"]), Progress: num(p["mc_percent"]), RemainingMinutes: num(p["mc_remaining_time"]),
		Job: str(p["subtask_name"]), File: str(p["gcode_file"]), Layer: num(p["layer_num"]), TotalLayers: num(p["total_layer_num"]),
		Nozzle: num(p["nozzle_temper"]), NozzleTarget: num(p["nozzle_target_temper"]), Bed: num(p["bed_temper"]), BedTarget: num(p["bed_target_temper"]),
		Speed: num(p["spd_lvl"]), WiFi: str(p["wifi_signal"]), Errors: parseErrors(p),
	}
	if s.State == "" {
		s.State = "UNKNOWN"
	}
	if c := num(p["chamber_temper"]); c != nil && *c > 0 && *c < 100 {
		s.Chamber = c
	} else if dev, ok := isObj(p["device"]); ok { // P2S: device.ctc.info.temp (degrees; bed/extruder there are packed)
		if ctc, ok := isObj(dev["ctc"]); ok {
			if info, ok := isObj(ctc["info"]); ok {
				if t := num(info["temp"]); t != nil && *t > 0 && *t < 100 {
					s.Chamber = t
				}
			}
		}
	}
	if ip, ok := isObj(p["ipcam"]); ok {
		switch u := str(ip["rtsp_url"]); {
		case u == "disable":
			s.Camera = "disabled"
		case u != "":
			s.Camera = "rtsp"
		}
	}
	lights, _ := p["lights_report"].([]any)
	for _, l := range lights {
		if o, ok := isObj(l); ok && o["node"] == "chamber_light" {
			on := o["mode"] == "on"
			s.Light = &on
		}
	}
	if f, err := strconv.ParseFloat(str(p["cooling_fan_speed"]), 64); err == nil {
		pct := math.Round(f / 15 * 100)
		s.Fan = &pct
	}
	return s
}

var pushall = obj{"pushing": obj{"sequence_id": "0", "command": "pushall"}}
var getVersion = obj{"info": obj{"sequence_id": "0", "command": "get_version"}}

// parseFirmware reads the printer's own firmware (module "ota") from a get_version answer.
func parseFirmware(info any) string {
	o, ok := isObj(info)
	if !ok || o["command"] != "get_version" {
		return ""
	}
	mods, _ := o["module"].([]any)
	for _, m := range mods {
		if mo, ok := isObj(m); ok && mo["name"] == "ota" {
			return str(mo["sw_ver"])
		}
	}
	return ""
}

func mustJSON(v any) []byte { b, _ := json.Marshal(v); return b }

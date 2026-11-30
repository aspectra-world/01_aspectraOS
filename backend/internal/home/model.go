package home

import (
	"sort"
	"strings"
)

// Home Assistant registry entries, as config/*_registry/list returns them (only what is used).
type area struct {
	ID   string `json:"area_id"`
	Name string `json:"name"`
}

type regDevice struct {
	ID           string  `json:"id"`
	Name         string  `json:"name"`
	NameByUser   *string `json:"name_by_user"`
	Manufacturer string  `json:"manufacturer"`
	Model        string  `json:"model"`
	AreaID       *string `json:"area_id"`
	DisabledBy   *string `json:"disabled_by"`
}

type regEntity struct {
	EntityID       string  `json:"entity_id"`
	DeviceID       *string `json:"device_id"`
	AreaID         *string `json:"area_id"`
	Name           *string `json:"name"`
	OriginalName   *string `json:"original_name"`
	EntityCategory *string `json:"entity_category"`
	HiddenBy       *string `json:"hidden_by"`
	DisabledBy     *string `json:"disabled_by"`
}

// State as get_states and state_changed events carry it.
type State struct {
	EntityID    string         `json:"entity_id"`
	State       string         `json:"state"`
	Attributes  map[string]any `json:"attributes"`
	LastChanged string         `json:"last_changed"`
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// Domains aspectra Home shows, the earlier ones decide what a device "is".
var kindOrder = []string{"camera", "climate", "light", "cover", "fan", "switch", "input_boolean", "sensor", "binary_sensor", "scene", "script"}

func kindRank(domain string) int {
	for i, d := range kindOrder {
		if d == domain {
			return i
		}
	}
	return -1
}

// Sensors worth showing; diagnostics (signal strength, voltage …) stay out.
var sensorClasses = map[string]bool{
	"temperature": true, "humidity": true, "power": true, "energy": true, "battery": true, "illuminance": true,
	"carbon_dioxide": true, "pm25": true, "pressure": true, "moisture": true,
}

// Attributes the UI needs. Everything else stays here – camera entity_picture
// and access_token carry Home Assistant's camera token.
var attrAllow = map[string]bool{
	"friendly_name": true, "unit_of_measurement": true, "device_class": true, "state_class": true, "supported_features": true,
	"brightness": true, "color_mode": true, "supported_color_modes": true, "hs_color": true, "rgb_color": true,
	"color_temp_kelvin": true, "min_color_temp_kelvin": true, "max_color_temp_kelvin": true,
	"current_position": true, "current_temperature": true, "current_humidity": true, "temperature": true, "target_temp_step": true,
	"min_temp": true, "max_temp": true, "hvac_modes": true, "hvac_action": true,
	"percentage": true, "percentage_step": true, "oscillating": true,
}

func domainOf(entityID string) string {
	d, _, _ := strings.Cut(entityID, ".")
	return d
}

func shown(domain string, st State) bool {
	r := kindRank(domain)
	if r < 0 {
		return false
	}
	if domain == "sensor" {
		dc, _ := st.Attributes["device_class"].(string)
		return sensorClasses[dc]
	}
	return true
}

func entityView(st State, deviceName string) Entity {
	attrs := map[string]any{}
	for k, v := range st.Attributes {
		if attrAllow[k] {
			attrs[k] = v
		}
	}
	name, _ := st.Attributes["friendly_name"].(string)
	if name == "" {
		name = st.EntityID
	}
	// "Wohnzimmer Lampe Helligkeit" inside the device "Wohnzimmer Lampe" → "Helligkeit"
	if deviceName != "" && strings.HasPrefix(name, deviceName+" ") {
		name = strings.TrimSpace(strings.TrimPrefix(name, deviceName))
	}
	return Entity{ID: st.EntityID, Domain: domainOf(st.EntityID), Name: name, State: st.State, Attributes: attrs, Changed: st.LastChanged}
}

// buildLocked groups the shown entities into devices (mu held). Entities
// without a device become a device of their own, named by the entity id.
func (s *Service) buildLocked(dec map[string]string) []Device {
	byDevice := map[string][]State{}
	areaOf := map[string]string{} // entity → own area
	for id, st := range s.states {
		dom := domainOf(id)
		if !shown(dom, st) {
			continue
		}
		key := id
		if re, ok := s.entities[id]; ok {
			if re.EntityCategory != nil || re.HiddenBy != nil || re.DisabledBy != nil {
				continue
			}
			if dev := deref(re.DeviceID); dev != "" {
				if d, ok := s.devices[dev]; ok && d.DisabledBy == nil {
					key = dev
				}
			}
			areaOf[id] = deref(re.AreaID)
		}
		byDevice[key] = append(byDevice[key], st)
	}
	out := []Device{}
	opts := s.options()
	for key, states := range byDevice {
		d := Device{ID: key}
		if rd, ok := s.devices[key]; ok {
			d.Name, d.Manufacturer, d.Model, d.Area = rd.Name, rd.Manufacturer, rd.Model, deref(rd.AreaID)
			if n := deref(rd.NameByUser); n != "" {
				d.Name = n
			}
		}
		sort.Slice(states, func(i, j int) bool {
			ri, rj := kindRank(domainOf(states[i].EntityID)), kindRank(domainOf(states[j].EntityID))
			if ri != rj {
				return ri < rj
			}
			return states[i].EntityID < states[j].EntityID
		})
		for _, st := range states {
			e := entityView(st, d.Name)
			if a := areaOf[st.EntityID]; d.Area == "" && a != "" {
				d.Area = a
			}
			if e.Domain == "sensor" {
				switch e.Attributes["device_class"] {
				case "power":
					if d.Power == "" {
						d.Power = e.ID
					}
				case "energy":
					if d.Energy == "" {
						d.Energy = e.ID
					}
				}
			}
			d.Entities = append(d.Entities, e)
		}
		if d.Name == "" {
			if n, _ := states[0].Attributes["friendly_name"].(string); n != "" {
				d.Name = n
			} else {
				d.Name = key
			}
			// an entity on its own: show its name in full
			d.Entities[0].Name = d.Name
		}
		if _, ok := s.areas[d.Area]; !ok {
			d.Area = ""
		}
		d.Kind = d.Entities[0].Domain
		if d.Kind == "input_boolean" {
			d.Kind = "switch"
		}
		d.Status = "new"
		d.Options = opts[key]
		if v := dec[key]; v != "" {
			d.Status = v
		}
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := strings.ToLower(out[i].Name), strings.ToLower(out[j].Name)
		if a != b {
			return a < b
		}
		return out[i].ID < out[j].ID
	})
	return out
}

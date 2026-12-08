package hafake

import (
	"math/rand"
	"strconv"
	"time"
)

// Demo fills the fake with a small home: rooms, lamps, plugs, a camera,
// sensors, blinds, a thermostat, a fan, scenes and things to leave out.
func (s *Server) Demo() {
	s.AddArea("wohnzimmer", "Wohnzimmer")
	s.AddArea("kueche", "Küche")
	s.AddArea("buero", "Büro")
	s.AddArea("garten", "Garten")
	s.AddArea("schlafzimmer", "Schlafzimmer")

	light := func(id, name string, color bool) State {
		a := map[string]any{"friendly_name": name, "brightness": 180, "color_mode": "brightness", "supported_color_modes": []any{"brightness"}, "supported_features": 40}
		if color {
			a["supported_color_modes"] = []any{"color_temp", "hs"}
			a["color_mode"], a["hs_color"] = "hs", []any{32.0, 70.0}
			a["min_color_temp_kelvin"], a["max_color_temp_kelvin"], a["color_temp_kelvin"] = 2000, 6500, nil
		}
		return State{EntityID: id, State: "on", Attributes: a}
	}
	sensor := func(id, name, class, unit, v string) State {
		return State{EntityID: id, State: v, Attributes: map[string]any{"friendly_name": name, "device_class": class, "unit_of_measurement": unit, "state_class": "measurement"}}
	}
	plug := func(dev, area, name, entity string, on bool, watt string, kwh string) {
		st := "off"
		if on {
			st = "on"
		}
		s.AddDevice(Device{ID: dev, Name: name, Manufacturer: "Shelly", Model: "Plus Plug S", AreaID: Str(area)},
			State{EntityID: "switch." + entity, State: st, Attributes: map[string]any{"friendly_name": name}},
			sensor("sensor."+entity+"_power", name+" Leistung", "power", "W", watt),
			sensor("sensor."+entity+"_energy", name+" Energie", "energy", "kWh", kwh))
	}

	s.AddDevice(Device{ID: "a1b2c3d4e5f60718293a4b5c6d7e8f01", Name: "Stehlampe", Manufacturer: "Philips", Model: "Hue Go", AreaID: Str("wohnzimmer")},
		light("light.stehlampe", "Stehlampe", true))
	s.AddDevice(Device{ID: "a1b2c3d4e5f60718293a4b5c6d7e8f02", Name: "Deckenlicht", Manufacturer: "IKEA", Model: "TRÅDFRI", AreaID: Str("wohnzimmer")},
		light("light.deckenlicht", "Deckenlicht", false))
	plug("a1b2c3d4e5f60718293a4b5c6d7e8f03", "wohnzimmer", "Fernseher", "fernseher", true, "84.2", "112.47")
	plug("a1b2c3d4e5f60718293a4b5c6d7e8f04", "kueche", "Kaffeemaschine", "kaffeemaschine", false, "0", "41.9")
	plug("a1b2c3d4e5f60718293a4b5c6d7e8f05", "buero", "Schreibtisch", "schreibtisch", true, "126.5", "302.18")
	s.AddDevice(Device{ID: "a1b2c3d4e5f60718293a4b5c6d7e8f06", Name: "Küchenlicht", Manufacturer: "Philips", Model: "Hue White", AreaID: Str("kueche")},
		light("light.kuechenlicht", "Küchenlicht", false))
	s.AddDevice(Device{ID: "a1b2c3d4e5f60718293a4b5c6d7e8f07", Name: "Klima Büro", Manufacturer: "Aqara", Model: "TH-S02", AreaID: Str("buero")},
		sensor("sensor.klima_buero_temperatur", "Klima Büro Temperatur", "temperature", "°C", "21.4"),
		sensor("sensor.klima_buero_luftfeuchtigkeit", "Klima Büro Luftfeuchtigkeit", "humidity", "%", "47"),
		sensor("sensor.klima_buero_batterie", "Klima Büro Batterie", "battery", "%", "88"),
		State{EntityID: "sensor.klima_buero_signal", State: "-61", Attributes: map[string]any{"friendly_name": "Klima Büro Signal", "device_class": "signal_strength", "unit_of_measurement": "dBm"}})
	s.AddDevice(Device{ID: "a1b2c3d4e5f60718293a4b5c6d7e8f08", Name: "Rollladen", Manufacturer: "Somfy", Model: "RTS", AreaID: Str("wohnzimmer")},
		State{EntityID: "cover.rollladen", State: "open", Attributes: map[string]any{"friendly_name": "Rollladen", "current_position": 70, "device_class": "shutter", "supported_features": 15}})
	s.AddDevice(Device{ID: "a1b2c3d4e5f60718293a4b5c6d7e8f09", Name: "Thermostat", Manufacturer: "tado", Model: "Smart Radiator", AreaID: Str("schlafzimmer")},
		State{EntityID: "climate.thermostat", State: "heat", Attributes: map[string]any{"friendly_name": "Thermostat", "current_temperature": 19.5, "temperature": 20.5, "min_temp": 5, "max_temp": 25, "target_temp_step": 0.5, "hvac_modes": []any{"off", "heat", "auto"}, "hvac_action": "heating"}})
	s.AddDevice(Device{ID: "a1b2c3d4e5f60718293a4b5c6d7e8f0a", Name: "Ventilator", Manufacturer: "Dyson", Model: "Pure Cool", AreaID: Str("schlafzimmer")},
		State{EntityID: "fan.ventilator", State: "off", Attributes: map[string]any{"friendly_name": "Ventilator", "percentage": 0, "percentage_step": 10, "oscillating": false, "supported_features": 3}})
	s.AddDevice(Device{ID: "a1b2c3d4e5f60718293a4b5c6d7e8f0b", Name: "Gartenkamera", Manufacturer: "Reolink", Model: "RLC-510A", AreaID: Str("garten")},
		State{EntityID: "camera.gartenkamera", State: "streaming", Attributes: map[string]any{"friendly_name": "Gartenkamera", "access_token": "secret-camera-token", "entity_picture": "/api/camera_proxy/camera.gartenkamera?token=secret-camera-token", "supported_features": 2}},
		State{EntityID: "binary_sensor.gartenkamera_bewegung", State: "off", Attributes: map[string]any{"friendly_name": "Gartenkamera Bewegung", "device_class": "motion"}})
	s.AddDevice(Device{ID: "a1b2c3d4e5f60718293a4b5c6d7e8f0c", Name: "Haustür", Manufacturer: "Aqara", Model: "MCCGQ11LM"},
		State{EntityID: "binary_sensor.haustuer", State: "off", Attributes: map[string]any{"friendly_name": "Haustür", "device_class": "door"}})
	// only diagnostics: not suggested
	s.AddDevice(Device{ID: "a1b2c3d4e5f60718293a4b5c6d7e8f0d", Name: "Router", Manufacturer: "AVM", Model: "FRITZ!Box 7590"},
		State{EntityID: "sensor.router_upload", State: "2.1", Attributes: map[string]any{"friendly_name": "Router Upload", "unit_of_measurement": "MB/s", "device_class": "data_rate"}})
	// scenes and scripts have no device
	s.AddEntity(&Entity{EntityID: "scene.filmabend", AreaID: Str("wohnzimmer")}, State{EntityID: "scene.filmabend", State: "unknown", Attributes: map[string]any{"friendly_name": "Filmabend"}})
	s.AddEntity(&Entity{EntityID: "script.alles_aus"}, State{EntityID: "script.alles_aus", State: "off", Attributes: map[string]any{"friendly_name": "Alles aus"}})
	s.AddEntity(nil, State{EntityID: "sun.sun", State: "above_horizon", Attributes: map[string]any{"friendly_name": "Sun"}})
	// people (presence): no device, like in Home Assistant
	s.AddEntity(nil, State{EntityID: "person.robin", State: "home", Attributes: map[string]any{"friendly_name": "Robin"}, LastChanged: time.Now().Add(-3 * time.Hour).UTC().Format(time.RFC3339)})
	s.AddEntity(nil, State{EntityID: "person.anna", State: "not_home", Attributes: map[string]any{"friendly_name": "Anna"}, LastChanged: time.Now().Add(-40 * time.Minute).UTC().Format(time.RFC3339)})
}

// Wiggle changes the plugs' power now and then, like real meters.
func (s *Server) Wiggle(stop <-chan struct{}) {
	t := time.NewTicker(3 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
			for _, id := range []string{"sensor.fernseher_power", "sensor.schreibtisch_power"} {
				st := s.State(id)
				if st.EntityID == "" {
					continue
				}
				base := 84.0
				if id == "sensor.schreibtisch_power" {
					base = 126
				}
				st.State = strconv.FormatFloat(base+rand.Float64()*8-4, 'f', 1, 64)
				s.SetState(st)
			}
		}
	}
}

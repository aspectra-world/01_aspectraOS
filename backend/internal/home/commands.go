package home

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strings"
)

// Command is what the browser may ask for: a Home Assistant service of the
// entity's own domain, with a few checked fields.
type Command struct {
	Service string         `json:"service"`
	Data    map[string]any `json:"data"`
}

type numRange struct{ min, max float64 }

var onOff = map[string][]string{"turn_on": nil, "turn_off": nil, "toggle": nil}

// domain → service → allowed fields
var services = map[string]map[string][]string{
	"light":         {"turn_on": {"brightness_pct", "hs_color", "color_temp_kelvin"}, "turn_off": nil, "toggle": nil},
	"switch":        onOff,
	"input_boolean": onOff,
	"fan":           {"turn_on": nil, "turn_off": nil, "toggle": nil, "set_percentage": {"percentage"}, "oscillate": {"oscillating"}},
	"cover":         {"open_cover": nil, "close_cover": nil, "stop_cover": nil, "set_cover_position": {"position"}},
	"climate":       {"set_temperature": {"temperature"}, "set_hvac_mode": {"hvac_mode"}, "turn_on": nil, "turn_off": nil},
	"scene":         {"turn_on": nil},
	"script":        {"turn_on": nil},
}

var ranges = map[string]numRange{
	"brightness_pct": {0, 100}, "color_temp_kelvin": {1000, 12000}, "percentage": {0, 100}, "position": {0, 100}, "temperature": {-30, 60},
}

// ErrNotAdded: the entity does not belong to a device added in aspectra Home.
var ErrNotAdded = errors.New("not-added")

// ErrInvalid: a service or field aspectra Home does not send.
type ErrInvalid struct{ Msg string }

func (e *ErrInvalid) Error() string { return e.Msg }

func num(v any) (float64, bool) {
	f, ok := v.(float64)
	return f, ok && !math.IsNaN(f) && !math.IsInf(f, 0)
}

// validate checks a command for an entity and returns the service data.
func validate(e Entity, c Command) (map[string]any, error) {
	allowed, ok := services[e.Domain][c.Service]
	if !ok {
		if _, known := services[e.Domain]; !known {
			return nil, &ErrInvalid{"Dieses Gerät lässt sich nicht steuern"}
		}
		return nil, &ErrInvalid{"Unbekannter Befehl"}
	}
	data := map[string]any{"entity_id": e.ID}
	for k, v := range c.Data {
		if !contains(allowed, k) {
			return nil, &ErrInvalid{"Unbekanntes Feld " + k}
		}
		switch k {
		case "hs_color":
			l, ok := v.([]any)
			if !ok || len(l) != 2 {
				return nil, &ErrInvalid{"Ungültige Farbe"}
			}
			h, ok1 := num(l[0])
			sat, ok2 := num(l[1])
			if !ok1 || !ok2 || h < 0 || h > 360 || sat < 0 || sat > 100 {
				return nil, &ErrInvalid{"Ungültige Farbe"}
			}
			data[k] = []float64{h, sat}
		case "hvac_mode":
			m, _ := v.(string)
			modes, _ := e.Attributes["hvac_modes"].([]any)
			found := false
			for _, x := range modes {
				if x == m {
					found = true
				}
			}
			if !found {
				return nil, &ErrInvalid{"Unbekannter Modus"}
			}
			data[k] = m
		case "oscillating":
			b, ok := v.(bool)
			if !ok {
				return nil, &ErrInvalid{"Ungültiger Wert für " + k}
			}
			data[k] = b
		default:
			f, ok := num(v)
			r := ranges[k]
			if !ok || f < r.min || f > r.max {
				return nil, &ErrInvalid{fmt.Sprintf("%s muss zwischen %g und %g liegen", k, r.min, r.max)}
			}
			data[k] = f
		}
	}
	return data, nil
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

// Call sends a command for an entity of an added device. It returns the
// device's name for the audit log.
func (s *Service) Call(ctx context.Context, entityID string, c Command) (string, error) {
	s.mu.Lock()
	ready := s.ready && s.status.Connected
	d, e, ok := s.addedEntity(entityID)
	s.mu.Unlock()
	if !ready {
		return "", ErrNotConnected
	}
	if !ok {
		return "", ErrNotAdded
	}
	if d.Options.ReadOnly {
		return d.Name, ErrReadOnly
	}
	data, err := validate(e, c)
	if err != nil {
		return d.Name, err
	}
	resp, err := s.rest(ctx, s.config(), "POST", "/api/services/"+e.Domain+"/"+c.Service, data)
	if err != nil {
		return d.Name, err
	}
	io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	resp.Body.Close()
	return d.Name, nil
}

// Camera forwards a still picture (stream=false) or the MJPEG live stream of
// a camera entity of an added device.
func (s *Service) Camera(w http.ResponseWriter, r *http.Request, entityID string, stream bool) error {
	s.mu.Lock()
	_, e, ok := s.addedEntity(entityID)
	s.mu.Unlock()
	if !ok || e.Domain != "camera" {
		return ErrNotAdded
	}
	c := s.config()
	path := "/api/camera_proxy/"
	client := s.hc
	if stream {
		path, client = "/api/camera_proxy_stream/", s.sc
	}
	req, err := http.NewRequestWithContext(r.Context(), "GET", c.URL+path+url.PathEscape(entityID), nil)
	if err != nil {
		return ErrUnreachable
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	resp, err := client.Do(req)
	if err != nil {
		return ErrUnreachable
	}
	defer resp.Body.Close()
	ct := resp.Header.Get("Content-Type")
	switch {
	case resp.StatusCode == 401 || resp.StatusCode == 403:
		return ErrAuth
	case resp.StatusCode >= 300:
		return &HTTPProblem{resp.StatusCode}
	case stream && !strings.HasPrefix(ct, "multipart/x-mixed-replace"):
		return &HTTPProblem{502}
	case !stream && !strings.HasPrefix(ct, "image/"):
		return &HTTPProblem{502}
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "no-store")
	if !stream {
		_, err := io.Copy(w, io.LimitReader(resp.Body, 20<<20))
		return err
	}
	fl, _ := w.(http.Flusher)
	buf := make([]byte, 32<<10)
	for {
		n, err := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := w.Write(buf[:n]); werr != nil {
				return nil
			}
			if fl != nil {
				fl.Flush()
			}
		}
		if err != nil {
			return nil
		}
	}
}

// SnapshotFor returns a camera picture from the same added device as a sensor (motion notification), or nil.
func (s *Service) SnapshotFor(ctx context.Context, sensor string) []byte {
	s.mu.Lock()
	d, _, ok := s.addedEntity(sensor)
	s.mu.Unlock()
	if !ok {
		return nil
	}
	cam := ""
	for _, e := range d.Entities {
		if e.Domain == "camera" {
			cam = e.ID
		}
	}
	if cam == "" {
		return nil
	}
	return s.CameraSnapshot(ctx, cam)
}

// CameraSnapshot returns the current picture of a camera entity, or nil.
func (s *Service) CameraSnapshot(ctx context.Context, cam string) []byte {
	if !strings.HasPrefix(cam, "camera.") {
		return nil
	}
	c := s.config()
	req, err := http.NewRequestWithContext(ctx, "GET", c.URL+"/api/camera_proxy/"+url.PathEscape(cam), nil)
	if err != nil {
		return nil
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	resp, err := s.hc.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 || !strings.HasPrefix(resp.Header.Get("Content-Type"), "image/") {
		return nil
	}
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	return b
}

// DeviceName of the added device an entity belongs to ("" when none).
func (s *Service) DeviceName(entity string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if d, _, ok := s.addedEntity(entity); ok {
		return d.Name
	}
	return ""
}

// StateOf returns an entity's current state ("" when unknown).
func (s *Service) StateOf(entity string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.states[entity].State
}

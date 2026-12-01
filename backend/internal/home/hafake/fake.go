// Package hafake is a small simulated Home Assistant: REST API (root,
// services, camera proxy) and WebSocket API (auth, registries, states,
// subscribe_events). It backs the tests of aspectra Home and cmd/hasim for
// trying the app without a real Home Assistant.
package hafake

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

type Area struct {
	ID   string `json:"area_id"`
	Name string `json:"name"`
}

type Device struct {
	ID           string  `json:"id"`
	Name         string  `json:"name"`
	NameByUser   *string `json:"name_by_user"`
	Manufacturer string  `json:"manufacturer"`
	Model        string  `json:"model"`
	AreaID       *string `json:"area_id"`
	DisabledBy   *string `json:"disabled_by"`
}

type Entity struct {
	EntityID       string  `json:"entity_id"`
	DeviceID       *string `json:"device_id"`
	AreaID         *string `json:"area_id"`
	EntityCategory *string `json:"entity_category"`
	HiddenBy       *string `json:"hidden_by"`
	DisabledBy     *string `json:"disabled_by"`
}

type State struct {
	EntityID    string         `json:"entity_id"`
	State       string         `json:"state"`
	Attributes  map[string]any `json:"attributes"`
	LastChanged string         `json:"last_changed"`
}

// Call is a service call the fake received.
type Call struct {
	Domain, Service string
	Data            map[string]any
}

type Server struct {
	Token string

	mu       sync.Mutex
	areas    []Area
	devices  []Device
	entities []Entity
	states   map[string]State
	calls    []Call
	subs     map[*sub]bool
}

type sub struct {
	mu  sync.Mutex
	c   *websocket.Conn
	ids map[string][]int // event type → subscription ids
}

func New(token string) *Server {
	return &Server{Token: token, states: map[string]State{}, subs: map[*sub]bool{}}
}

func Str(s string) *string { return &s }

func (s *Server) AddArea(id, name string) {
	s.mu.Lock()
	s.areas = append(s.areas, Area{id, name})
	s.mu.Unlock()
	s.emit("area_registry_updated", map[string]any{"action": "create", "area_id": id})
}

// AddDevice registers a device with its entities and their states.
func (s *Server) AddDevice(d Device, states ...State) {
	s.mu.Lock()
	s.devices = append(s.devices, d)
	for _, st := range states {
		s.entities = append(s.entities, Entity{EntityID: st.EntityID, DeviceID: Str(d.ID)})
	}
	s.mu.Unlock()
	s.emit("device_registry_updated", map[string]any{"action": "create", "device_id": d.ID})
	for _, st := range states {
		s.SetState(st)
	}
}

// AddEntity registers an entity, with a registry entry when reg is set.
func (s *Server) AddEntity(reg *Entity, st State) {
	if reg != nil {
		s.mu.Lock()
		s.entities = append(s.entities, *reg)
		s.mu.Unlock()
	}
	s.SetState(st)
}

// SetState changes an entity's state and sends state_changed.
func (s *Server) SetState(st State) {
	if st.Attributes == nil {
		st.Attributes = map[string]any{}
	}
	st.LastChanged = time.Now().UTC().Format(time.RFC3339Nano)
	s.mu.Lock()
	old, had := s.states[st.EntityID]
	s.states[st.EntityID] = st
	s.mu.Unlock()
	data := map[string]any{"entity_id": st.EntityID, "new_state": st, "old_state": nil}
	if had {
		data["old_state"] = old
	}
	s.emit("state_changed", data)
}

func (s *Server) State(id string) State {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.states[id]
}

func (s *Server) Calls() []Call {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Call(nil), s.calls...)
}

// Subscribers: open WebSocket connections that subscribed to state_changed.
func (s *Server) Subscribers() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for c := range s.subs {
		c.mu.Lock()
		if len(c.ids["state_changed"]) > 0 {
			n++
		}
		c.mu.Unlock()
	}
	return n
}

// DropConnections closes every WebSocket (Home Assistant restarting).
func (s *Server) DropConnections() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for c := range s.subs {
		c.c.CloseNow()
	}
}

func (s *Server) emit(eventType string, data any) {
	s.mu.Lock()
	subs := make([]*sub, 0, len(s.subs))
	for c := range s.subs {
		subs = append(subs, c)
	}
	s.mu.Unlock()
	for _, c := range subs {
		c.mu.Lock()
		for _, id := range c.ids[eventType] {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			wsjson.Write(ctx, c.c, map[string]any{"id": id, "type": "event", "event": map[string]any{
				"event_type": eventType, "data": data, "origin": "LOCAL", "time_fired": time.Now().UTC().Format(time.RFC3339Nano)}})
			cancel()
		}
		c.mu.Unlock()
	}
}

func (s *Server) authorized(r *http.Request) bool {
	return r.Header.Get("Authorization") == "Bearer "+s.Token
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Path
	if p == "/api/websocket" {
		s.websocket(w, r)
		return
	}
	if !s.authorized(r) {
		http.Error(w, "401: Unauthorized", http.StatusUnauthorized)
		return
	}
	switch {
	case p == "/api/" && r.Method == "GET":
		writeJSON(w, map[string]string{"message": "API running."})
	case strings.HasPrefix(p, "/api/services/") && r.Method == "POST":
		parts := strings.Split(strings.TrimPrefix(p, "/api/services/"), "/")
		if len(parts) != 2 {
			http.NotFound(w, r)
			return
		}
		var data map[string]any
		json.NewDecoder(r.Body).Decode(&data)
		s.mu.Lock()
		s.calls = append(s.calls, Call{parts[0], parts[1], data})
		s.mu.Unlock()
		changed := s.applyService(parts[0], parts[1], data)
		writeJSON(w, changed)
	case strings.HasPrefix(p, "/api/history/period/") && r.Method == "GET":
		s.history(w, r, strings.TrimPrefix(p, "/api/history/period/"))
	case strings.HasPrefix(p, "/api/camera_proxy_stream/"):
		s.mjpeg(w, r, strings.TrimPrefix(p, "/api/camera_proxy_stream/"))
	case strings.HasPrefix(p, "/api/camera_proxy/"):
		id := strings.TrimPrefix(p, "/api/camera_proxy/")
		if _, ok := s.stateOK(id); !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		w.Write(frame(0))
	default:
		http.NotFound(w, r)
	}
}

func (s *Server) stateOK(id string) (State, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, ok := s.states[id]
	return st, ok
}

// applyService changes states roughly like Home Assistant would.
func (s *Server) applyService(domain, service string, data map[string]any) []State {
	id, _ := data["entity_id"].(string)
	st, ok := s.stateOK(id)
	if !ok {
		return []State{}
	}
	attrs := map[string]any{}
	for k, v := range st.Attributes {
		attrs[k] = v
	}
	st.Attributes = attrs
	switch service {
	case "turn_on":
		st.State = "on"
		if domain == "scene" || domain == "script" {
			st.State = time.Now().UTC().Format(time.RFC3339)
		}
		if b, ok := data["brightness_pct"].(float64); ok {
			attrs["brightness"] = int(b*255/100 + 0.5)
		}
		if hs, ok := data["hs_color"].([]any); ok {
			attrs["hs_color"], attrs["color_mode"] = hs, "hs"
		}
		if k, ok := data["color_temp_kelvin"].(float64); ok {
			attrs["color_temp_kelvin"], attrs["color_mode"] = k, "color_temp"
		}
		if domain == "light" && attrs["brightness"] == nil {
			attrs["brightness"] = 255
		}
	case "turn_off":
		st.State = "off"
		if domain == "light" {
			attrs["brightness"] = nil
		}
	case "toggle":
		if st.State == "on" {
			st.State = "off"
		} else {
			st.State = "on"
		}
	case "open_cover":
		st.State, attrs["current_position"] = "open", 100
	case "close_cover":
		st.State, attrs["current_position"] = "closed", 0
	case "set_cover_position":
		pos, _ := data["position"].(float64)
		attrs["current_position"] = int(pos)
		st.State = "open"
		if pos == 0 {
			st.State = "closed"
		}
	case "set_temperature":
		attrs["temperature"] = data["temperature"]
	case "set_hvac_mode":
		st.State, _ = data["hvac_mode"].(string)
	case "set_percentage":
		attrs["percentage"] = data["percentage"]
		st.State = "on"
	case "oscillate":
		attrs["oscillating"] = data["oscillating"]
	}
	s.SetState(st)
	return []State{s.State(id)}
}

func (s *Server) mjpeg(w http.ResponseWriter, r *http.Request, id string) {
	if _, ok := s.stateOK(id); !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "multipart/x-mixed-replace;boundary=frame")
	fl, _ := w.(http.Flusher)
	for i := 0; ; i++ {
		f := frame(i)
		fmt.Fprintf(w, "--frame\r\nContent-Type: image/jpeg\r\nContent-Length: %d\r\n\r\n", len(f))
		w.Write(f)
		w.Write([]byte("\r\n"))
		if fl != nil {
			fl.Flush()
		}
		select {
		case <-r.Context().Done():
			return
		case <-time.After(500 * time.Millisecond):
		}
	}
}

// frame: a small moving picture, so a live stream visibly changes.
func frame(i int) []byte {
	const W, H = 320, 180
	img := image.NewRGBA(image.Rect(0, 0, W, H))
	x0 := (i * 12) % W
	for y := 0; y < H; y++ {
		for x := 0; x < W; x++ {
			c := color.RGBA{uint8(40 + y/3), uint8(60 + y/4), uint8(90 + x/6), 255}
			if x >= x0 && x < x0+40 && y > 70 && y < 110 {
				c = color.RGBA{250, 200, 80, 255}
			}
			img.Set(x, y, c)
		}
	}
	var b bytes.Buffer
	jpeg.Encode(&b, img, &jpeg.Options{Quality: 70})
	return b.Bytes()
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

func (s *Server) websocket(w http.ResponseWriter, r *http.Request) {
	c, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}
	defer c.CloseNow()
	ctx := r.Context()
	cl := &sub{c: c, ids: map[string][]int{}}
	write := func(v any) error {
		cl.mu.Lock()
		defer cl.mu.Unlock()
		return wsjson.Write(ctx, c, v)
	}
	write(map[string]string{"type": "auth_required", "ha_version": "2026.11.3"})
	var auth struct {
		Type        string `json:"type"`
		AccessToken string `json:"access_token"`
	}
	if wsjson.Read(ctx, c, &auth) != nil {
		return
	}
	if auth.Type != "auth" || auth.AccessToken != s.Token {
		write(map[string]string{"type": "auth_invalid", "message": "Invalid access token or password"})
		return
	}
	write(map[string]string{"type": "auth_ok", "ha_version": "2026.11.3"})
	s.mu.Lock()
	s.subs[cl] = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.subs, cl)
		s.mu.Unlock()
	}()
	for {
		var m map[string]any
		if wsjson.Read(ctx, c, &m) != nil {
			return
		}
		id, _ := m["id"].(float64)
		typ, _ := m["type"].(string)
		result := func(v any) { write(map[string]any{"id": int(id), "type": "result", "success": true, "result": v}) }
		s.mu.Lock()
		switch typ {
		case "config/area_registry/list":
			l := append([]Area{}, s.areas...)
			s.mu.Unlock()
			result(l)
		case "config/device_registry/list":
			l := append([]Device{}, s.devices...)
			s.mu.Unlock()
			result(l)
		case "config/entity_registry/list":
			l := append([]Entity{}, s.entities...)
			s.mu.Unlock()
			result(l)
		case "get_states":
			l := []State{}
			for _, st := range s.states {
				l = append(l, st)
			}
			s.mu.Unlock()
			result(l)
		case "subscribe_events":
			et, _ := m["event_type"].(string)
			s.mu.Unlock()
			cl.mu.Lock()
			cl.ids[et] = append(cl.ids[et], int(id))
			cl.mu.Unlock()
			result(nil)
		case "ping":
			s.mu.Unlock()
			write(map[string]any{"id": int(id), "type": "pong"})
		default:
			s.mu.Unlock()
			write(map[string]any{"id": int(id), "type": "result", "success": false, "error": map[string]string{"code": "unknown_command", "message": "Unknown command."}})
		}
	}
}

// history answers /api/history/period with hourly readings of energy meters
// that end at the meter's current value: more in the evening, less at night.
func (s *Server) history(w http.ResponseWriter, r *http.Request, from string) {
	start, err1 := time.Parse(time.RFC3339, from)
	end, err2 := time.Parse(time.RFC3339, r.URL.Query().Get("end_time"))
	if err1 != nil || err2 != nil || end.Before(start) {
		http.Error(w, "bad time", http.StatusBadRequest)
		return
	}
	out := [][]map[string]any{}
	for _, id := range strings.Split(r.URL.Query().Get("filter_entity_id"), ",") {
		st, ok := s.stateOK(id)
		if !ok {
			continue
		}
		v, err := strconv.ParseFloat(st.State, 64)
		if err != nil {
			continue
		}
		h := 0
		for _, c := range id {
			h += int(c)
		}
		base := 0.02 + float64(h%7)*0.012 // kWh per hour
		var pts []map[string]any
		for t := end.Truncate(time.Hour); !t.Before(start); t = t.Add(-time.Hour) {
			pts = append(pts, map[string]any{"state": strconv.FormatFloat(v, 'f', 3, 64), "last_changed": t.UTC().Format(time.RFC3339)})
			hr := t.Local().Hour()
			f := 0.3
			if hr >= 17 && hr <= 22 {
				f = 1.6
			} else if hr >= 7 && hr < 17 {
				f = 0.8
			}
			f *= 1 + 0.25*float64((t.YearDay()*h)%5)/4
			v -= base * f
		}
		for i, j := 0, len(pts)-1; i < j; i, j = i+1, j-1 {
			pts[i], pts[j] = pts[j], pts[i]
		}
		if len(pts) > 0 {
			pts[0]["entity_id"] = id
			out = append(out, pts)
		}
	}
	writeJSON(w, out)
}

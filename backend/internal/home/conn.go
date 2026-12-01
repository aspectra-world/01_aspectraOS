package home

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

// ---------- REST ----------

func (s *Service) rest(ctx context.Context, c config, method, path string, body any) (*http.Response, error) {
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.URL+path, rd)
	if err != nil {
		return nil, ErrUnreachable
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := s.hc.Do(req)
	if err != nil {
		return nil, ErrUnreachable
	}
	switch {
	case resp.StatusCode == 401 || resp.StatusCode == 403:
		resp.Body.Close()
		return nil, ErrAuth
	case resp.StatusCode >= 300:
		resp.Body.Close()
		return nil, &HTTPProblem{resp.StatusCode}
	}
	return resp, nil
}

// HTTPProblem: Home Assistant answered with an error status.
type HTTPProblem struct{ Code int }

func (e *HTTPProblem) Error() string { return "home assistant: status " + itoa(int64(e.Code)) }

// ping checks address and token with the REST API root.
func (s *Service) ping(ctx context.Context, c config) error {
	resp, err := s.rest(ctx, c, "GET", "/api/", nil)
	if err != nil {
		var hp *HTTPProblem
		if errors.As(err, &hp) {
			return ErrUnreachable // something else answers there
		}
		return err
	}
	defer resp.Body.Close()
	var out struct{ Message string }
	if json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&out) != nil || out.Message == "" {
		return ErrUnreachable
	}
	return nil
}

// ---------- WebSocket ----------

type wsMsg struct {
	ID      int             `json:"id"`
	Type    string          `json:"type"`
	Success bool            `json:"success"`
	Result  json.RawMessage `json:"result"`
	Event   *struct {
		EventType string          `json:"event_type"`
		Data      json.RawMessage `json:"data"`
	} `json:"event"`
	HAVersion string `json:"ha_version"`
}

func wsURL(httpURL string) string {
	if strings.HasPrefix(httpURL, "https://") {
		return "wss://" + strings.TrimPrefix(httpURL, "https://") + "/api/websocket"
	}
	return "ws://" + strings.TrimPrefix(httpURL, "http://") + "/api/websocket"
}

// session runs one WebSocket connection: authenticate, load the registries and
// states, then follow state changes and registry updates until it breaks.
func (s *Service) session(ctx context.Context, c config) error {
	dctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(dctx, wsURL(c.URL), &websocket.DialOptions{HTTPClient: s.hc})
	if err != nil {
		return ErrUnreachable
	}
	defer conn.CloseNow()
	conn.SetReadLimit(64 << 20) // registries of large homes are several MB

	var m wsMsg
	if wsjson.Read(dctx, conn, &m) != nil || m.Type != "auth_required" {
		return ErrProtocol
	}
	if wsjson.Write(dctx, conn, map[string]string{"type": "auth", "access_token": c.Token}) != nil {
		return ErrUnreachable
	}
	m = wsMsg{}
	if wsjson.Read(dctx, conn, &m) != nil {
		return ErrProtocol
	}
	switch m.Type {
	case "auth_ok":
	case "auth_invalid":
		return ErrAuth
	default:
		return ErrProtocol
	}
	s.mu.Lock()
	s.status.Version = m.HAVersion
	s.mu.Unlock()

	// everything below writes from this goroutine only; a reader feeds msgs
	msgs := make(chan wsMsg, 64)
	readErr := make(chan error, 1)
	go func() {
		for {
			var m wsMsg
			if err := wsjson.Read(ctx, conn, &m); err != nil {
				readErr <- err
				return
			}
			select {
			case msgs <- m:
			case <-ctx.Done():
				return
			}
		}
	}()

	next := 0
	pending := map[int]string{} // id → what the result is
	send := func(kind string, extra map[string]any) error {
		next++
		msg := map[string]any{"id": next, "type": kind}
		for k, v := range extra {
			msg[k] = v
		}
		if kind != "subscribe_events" && kind != "ping" {
			pending[next] = kind
		}
		wctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		return wsjson.Write(wctx, conn, msg)
	}
	loadRegistries := func() error {
		for _, k := range []string{"config/area_registry/list", "config/device_registry/list", "config/entity_registry/list"} {
			if err := send(k, nil); err != nil {
				return err
			}
		}
		return nil
	}
	if err := loadRegistries(); err != nil {
		return ErrUnreachable
	}
	if err := send("get_states", nil); err != nil {
		return ErrUnreachable
	}
	subs := map[int]bool{}
	for _, ev := range []string{"state_changed", "device_registry_updated", "entity_registry_updated", "area_registry_updated"} {
		if err := send("subscribe_events", map[string]any{"event_type": ev}); err != nil {
			return ErrUnreachable
		}
		subs[next] = true
	}

	initial := 4 // results until the first picture is complete
	heartbeat := time.NewTicker(30 * time.Second)
	defer heartbeat.Stop()
	var reload <-chan time.Time
	pongDue := time.Time{}
	for {
		select {
		case <-ctx.Done():
			conn.Close(websocket.StatusNormalClosure, "")
			return ctx.Err()
		case <-readErr:
			return ErrUnreachable
		case <-heartbeat.C:
			if !pongDue.IsZero() && time.Now().After(pongDue) {
				return ErrUnreachable
			}
			if send("ping", nil) != nil {
				return ErrUnreachable
			}
			pongDue = time.Now().Add(20 * time.Second)
		case <-reload:
			// registries changed (new device, renamed, moved): load them again
			reload = nil
			if loadRegistries() != nil {
				return ErrUnreachable
			}
		case m := <-msgs:
			switch m.Type {
			case "pong":
				pongDue = time.Time{}
			case "result":
				kind, ok := pending[m.ID]
				delete(pending, m.ID)
				if !ok {
					if !m.Success && subs[m.ID] {
						return ErrProtocol
					}
					continue
				}
				if !m.Success {
					return ErrProtocol
				}
				if err := s.apply(kind, m.Result); err != nil {
					return ErrProtocol
				}
				if initial > 0 {
					if initial--; initial == 0 {
						s.mu.Lock()
						s.ready = true
						s.status.Connected, s.status.Problem = true, ""
						s.rewatch(s.decisions())
						ver := s.status.Version
						s.mu.Unlock()
						s.log.Info("home assistant connected", "version", ver)
						s.publishStatus()
						s.publish(map[string]any{"kind": "devices"})
					}
				} else if kind == "config/entity_registry/list" {
					// last of a reload
					s.mu.Lock()
					s.rewatch(s.decisions())
					s.mu.Unlock()
					s.publish(map[string]any{"kind": "devices"})
				}
			case "event":
				if m.Event == nil {
					continue
				}
				if m.Event.EventType == "state_changed" {
					s.stateChanged(m.Event.Data)
				} else if reload == nil {
					reload = time.After(2 * time.Second) // several updates come in a burst
				}
			}
		}
	}
}

// apply stores a registry list or the states.
func (s *Service) apply(kind string, raw json.RawMessage) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch kind {
	case "config/area_registry/list":
		var l []area
		if err := json.Unmarshal(raw, &l); err != nil {
			return err
		}
		s.areas = map[string]area{}
		for _, a := range l {
			s.areas[a.ID] = a
		}
	case "config/device_registry/list":
		var l []regDevice
		if err := json.Unmarshal(raw, &l); err != nil {
			return err
		}
		s.devices = map[string]regDevice{}
		for _, d := range l {
			s.devices[d.ID] = d
		}
	case "config/entity_registry/list":
		var l []regEntity
		if err := json.Unmarshal(raw, &l); err != nil {
			return err
		}
		s.entities = map[string]regEntity{}
		for _, e := range l {
			s.entities[e.EntityID] = e
		}
	case "get_states":
		var l []State
		if err := json.Unmarshal(raw, &l); err != nil {
			return err
		}
		s.states = map[string]State{}
		for _, st := range l {
			s.states[st.EntityID] = st
		}
	}
	return nil
}

func (s *Service) stateChanged(raw json.RawMessage) {
	var d struct {
		EntityID string `json:"entity_id"`
		NewState *State `json:"new_state"`
	}
	if json.Unmarshal(raw, &d) != nil || d.EntityID == "" {
		return
	}
	s.mu.Lock()
	old, known := s.states[d.EntityID]
	if d.NewState == nil {
		delete(s.states, d.EntityID)
	} else {
		s.states[d.EntityID] = *d.NewState
	}
	if !known || d.NewState == nil {
		s.rewatch(s.decisions())
	}
	watched := s.watched[d.EntityID]
	var view Entity
	if watched && d.NewState != nil {
		name := ""
		if re, ok := s.entities[d.EntityID]; ok {
			if rd, ok := s.devices[deref(re.DeviceID)]; ok {
				name = rd.Name
				if n := deref(rd.NameByUser); n != "" {
					name = n
				}
			}
		}
		view = entityView(*d.NewState, name)
		if name == "" { // an entity on its own keeps its full name
			if n, _ := d.NewState.Attributes["friendly_name"].(string); n != "" {
				view.Name = n
			}
		}
	}
	s.mu.Unlock()
	if s.OnState != nil && d.NewState != nil && old.State != d.NewState.State {
		go s.OnState(d.EntityID, old.State, d.NewState.State, d.NewState.Attributes, watched)
	}
	switch {
	case watched && d.NewState != nil:
		s.publish(map[string]any{"kind": "state", "entity": view})
	case !known || d.NewState == nil:
		// an entity appeared or went away: the lists change
		if shown(domainOf(d.EntityID), derefState(d.NewState)) || watched {
			s.publish(map[string]any{"kind": "devices"})
		}
	}
}

func derefState(p *State) State {
	if p == nil {
		return State{}
	}
	return *p
}

package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"unicode/utf8"

	"aspectra.local/aspectrad/internal/auth"
)

// Wall tablet dashboards: per user, edited in the browser's WYSIWYG editor and
// shown only in wall tablet mode (the normal home screen is not affected).

type wallWidget struct {
	ID   string            `json:"id"`
	Type string            `json:"type"`
	W    int               `json:"w"` // columns 1–4
	H    int               `json:"h"` // rows 1–3
	Cfg  map[string]string `json:"cfg"`
}

type wallBoard struct {
	ID      string       `json:"id"`
	Name    string       `json:"name"`
	Dim     int          `json:"dim"`     // minutes until the screen dims, 0 = never
	Format  string       `json:"format"`  // device the editor shows: preset id or WxH, ":portrait" turns it
	Widgets []wallWidget `json:"widgets"` // in display order
	// what the idle screen shows: "" (dimmed clock) or "photos" (photo frame from Immich)
	Saver        string `json:"saver,omitempty"`
	PhotoSource  string `json:"photoSource,omitempty"` // random | favorites | memories | album
	PhotoAlbum   string `json:"photoAlbum,omitempty"`
	PhotoSeconds int    `json:"photoSeconds,omitempty"`
}

var (
	wallIDRe    = regexp.MustCompile(`^[a-z0-9]{1,24}$`)
	wallCfgKey  = regexp.MustCompile(`^[a-zA-Z]{1,20}$`)
	wallFormat  = regexp.MustCompile(`^([a-z0-9-]{1,32}|[0-9]{3,4}x[0-9]{3,4})(:portrait)?$`)
	wallTypes   = map[string]bool{"clock": true, "greeting": true, "device": true, "room": true, "camera": true, "server": true, "containers": true, "apps": true, "printing": true, "text": true, "scene": true, "servers": true, "pinned": true, "weather": true, "music": true, "calendar": true, "waste": true, "list": true, "energy": true, "uptime": true, "nova": true, "people": true, "chores": true, "meals": true, "departures": true, "power": true, "timer": true, "parcels": true, "floorplan": true}
	maxWallSize = 64 << 10
	albumIDRe   = regexp.MustCompile(`^[0-9a-f-]{36}$`)
)

func wallKey(uid int64) string { return fmt.Sprintf("wall.boards.%d", uid) }

func (s *Server) getWall(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	boards := []wallBoard{}
	json.Unmarshal([]byte(s.Store.Setting(wallKey(sess.User.ID), "[]")), &boards)
	return ok(w, boards)
}

func validateWall(boards []wallBoard) error {
	if len(boards) > 10 {
		return bad("Höchstens 10 Wandtablet-Ansichten")
	}
	seen := map[string]bool{}
	for _, b := range boards {
		if !wallIDRe.MatchString(b.ID) || seen[b.ID] {
			return bad("ungültige Ansicht")
		}
		seen[b.ID] = true
		if n := utf8.RuneCountInString(b.Name); n == 0 || n > 40 {
			return bad("Name der Ansicht: 1–40 Zeichen")
		}
		if b.Format != "" && !wallFormat.MatchString(b.Format) {
			return bad("ungültiges Format")
		}
		if b.Dim < 0 || b.Dim > 120 {
			return bad("Abdunkeln: 0–120 Minuten")
		}
		if (b.Saver != "" && b.Saver != "photos") || (b.PhotoSource != "" && !map[string]bool{"random": true, "favorites": true, "memories": true, "album": true}[b.PhotoSource]) ||
			(b.PhotoAlbum != "" && !albumIDRe.MatchString(b.PhotoAlbum)) || b.PhotoSeconds < 0 || b.PhotoSeconds > 600 {
			return bad("ungültiger Fotorahmen")
		}
		if len(b.Widgets) > 60 {
			return bad("Höchstens 60 Elemente je Ansicht")
		}
		ws := map[string]bool{}
		for _, wd := range b.Widgets {
			if !wallIDRe.MatchString(wd.ID) || ws[wd.ID] || !wallTypes[wd.Type] || wd.W < 1 || wd.W > 4 || wd.H < 1 || wd.H > 3 || len(wd.Cfg) > 8 {
				return bad("ungültiges Element in „" + b.Name + "“")
			}
			ws[wd.ID] = true
			for k, v := range wd.Cfg {
				if !wallCfgKey.MatchString(k) || utf8.RuneCountInString(v) > 500 {
					return bad("ungültige Einstellung eines Elements")
				}
			}
		}
	}
	return nil
}

func (s *Server) putWall(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	var in []wallBoard
	if err := decode(r, &in); err != nil {
		return err
	}
	if in == nil {
		in = []wallBoard{}
	}
	if err := validateWall(in); err != nil {
		return err
	}
	b, _ := json.Marshal(in)
	if len(b) > maxWallSize {
		return bad("Wandtablet-Ansichten sind zu groß")
	}
	if err := s.Store.SetSetting(wallKey(sess.User.ID), string(b)); err != nil {
		return err
	}
	return ok(w, in)
}

// ---------- home screen ----------
// The home screen is a board of widgets too (one per user); "null" until the
// user edits it, then the browser builds the first one from the old sections.

func homeKey(uid int64) string { return fmt.Sprintf("home.board.%d", uid) }

func (s *Server) getHomeBoard(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	raw := s.Store.Setting(homeKey(sess.User.ID), "")
	if raw == "" {
		return ok(w, nil)
	}
	var b wallBoard
	json.Unmarshal([]byte(raw), &b)
	return ok(w, b)
}

func (s *Server) putHomeBoard(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	var in wallBoard
	if err := decode(r, &in); err != nil {
		return err
	}
	in.ID, in.Dim, in.Format = "home", 0, ""
	if in.Name == "" {
		in.Name = "Homescreen"
	}
	if in.Widgets == nil {
		in.Widgets = []wallWidget{}
	}
	if err := validateWall([]wallBoard{in}); err != nil {
		return err
	}
	b, _ := json.Marshal(in)
	if len(b) > maxWallSize {
		return bad("Homescreen ist zu groß")
	}
	if err := s.Store.SetSetting(homeKey(sess.User.ID), string(b)); err != nil {
		return err
	}
	return ok(w, in)
}

// ---------- weather widget ----------

func (s *Server) weather(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	lat, err1 := strconv.ParseFloat(r.URL.Query().Get("lat"), 64)
	lon, err2 := strconv.ParseFloat(r.URL.Query().Get("lon"), 64)
	if err1 != nil || err2 != nil {
		return bad("Ort fehlt")
	}
	data, err := s.Weather.Forecast(r.Context(), lat, lon)
	if err != nil {
		return &HTTPError{http.StatusBadGateway, err.Error()}
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Write(data)
	return nil
}

func (s *Server) weatherSearch(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	p, err := s.Weather.Search(r.Context(), r.URL.Query().Get("q"))
	if err != nil {
		return &HTTPError{http.StatusBadGateway, err.Error()}
	}
	return ok(w, p)
}

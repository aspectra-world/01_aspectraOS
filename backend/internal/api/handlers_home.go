package api

import (
	"errors"
	"fmt"
	"net/http"
	"regexp"

	"aspectra.local/aspectrad/internal/auth"
	"aspectra.local/aspectrad/internal/home"
)

// aspectra Home: Home Assistant. Everyone signed in sees the added devices;
// connecting, choosing devices and controlling them is for administrators.

var entityIDRe = regexp.MustCompile(`^[a-z_]+\.[a-z0-9_]{1,200}$`)

// homeErr maps the package's problems to status codes and German messages.
func homeErr(err error) error {
	var p home.Problem
	var inv *home.ErrInvalid
	var hp *home.HTTPProblem
	switch {
	case err == nil:
		return nil
	case errors.As(err, &inv):
		return bad(inv.Msg)
	case errors.Is(err, home.ErrReadOnly):
		return &HTTPError{http.StatusForbidden, "Dieses Gerät ist auf „Nur Wert anzeigen“ gestellt"}
	case errors.Is(err, home.ErrNotAdded):
		return notFound("Gerät ist nicht in aspectra Home")
	case errors.As(err, &hp):
		return &HTTPError{http.StatusBadGateway, "Home Assistant hat den Befehl abgelehnt"}
	case errors.As(err, &p):
		switch p {
		case home.ErrBadURL:
			return bad("Adresse muss mit http:// oder https:// beginnen, z. B. http://homeassistant.local:8123")
		case home.ErrBadToken:
			return bad("Der Token fehlt oder hat kein gültiges Format")
		case home.ErrAuth:
			return &HTTPError{http.StatusBadGateway, "Home Assistant lehnt den Token ab"}
		case home.ErrNotConnected:
			return &HTTPError{http.StatusServiceUnavailable, "Home Assistant ist gerade nicht verbunden"}
		default:
			return &HTTPError{http.StatusBadGateway, "Home Assistant ist unter dieser Adresse nicht erreichbar"}
		}
	}
	return err
}

func (s *Server) homeStatus(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	return ok(w, s.Home.Status())
}

func (s *Server) homeConfig(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	var in struct {
		URL   string `json:"url"`
		Token string `json:"token"`
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	st, err := s.Home.Configure(r.Context(), in.URL, in.Token)
	s.Audit.Record(user(sess), "home.configure", in.URL, err, "")
	if err != nil {
		return homeErr(err)
	}
	return ok(w, st)
}

func (s *Server) homeDisconnect(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	s.Home.Disconnect()
	s.Audit.Record(user(sess), "home.disconnect", "", nil, "")
	return ok(w, map[string]bool{"ok": true})
}

func (s *Server) homeDevices(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	if sess.Guest != nil {
		return ok(w, s.guestOverview(sess.Guest))
	}
	return ok(w, s.Home.Overview(sess.User.IsAdmin()))
}

// homeDecide: {"ids": [...], "status": "added" | "ignored" | ""}
func (s *Server) homeDecide(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	var in struct {
		IDs    []string `json:"ids"`
		Status string   `json:"status"`
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	if len(in.IDs) == 0 || len(in.IDs) > 500 {
		return bad("keine Geräte angegeben")
	}
	for _, id := range in.IDs {
		if !home.ValidID(id) {
			return bad("ungültige Geräte-ID")
		}
	}
	if err := s.Home.Decide(in.IDs, in.Status); err != nil {
		return bad(err.Error())
	}
	action := map[string]string{"added": "home.device.add", "ignored": "home.device.ignore", "": "home.device.reset"}[in.Status]
	for _, id := range in.IDs {
		s.Audit.Record(user(sess), action, id, nil, "")
	}
	return ok(w, map[string]bool{"ok": true})
}

func (s *Server) homeCall(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	id := r.PathValue("entity")
	if !entityIDRe.MatchString(id) {
		return bad("ungültige Entität")
	}
	if sess.Guest != nil && !s.guestEntity(sess.Guest, id) {
		return &HTTPError{http.StatusForbidden, "Dieses Gerät ist für den Gastzugang nicht freigegeben"}
	}
	var in home.Command
	if err := decode(r, &in); err != nil {
		return err
	}
	name, err := s.Home.Call(r.Context(), id, in)
	detail := in.Service
	if name != "" {
		detail = name + ": " + in.Service
	}
	s.Audit.Record(user(sess), "home.control", id, err, detail)
	if err != nil {
		return homeErr(err)
	}
	return ok(w, map[string]bool{"ok": true})
}

func (s *Server) homeCamera(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	id := r.PathValue("entity")
	if !entityIDRe.MatchString(id) {
		return bad("ungültige Entität")
	}
	if sess.Guest != nil && !s.guestEntity(sess.Guest, id) {
		return &HTTPError{http.StatusForbidden, "Diese Kamera ist für den Gastzugang nicht freigegeben"}
	}
	mode := r.PathValue("mode")
	if mode != "snapshot" && mode != "stream" {
		return notFound("unbekannte Ansicht")
	}
	return homeErr(s.Home.Camera(w, r, id, mode == "stream"))
}

func (s *Server) homeGetPins(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	return ok(w, s.Home.Pins(sess.User.ID))
}

func (s *Server) homePutPins(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	var in []string
	if err := decode(r, &in); err != nil {
		return err
	}
	out, err := s.Home.SetPins(sess.User.ID, in)
	if err != nil {
		return bad("ungültige Auswahl für den Homescreen")
	}
	return ok(w, out)
}

func (s *Server) homeOptions(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	id := r.PathValue("id")
	if !home.ValidID(id) {
		return bad("ungültige Geräte-ID")
	}
	var in home.DeviceOptions
	if err := decode(r, &in); err != nil {
		return err
	}
	err := s.Home.SetOptions(id, in)
	s.Audit.Record(user(sess), "home.device.options", id, err, fmt.Sprintf("readOnly=%v confirm=%v", in.ReadOnly, in.Confirm))
	if err != nil {
		return err
	}
	return ok(w, in)
}

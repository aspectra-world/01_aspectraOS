package api

import (
	"net/http"

	"aspectra.local/aspectrad/internal/auth"
	"aspectra.local/aspectrad/internal/notify"
)

func (s *Server) getNotify(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	return ok(w, s.Notify.Public())
}

func (s *Server) putNotify(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	var in notify.Config
	if err := decode(r, &in); err != nil {
		return err
	}
	c, err := s.Notify.Save(in)
	s.Audit.Record(user(sess), "notify.configure", "", err, "")
	if err != nil {
		return bad(err.Error())
	}
	return ok(w, c)
}

func (s *Server) testNotify(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	if err := s.Notify.Test(r.PathValue("id")); err != nil {
		return &HTTPError{http.StatusBadGateway, "Senden fehlgeschlagen: " + err.Error()}
	}
	return ok(w, map[string]bool{"ok": true})
}

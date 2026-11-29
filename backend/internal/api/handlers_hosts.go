package api

import (
	"net/http"

	"aspectra.local/aspectrad/internal/auth"
)

func (s *Server) dockerHosts(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	return ok(w, s.Remotes.List(r.Context()))
}

func (s *Server) addDockerHost(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	var in struct{ Name, URL, Key string }
	if err := decode(r, &in); err != nil {
		return err
	}
	st, err := s.Remotes.Add(r.Context(), in.Name, in.URL, in.Key)
	s.Audit.Record(user(sess), "dockerhost.add", in.Name, err, st.URL)
	if err != nil {
		return bad(err.Error())
	}
	return ok(w, st)
}

func (s *Server) removeDockerHost(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	var in struct{ Confirm string }
	if err := decode(r, &in); err != nil {
		return err
	}
	h, found := s.Remotes.Get(r.PathValue("id"))
	if !found {
		return bad("unbekannter Docker-Host")
	}
	if in.Confirm != h.Name {
		return bad("Bitte zur Bestätigung den Namen des Hosts eingeben")
	}
	_, err := s.Remotes.Remove(h.ID)
	s.Audit.Record(user(sess), "dockerhost.remove", h.Name, err, h.URL)
	if err != nil {
		return err
	}
	return ok(w, map[string]bool{"ok": true})
}

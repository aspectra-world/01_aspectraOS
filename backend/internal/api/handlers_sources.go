package api

import (
	"net/http"

	"aspectra.local/aspectrad/internal/auth"
)

// Additional app store sources (admins only, see apps/sources.go).

func (s *Server) listSources(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	return ok(w, s.Sources.List())
}

func (s *Server) addSource(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	var in struct {
		URL string `json:"url"`
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	src, err := s.Sources.Add(r.Context(), in.URL)
	s.Audit.Record(user(sess), "store.source_add", src.URL, err, src.Name)
	if err != nil {
		return bad(err.Error())
	}
	return ok(w, src)
}

func (s *Server) refreshSource(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	src, err := s.Sources.Refresh(r.Context(), r.PathValue("id"))
	s.Audit.Record(user(sess), "store.source_refresh", r.PathValue("id"), err, src.Name)
	if err != nil {
		return bad(err.Error())
	}
	return ok(w, src)
}

func (s *Server) removeSource(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	err := s.Sources.Remove(r.PathValue("id"))
	s.Audit.Record(user(sess), "store.source_remove", r.PathValue("id"), err, "")
	if err != nil {
		return bad(err.Error())
	}
	return ok(w, map[string]bool{"ok": true})
}

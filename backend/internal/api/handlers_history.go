package api

import (
	"net/http"

	"aspectra.local/aspectrad/internal/auth"
	"aspectra.local/aspectrad/internal/cleanup"
)

func (s *Server) hostHistory(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	pts, err := s.History.Host(r.URL.Query().Get("range"))
	if err != nil {
		return bad("Zeitraum: 1h, 24h, 7d oder 30d")
	}
	return ok(w, map[string]any{"points": pts})
}

func (s *Server) containerHistory(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	ser, err := s.History.ContainerSeries(r.URL.Query().Get("range"), 8)
	if err != nil {
		return err
	}
	return ok(w, map[string]any{"containers": ser})
}

func (s *Server) getCleanup(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	p, err := s.Cleanup.Look(r.Context())
	out := map[string]any{"config": s.Cleanup.Config(), "preview": p}
	if err != nil {
		out["error"] = err.Error()
	}
	return ok(w, out)
}

func (s *Server) putCleanup(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	var in cleanup.Config
	if err := decode(r, &in); err != nil {
		return err
	}
	c, err := s.Cleanup.Save(in)
	s.Audit.Record(user(sess), "docker.cleanup.configure", "", err, "")
	if err != nil {
		return bad(err.Error())
	}
	return ok(w, c)
}

func (s *Server) runCleanup(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	var in cleanup.Config
	if err := decode(r, &in); err != nil {
		return err
	}
	job, err := s.Cleanup.Run(in, "manual", user(sess))
	s.Audit.Record(user(sess), "docker.cleanup", in.Images, err, "")
	if err != nil {
		return err
	}
	return ok(w, job)
}

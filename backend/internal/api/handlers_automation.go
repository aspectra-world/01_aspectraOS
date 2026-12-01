package api

import (
	"net/http"

	"aspectra.local/aspectrad/internal/auth"
	"aspectra.local/aspectrad/internal/automation"
)

func (s *Server) getAutomations(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	return ok(w, map[string]any{"rules": s.Automation.Rules(), "runs": s.Automation.Runs()})
}

func (s *Server) putAutomations(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	var in []automation.Rule
	if err := decode(r, &in); err != nil {
		return err
	}
	err := s.Automation.Save(in)
	s.Audit.Record(user(sess), "automation.save", "", err, "")
	if err != nil {
		return bad(err.Error())
	}
	return s.getAutomations(w, r, sess)
}

func (s *Server) runAutomation(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	if err := s.Automation.RunNow(r.PathValue("id")); err != nil {
		return notFound(err.Error())
	}
	s.Audit.Record(user(sess), "automation.test", r.PathValue("id"), nil, "")
	return ok(w, map[string]bool{"ok": true})
}

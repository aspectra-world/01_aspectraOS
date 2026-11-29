package api

import (
	"context"
	"net/http"
	"time"

	"aspectra.local/aspectrad/internal/auth"
)

func (s *Server) selfStatus(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	if r.URL.Query().Get("check") == "1" {
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		return ok(w, s.Self.Check(ctx))
	}
	return ok(w, s.Self.Cached())
}

func (s *Server) selfConfig(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	var in struct {
		Repo    string  `json:"repo"`
		Channel string  `json:"channel"`
		Token   *string `json:"token"`   // nil = keep, "" = remove
		APIBase *string `json:"apiBase"` // nil = keep
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	c := s.Self.Config()
	c.Repo, c.Channel = in.Repo, in.Channel
	if in.Token != nil {
		c.Token = *in.Token
	}
	if in.APIBase != nil {
		c.APIBase = *in.APIBase
	}
	if err := c.Validate(); err != nil {
		return bad(err.Error())
	}
	err := s.Self.SaveConfig(c)
	s.Audit.Record(user(sess), "aspectra.update.config", c.Repo, err, "channel="+c.Channel)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	return ok(w, s.Self.Check(ctx))
}

func (s *Server) selfApply(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	var in struct{ Confirm bool }
	if err := decode(r, &in); err != nil {
		return err
	}
	if !in.Confirm {
		return bad("aspectraOS-Update muss bestätigt werden")
	}
	st := s.Self.Cached()
	if !st.Managed || !st.Signed {
		return bad(map[bool]string{true: "Dieser Build enthält keinen Signaturschlüssel – Updates sind deaktiviert", false: "aspectraOS-Updates sind nur auf einem installierten System möglich"}[st.Managed])
	}
	job, err := s.Self.Apply(user(sess))
	target := ""
	if st.Release != nil {
		target = st.Release.Version
	}
	s.Audit.Record(user(sess), "aspectra.update", target, err, "")
	if err != nil {
		return err
	}
	return ok(w, job)
}

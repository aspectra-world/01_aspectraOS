package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"aspectra.local/aspectrad/internal/auth"
)

func (s *Server) setupStatus(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	return ok(w, map[string]any{"needsSetup": !s.Auth.HasUsers(), "hostname": s.Host.Info().Hostname})
}

// setup creates the first administrator. Only possible while no user exists.
func (s *Server) setup(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	var in struct{ Username, DisplayName, Password string }
	if err := decode(r, &in); err != nil {
		return err
	}
	s.setupMu.Lock()
	defer s.setupMu.Unlock()
	if s.Auth.HasUsers() {
		return &HTTPError{http.StatusForbidden, "Einrichtung bereits abgeschlossen"}
	}
	u, err := s.Auth.CreateUser(in.Username, in.DisplayName, in.Password, "admin")
	if err != nil {
		return bad(err.Error())
	}
	if err := s.Auth.StartSession(w, r, u.ID); err != nil {
		return err
	}
	s.Audit.Record(u.Username, "setup.admin_created", u.Username, nil, "")
	s.syncShareUser(u.Username, in.Password)
	return ok(w, u)
}

func (s *Server) login(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	var in struct{ Username, Password string }
	if err := decode(r, &in); err != nil {
		return err
	}
	u, err := s.Auth.Login(w, r, in.Username, in.Password)
	var need *auth.NeedSecondFactor
	if errors.As(err, &need) {
		s.syncShareUser(in.Username, in.Password) // the password was right
		return ok(w, map[string]string{"need": "totp", "token": need.Token})
	}
	if err != nil {
		s.Audit.Record(in.Username, "auth.login", r.RemoteAddr, err, "")
		code := http.StatusUnauthorized
		if err == auth.ErrRateLimited {
			code = http.StatusTooManyRequests
		}
		return &HTTPError{code, err.Error()}
	}
	s.Audit.Record(u.Username, "auth.login", r.RemoteAddr, nil, "")
	s.syncShareUser(u.Username, in.Password)
	return ok(w, u)
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	if sess.Guest != nil {
		s.Auth.GuestLogout(w, sess)
		return ok(w, map[string]bool{"ok": true})
	}
	s.Auth.Logout(w, sess)
	s.Audit.Record(user(sess), "auth.logout", "", nil, "")
	return ok(w, map[string]bool{"ok": true})
}

func (s *Server) me(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	if sess.Guest != nil {
		return ok(w, map[string]any{"id": 0, "username": sess.User.Username, "displayName": sess.User.DisplayName, "role": "guest", "guest": sess.Guest})
	}
	return ok(w, sess.User)
}

func (s *Server) changePassword(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	var in struct{ Current, New string }
	if err := decode(r, &in); err != nil {
		return err
	}
	err := s.Auth.ChangePassword(sess.User.ID, in.Current, in.New, sess.Hash)
	s.Audit.Record(user(sess), "auth.password_change", sess.User.Username, err, "")
	if err == nil {
		s.syncShareUser(sess.User.Username, in.New)
	}
	if err != nil {
		return bad(err.Error())
	}
	return ok(w, map[string]bool{"ok": true})
}

func (s *Server) listUsers(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	u, err := s.Auth.ListUsers()
	if err != nil {
		return err
	}
	return ok(w, u)
}

func (s *Server) createUser(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	var in struct{ Username, DisplayName, Password, Role string }
	if err := decode(r, &in); err != nil {
		return err
	}
	u, err := s.Auth.CreateUser(in.Username, in.DisplayName, in.Password, in.Role)
	s.Audit.Record(user(sess), "user.create", in.Username, err, "role="+in.Role)
	if err != nil {
		return bad(err.Error())
	}
	s.syncShareUser(u.Username, in.Password)
	return ok(w, u)
}

func pathID(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		return 0, bad("ungültige ID")
	}
	return id, nil
}

func (s *Server) deleteUser(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	if id == sess.User.ID {
		return bad("Das eigene Konto kann nicht gelöscht werden")
	}
	name := s.usernameOf(id)
	err = s.Auth.DeleteUser(id)
	s.Audit.Record(user(sess), "user.delete", strconv.FormatInt(id, 10), err, "")
	if err == nil && s.Shares != nil && name != "" {
		go s.Shares.RemoveUser(context.Background(), name)
	}
	if err == nil && s.Push != nil {
		s.Push.RemoveUser(id)
	}
	if err != nil {
		return bad(err.Error())
	}
	s.removeProfile(id)
	if s.Photos != nil {
		s.Photos.ForgetUser(id) // their own Immich key
	}
	if s.Music != nil {
		s.Music.ForgetUser(id) // Navidrome password, Spotify tokens
	}
	return ok(w, map[string]bool{"ok": true})
}

func (s *Server) setRole(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var in struct{ Role string }
	if err := decode(r, &in); err != nil {
		return err
	}
	err = s.Auth.SetRole(id, in.Role)
	s.Audit.Record(user(sess), "user.role", strconv.FormatInt(id, 10), err, "role="+in.Role)
	if err != nil {
		return bad(err.Error())
	}
	return ok(w, map[string]bool{"ok": true})
}

func (s *Server) resetPassword(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var in struct{ Password string }
	if err := decode(r, &in); err != nil {
		return err
	}
	keep := ""
	if id == sess.User.ID {
		keep = sess.Hash
	}
	err = s.Auth.SetPassword(id, in.Password, keep)
	s.Audit.Record(user(sess), "user.password_reset", strconv.FormatInt(id, 10), err, "")
	if err != nil {
		return bad(err.Error())
	}
	s.syncShareUser(s.usernameOf(id), in.Password)
	return ok(w, map[string]bool{"ok": true})
}

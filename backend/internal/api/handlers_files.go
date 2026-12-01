package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"aspectra.local/aspectrad/internal/auth"
	"aspectra.local/aspectrad/internal/files"
)

func filesErr(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, files.ErrNotConnected):
		return &HTTPError{http.StatusConflict, err.Error()}
	case errors.Is(err, files.ErrNotFound):
		return notFound(err.Error())
	case errors.Is(err, files.ErrAuth), errors.Is(err, files.ErrUnreachable):
		return &HTTPError{http.StatusBadGateway, err.Error()}
	case errors.Is(err, context.Canceled):
		return &HTTPError{499, "abgebrochen"}
	}
	return bad(err.Error())
}

func uid(sess *auth.Session) int64 { return sess.User.ID }

func (s *Server) filesStatus(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	c, connected := s.Files.Status(uid(sess))
	out := map[string]any{"connected": connected, "config": c}
	if connected {
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		if q, err := s.Files.Quota(ctx, uid(sess)); err == nil {
			out["quota"] = q
		} else {
			out["problem"] = err.Error()
		}
	}
	return ok(w, out)
}

func (s *Server) filesConfig(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	var in files.Config
	if err := decode(r, &in); err != nil {
		return err
	}
	c, err := s.Files.Save(r.Context(), uid(sess), in)
	s.Audit.Record(user(sess), "files.connect", in.Kind, err, "")
	if err != nil {
		return filesErr(err)
	}
	return ok(w, c)
}

func (s *Server) filesDisconnect(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	s.Files.Disconnect(r.Context(), uid(sess))
	s.Audit.Record(user(sess), "files.disconnect", "", nil, "")
	return ok(w, map[string]bool{"ok": true})
}

func (s *Server) filesLogin(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	var in struct{ URL string }
	if err := decode(r, &in); err != nil {
		return err
	}
	login, err := s.Files.LoginStart(r.Context(), uid(sess), in.URL)
	if err != nil {
		return filesErr(err)
	}
	return ok(w, map[string]string{"login": login})
}

func (s *Server) filesLoginPoll(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	done, err := s.Files.LoginPoll(r.Context(), uid(sess))
	if done || err != nil {
		s.Audit.Record(user(sess), "files.connect", "nextcloud", err, "Anmeldung über Nextcloud")
	}
	if err != nil {
		return filesErr(err)
	}
	return ok(w, map[string]bool{"done": done})
}

func (s *Server) filesList(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	ls, err := s.Files.List(r.Context(), uid(sess), r.URL.Query().Get("path"))
	if err != nil {
		return filesErr(err)
	}
	return ok(w, map[string]any{"entries": ls})
}

func (s *Server) filesDownload(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	return filesErr(s.Files.Download(w, r, uid(sess), r.URL.Query().Get("path"), r.URL.Query().Get("inline") == "1"))
}

func (s *Server) filesUpload(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	err := s.Files.Upload(r.Context(), uid(sess), r.URL.Query().Get("path"), r.Body, r.ContentLength, r.URL.Query().Get("overwrite") == "1")
	if err != nil {
		return filesErr(err)
	}
	return ok(w, map[string]bool{"ok": true})
}

func (s *Server) filesMkdir(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	var in struct{ Path string }
	if err := decode(r, &in); err != nil {
		return err
	}
	return okOr(w, filesErr(s.Files.Mkdir(r.Context(), uid(sess), in.Path)))
}

func (s *Server) filesMove(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	var in struct{ From, To string }
	if err := decode(r, &in); err != nil {
		return err
	}
	return okOr(w, filesErr(s.Files.Move(r.Context(), uid(sess), in.From, in.To)))
}

func (s *Server) filesDelete(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	var in struct{ Paths []string }
	if err := decode(r, &in); err != nil {
		return err
	}
	err := s.Files.Delete(r.Context(), uid(sess), in.Paths)
	s.Audit.Record(user(sess), "files.delete", strconv.Itoa(len(in.Paths))+" Einträge", err, "")
	return okOr(w, filesErr(err))
}

func (s *Server) filesPreview(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	size, _ := strconv.Atoi(r.URL.Query().Get("size"))
	return filesErr(s.Files.Preview(w, r, uid(sess), r.URL.Query().Get("id"), size))
}

func (s *Server) filesShare(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	var in struct {
		Path string
		Days int
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	u, err := s.Files.Share(r.Context(), uid(sess), in.Path, in.Days)
	s.Audit.Record(user(sess), "files.share", in.Path, err, "")
	if err != nil {
		return filesErr(err)
	}
	return ok(w, map[string]string{"url": u})
}

func okOr(w http.ResponseWriter, err error) error {
	if err != nil {
		return err
	}
	return ok(w, map[string]bool{"ok": true})
}

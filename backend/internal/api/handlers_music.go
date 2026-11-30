package api

import (
	"errors"
	"html"
	"net/http"

	"aspectra.local/aspectrad/internal/auth"
	"aspectra.local/aspectrad/internal/music"
)

// Music widget: each user's own Navidrome and Spotify account.

func musicErr(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, music.ErrNotConfigured):
		return &HTTPError{http.StatusConflict, "Navidrome ist für dein Konto nicht eingerichtet"}
	case errors.Is(err, music.ErrSpotifyNotConnected):
		return &HTTPError{http.StatusConflict, "Spotify ist nicht verbunden – bitte im Musik-Widget anmelden"}
	}
	return &HTTPError{http.StatusBadGateway, err.Error()}
}

// spotifyRedirect: the callback address of this server as the browser sees it
// (Spotify accepts http only for 127.0.0.1, so in practice the HTTPS address).
func spotifyRedirect(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	return scheme + "://" + r.Host + "/api/music/spotify/callback"
}

func (s *Server) musicStatus(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	return ok(w, map[string]any{"status": s.Music.Status(sess.User.ID), "redirect": spotifyRedirect(r)})
}

func (s *Server) navidromeConnect(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	var in struct{ URL, User, Password string }
	if err := decode(r, &in); err != nil {
		return err
	}
	err := s.Music.ConnectNavidrome(r.Context(), sess.User.ID, in.URL, in.User, in.Password)
	s.Audit.Record(user(sess), "music.navidrome.connect", in.URL, err, "")
	if err != nil {
		return bad(err.Error())
	}
	return ok(w, s.Music.Status(sess.User.ID))
}

func (s *Server) navidromeDisconnect(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	s.Music.DisconnectNavidrome(sess.User.ID)
	return ok(w, s.Music.Status(sess.User.ID))
}

func (s *Server) navidromePlaylists(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	p, err := s.Music.Playlists(r.Context(), sess.User.ID)
	if err != nil {
		return musicErr(err)
	}
	return ok(w, p)
}

func (s *Server) navidromeQueue(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	q, err := s.Music.Queue(r.Context(), sess.User.ID, r.URL.Query().Get("playlist"))
	if err != nil {
		return musicErr(err)
	}
	return ok(w, q)
}

func (s *Server) navidromeMedia(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	return musicErr(s.Music.Media(w, r, sess.User.ID, r.PathValue("kind"), r.PathValue("id")))
}

func (s *Server) spotifyClient(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	var in struct{ ClientID string }
	if err := decode(r, &in); err != nil {
		return err
	}
	err := s.Music.SetSpotifyClient(sess.User.ID, in.ClientID)
	s.Audit.Record(user(sess), "music.spotify.client", "", err, "")
	if err != nil {
		return bad(err.Error())
	}
	return ok(w, s.Music.Status(sess.User.ID))
}

func (s *Server) spotifyDisconnect(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	s.Music.DisconnectSpotify(sess.User.ID)
	return ok(w, s.Music.Status(sess.User.ID))
}

func (s *Server) spotifyLogin(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	u, err := s.Music.SpotifyLogin(sess.User.ID, spotifyRedirect(r))
	if err != nil {
		return bad(err.Error())
	}
	return ok(w, map[string]string{"url": u})
}

// spotifyCallback is where Spotify sends the browser back after the sign-in.
func (s *Server) spotifyCallback(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	q := r.URL.Query()
	err := errors.New("Anmeldung abgebrochen")
	if q.Get("error") == "" {
		err = s.Music.SpotifyCallback(r.Context(), q.Get("state"), q.Get("code"))
	}
	s.Audit.Record("spotify", "music.spotify.signin", "", err, "")
	if err == nil {
		http.Redirect(w, r, "/?music=spotify", http.StatusFound)
		return nil
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusBadRequest)
	w.Write([]byte(`<!doctype html><meta charset="utf-8"><title>Spotify</title><body style="font-family:system-ui;background:#0c0f16;color:#e7e9ef;display:grid;place-items:center;height:100vh;margin:0"><div style="max-width:28rem;text-align:center"><h1 style="font-weight:600">Spotify-Anmeldung fehlgeschlagen</h1><p style="color:#9aa3b2">` +
		html.EscapeString(err.Error()) + `</p><p><a style="color:#4e9bd6" href="/">Zurück zu aspectraOS</a></p></div>`))
	return nil
}

func (s *Server) spotifyPlayer(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	st, err := s.Music.SpotifyState(r.Context(), sess.User.ID)
	if err != nil {
		return musicErr(err)
	}
	return ok(w, st)
}

func (s *Server) spotifyControl(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	err := s.Music.SpotifyControl(r.Context(), sess.User.ID, r.PathValue("action"), r.URL.Query().Get("v"))
	if err != nil {
		return musicErr(err)
	}
	return ok(w, map[string]bool{"ok": true})
}

func (s *Server) spotifyDevices(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	d, err := s.Music.SpotifyDevices(r.Context(), sess.User.ID)
	if err != nil {
		return musicErr(err)
	}
	return ok(w, d)
}

func (s *Server) spotifyCover(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	if err := s.Music.Cover(w, r, r.URL.Query().Get("u")); err != nil {
		return bad(err.Error())
	}
	return nil
}

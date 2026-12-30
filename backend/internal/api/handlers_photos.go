package api

import (
	"net/http"
	"strconv"

	"aspectra.local/aspectrad/internal/auth"
	"aspectra.local/aspectrad/internal/photos"
)

func (s *Server) photosStatus(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	return ok(w, s.Photos.Status(r.Context()))
}

// photosConfig: the shared connection is the administrators'; in personal
// mode everyone connects their own account.
func (s *Server) photosConfig(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	if !s.allowed(sess, "photos") || (s.Photos.Mode() == "shared" && !sess.User.IsAdmin()) {
		return &HTTPError{http.StatusForbidden, "Nur für Administratoren"}
	}
	var in struct {
		URL    string `json:"url"`
		APIKey string `json:"apiKey"`
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	st, err := s.Photos.Configure(r.Context(), in.URL, in.APIKey)
	s.Audit.Record(user(sess), "photos.configure", in.URL, err, "")
	if err != nil {
		return bad(err.Error())
	}
	return ok(w, st)
}

func (s *Server) photosDisconnect(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	if !s.allowed(sess, "photos") || (s.Photos.Mode() == "shared" && !sess.User.IsAdmin()) {
		return &HTTPError{http.StatusForbidden, "Nur für Administratoren"}
	}
	s.Photos.Disconnect(r.Context())
	s.Audit.Record(user(sess), "photos.disconnect", "", nil, "")
	return ok(w, map[string]bool{"ok": true})
}

func (s *Server) photosSearch(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	s.Photos.Search(w, r)
	return nil
}

func (s *Server) photosAlbums(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	s.Photos.Albums(w, r)
	return nil
}

func (s *Server) photosAlbum(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	id := r.PathValue("id")
	if !photos.ValidID(id) {
		return bad("ungültige ID")
	}
	s.Photos.Album(w, r, id)
	return nil
}

func (s *Server) photosPeople(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	s.Photos.People(w, r)
	return nil
}

func (s *Server) photosCities(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	s.Photos.Cities(w, r)
	return nil
}

func (s *Server) photosAsset(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	id := r.PathValue("id")
	if !photos.ValidID(id) {
		return bad("ungültige ID")
	}
	s.Photos.Asset(w, r, id)
	return nil
}

func (s *Server) photosMedia(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	id := r.PathValue("id")
	if !photos.ValidID(id) {
		return bad("ungültige ID")
	}
	s.Photos.Media(w, r, r.PathValue("kind"), id)
	return nil
}

func (s *Server) photosBuckets(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	s.Photos.Buckets(w, r)
	return nil
}

func (s *Server) photosBucket(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	s.Photos.Bucket(w, r)
	return nil
}

func (s *Server) photosFavorite(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	id := r.PathValue("id")
	if !photos.ValidID(id) {
		return bad("ungültige ID")
	}
	var in struct{ Favorite bool }
	if err := decode(r, &in); err != nil {
		return err
	}
	s.Photos.SetFavorite(w, r, id, in.Favorite)
	return nil
}

func (s *Server) photosPersonStats(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	id := r.PathValue("id")
	if !photos.ValidID(id) {
		return bad("ungültige ID")
	}
	s.Photos.PersonStats(w, r, id)
	return nil
}

func (s *Server) photosRandom(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	s.Photos.Random(w, r)
	return nil
}

// photosMap: where the photos were taken, for the globe.
func (s *Server) photosMap(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	ms, err := s.Photos.Markers(r.Context())
	if err != nil {
		return &HTTPError{http.StatusBadGateway, err.Error()}
	}
	return ok(w, map[string]any{"photos": ms, "online": s.Photos.MapOnline()})
}

func (s *Server) photosMapConfig(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	var in struct {
		Online bool `json:"online"`
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	err := s.Photos.SetMapOnline(in.Online)
	s.Audit.Record(user(sess), "photos.map", "", err, "online="+strconv.FormatBool(in.Online))
	if err != nil {
		return err
	}
	return ok(w, map[string]bool{"ok": true})
}

func (s *Server) photosTile(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	s.Photos.Tile(w, r, r.PathValue("layer"), r.PathValue("z"), r.PathValue("x"), r.PathValue("y"))
	return nil
}

func (s *Server) photosFont(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	s.Photos.Font(w, r, r.PathValue("stack"), r.PathValue("range"))
	return nil
}

package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"time"

	"aspectra.local/aspectrad/internal/auth"
	"aspectra.local/aspectrad/internal/imaging"
)

// Profile pictures and own wallpapers: uploaded as raw image bodies, validated
// and re-encoded by internal/imaging, stored per user under <data>/profiles/<id>/.

const (
	avatarMaxBytes    = 10 << 20
	avatarSize        = 256
	wallpaperMaxBytes = 25 << 20
)

var avatarOpts = imaging.Options{MaxBytes: avatarMaxBytes, MaxW: avatarSize, MaxH: avatarSize, Square: true, MinSide: 32, Quality: 88}
var wallpaperOpts = imaging.Options{MaxBytes: wallpaperMaxBytes, MaxW: 2560, MaxH: 1600, MinSide: 200, Quality: 82}

func (s *Server) profileDir(id int64) string {
	return filepath.Join(s.DataDir, "profiles", strconv.FormatInt(id, 10))
}

// writeAtomic writes b to path via a temp file, so readers never see half a picture.
func writeAtomic(path string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func serveJPEG(w http.ResponseWriter, path string, immutable bool) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return notFound("Kein Bild vorhanden")
	}
	w.Header().Set("Content-Type", "image/jpeg")
	if immutable {
		w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "private, no-cache")
	}
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.Write(b)
	return nil
}

// ---- profile picture ----

func (s *Server) putAvatar(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	img, err := imaging.Process(r.Body, avatarOpts)
	if err != nil {
		s.Audit.Record(user(sess), "profile.avatar", sess.User.Username, err, "")
		return bad(err.Error())
	}
	if err := writeAtomic(filepath.Join(s.profileDir(sess.User.ID), "avatar.jpg"), img); err != nil {
		return err
	}
	v := time.Now().UnixNano()
	if err := s.Auth.SetAvatar(sess.User.ID, v); err != nil {
		return err
	}
	s.Audit.Record(user(sess), "profile.avatar", sess.User.Username, nil, fmt.Sprintf("%d bytes", len(img)))
	u := *sess.User
	u.Avatar = v
	return ok(w, u)
}

func (s *Server) deleteAvatar(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	os.Remove(filepath.Join(s.profileDir(sess.User.ID), "avatar.jpg"))
	if err := s.Auth.SetAvatar(sess.User.ID, 0); err != nil {
		return err
	}
	s.Audit.Record(user(sess), "profile.avatar_remove", sess.User.Username, nil, "")
	u := *sess.User
	u.Avatar = 0
	return ok(w, u)
}

// userAvatar serves any user's picture to signed-in users (shown in lists and menus).
func (s *Server) userAvatar(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	if s.Auth.AvatarVersion(id) == 0 {
		return notFound("Kein Profilbild")
	}
	// the URL carries ?v=<version>, so the browser may cache it for good
	return serveJPEG(w, filepath.Join(s.profileDir(id), "avatar.jpg"), r.URL.Query().Get("v") != "")
}

// ---- personalization ----

type uiPrefs struct {
	Wallpaper       string `json:"wallpaper"`       // built-in id or "custom"
	Accent          string `json:"accent"`          // preset id or #rrggbb
	Blur            int    `json:"blur"`            // wallpaper blur in px, 0–24
	Dim             int    `json:"dim"`             // wallpaper darkening in %, 0–70
	DockSize        string `json:"dockSize"`        // sm | md | lg
	Motion          string `json:"motion"`          // auto | off (animated wallpapers)
	CustomWallpaper int64  `json:"customWallpaper"` // version of the uploaded picture, 0 = none (server-managed)

	// task bar (dock)
	DockPosition string   `json:"dockPosition"` // bottom | left | right (phones always bottom)
	DockStyle    string   `json:"dockStyle"`    // tile (aspectra) | raised (3D) | glass | flat
	DockAutoHide bool     `json:"dockAutoHide"` // slides away until the pointer reaches the edge
	DockLabels   bool     `json:"dockLabels"`   // names under the icons
	DockHidden   []string `json:"dockHidden"`   // app paths left out, e.g. "/smarthome"

	// home screen
	Servers        []string `json:"servers"`        // resource cards: "local" and Docker host ids
	ContainerTiles string   `json:"containerTiles"` // full (with CPU/RAM) | buttons
	Sections       []string `json:"sections"`       // home screen sections in order
	HiddenSections []string `json:"hiddenSections"` // home screen sections switched off
	Fullscreen     []string `json:"fullscreen"`     // apps (paths) opened as full screen instead of a sheet
	Clock          bool     `json:"clock"`          // big clock above the greeting
}

var homeSections = map[string]bool{"servers": true, "home": true, "containers": true, "apps": true}

var (
	dockPathRe = regexp.MustCompile(`^/[a-z]{1,20}$`)
	serverIDRe = regexp.MustCompile(`^[a-z0-9]{1,32}$`)
	prefIDRe   = regexp.MustCompile(`^[a-z][a-zA-Z0-9-]{0,31}$`)
	prefHexRe  = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
)

func defaultPrefs() uiPrefs {
	return uiPrefs{Wallpaper: "starfield", Accent: "bluebell", Blur: 0, Dim: 0, DockSize: "md", Motion: "auto",
		DockPosition: "bottom", DockStyle: "tile", DockHidden: []string{}, Servers: []string{"local"}, ContainerTiles: "full",
		Sections: []string{"servers", "home", "containers", "apps"}, HiddenSections: []string{}, Fullscreen: []string{}, Clock: true}
}

func prefsKey(id int64) string { return fmt.Sprintf("ui.prefs.%d", id) }

func (s *Server) loadPrefs(id int64) uiPrefs {
	p := defaultPrefs()
	json.Unmarshal([]byte(s.Store.Setting(prefsKey(id), "{}")), &p)
	return p
}

func (s *Server) savePrefs(id int64, p uiPrefs) error {
	b, _ := json.Marshal(p)
	return s.Store.SetSetting(prefsKey(id), string(b))
}

func validatePrefs(p uiPrefs) error {
	switch {
	case !prefIDRe.MatchString(p.Wallpaper):
		return bad("ungültiger Hintergrund")
	case !prefIDRe.MatchString(p.Accent) && !prefHexRe.MatchString(p.Accent):
		return bad("ungültige Akzentfarbe")
	case p.Blur < 0 || p.Blur > 24:
		return bad("Unschärfe: 0–24")
	case p.Dim < 0 || p.Dim > 70:
		return bad("Abdunklung: 0–70 %")
	case p.DockSize != "sm" && p.DockSize != "md" && p.DockSize != "lg":
		return bad("ungültige Dock-Größe")
	case p.Motion != "auto" && p.Motion != "off":
		return bad("ungültige Animationseinstellung")
	case p.DockPosition != "bottom" && p.DockPosition != "left" && p.DockPosition != "right":
		return bad("ungültige Position der Taskleiste")
	case p.DockStyle != "tile" && p.DockStyle != "raised" && p.DockStyle != "glass" && p.DockStyle != "flat":
		return bad("ungültiger Stil der Taskleiste")
	case p.ContainerTiles != "full" && p.ContainerTiles != "buttons":
		return bad("ungültige Darstellung der Container")
	case len(p.DockHidden) > 20 || len(p.Servers) > 12 || len(p.Sections) > 10 || len(p.HiddenSections) > 10 || len(p.Fullscreen) > 20:
		return bad("zu viele Einträge")
	}
	for _, d := range p.DockHidden {
		if !dockPathRe.MatchString(d) || d == "/settings" {
			return bad("ungültiger Eintrag der Taskleiste") // Einstellungen bleiben immer erreichbar
		}
	}
	for _, x := range append(append([]string{}, p.Sections...), p.HiddenSections...) {
		if !homeSections[x] {
			return bad("unbekannter Bereich des Homescreens")
		}
	}
	for _, d := range p.Fullscreen {
		if !dockPathRe.MatchString(d) {
			return bad("ungültige App für Vollbild")
		}
	}
	for _, id := range p.Servers {
		if !serverIDRe.MatchString(id) {
			return bad("ungültiger Server")
		}
	}
	return nil
}

func (s *Server) getPrefs(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	if g := sess.Guest; g != nil {
		return ok(w, s.loadPrefs(g.Scope.Owner)) // a wall guest sees the owner's look; 0 = defaults
	}
	return ok(w, s.loadPrefs(sess.User.ID))
}

func (s *Server) putPrefs(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	var in uiPrefs
	if err := decode(r, &in); err != nil {
		return err
	}
	if in.DockHidden == nil {
		in.DockHidden = []string{}
	}
	if in.Servers == nil {
		in.Servers = []string{}
	}
	for _, l := range []*[]string{&in.Sections, &in.HiddenSections, &in.Fullscreen} {
		if *l == nil {
			*l = []string{}
		}
	}
	if err := validatePrefs(in); err != nil {
		return err
	}
	cur := s.loadPrefs(sess.User.ID)
	in.CustomWallpaper = cur.CustomWallpaper // only changed by upload/delete
	if in.Wallpaper == "custom" && in.CustomWallpaper == 0 {
		return bad("Noch kein eigener Hintergrund hochgeladen")
	}
	if err := s.savePrefs(sess.User.ID, in); err != nil {
		return err
	}
	return ok(w, in)
}

func (s *Server) putWallpaper(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	img, err := imaging.Process(r.Body, wallpaperOpts)
	if err != nil {
		s.Audit.Record(user(sess), "profile.wallpaper", sess.User.Username, err, "")
		return bad(err.Error())
	}
	if err := writeAtomic(filepath.Join(s.profileDir(sess.User.ID), "wallpaper.jpg"), img); err != nil {
		return err
	}
	p := s.loadPrefs(sess.User.ID)
	p.Wallpaper, p.CustomWallpaper = "custom", time.Now().UnixNano()
	if err := s.savePrefs(sess.User.ID, p); err != nil {
		return err
	}
	s.Audit.Record(user(sess), "profile.wallpaper", sess.User.Username, nil, fmt.Sprintf("%d bytes", len(img)))
	return ok(w, p)
}

func (s *Server) deleteWallpaper(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	os.Remove(filepath.Join(s.profileDir(sess.User.ID), "wallpaper.jpg"))
	p := s.loadPrefs(sess.User.ID)
	p.CustomWallpaper = 0
	if p.Wallpaper == "custom" {
		p.Wallpaper = defaultPrefs().Wallpaper
	}
	if err := s.savePrefs(sess.User.ID, p); err != nil {
		return err
	}
	return ok(w, p)
}

func (s *Server) getWallpaper(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	return serveJPEG(w, filepath.Join(s.profileDir(sess.User.ID), "wallpaper.jpg"), r.URL.Query().Get("v") != "")
}

// removeProfile deletes pictures and preferences of a deleted user.
func (s *Server) removeProfile(id int64) {
	os.RemoveAll(s.profileDir(id))
	s.Store.DB.Exec(`DELETE FROM settings WHERE key=?`, prefsKey(id))
}

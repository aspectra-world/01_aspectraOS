package api

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"

	"aspectra.local/aspectrad/internal/apps"
	"aspectra.local/aspectrad/internal/auth"
)

// App access: which users see Photos, Printing and aspectra Home. Admins
// always do. The rule is checked on every request of the app (and filters
// its live events), not only in the task bar.

var accessApps = []string{"photos", "printing", "smarthome", "files"}

type appRule struct {
	Who   string  `json:"who"`   // all | admins | users
	Users []int64 `json:"users"` // with "users"
}

type accessRules map[string]appRule

func (s *Server) rules() accessRules {
	r := accessRules{}
	json.Unmarshal([]byte(s.Store.Setting("access.apps", "{}")), &r)
	for _, a := range accessApps {
		if x, ok := r[a]; !ok || x.Who == "" {
			r[a] = appRule{Who: "all", Users: []int64{}}
		} else if x.Users == nil {
			x.Users = []int64{}
			r[a] = x
		}
	}
	for a, x := range r {
		if x.Users == nil {
			x.Users = []int64{}
			r[a] = x
		}
	}
	return r
}

// appAllowed: may this user see an app from the store? The rule hides the app in
// aspectraOS; the app's own port stays reachable, its login still counts there.
func (s *Server) appAllowed(sess *auth.Session, r accessRules, id string) bool {
	if sess == nil {
		return false
	}
	if sess.User.IsAdmin() {
		return true
	}
	switch x := r["app:"+id]; x.Who {
	case "admins":
		return false
	case "users":
		return sess.Guest == nil && slices.Contains(x.Users, sess.User.ID)
	}
	return true
}

func (s *Server) allowed(sess *auth.Session, app string) bool {
	if sess == nil {
		return false
	}
	if sess.User.IsAdmin() {
		return true
	}
	if sess.Guest != nil {
		return app == "smarthome" // and only their own devices, checked by the handlers
	}
	r := s.rules()[app]
	switch r.Who {
	case "admins":
		return false
	case "users":
		return slices.Contains(r.Users, sess.User.ID)
	}
	return true
}

// gate wraps an app's handler with its access rule.
func (s *Server) gate(app string, h handler) handler {
	return func(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
		if !s.allowed(sess, app) {
			return &HTTPError{http.StatusForbidden, "Diese App ist für dich nicht freigegeben"}
		}
		return h(w, r, sess)
	}
}

// accessMe: what the signed-in user may open, for the task bar and the apps.
func (s *Server) accessMe(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	may := map[string]bool{}
	for _, a := range accessApps {
		may[a] = s.allowed(sess, a)
	}
	mode := "shared"
	if s.Photos != nil {
		mode = s.Photos.Mode()
	}
	return ok(w, map[string]any{"apps": may, "photosMode": mode, "ready": s.ready(r, sess)})
}

// ready: which built-in apps are set up for this user – the task bar shows the
// others only once they are (Photos, Files, Printing and Home start hidden).
func (s *Server) ready(r *http.Request, sess *auth.Session) map[string]bool {
	out := map[string]bool{"photos": false, "files": false, "printing": false, "smarthome": false}
	if s.Photos != nil {
		out["photos"] = s.Photos.Configured(r.Context())
	}
	if s.Files != nil {
		_, out["files"] = s.Files.Status(uid(sess))
	}
	if s.Printing != nil && s.Printing.Printers != nil {
		out["printing"] = len(s.Printing.Printers.List()) > 0
	}
	if s.Home != nil {
		out["smarthome"] = s.Home.Status().Configured
	}
	return out
}

func (s *Server) getAccess(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	return ok(w, map[string]any{"apps": s.rules(), "photosMode": s.Photos.Mode()})
}

func (s *Server) putAccess(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	var in struct {
		Apps       accessRules `json:"apps"`
		PhotosMode string      `json:"photosMode"`
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	out := accessRules{}
	if len(in.Apps) > 500 {
		return bad("zu viele Apps")
	}
	for name, rule := range in.Apps {
		if id, store := strings.CutPrefix(name, "app:"); !slices.Contains(accessApps, name) && (!store || !apps.ValidAppID(id)) {
			return bad("unbekannte App")
		}
		if rule.Who != "all" && rule.Who != "admins" && rule.Who != "users" {
			return bad("ungültige Freigabe")
		}
		if rule.Users == nil || rule.Who != "users" {
			rule.Users = []int64{}
		}
		if len(rule.Users) > 200 {
			return bad("zu viele Benutzer")
		}
		out[name] = rule
	}
	if in.PhotosMode == "personal" && s.Photos.Mode() == "shared" {
		s.Photos.AdoptShared(sess.User.ID)
	}
	if err := s.Photos.SetMode(in.PhotosMode); err != nil {
		return bad(err.Error())
	}
	b, _ := json.Marshal(out)
	if err := s.Store.SetSetting("access.apps", string(b)); err != nil {
		return err
	}
	s.Audit.Record(user(sess), "access.apps", "", nil, string(b)+" photos="+in.PhotosMode)
	return s.getAccess(w, r, sess)
}

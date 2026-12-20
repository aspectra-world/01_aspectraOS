package api

// Two-factor sign-in, passkeys and guest links.

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"rsc.io/qr"

	"aspectra.local/aspectrad/internal/auth"
	"aspectra.local/aspectrad/internal/home"
)

// ---------- sign-in, second step ----------

func (s *Server) loginTOTP(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	var in struct{ Token, Code string }
	if err := decode(r, &in); err != nil {
		return err
	}
	u, err := s.Auth.LoginSecondFactor(w, r, in.Token, in.Code)
	if err != nil {
		s.Audit.Record("", "auth.login.2fa", r.RemoteAddr, err, "")
		code := http.StatusUnauthorized
		if errors.Is(err, auth.ErrRateLimited) {
			code = http.StatusTooManyRequests
		}
		return &HTTPError{code, err.Error()}
	}
	s.Audit.Record(u.Username, "auth.login", r.RemoteAddr, nil, "mit Bestätigungscode")
	return ok(w, u)
}

// ---------- own security settings ----------

func (s *Server) getSecurity(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	id := sess.User.ID
	return ok(w, map[string]any{"totp": s.Auth.TOTPEnabled(id), "recoveryLeft": s.Auth.RecoveryLeft(id), "passkeys": s.Auth.Passkeys(id)})
}

func (s *Server) totpSetup(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	if s.Auth.TOTPEnabled(sess.User.ID) {
		return bad("Die Bestätigung in zwei Schritten ist schon eingeschaltet")
	}
	secret, uri := s.Auth.BeginTOTP(sess.User.ID, sess.User.Username)
	code, err := qr.Encode(uri, qr.M)
	if err != nil {
		return err
	}
	code.Scale = 6
	return ok(w, map[string]string{"secret": secret, "uri": uri, "qr": "data:image/png;base64," + base64.StdEncoding.EncodeToString(code.PNG())})
}

func (s *Server) totpEnable(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	var in struct{ Code string }
	if err := decode(r, &in); err != nil {
		return err
	}
	codes, err := s.Auth.EnableTOTP(sess.User.ID, in.Code)
	s.Audit.Record(user(sess), "auth.2fa.enable", "", err, "")
	if err != nil {
		return bad(err.Error())
	}
	return ok(w, map[string]any{"codes": codes})
}

func (s *Server) passwordCheck(r *http.Request, sess *auth.Session) error {
	var in struct{ Password string }
	if err := decode(r, &in); err != nil {
		return err
	}
	if s.Auth.CheckPassword(sess.User.ID, in.Password) != nil {
		return &HTTPError{http.StatusForbidden, "Passwort falsch"}
	}
	return nil
}

func (s *Server) totpDisable(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	if err := s.passwordCheck(r, sess); err != nil {
		return err
	}
	err := s.Auth.DisableTOTP(sess.User.ID)
	s.Audit.Record(user(sess), "auth.2fa.disable", "", err, "")
	return okOr(w, err)
}

func (s *Server) totpRecovery(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	if err := s.passwordCheck(r, sess); err != nil {
		return err
	}
	if !s.Auth.TOTPEnabled(sess.User.ID) {
		return bad("Die Bestätigung in zwei Schritten ist aus")
	}
	codes, err := s.Auth.NewRecoveryCodes(sess.User.ID)
	s.Audit.Record(user(sess), "auth.2fa.recovery", "", err, "")
	if err != nil {
		return err
	}
	return ok(w, map[string]any{"codes": codes})
}

// resetTOTP: an administrator switches two-factor off for someone who lost their phone.
func (s *Server) resetTOTP(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		return bad("ungültige ID")
	}
	err = s.Auth.DisableTOTP(id)
	s.Audit.Record(user(sess), "auth.2fa.reset", r.PathValue("id"), err, "")
	return okOr(w, err)
}

// ---------- passkeys ----------

func passkeyErr(err error) error {
	if errors.Is(err, auth.ErrRateLimited) {
		return &HTTPError{http.StatusTooManyRequests, err.Error()}
	}
	return bad(err.Error())
}

func (s *Server) passkeyBegin(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	opts, err := s.Auth.BeginPasskeyRegistration(r, sess.User)
	if err != nil {
		return passkeyErr(err)
	}
	return ok(w, opts)
}

func (s *Server) passkeyFinish(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	p, err := s.Auth.FinishPasskeyRegistration(r, sess.User, r.URL.Query().Get("name"))
	s.Audit.Record(user(sess), "auth.passkey.add", p.Name, err, "")
	if err != nil {
		return passkeyErr(err)
	}
	return ok(w, p)
}

func (s *Server) passkeyDelete(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	err := s.Auth.DeletePasskey(sess.User.ID, r.PathValue("id"))
	s.Audit.Record(user(sess), "auth.passkey.remove", "", err, "")
	if err != nil {
		return notFound(err.Error())
	}
	return ok(w, map[string]bool{"ok": true})
}

func (s *Server) passkeyLoginBegin(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	id, opts, err := s.Auth.BeginPasskeyLogin(r)
	if err != nil {
		return passkeyErr(err)
	}
	return ok(w, map[string]any{"id": id, "options": opts})
}

func (s *Server) passkeyLoginFinish(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	u, err := s.Auth.FinishPasskeyLogin(w, r, r.URL.Query().Get("id"))
	if err != nil {
		s.Audit.Record("", "auth.login.passkey", r.RemoteAddr, err, "")
		return passkeyErr(err)
	}
	s.Audit.Record(u.Username, "auth.login", r.RemoteAddr, nil, "mit Passkey")
	return ok(w, u)
}

// ---------- guest links ----------

func (s *Server) listGuests(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	return ok(w, map[string]any{"guests": s.Auth.Guests()})
}

func (s *Server) createGuest(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	var in struct {
		Name    string
		Kind    string
		Board   string
		Devices []string
		Hours   int
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	scope := auth.GuestScope{Kind: in.Kind, Board: in.Board, Devices: in.Devices}
	if in.Kind == "wall" {
		scope.Owner = sess.User.ID
		if !slices.ContainsFunc(s.wallBoards(sess.User.ID), func(b wallBoard) bool { return b.ID == in.Board }) {
			return bad("Diese Wandtablet-Ansicht gibt es nicht")
		}
	}
	g, tok, err := s.Auth.CreateGuest(in.Name, scope, time.Duration(in.Hours)*time.Hour, user(sess))
	s.Audit.Record(user(sess), "guest.create", in.Name, err, in.Kind)
	if err != nil {
		return bad(err.Error())
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	link := scheme + "://" + r.Host + "/guest/" + tok
	out := map[string]any{"guest": g, "token": tok, "link": link}
	if code, err := qr.Encode(link, qr.M); err == nil {
		code.Scale = 6
		out["qr"] = "data:image/png;base64," + base64.StdEncoding.EncodeToString(code.PNG())
	}
	return ok(w, out)
}

func (s *Server) deleteGuest(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	err := s.Auth.DeleteGuest(r.PathValue("id"))
	s.Audit.Record(user(sess), "guest.delete", r.PathValue("id"), err, "")
	if err != nil {
		return notFound(err.Error())
	}
	return ok(w, map[string]bool{"ok": true})
}

func (s *Server) guestLogin(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	var in struct{ Token string }
	if err := decode(r, &in); err != nil {
		return err
	}
	g, err := s.Auth.GuestLogin(w, r, in.Token)
	s.Audit.Record("gast", "guest.login", r.RemoteAddr, err, g.Name)
	if err != nil {
		if errors.Is(err, auth.ErrRateLimited) {
			return &HTTPError{http.StatusTooManyRequests, err.Error()}
		}
		return &HTTPError{http.StatusUnauthorized, err.Error()}
	}
	return ok(w, g)
}

func (s *Server) wallBoards(uid int64) []wallBoard {
	boards := []wallBoard{}
	json.Unmarshal([]byte(s.Store.Setting(wallKey(uid), "[]")), &boards)
	return boards
}

// guestWidgets: what a guest's wall may show (no server, Docker, apps, printer or music).
var guestWidgets = map[string]bool{"clock": true, "greeting": true, "weather": true, "device": true, "room": true, "scene": true,
	"camera": true, "text": true, "calendar": true, "waste": true, "list": true, "nova": true,
	"chores": true, "meals": true, "departures": true, "power": true}

// guestBoard: the board of a wall guest, only with widgets a guest may see.
func (s *Server) guestBoard(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	g := sess.Guest
	if g == nil {
		return &HTTPError{http.StatusForbidden, "Nur für Gäste"}
	}
	out := map[string]any{"guest": g}
	if b, found := s.guestWall(g); found {
		out["board"] = b
	}
	return ok(w, out)
}

// guestWall: the wall board of a wall guest, only with widgets a guest may see.
func (s *Server) guestWall(g *auth.Guest) (wallBoard, bool) {
	if g.Scope.Kind != "wall" {
		return wallBoard{}, false
	}
	for _, b := range s.wallBoards(g.Scope.Owner) {
		if b.ID != g.Scope.Board {
			continue
		}
		ws := []wallWidget{}
		for _, x := range b.Widgets {
			if guestWidgets[x.Type] {
				ws = append(ws, x)
			}
		}
		b.Widgets = ws
		return b, true
	}
	return wallBoard{}, false
}

// guestNeeds: the household routes a guest may call only when their wall shows a matching
// widget; "*" is any wall guest. A guest for chosen devices gets none of them. Routes in
// guestRoutes but not here (sign-in, the board itself, aspectra Home) check the guest themselves.
var guestNeeds = map[string][]string{
	"GET /api/weather":                     {"weather"},
	"GET /api/calendar/events":             {"calendar", "nova", "waste"},
	"GET /api/lists":                       {"list"},
	"POST /api/lists/{id}/items":           {"list"},
	"PATCH /api/lists/{id}/items/{item}":   {"list"},
	"POST /api/lists/{id}/clear":           {"list"},
	"GET /api/chores":                      {"chores"},
	"POST /api/chores/{id}/done":           {"chores"},
	"GET /api/meals":                       {"meals"},
	"GET /api/power/price":                 {"power"},
	"GET /api/transit/departures":          {"departures"},
	"GET /api/clock":                       {"*"},
	"POST /api/clock/timers":               {"*"},
	"POST /api/clock/timers/{id}/{action}": {"*"},
	"POST /api/clock/alarms/{id}/{action}": {"*"},
}

// guestMay: whether the guest's wall carries what the route returns or changes.
func (s *Server) guestMay(g *auth.Guest, r *http.Request) bool {
	needs, scoped := guestNeeds[r.Pattern]
	if !scoped {
		return true
	}
	b, found := s.guestWall(g)
	if !found {
		return false
	}
	has := map[string]bool{"*": true}
	for _, x := range b.Widgets {
		has[x.Type] = true
	}
	if !slices.ContainsFunc(needs, func(n string) bool { return has[n] }) {
		return false
	}
	switch {
	case r.Pattern == "GET /api/calendar/events" && !has["calendar"] && !has["nova"]:
		// only the waste widget: bin dates, no appointments
		return r.URL.Query().Get("kind") == "waste"
	case strings.Contains(r.Pattern, " /api/lists/{id}/"):
		return guestLists(b)[r.PathValue("id")]
	}
	return true
}

// guestLists: the lists on a guest's wall.
func guestLists(b wallBoard) map[string]bool {
	ids := map[string]bool{}
	for _, x := range b.Widgets {
		if x.Type == "list" && x.Cfg["list"] != "" {
			ids[x.Cfg["list"]] = true
		}
	}
	return ids
}

// guestDevices: the devices a guest may see and switch.
func (s *Server) guestDevices(g *auth.Guest) map[string]bool {
	ok := map[string]bool{}
	if g.Scope.Kind == "devices" {
		for _, d := range g.Scope.Devices {
			ok[d] = true
		}
		return ok
	}
	if s.Home == nil {
		return ok
	}
	ov := s.Home.Overview(false)
	for _, b := range s.wallBoards(g.Scope.Owner) {
		if b.ID != g.Scope.Board {
			continue
		}
		for _, x := range b.Widgets {
			switch x.Type {
			case "device", "scene":
				ok[x.Cfg["id"]] = true
			case "room":
				for _, d := range ov.Devices {
					if (x.Cfg["area"] == "none" && d.Area == "") || (d.Area != "" && d.Area == x.Cfg["area"]) {
						ok[d.ID] = true
					}
				}
			case "camera":
				for _, d := range ov.Devices {
					if slices.ContainsFunc(d.Entities, func(e home.Entity) bool { return e.ID == x.Cfg["entity"] }) {
						ok[d.ID] = true
					}
				}
			}
		}
	}
	return ok
}

// guestOverview filters aspectra Home to the guest's devices.
func (s *Server) guestOverview(g *auth.Guest) home.Overview {
	ov := s.Home.Overview(false)
	allowed := s.guestDevices(g)
	ds := []home.Device{}
	areas := map[string]bool{}
	for _, d := range ov.Devices {
		if allowed[d.ID] && d.Status == "added" {
			ds = append(ds, d)
			areas[d.Area] = true
		}
	}
	ov.Devices = ds
	as := ov.Areas[:0]
	for _, a := range ov.Areas {
		if areas[a.ID] {
			as = append(as, a)
		}
	}
	ov.Areas = as
	return ov
}

// guestEntity: may this guest use the entity?
func (s *Server) guestEntity(g *auth.Guest, entity string) bool {
	for _, d := range s.guestOverview(g).Devices {
		if slices.ContainsFunc(d.Entities, func(e home.Entity) bool { return e.ID == entity }) {
			return true
		}
	}
	return false
}

// guestRoutes: everything a guest session may call. All other routes answer 401.
var guestRoutes = map[string]bool{
	"GET /api/auth/me": true, "POST /api/auth/logout": true, "GET /api/access/me": true, "GET /api/guest/board": true,
	"GET /api/weather": true, "GET /api/calendar/events": true,
	"GET /api/lists": true, "POST /api/lists/{id}/items": true, "PATCH /api/lists/{id}/items/{item}": true, "POST /api/lists/{id}/clear": true,
	"GET /api/home/status": true, "GET /api/home/devices": true, "POST /api/home/entities/{entity}/call": true, "GET /api/home/camera/{entity}/{mode}": true,
	"GET /api/profile/prefs": true,
	"GET /api/chores":        true, "POST /api/chores/{id}/done": true, "GET /api/meals": true, "GET /api/power/price": true, "GET /api/transit/departures": true,
	"GET /api/clock": true, "POST /api/clock/timers": true, "POST /api/clock/timers/{id}/{action}": true, "POST /api/clock/alarms/{id}/{action}": true,
}

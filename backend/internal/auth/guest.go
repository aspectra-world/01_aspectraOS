package auth

// Guest links: a babysitter or visitor opens a link and sees only the wall
// tablet board or chosen devices, until the link expires. Guests have their
// own cookies, so a guest link never replaces a family member's session.

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"
)

const (
	GuestCookie     = "aspectra_guest"
	GuestCSRFCookie = "aspectra_gcsrf"
)

type GuestScope struct {
	Kind    string   `json:"kind"`  // wall | devices
	Owner   int64    `json:"owner"` // whose wall board
	Board   string   `json:"board,omitempty"`
	Devices []string `json:"devices,omitempty"`
}

type Guest struct {
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	Scope     GuestScope `json:"scope"`
	Expires   int64      `json:"expires"`
	Created   int64      `json:"created"`
	CreatedBy string     `json:"createdBy"`
	LastUsed  int64      `json:"lastUsed"`
}

var (
	ErrGuestLink = errors.New("Dieser Gastzugang ist abgelaufen oder wurde zurückgezogen")
	boardIDRe    = regexp.MustCompile(`^[a-z0-9]{4,16}$`)
	deviceIDRe   = regexp.MustCompile(`^[a-zA-Z0-9_.-]{1,80}$`)
)

func (s *Service) CreateGuest(name string, scope GuestScope, valid time.Duration, by string) (Guest, string, error) {
	name = strings.TrimSpace(name)
	if name == "" || len([]rune(name)) > 40 {
		return Guest{}, "", errors.New("Name: 1–40 Zeichen")
	}
	if valid < time.Hour || valid > 90*24*time.Hour {
		return Guest{}, "", errors.New("Gültigkeit: 1 Stunde bis 90 Tage")
	}
	switch scope.Kind {
	case "wall":
		if !boardIDRe.MatchString(scope.Board) || scope.Owner <= 0 {
			return Guest{}, "", errors.New("Bitte eine Wandtablet-Ansicht wählen")
		}
		scope.Devices = nil
	case "devices":
		if len(scope.Devices) == 0 || len(scope.Devices) > 50 {
			return Guest{}, "", errors.New("Bitte 1–50 Geräte wählen")
		}
		for _, d := range scope.Devices {
			if !deviceIDRe.MatchString(d) {
				return Guest{}, "", errors.New("Ungültiges Gerät")
			}
		}
		scope.Board, scope.Owner = "", 0
	default:
		return Guest{}, "", errors.New("Ungültiger Bereich")
	}
	idb := make([]byte, 6)
	rand.Read(idb)
	now := time.Now()
	g := Guest{ID: hex.EncodeToString(idb), Name: name, Scope: scope, Expires: now.Add(valid).Unix(), Created: now.Unix(), CreatedBy: by}
	tok := randToken(24)
	sc, _ := json.Marshal(scope)
	if _, err := s.db.Exec(`INSERT INTO guests(id,name,token_hash,scope,expires_at,created_by,created_at) VALUES(?,?,?,?,?,?,?)`,
		g.ID, g.Name, hashToken(tok), string(sc), g.Expires, by, g.Created); err != nil {
		return Guest{}, "", err
	}
	return g, tok, nil
}

func scanGuest(sc interface{ Scan(...any) error }) (Guest, error) {
	var g Guest
	var scope string
	if err := sc.Scan(&g.ID, &g.Name, &scope, &g.Expires, &g.Created, &g.CreatedBy, &g.LastUsed); err != nil {
		return g, err
	}
	json.Unmarshal([]byte(scope), &g.Scope)
	return g, nil
}

const guestCols = `id,name,scope,expires_at,created_at,created_by,last_used`

// Guests lists the links that have not expired (expired ones are removed).
func (s *Service) Guests() []Guest {
	s.db.Exec(`DELETE FROM guests WHERE expires_at < ?`, time.Now().Unix())
	out := []Guest{}
	rows, err := s.db.Query(`SELECT ` + guestCols + ` FROM guests ORDER BY created_at DESC`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		if g, err := scanGuest(rows); err == nil {
			out = append(out, g)
		}
	}
	return out
}

// DeleteGuest withdraws a link; open guest sessions end at once.
func (s *Service) DeleteGuest(id string) error {
	res, err := s.db.Exec(`DELETE FROM guests WHERE id=?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errors.New("Gastzugang nicht gefunden")
	}
	return nil
}

// GuestLogin exchanges the link's token for a guest session.
func (s *Service) GuestLogin(w http.ResponseWriter, r *http.Request, token string) (Guest, error) {
	ip := clientIP(r)
	if s.limited(ip) {
		return Guest{}, ErrRateLimited
	}
	g, err := scanGuest(s.db.QueryRow(`SELECT `+guestCols+` FROM guests WHERE token_hash=?`, hashToken(token)))
	if err != nil || g.Expires < time.Now().Unix() {
		s.fail(ip)
		return Guest{}, ErrGuestLink
	}
	tok, csrf := randToken(32), randToken(24)
	exp := min(g.Expires, time.Now().Add(30*24*time.Hour).Unix())
	if _, err := s.db.Exec(`INSERT INTO guest_sessions(token_hash,guest_id,csrf,expires_at) VALUES(?,?,?,?)`, hashToken(tok), g.ID, csrf, exp); err != nil {
		return Guest{}, err
	}
	s.db.Exec(`UPDATE guests SET last_used=? WHERE id=?`, time.Now().Unix(), g.ID)
	secure := s.secure || r.TLS != nil
	age := int(time.Until(time.Unix(exp, 0)).Seconds())
	http.SetCookie(w, &http.Cookie{Name: GuestCookie, Value: tok, Path: "/", HttpOnly: true, Secure: secure, SameSite: http.SameSiteStrictMode, MaxAge: age})
	http.SetCookie(w, &http.Cookie{Name: GuestCSRFCookie, Value: csrf, Path: "/", Secure: secure, SameSite: http.SameSiteStrictMode, MaxAge: age})
	return g, nil
}

// GuestLookup returns the guest session of the request, if any.
func (s *Service) GuestLookup(r *http.Request) *Session {
	c, err := r.Cookie(GuestCookie)
	if err != nil || c.Value == "" {
		return nil
	}
	h := hashToken(c.Value)
	var csrf string
	var exp int64
	row := s.db.QueryRow(`SELECT g.id,g.name,g.scope,g.expires_at,g.created_at,g.created_by,g.last_used,gs.csrf,gs.expires_at
		FROM guest_sessions gs JOIN guests g ON g.id=gs.guest_id WHERE gs.token_hash=?`, h)
	var g Guest
	var scope string
	if err := row.Scan(&g.ID, &g.Name, &scope, &g.Expires, &g.Created, &g.CreatedBy, &g.LastUsed, &csrf, &exp); err != nil {
		return nil
	}
	now := time.Now().Unix()
	if exp < now || g.Expires < now {
		return nil
	}
	json.Unmarshal([]byte(scope), &g.Scope)
	u := &User{ID: 0, Username: "gast-" + g.ID, DisplayName: g.Name, Role: "guest", CreatedAt: g.Created}
	return &Session{User: u, CSRF: csrf, Hash: h, Guest: &g}
}

func (s *Service) GuestLogout(w http.ResponseWriter, sess *Session) {
	if sess != nil {
		s.db.Exec(`DELETE FROM guest_sessions WHERE token_hash=?`, sess.Hash)
	}
	for _, n := range []string{GuestCookie, GuestCSRFCookie} {
		http.SetCookie(w, &http.Cookie{Name: n, Value: "", Path: "/", MaxAge: -1, SameSite: http.SameSiteStrictMode})
	}
}

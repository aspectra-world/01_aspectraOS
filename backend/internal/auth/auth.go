// Package auth implements users, password hashing, sessions, CSRF and rate limiting.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"
)

const (
	CookieName = "aspectra_session"
	CSRFCookie = "aspectra_csrf"
	CSRFHeader = "X-CSRF-Token"
	sessionTTL = 7 * 24 * time.Hour
)

var (
	ErrInvalid      = errors.New("Benutzername oder Passwort falsch")
	ErrRateLimited  = errors.New("Zu viele Anmeldeversuche – bitte kurz warten")
	ErrWeakPassword = errors.New("Passwort muss mindestens 10 Zeichen lang sein")
	ErrBadUsername  = errors.New("Benutzername: 2–32 Zeichen, a–z, 0–9, . _ -")
	usernameRe      = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{1,31}$`)
	dummyHash, _    = bcrypt.GenerateFromPassword([]byte("timing-equalization"), 12)
)

type User struct {
	ID          int64  `json:"id"`
	Username    string `json:"username"`
	DisplayName string `json:"displayName"`
	Role        string `json:"role"`
	CreatedAt   int64  `json:"createdAt"`
	Avatar      int64  `json:"avatar"` // version of the profile picture, 0 = none
}

func (u *User) IsAdmin() bool { return u != nil && u.Role == "admin" }

type Session struct {
	User  *User
	CSRF  string
	Hash  string
	Guest *Guest // set for guest-link sessions (User.Role "guest")
}

type Service struct {
	db     *sql.DB
	secure bool // set Secure flag on cookies (behind TLS)
	mu     sync.Mutex
	fails  map[string][]time.Time

	totpPending map[int64]pendingTOTP     // secret shown, not yet confirmed
	challenges  map[string]loginChallenge // password ok, second factor missing
	waReg       map[int64]waSession       // passkey registration in progress
	waLogin     map[string]waSession      // passkey login in progress
}

func New(db *sql.DB, secureCookies bool) *Service {
	s := &Service{db: db, secure: secureCookies, fails: map[string][]time.Time{},
		totpPending: map[int64]pendingTOTP{}, challenges: map[string]loginChallenge{}, waReg: map[int64]waSession{}, waLogin: map[string]waSession{}}
	go s.gc()
	return s
}

func (s *Service) gc() {
	for range time.Tick(time.Hour) {
		s.db.Exec(`DELETE FROM sessions WHERE expires_at < ?`, time.Now().Unix())
		s.db.Exec(`DELETE FROM guest_sessions WHERE expires_at < ?`, time.Now().Unix())
		s.expirePending()
	}
}

func randToken(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

func hashToken(t string) string {
	h := sha256.Sum256([]byte(t))
	return hex.EncodeToString(h[:])
}

func ValidatePassword(p string) error {
	if len([]rune(p)) < 10 || len(p) > 72 { // bcrypt limit 72 bytes
		return ErrWeakPassword
	}
	return nil
}

func (s *Service) HasUsers() bool {
	var n int
	s.db.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&n)
	return n > 0
}

func (s *Service) CreateUser(username, display, password, role string) (*User, error) {
	username = strings.ToLower(strings.TrimSpace(username))
	if !usernameRe.MatchString(username) {
		return nil, ErrBadUsername
	}
	if role != "admin" && role != "user" {
		return nil, errors.New("ungültige Rolle")
	}
	if err := ValidatePassword(password); err != nil {
		return nil, err
	}
	display = strings.TrimSpace(display)
	if display == "" {
		display = username
	}
	if len(display) > 64 {
		return nil, errors.New("Anzeigename zu lang")
	}
	h, err := bcrypt.GenerateFromPassword([]byte(password), 12)
	if err != nil {
		return nil, err
	}
	now := time.Now().Unix()
	res, err := s.db.Exec(`INSERT INTO users(username,display_name,password_hash,role,created_at) VALUES(?,?,?,?,?)`,
		username, display, string(h), role, now)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return nil, errors.New("Benutzername existiert bereits")
		}
		return nil, err
	}
	id, _ := res.LastInsertId()
	return &User{ID: id, Username: username, DisplayName: display, Role: role, CreatedAt: now}, nil
}

func (s *Service) ListUsers() ([]User, error) {
	rows, err := s.db.Query(`SELECT id,username,display_name,role,created_at,avatar FROM users ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []User{}
	for rows.Next() {
		var u User
		rows.Scan(&u.ID, &u.Username, &u.DisplayName, &u.Role, &u.CreatedAt, &u.Avatar)
		out = append(out, u)
	}
	return out, nil
}

func (s *Service) adminCount() int {
	var n int
	s.db.QueryRow(`SELECT COUNT(*) FROM users WHERE role='admin'`).Scan(&n)
	return n
}

func (s *Service) DeleteUser(id int64) error {
	var role string
	if err := s.db.QueryRow(`SELECT role FROM users WHERE id=?`, id).Scan(&role); err != nil {
		return errors.New("Benutzer nicht gefunden")
	}
	if role == "admin" && s.adminCount() <= 1 {
		return errors.New("Der letzte Administrator kann nicht gelöscht werden")
	}
	_, err := s.db.Exec(`DELETE FROM users WHERE id=?`, id)
	return err
}

func (s *Service) SetRole(id int64, role string) error {
	if role != "admin" && role != "user" {
		return errors.New("ungültige Rolle")
	}
	var cur string
	if err := s.db.QueryRow(`SELECT role FROM users WHERE id=?`, id).Scan(&cur); err != nil {
		return errors.New("Benutzer nicht gefunden")
	}
	if cur == "admin" && role == "user" && s.adminCount() <= 1 {
		return errors.New("Es muss mindestens ein Administrator bleiben")
	}
	_, err := s.db.Exec(`UPDATE users SET role=? WHERE id=?`, role, id)
	return err
}

func (s *Service) checkPassword(userID int64, password string) error {
	var h string
	if err := s.db.QueryRow(`SELECT password_hash FROM users WHERE id=?`, userID).Scan(&h); err != nil {
		return ErrInvalid
	}
	if bcrypt.CompareHashAndPassword([]byte(h), []byte(password)) != nil {
		return ErrInvalid
	}
	return nil
}

// ChangePassword verifies the old password, sets the new one and drops all other sessions.
func (s *Service) ChangePassword(userID int64, old, new, keepSessionHash string) error {
	if err := s.checkPassword(userID, old); err != nil {
		return errors.New("Aktuelles Passwort ist falsch")
	}
	return s.SetPassword(userID, new, keepSessionHash)
}

func (s *Service) SetPassword(userID int64, new, keepSessionHash string) error {
	if err := ValidatePassword(new); err != nil {
		return err
	}
	h, err := bcrypt.GenerateFromPassword([]byte(new), 12)
	if err != nil {
		return err
	}
	if _, err := s.db.Exec(`UPDATE users SET password_hash=? WHERE id=?`, string(h), userID); err != nil {
		return err
	}
	_, err = s.db.Exec(`DELETE FROM sessions WHERE user_id=? AND token_hash<>?`, userID, keepSessionHash)
	return err
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func (s *Service) limited(ip string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	cut := time.Now().Add(-10 * time.Minute)
	kept := s.fails[ip][:0]
	for _, t := range s.fails[ip] {
		if t.After(cut) {
			kept = append(kept, t)
		}
	}
	s.fails[ip] = kept
	return len(kept) >= 8
}

func (s *Service) fail(ip string) {
	s.mu.Lock()
	s.fails[ip] = append(s.fails[ip], time.Now())
	s.mu.Unlock()
}

// Login checks credentials and, on success, sets session + CSRF cookies.
func (s *Service) Login(w http.ResponseWriter, r *http.Request, username, password string) (*User, error) {
	ip := clientIP(r)
	if s.limited(ip) {
		return nil, ErrRateLimited
	}
	var u User
	var h string
	err := s.db.QueryRow(`SELECT id,username,display_name,role,created_at,avatar,password_hash FROM users WHERE username=?`,
		strings.ToLower(strings.TrimSpace(username))).Scan(&u.ID, &u.Username, &u.DisplayName, &u.Role, &u.CreatedAt, &u.Avatar, &h)
	if err != nil {
		bcrypt.CompareHashAndPassword(dummyHash, []byte(password)) // timing equalization
		s.fail(ip)
		return nil, ErrInvalid
	}
	if bcrypt.CompareHashAndPassword([]byte(h), []byte(password)) != nil {
		s.fail(ip)
		return nil, ErrInvalid
	}
	if s.TOTPEnabled(u.ID) {
		return &u, s.newChallenge(u.ID)
	}
	return &u, s.StartSession(w, r, u.ID)
}

func (s *Service) StartSession(w http.ResponseWriter, r *http.Request, userID int64) error {
	tok, csrf := randToken(32), randToken(24)
	now := time.Now()
	ua := r.UserAgent()
	if len(ua) > 200 {
		ua = ua[:200]
	}
	if _, err := s.db.Exec(`INSERT INTO sessions(token_hash,user_id,csrf,created_at,expires_at,ip,user_agent) VALUES(?,?,?,?,?,?,?)`,
		hashToken(tok), userID, csrf, now.Unix(), now.Add(sessionTTL).Unix(), clientIP(r), ua); err != nil {
		return err
	}
	secure := s.secure || r.TLS != nil // over https the cookies never travel over http
	http.SetCookie(w, &http.Cookie{Name: CookieName, Value: tok, Path: "/", HttpOnly: true, Secure: secure,
		SameSite: http.SameSiteStrictMode, MaxAge: int(sessionTTL.Seconds())})
	http.SetCookie(w, &http.Cookie{Name: CSRFCookie, Value: csrf, Path: "/", HttpOnly: false, Secure: secure,
		SameSite: http.SameSiteStrictMode, MaxAge: int(sessionTTL.Seconds())})
	return nil
}

func (s *Service) Logout(w http.ResponseWriter, sess *Session) {
	if sess != nil {
		s.db.Exec(`DELETE FROM sessions WHERE token_hash=?`, sess.Hash)
	}
	for _, n := range []string{CookieName, CSRFCookie} {
		http.SetCookie(w, &http.Cookie{Name: n, Value: "", Path: "/", MaxAge: -1, SameSite: http.SameSiteStrictMode})
	}
}

func (s *Service) Lookup(r *http.Request) *Session {
	c, err := r.Cookie(CookieName)
	if err != nil || c.Value == "" {
		return nil
	}
	h := hashToken(c.Value)
	var sess Session
	var u User
	var exp int64
	err = s.db.QueryRow(`SELECT u.id,u.username,u.display_name,u.role,u.created_at,u.avatar,s.csrf,s.expires_at
		FROM sessions s JOIN users u ON u.id=s.user_id WHERE s.token_hash=?`, h).
		Scan(&u.ID, &u.Username, &u.DisplayName, &u.Role, &u.CreatedAt, &u.Avatar, &sess.CSRF, &exp)
	if err != nil || exp < time.Now().Unix() {
		return nil
	}
	sess.User, sess.Hash = &u, h
	return &sess
}

type ctxKey struct{}

func FromContext(ctx context.Context) *Session {
	s, _ := ctx.Value(ctxKey{}).(*Session)
	return s
}

func WithSession(ctx context.Context, s *Session) context.Context {
	return context.WithValue(ctx, ctxKey{}, s)
}

// CheckCSRF validates the double-submit token for state-changing requests.
func CheckCSRF(r *http.Request, sess *Session) bool {
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return true
	}
	h := r.Header.Get(CSRFHeader)
	return h != "" && subtle.ConstantTimeCompare([]byte(h), []byte(sess.CSRF)) == 1
}

// SetAvatar records the version of a user's profile picture (0 = removed).
func (s *Service) SetAvatar(id, version int64) error {
	res, err := s.db.Exec(`UPDATE users SET avatar=? WHERE id=?`, version, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errors.New("Benutzer nicht gefunden")
	}
	return nil
}

// AvatarVersion returns the profile picture version of a user (0 = none or unknown user).
func (s *Service) AvatarVersion(id int64) int64 {
	var v int64
	s.db.QueryRow(`SELECT avatar FROM users WHERE id=?`, id).Scan(&v)
	return v
}

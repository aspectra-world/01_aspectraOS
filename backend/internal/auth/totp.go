package auth

// Two-factor sign-in with an authenticator app (TOTP, RFC 6238: SHA-1,
// 30 seconds, 6 digits) and one-time recovery codes.

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

var (
	ErrBadCode      = errors.New("Code falsch oder abgelaufen")
	ErrChallengeOld = errors.New("Anmeldung abgelaufen – bitte erneut mit Passwort anmelden")
)

// NeedSecondFactor is returned by Login when the password was right and the
// user has two-factor sign-in on: finish with LoginSecondFactor(Token, code).
type NeedSecondFactor struct{ Token string }

func (e *NeedSecondFactor) Error() string { return "second factor required" }

type pendingTOTP struct {
	secret  string
	expires time.Time
}

type loginChallenge struct {
	uid     int64
	expires time.Time
	tries   int
}

var b32 = base32.StdEncoding.WithPadding(base32.NoPadding)

func newSecret() string {
	b := make([]byte, 20)
	rand.Read(b)
	return b32.EncodeToString(b)
}

func totpAt(secret string, counter uint64) string {
	key, err := b32.DecodeString(strings.ToUpper(secret))
	if err != nil {
		return ""
	}
	m := hmac.New(sha1.New, key)
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], counter)
	m.Write(msg[:])
	sum := m.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	v := binary.BigEndian.Uint32(sum[off:off+4]) & 0x7fffffff
	return fmt.Sprintf("%06d", v%1_000_000)
}

// checkTOTP accepts the code of the current, previous or next 30 s step
// (clock drift), but never a step at or before `last` (no replay).
func checkTOTP(secret, code string, now time.Time, last int64) (int64, bool) {
	code = strings.ReplaceAll(strings.TrimSpace(code), " ", "")
	if len(code) != 6 {
		return 0, false
	}
	c := now.Unix() / 30
	for _, d := range []int64{0, -1, 1} {
		step := c + d
		if step <= last {
			continue
		}
		if subtle.ConstantTimeCompare([]byte(totpAt(secret, uint64(step))), []byte(code)) == 1 {
			return step, true
		}
	}
	return 0, false
}

func (s *Service) TOTPEnabled(uid int64) bool {
	var sec string
	s.db.QueryRow(`SELECT totp_secret FROM users WHERE id=?`, uid).Scan(&sec)
	return sec != ""
}

// BeginTOTP creates a secret to scan; it is only stored once confirmed.
func (s *Service) BeginTOTP(uid int64, username string) (secret, uri string) {
	secret = newSecret()
	s.mu.Lock()
	s.totpPending[uid] = pendingTOTP{secret, time.Now().Add(15 * time.Minute)}
	s.mu.Unlock()
	label := url.PathEscape("aspectraOS:" + username)
	return secret, "otpauth://totp/" + label + "?secret=" + secret + "&issuer=aspectraOS&algorithm=SHA1&digits=6&period=30"
}

// EnableTOTP confirms the pending secret with a code and returns recovery codes (shown once).
func (s *Service) EnableTOTP(uid int64, code string) ([]string, error) {
	s.mu.Lock()
	p, ok := s.totpPending[uid]
	s.mu.Unlock()
	if !ok || time.Now().After(p.expires) {
		return nil, errors.New("Einrichtung abgelaufen – bitte neu beginnen")
	}
	step, ok := checkTOTP(p.secret, code, time.Now(), 0)
	if !ok {
		return nil, ErrBadCode
	}
	if _, err := s.db.Exec(`UPDATE users SET totp_secret=?, totp_last=? WHERE id=?`, p.secret, step, uid); err != nil {
		return nil, err
	}
	s.mu.Lock()
	delete(s.totpPending, uid)
	s.mu.Unlock()
	return s.NewRecoveryCodes(uid)
}

// DisableTOTP turns two-factor sign-in off (and drops the recovery codes).
func (s *Service) DisableTOTP(uid int64) error {
	s.db.Exec(`DELETE FROM recovery_codes WHERE user_id=?`, uid)
	_, err := s.db.Exec(`UPDATE users SET totp_secret='', totp_last=0 WHERE id=?`, uid)
	return err
}

// CheckPassword re-asks the password before sensitive changes.
func (s *Service) CheckPassword(uid int64, password string) error {
	return s.checkPassword(uid, password)
}

const recoveryAlphabet = "abcdefghjkmnpqrstuvwxyz23456789"

func recoveryCode() string {
	b := make([]byte, 10)
	rand.Read(b)
	out := make([]byte, 0, 11)
	for i, x := range b {
		if i == 5 {
			out = append(out, '-')
		}
		out = append(out, recoveryAlphabet[int(x)%len(recoveryAlphabet)])
	}
	return string(out)
}

func normRecovery(c string) string {
	return strings.ReplaceAll(strings.ReplaceAll(strings.ToLower(strings.TrimSpace(c)), "-", ""), " ", "")
}

// NewRecoveryCodes replaces the user's recovery codes with 10 new ones.
func (s *Service) NewRecoveryCodes(uid int64) ([]string, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	tx.Exec(`DELETE FROM recovery_codes WHERE user_id=?`, uid)
	codes := make([]string, 10)
	for i := range codes {
		codes[i] = recoveryCode()
		if _, err := tx.Exec(`INSERT INTO recovery_codes(user_id, code_hash) VALUES(?,?)`, uid, hashToken(normRecovery(codes[i]))); err != nil {
			return nil, err
		}
	}
	return codes, tx.Commit()
}

func (s *Service) RecoveryLeft(uid int64) int {
	var n int
	s.db.QueryRow(`SELECT COUNT(*) FROM recovery_codes WHERE user_id=?`, uid).Scan(&n)
	return n
}

func (s *Service) newChallenge(uid int64) error {
	t := randToken(24)
	s.mu.Lock()
	s.challenges[t] = loginChallenge{uid: uid, expires: time.Now().Add(5 * time.Minute)}
	s.mu.Unlock()
	return &NeedSecondFactor{Token: t}
}

// LoginSecondFactor finishes a sign-in with an authenticator or recovery code.
func (s *Service) LoginSecondFactor(w http.ResponseWriter, r *http.Request, token, code string) (*User, error) {
	ip := clientIP(r)
	if s.limited(ip) {
		return nil, ErrRateLimited
	}
	s.mu.Lock()
	ch, ok := s.challenges[token]
	if ok {
		ch.tries++
		s.challenges[token] = ch
	}
	s.mu.Unlock()
	if !ok || time.Now().After(ch.expires) || ch.tries > 5 {
		s.mu.Lock()
		delete(s.challenges, token)
		s.mu.Unlock()
		return nil, ErrChallengeOld
	}
	var secret string
	var last int64
	if err := s.db.QueryRow(`SELECT totp_secret, totp_last FROM users WHERE id=?`, ch.uid).Scan(&secret, &last); err != nil || secret == "" {
		return nil, ErrChallengeOld
	}
	okCode := false
	if step, good := checkTOTP(secret, code, time.Now(), last); good {
		s.db.Exec(`UPDATE users SET totp_last=? WHERE id=?`, step, ch.uid)
		okCode = true
	} else if n := normRecovery(code); len(n) == 10 {
		res, _ := s.db.Exec(`DELETE FROM recovery_codes WHERE user_id=? AND code_hash=?`, ch.uid, hashToken(n))
		if res != nil {
			if k, _ := res.RowsAffected(); k == 1 {
				okCode = true
			}
		}
	}
	if !okCode {
		s.fail(ip)
		return nil, ErrBadCode
	}
	s.mu.Lock()
	delete(s.challenges, token)
	s.mu.Unlock()
	u, err := s.userByID(ch.uid)
	if err != nil {
		return nil, err
	}
	return u, s.StartSession(w, r, u.ID)
}

func (s *Service) userByID(id int64) (*User, error) {
	var u User
	err := s.db.QueryRow(`SELECT id,username,display_name,role,created_at,avatar FROM users WHERE id=?`, id).
		Scan(&u.ID, &u.Username, &u.DisplayName, &u.Role, &u.CreatedAt, &u.Avatar)
	if err != nil {
		return nil, err
	}
	return &u, nil
}

func (s *Service) expirePending() {
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, v := range s.totpPending {
		if now.After(v.expires) {
			delete(s.totpPending, k)
		}
	}
	for k, v := range s.challenges {
		if now.After(v.expires) {
			delete(s.challenges, k)
		}
	}
	for k, v := range s.waReg {
		if now.After(v.expires) {
			delete(s.waReg, k)
		}
	}
	for k, v := range s.waLogin {
		if now.After(v.expires) {
			delete(s.waLogin, k)
		}
	}
}

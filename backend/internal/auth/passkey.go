package auth

// Passkeys (WebAuthn): sign in with Face ID, fingerprint or a security key.
// Browsers allow them only over HTTPS (or on localhost) and for a name, not
// an IP address; the relying party is the host the browser used.

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
)

var (
	ErrPasskeyHTTPS = errors.New("Passkeys gehen nur über HTTPS mit einem Namen (z. B. https://aspectra.local), nicht über eine IP-Adresse")
	ErrPasskeyFail  = errors.New("Passkey wurde nicht akzeptiert")
)

type waSession struct {
	data    webauthn.SessionData
	rpID    string
	expires time.Time
}

type waUser struct {
	u     *User
	creds []webauthn.Credential
}

func handle(uid int64) []byte {
	b := make([]byte, 12)
	copy(b, "aos:")
	binary.BigEndian.PutUint64(b[4:], uint64(uid))
	return b
}

func (w *waUser) WebAuthnID() []byte                         { return handle(w.u.ID) }
func (w *waUser) WebAuthnName() string                       { return w.u.Username }
func (w *waUser) WebAuthnDisplayName() string                { return w.u.DisplayName }
func (w *waUser) WebAuthnCredentials() []webauthn.Credential { return w.creds }

// relyingParty derives the WebAuthn configuration from the request's host.
func relyingParty(r *http.Request) (*webauthn.WebAuthn, string, error) {
	host := r.Host
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.ToLower(host)
	if net.ParseIP(strings.Trim(host, "[]")) != nil {
		return nil, "", ErrPasskeyHTTPS
	}
	scheme := "https"
	if r.TLS == nil {
		if host != "localhost" {
			return nil, "", ErrPasskeyHTTPS
		}
		scheme = "http"
	}
	wa, err := webauthn.New(&webauthn.Config{RPDisplayName: "aspectraOS", RPID: host, RPOrigins: []string{scheme + "://" + r.Host}})
	return wa, host, err
}

func (s *Service) credentials(uid int64) []webauthn.Credential {
	rows, err := s.db.Query(`SELECT data FROM passkeys WHERE user_id=?`, uid)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []webauthn.Credential
	for rows.Next() {
		var raw string
		var c webauthn.Credential
		if rows.Scan(&raw) == nil && json.Unmarshal([]byte(raw), &c) == nil {
			out = append(out, c)
		}
	}
	return out
}

type Passkey struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Created  int64  `json:"created"`
	LastUsed int64  `json:"lastUsed"`
}

func (s *Service) Passkeys(uid int64) []Passkey {
	out := []Passkey{}
	rows, err := s.db.Query(`SELECT id,name,created_at,last_used FROM passkeys WHERE user_id=? ORDER BY created_at`, uid)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var p Passkey
		rows.Scan(&p.ID, &p.Name, &p.Created, &p.LastUsed)
		out = append(out, p)
	}
	return out
}

func (s *Service) DeletePasskey(uid int64, id string) error {
	res, err := s.db.Exec(`DELETE FROM passkeys WHERE user_id=? AND id=?`, uid, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errors.New("Passkey nicht gefunden")
	}
	return nil
}

// BeginPasskeyRegistration returns the options for navigator.credentials.create.
func (s *Service) BeginPasskeyRegistration(r *http.Request, u *User) (*protocol.CredentialCreation, error) {
	wa, rp, err := relyingParty(r)
	if err != nil {
		return nil, err
	}
	wu := &waUser{u, s.credentials(u.ID)}
	excl := make([]protocol.CredentialDescriptor, len(wu.creds))
	for i, c := range wu.creds {
		excl[i] = c.Descriptor()
	}
	opts, data, err := wa.BeginRegistration(wu,
		webauthn.WithResidentKeyRequirement(protocol.ResidentKeyRequirementRequired),
		webauthn.WithExclusions(excl))
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.waReg[u.ID] = waSession{*data, rp, time.Now().Add(5 * time.Minute)}
	s.mu.Unlock()
	return opts, nil
}

// FinishPasskeyRegistration verifies the browser's answer (request body) and stores the passkey.
func (s *Service) FinishPasskeyRegistration(r *http.Request, u *User, name string) (Passkey, error) {
	s.mu.Lock()
	sess, ok := s.waReg[u.ID]
	delete(s.waReg, u.ID)
	s.mu.Unlock()
	wa, rp, err := relyingParty(r)
	if err != nil {
		return Passkey{}, err
	}
	if !ok || time.Now().After(sess.expires) || rp != sess.rpID {
		return Passkey{}, errors.New("Einrichtung abgelaufen – bitte erneut versuchen")
	}
	cred, err := wa.FinishRegistration(&waUser{u, s.credentials(u.ID)}, sess.data, r)
	if err != nil {
		return Passkey{}, ErrPasskeyFail
	}
	name = strings.TrimSpace(name)
	if name == "" || len([]rune(name)) > 40 {
		name = "Passkey"
	}
	raw, _ := json.Marshal(cred)
	p := Passkey{ID: base64.RawURLEncoding.EncodeToString(cred.ID), Name: name, Created: time.Now().Unix()}
	if _, err := s.db.Exec(`INSERT INTO passkeys(id,user_id,name,data,created_at) VALUES(?,?,?,?,?)`, p.ID, u.ID, p.Name, string(raw), p.Created); err != nil {
		return Passkey{}, errors.New("Dieser Passkey ist schon eingerichtet")
	}
	return p, nil
}

// BeginPasskeyLogin starts a sign-in without username (discoverable credential).
func (s *Service) BeginPasskeyLogin(r *http.Request) (string, *protocol.CredentialAssertion, error) {
	wa, rp, err := relyingParty(r)
	if err != nil {
		return "", nil, err
	}
	opts, data, err := wa.BeginDiscoverableLogin(webauthn.WithUserVerification(protocol.VerificationRequired))
	if err != nil {
		return "", nil, err
	}
	id := randToken(18)
	s.mu.Lock()
	s.waLogin[id] = waSession{*data, rp, time.Now().Add(5 * time.Minute)}
	s.mu.Unlock()
	return id, opts, nil
}

// FinishPasskeyLogin checks the assertion (request body) and starts a session.
// A passkey proves possession and the device lock, so no TOTP is asked.
func (s *Service) FinishPasskeyLogin(w http.ResponseWriter, r *http.Request, id string) (*User, error) {
	ip := clientIP(r)
	if s.limited(ip) {
		return nil, ErrRateLimited
	}
	s.mu.Lock()
	sess, ok := s.waLogin[id]
	delete(s.waLogin, id)
	s.mu.Unlock()
	wa, rp, err := relyingParty(r)
	if err != nil {
		return nil, err
	}
	if !ok || time.Now().After(sess.expires) || rp != sess.rpID {
		return nil, errors.New("Anmeldung abgelaufen – bitte erneut versuchen")
	}
	var found *User
	cred, err := wa.FinishDiscoverableLogin(func(rawID, userHandle []byte) (webauthn.User, error) {
		if len(userHandle) != 12 || !bytes.HasPrefix(userHandle, []byte("aos:")) {
			return nil, ErrPasskeyFail
		}
		u, err := s.userByID(int64(binary.BigEndian.Uint64(userHandle[4:])))
		if err != nil {
			return nil, ErrPasskeyFail
		}
		found = u
		return &waUser{u, s.credentials(u.ID)}, nil
	}, sess.data, r)
	if err != nil || found == nil {
		s.fail(ip)
		return nil, ErrPasskeyFail
	}
	raw, _ := json.Marshal(cred)
	s.db.Exec(`UPDATE passkeys SET data=?, last_used=? WHERE id=? AND user_id=?`, string(raw), time.Now().Unix(), base64.RawURLEncoding.EncodeToString(cred.ID), found.ID)
	return found, s.StartSession(w, r, found.ID)
}

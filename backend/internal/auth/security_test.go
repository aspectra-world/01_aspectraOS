package auth

import (
	"crypto/tls"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"aspectra.local/aspectrad/internal/store"
)

func newAuth(t *testing.T) (*Service, *User) {
	st, err := store.Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.DB.Close() })
	s := New(st.DB, false)
	u, err := s.CreateUser("robin", "Robin", "ein-langes-passwort", "admin")
	if err != nil {
		t.Fatal(err)
	}
	return s, u
}

func TestTOTPVectors(t *testing.T) {
	// RFC 6238 appendix B, SHA-1 secret "12345678901234567890"
	sec := b32.EncodeToString([]byte("12345678901234567890"))
	for ts, want := range map[int64]string{59: "287082", 1111111109: "081804", 1234567890: "005924", 2000000000: "279037"} {
		if got := totpAt(sec, uint64(ts/30)); got != want {
			t.Errorf("%d: %s want %s", ts, got, want)
		}
	}
	now := time.Unix(1234567890, 0)
	step, ok := checkTOTP(sec, "005924", now, 0)
	if !ok {
		t.Fatal("valid code refused")
	}
	if _, ok := checkTOTP(sec, "005924", now, step); ok {
		t.Error("replay accepted")
	}
	if _, ok := checkTOTP(sec, totpAt(sec, uint64(now.Unix()/30-1)), now, 0); !ok {
		t.Error("previous step (clock drift) refused")
	}
	if _, ok := checkTOTP(sec, totpAt(sec, uint64(now.Unix()/30-3)), now, 0); ok {
		t.Error("old code accepted")
	}
}

func login(s *Service, user, pw string) (*httptest.ResponseRecorder, error) {
	w := httptest.NewRecorder()
	_, err := s.Login(w, httptest.NewRequest("POST", "/api/auth/login", nil), user, pw)
	return w, err
}

func TestTwoFactorLogin(t *testing.T) {
	s, u := newAuth(t)
	secret, uri := s.BeginTOTP(u.ID, u.Username)
	if len(secret) != 32 || uri == "" {
		t.Fatal(secret, uri)
	}
	if _, err := s.EnableTOTP(u.ID, "000000"); !errors.Is(err, ErrBadCode) {
		t.Fatalf("wrong code: %v", err)
	}
	codes, err := s.EnableTOTP(u.ID, totpAt(secret, uint64(time.Now().Unix()/30)))
	if err != nil || len(codes) != 10 || s.RecoveryLeft(u.ID) != 10 {
		t.Fatalf("%v %v", err, codes)
	}
	// password alone: no session, a challenge instead
	w, err := login(s, "robin", "ein-langes-passwort")
	var need *NeedSecondFactor
	if !errors.As(err, &need) || len(w.Result().Cookies()) != 0 {
		t.Fatalf("expected challenge: %v", err)
	}
	r := httptest.NewRequest("POST", "/", nil)
	if _, err := s.LoginSecondFactor(httptest.NewRecorder(), r, need.Token, "123456"); !errors.Is(err, ErrBadCode) {
		t.Errorf("wrong code: %v", err)
	}
	// a recovery code works once
	w = httptest.NewRecorder()
	if _, err := s.LoginSecondFactor(w, r, need.Token, codes[0]); err != nil || len(w.Result().Cookies()) == 0 {
		t.Fatalf("recovery code: %v", err)
	}
	if s.RecoveryLeft(u.ID) != 9 {
		t.Error("recovery code not used up")
	}
	_, err = login(s, "robin", "ein-langes-passwort")
	errors.As(err, &need)
	if _, err := s.LoginSecondFactor(httptest.NewRecorder(), r, need.Token, codes[0]); !errors.Is(err, ErrBadCode) {
		t.Error("recovery code reused")
	}
	if _, err := s.LoginSecondFactor(httptest.NewRecorder(), r, "unknown", "123456"); !errors.Is(err, ErrChallengeOld) {
		t.Error("unknown challenge")
	}
	// after 5 tries the challenge is gone
	_, err = login(s, "robin", "ein-langes-passwort")
	errors.As(err, &need)
	for i := 0; i < 5; i++ {
		s.LoginSecondFactor(httptest.NewRecorder(), r, need.Token, "000000")
	}
	if _, err := s.LoginSecondFactor(httptest.NewRecorder(), r, need.Token, totpAt(secret, uint64(time.Now().Unix()/30))); err == nil {
		t.Error("challenge survived 6 tries")
	}
	s.DisableTOTP(u.ID)
	if _, err := login(s, "robin", "ein-langes-passwort"); err != nil && !errors.Is(err, ErrRateLimited) {
		t.Errorf("after disable: %v", err)
	}
}

func TestGuests(t *testing.T) {
	s, _ := newAuth(t)
	if _, _, err := s.CreateGuest("Babysitter", GuestScope{Kind: "wall"}, 4*time.Hour, "robin"); err == nil {
		t.Error("wall without board accepted")
	}
	if _, _, err := s.CreateGuest("X", GuestScope{Kind: "devices", Devices: []string{"a"}}, time.Minute, "robin"); err == nil {
		t.Error("1 minute accepted")
	}
	g, tok, err := s.CreateGuest("Babysitter", GuestScope{Kind: "wall", Owner: 1, Board: "flur1"}, 4*time.Hour, "robin")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.GuestLogin(httptest.NewRecorder(), httptest.NewRequest("POST", "/", nil), "falsch"); !errors.Is(err, ErrGuestLink) {
		t.Error("bad token accepted")
	}
	w := httptest.NewRecorder()
	if _, err := s.GuestLogin(w, httptest.NewRequest("POST", "/", nil), tok); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("GET", "/", nil)
	for _, c := range w.Result().Cookies() {
		req.AddCookie(c)
		if c.Name == CookieName {
			t.Error("guest got a normal session cookie")
		}
	}
	sess := s.GuestLookup(req)
	if sess == nil || sess.User.Role != "guest" || sess.Guest.Scope.Board != "flur1" || sess.User.IsAdmin() {
		t.Fatalf("%+v", sess)
	}
	if s.Lookup(req) != nil {
		t.Error("guest cookie works as a normal session")
	}
	if len(s.Guests()) != 1 {
		t.Error("list")
	}
	s.DeleteGuest(g.ID)
	if s.GuestLookup(req) != nil {
		t.Error("session survives withdrawn link")
	}
	// expired links stop working
	_, tok2, _ := s.CreateGuest("Oma", GuestScope{Kind: "devices", Devices: []string{"lamp1"}}, 2*time.Hour, "robin")
	s.db.Exec(`UPDATE guests SET expires_at=?`, time.Now().Add(-time.Minute).Unix())
	if _, err := s.GuestLogin(httptest.NewRecorder(), httptest.NewRequest("POST", "/", nil), tok2); !errors.Is(err, ErrGuestLink) {
		t.Error("expired link accepted")
	}
}

func TestPasskeyRelyingParty(t *testing.T) {
	for host, ok := range map[string]bool{"aspectra.local": true, "localhost:5180": true, "192.168.1.10": false, "[::1]:443": false} {
		r := httptest.NewRequest("GET", "/", nil)
		r.Host = host
		if host == "aspectra.local" {
			r.TLS = &tls.ConnectionState{}
		}
		_, rp, err := relyingParty(r)
		if (err == nil) != ok {
			t.Errorf("%s: %v", host, err)
		}
		if ok && rp == "" {
			t.Errorf("%s: no rp id", host)
		}
	}
	r := httptest.NewRequest("GET", "/", nil)
	r.Host = "aspectra.local" // plain http
	if _, _, err := relyingParty(r); err == nil {
		t.Error("http accepted")
	}
	s, u := newAuth(t)
	r.TLS = &tls.ConnectionState{}
	opts, err := s.BeginPasskeyRegistration(r, u)
	if err != nil || opts.Response.RelyingParty.ID != "aspectra.local" {
		t.Fatalf("%v %+v", err, opts)
	}
	if _, err := s.FinishPasskeyRegistration(httptest.NewRequest("POST", "/", http.NoBody), u, "x"); err == nil {
		t.Error("finish without https/answer accepted")
	}
	if len(s.Passkeys(u.ID)) != 0 {
		t.Error("passkey stored")
	}
}

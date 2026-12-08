// Package webpush sends notifications straight to phones and computers with
// the browser's own push service (Web Push, RFC 8030/8291/8292) – no extra app.
// Each device subscribes once in aspectraOS; the server keeps a VAPID key pair
// and encrypts every message end-to-end for that device, so the push service
// (Apple, Google, Mozilla, Microsoft) only sees ciphertext.
package webpush

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/big"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"aspectra.local/aspectrad/internal/store"
)

var b64 = base64.RawURLEncoding

type Subscription struct {
	ID       string `json:"id"`
	User     int64  `json:"user"`
	Username string `json:"username"`
	Name     string `json:"name"` // e.g. "iPhone von Robin"
	Endpoint string `json:"endpoint"`
	P256dh   string `json:"p256dh"`
	Auth     string `json:"auth"`
	Scope    string `json:"scope"` // all | home (household events only)
	Created  int64  `json:"created"`
	LastOK   int64  `json:"lastOk"`
	Failures int    `json:"failures"`
}

// Public view (no keys, endpoint shortened to the push service).
type DeviceView struct {
	ID       string `json:"id"`
	User     int64  `json:"user"`
	Username string `json:"username"`
	Name     string `json:"name"`
	Service  string `json:"service"`
	Scope    string `json:"scope"`
	Created  int64  `json:"created"`
	LastOK   int64  `json:"lastOk"`
}

type Message struct {
	Title string `json:"title"`
	Body  string `json:"body"`
	Kind  string `json:"kind"`
	Level string `json:"level"`
	URL   string `json:"url,omitempty"` // opened on tap (path in aspectraOS)
	Tag   string `json:"tag,omitempty"` // same tag replaces the previous notification
	Image string `json:"image,omitempty"`
}

type Service struct {
	St      *store.Store
	HTTP    *http.Client
	Log     *slog.Logger
	Subject string // VAPID contact
	// AllowHost decides which push services may be used (SSRF guard). Tests replace it.
	AllowHost func(host string) bool
	mu        sync.Mutex
	key       *ecdsa.PrivateKey
}

// pushHosts: the push services of Chrome/Android, Firefox, Safari/iOS and Edge.
var pushHosts = []string{".googleapis.com", ".push.services.mozilla.com", ".push.apple.com", ".notify.windows.com"}

func defaultAllow(host string) bool {
	for _, s := range pushHosts {
		if strings.HasSuffix(host, s) || host == strings.TrimPrefix(s, ".") {
			return true
		}
	}
	return false
}

func (s *Service) client() *http.Client {
	if s.HTTP != nil {
		return s.HTTP
	}
	return &http.Client{Timeout: 20 * time.Second}
}

// vapid returns the server key pair, created on first use.
func (s *Service) vapid() (*ecdsa.PrivateKey, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.key != nil {
		return s.key, nil
	}
	if raw := s.St.Setting("webpush.key", ""); raw != "" {
		if der, err := b64.DecodeString(raw); err == nil {
			if k, err := x509.ParseECPrivateKey(der); err == nil {
				s.key = k
				return k, nil
			}
		}
	}
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	der, _ := x509.MarshalECPrivateKey(k)
	if err := s.St.SetSetting("webpush.key", b64.EncodeToString(der)); err != nil {
		return nil, err
	}
	s.key = k
	return k, nil
}

func pubBytes(k *ecdsa.PrivateKey) []byte {
	pk, _ := k.PublicKey.ECDH()
	return pk.Bytes() // uncompressed point, 65 bytes
}

// PublicKey is the applicationServerKey for pushManager.subscribe.
func (s *Service) PublicKey() (string, error) {
	k, err := s.vapid()
	if err != nil {
		return "", err
	}
	return b64.EncodeToString(pubBytes(k)), nil
}

func (s *Service) load() []Subscription {
	var l []Subscription
	json.Unmarshal([]byte(s.St.Setting("webpush.subs", "[]")), &l)
	if l == nil {
		l = []Subscription{}
	}
	return l
}

func (s *Service) save(l []Subscription) error {
	b, _ := json.Marshal(l)
	return s.St.SetSetting("webpush.subs", string(b))
}

func view(x Subscription) DeviceView {
	host := ""
	if u, err := url.Parse(x.Endpoint); err == nil {
		host = u.Hostname()
	}
	svc := "Web Push"
	switch {
	case strings.HasSuffix(host, "push.apple.com"):
		svc = "Apple"
	case strings.HasSuffix(host, "googleapis.com"):
		svc = "Google"
	case strings.HasSuffix(host, "mozilla.com"):
		svc = "Firefox"
	case strings.HasSuffix(host, "windows.com"):
		svc = "Microsoft"
	}
	return DeviceView{ID: x.ID, User: x.User, Username: x.Username, Name: x.Name, Service: svc, Scope: x.Scope, Created: x.Created, LastOK: x.LastOK}
}

// Devices lists subscriptions; user 0 = all (administrators).
func (s *Service) Devices(user int64) []DeviceView {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []DeviceView{}
	for _, x := range s.load() {
		if user == 0 || x.User == user {
			out = append(out, view(x))
		}
	}
	return out
}

// Subscribe stores (or refreshes) a device's subscription.
func (s *Service) Subscribe(in Subscription) (DeviceView, error) {
	u, err := url.Parse(in.Endpoint)
	allow := s.AllowHost
	if allow == nil {
		allow = defaultAllow
	}
	if err != nil || u.Scheme != "https" || u.User != nil || !allow(u.Hostname()) || len(in.Endpoint) > 1024 {
		return DeviceView{}, errors.New("Unbekannter Push-Dienst")
	}
	p, err1 := b64.DecodeString(strings.TrimRight(in.P256dh, "="))
	a, err2 := b64.DecodeString(strings.TrimRight(in.Auth, "="))
	if err1 != nil || err2 != nil || len(p) != 65 || len(a) != 16 {
		return DeviceView{}, errors.New("Ungültiges Push-Abo")
	}
	if _, err := ecdh.P256().NewPublicKey(p); err != nil {
		return DeviceView{}, errors.New("Ungültiges Push-Abo")
	}
	in.Name = strings.TrimSpace(in.Name)
	if r := []rune(in.Name); len(r) > 40 {
		in.Name = string(r[:40])
	}
	if in.Name == "" {
		in.Name = "Gerät"
	}
	if in.Scope != "home" {
		in.Scope = "all"
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	l := s.load()
	l = slices.DeleteFunc(l, func(x Subscription) bool { return x.Endpoint == in.Endpoint })
	if len(l) >= 50 {
		return DeviceView{}, errors.New("Höchstens 50 Geräte")
	}
	id := make([]byte, 6)
	rand.Read(id)
	in.ID, in.Created, in.Failures = fmt.Sprintf("%x", id), time.Now().Unix(), 0
	in.P256dh, in.Auth = b64.EncodeToString(p), b64.EncodeToString(a)
	l = append(l, in)
	return view(in), s.save(l)
}

// Remove deletes a device; user 0 may remove any (administrators).
func (s *Service) Remove(id string, user int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	l := s.load()
	n := len(l)
	l = slices.DeleteFunc(l, func(x Subscription) bool { return x.ID == id && (user == 0 || x.User == user) })
	if len(l) == n {
		return errors.New("Gerät nicht gefunden")
	}
	return s.save(l)
}

// RemoveUser drops all devices of a deleted account.
func (s *Service) RemoveUser(user int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	l := s.load()
	s.save(slices.DeleteFunc(l, func(x Subscription) bool { return x.User == user }))
}

// HomeKinds: events every household member gets (Scope "home").
var HomeKinds = map[string]bool{"home.doorbell": true, "presence.arrived": true, "presence.left": true, "price.cheapest": true,
	"clock.timer": true, "clock.alarm": true, "parcel.out": true, "parcel.delivered": true, "print.finished": true, "print.failed": true,
	"print.cooled": true, "home.motion": true, "ups.onbattery": true, "ups.online": true, "automation": true, "test": true}

// Send delivers to every device that wants this kind; admins decides who gets
// system events (container crashed, backups …). Returns how many got it.
func (s *Service) Send(ctx context.Context, m Message, isAdmin func(user int64) bool) (int, error) {
	k, err := s.vapid()
	if err != nil {
		return 0, err
	}
	s.mu.Lock()
	subs := s.load()
	s.mu.Unlock()
	payload, _ := json.Marshal(m)
	sent := 0
	var last error
	gone := map[string]bool{}
	okAt := map[string]bool{}
	for _, x := range subs {
		home := HomeKinds[m.Kind]
		if !home && (x.Scope == "home" || (isAdmin != nil && !isAdmin(x.User))) {
			continue
		}
		code, err := s.deliver(ctx, k, x, payload, m.Level)
		switch {
		case code == 404 || code == 410:
			gone[x.ID] = true
		case err != nil:
			last = err
			if s.Log != nil {
				s.Log.Warn("web push not delivered", "device", x.Name, "err", err)
			}
		default:
			sent++
			okAt[x.ID] = true
		}
	}
	if len(gone) > 0 || len(okAt) > 0 {
		s.mu.Lock()
		l := s.load()
		l = slices.DeleteFunc(l, func(x Subscription) bool { return gone[x.ID] })
		for i := range l {
			if okAt[l[i].ID] {
				l[i].LastOK = time.Now().Unix()
			}
		}
		s.save(l)
		s.mu.Unlock()
	}
	return sent, last
}

// SendTo pushes a test message to one device.
func (s *Service) SendTo(ctx context.Context, id string, m Message) error {
	k, err := s.vapid()
	if err != nil {
		return err
	}
	s.mu.Lock()
	l := s.load()
	s.mu.Unlock()
	i := slices.IndexFunc(l, func(x Subscription) bool { return x.ID == id })
	if i < 0 {
		return errors.New("Gerät nicht gefunden")
	}
	payload, _ := json.Marshal(m)
	code, err := s.deliver(ctx, k, l[i], payload, m.Level)
	if code == 404 || code == 410 {
		s.Remove(id, 0)
		return errors.New("Das Gerät ist nicht mehr angemeldet – bitte dort Push neu einschalten")
	}
	return err
}

func (s *Service) deliver(ctx context.Context, k *ecdsa.PrivateKey, x Subscription, payload []byte, level string) (int, error) {
	if len(payload) > 3000 {
		payload = payload[:3000] // the push services accept about 4 KB; the text was already short
	}
	body, err := Encrypt(x.P256dh, x.Auth, payload)
	if err != nil {
		return 0, err
	}
	u, err := url.Parse(x.Endpoint)
	if err != nil {
		return 0, err
	}
	jwt, err := vapidJWT(k, u.Scheme+"://"+u.Host, s.subject())
	if err != nil {
		return 0, err
	}
	req, _ := http.NewRequestWithContext(ctx, "POST", x.Endpoint, bytes.NewReader(body))
	req.Header.Set("Content-Encoding", "aes128gcm")
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("TTL", "86400")
	urgency := "normal"
	if level == "error" || level == "warning" {
		urgency = "high"
	}
	req.Header.Set("Urgency", urgency)
	req.Header.Set("Authorization", "vapid t="+jwt+", k="+b64.EncodeToString(pubBytes(k)))
	resp, err := s.client().Do(req)
	if err != nil {
		return 0, errors.New("Push-Dienst nicht erreichbar")
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
	if resp.StatusCode >= 300 {
		return resp.StatusCode, fmt.Errorf("Push-Dienst antwortet mit %d", resp.StatusCode)
	}
	return resp.StatusCode, nil
}

func (s *Service) subject() string {
	if s.Subject != "" {
		return s.Subject
	}
	return "https://github.com/aspectra-world/aspectraOS"
}

// vapidJWT: ES256 token for the push service (RFC 8292), valid 12 hours.
func vapidJWT(k *ecdsa.PrivateKey, aud, sub string) (string, error) {
	h := b64.EncodeToString([]byte(`{"typ":"JWT","alg":"ES256"}`))
	c, _ := json.Marshal(map[string]any{"aud": aud, "exp": time.Now().Add(12 * time.Hour).Unix(), "sub": sub})
	in := h + "." + b64.EncodeToString(c)
	d := sha256.Sum256([]byte(in))
	r, sg, err := ecdsa.Sign(rand.Reader, k, d[:])
	if err != nil {
		return "", err
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	sg.FillBytes(sig[32:])
	return in + "." + b64.EncodeToString(sig), nil
}

// Encrypt: aes128gcm content encoding for Web Push (RFC 8291), one record.
func Encrypt(p256dh, authSecret string, plaintext []byte) ([]byte, error) {
	uaPub, err := b64.DecodeString(p256dh)
	if err != nil {
		return nil, err
	}
	auth, err := b64.DecodeString(authSecret)
	if err != nil {
		return nil, err
	}
	ua, err := ecdh.P256().NewPublicKey(uaPub)
	if err != nil {
		return nil, err
	}
	as, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	shared, err := as.ECDH(ua)
	if err != nil {
		return nil, err
	}
	asPub := as.PublicKey().Bytes()
	salt := make([]byte, 16)
	rand.Read(salt)
	cek, nonce, err := deriveKeys(shared, auth, uaPub, asPub, salt)
	if err != nil {
		return nil, err
	}
	block, _ := aes.NewCipher(cek)
	gcm, _ := cipher.NewGCM(block)
	ct := gcm.Seal(nil, nonce, append(slices.Clone(plaintext), 0x02), nil)
	hdr := make([]byte, 0, 16+4+1+65+len(ct))
	hdr = append(hdr, salt...)
	hdr = binary.BigEndian.AppendUint32(hdr, 4096)
	hdr = append(hdr, byte(len(asPub)))
	hdr = append(hdr, asPub...)
	return append(hdr, ct...), nil
}

func deriveKeys(shared, auth, uaPub, asPub, salt []byte) (cek, nonce []byte, err error) {
	info := append(append([]byte("WebPush: info\x00"), uaPub...), asPub...)
	ikm, err := hkdf.Key(sha256.New, shared, auth, string(info), 32)
	if err != nil {
		return nil, nil, err
	}
	prk, err := hkdf.Extract(sha256.New, ikm, salt)
	if err != nil {
		return nil, nil, err
	}
	if cek, err = hkdf.Expand(sha256.New, prk, "Content-Encoding: aes128gcm\x00", 16); err != nil {
		return nil, nil, err
	}
	nonce, err = hkdf.Expand(sha256.New, prk, "Content-Encoding: nonce\x00", 12)
	return cek, nonce, err
}

// decrypt is the receiving side (tests).
func decrypt(ua *ecdh.PrivateKey, auth, body []byte) ([]byte, error) {
	if len(body) < 21 {
		return nil, errors.New("short")
	}
	salt, idlen := body[:16], int(body[20])
	asPub := body[21 : 21+idlen]
	as, err := ecdh.P256().NewPublicKey(asPub)
	if err != nil {
		return nil, err
	}
	shared, err := ua.ECDH(as)
	if err != nil {
		return nil, err
	}
	cek, nonce, err := deriveKeys(shared, auth, ua.PublicKey().Bytes(), asPub, salt)
	if err != nil {
		return nil, err
	}
	block, _ := aes.NewCipher(cek)
	gcm, _ := cipher.NewGCM(block)
	pt, err := gcm.Open(nil, nonce, body[21+idlen:], nil)
	if err != nil {
		return nil, err
	}
	return bytes.TrimRight(pt[:len(pt)-1], "\x00"), nil
}

// verifyJWT checks a VAPID token against the public key (tests).
func verifyJWT(tok string, pub []byte) bool {
	parts := strings.Split(tok, ".")
	if len(parts) != 3 {
		return false
	}
	sig, err := b64.DecodeString(parts[2])
	if err != nil || len(sig) != 64 {
		return false
	}
	x, y := elliptic.Unmarshal(elliptic.P256(), pub) //nolint:staticcheck // test helper
	if x == nil {
		return false
	}
	d := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	return ecdsa.Verify(&ecdsa.PublicKey{Curve: elliptic.P256(), X: x, Y: y}, d[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:]))
}

// Package agent is aspectra-agent: it makes the Docker engine of another host
// manageable from aspectraOS without exposing the Docker socket.
//
// The agent is a filtering reverse proxy in front of the local Docker socket:
//   - HTTPS only (TLS 1.3, self-signed certificate pinned by aspectraOS),
//   - every request needs the agent's bearer token,
//   - only an allowlist of read-only endpoints plus start/stop/restart is
//     forwarded; exec, create, build, pull, delete, volumes binds … are refused,
//   - updates, backup and restore are the agent's own, checked operations.
package agent

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/big"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"aspectra.local/aspectrad/internal/docker"
	"aspectra.local/aspectrad/internal/system"
)

const KeyPrefix = "aak1_"

// ---------- connection key ----------

// EncodeKey bundles token and certificate fingerprint into the one string the
// user copies into aspectraOS.
func EncodeKey(token, fingerprint string) string {
	return KeyPrefix + base64.RawURLEncoding.EncodeToString([]byte(token+"."+fingerprint))
}

func DecodeKey(key string) (token, fingerprint string, err error) {
	key = strings.TrimSpace(key)
	if !strings.HasPrefix(key, KeyPrefix) {
		return "", "", errors.New("Verbindungsschlüssel muss mit " + KeyPrefix + " beginnen")
	}
	b, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(key, KeyPrefix))
	if err != nil {
		return "", "", errors.New("Verbindungsschlüssel ist beschädigt")
	}
	token, fingerprint, ok := strings.Cut(string(b), ".")
	if !ok || !regexp.MustCompile(`^[a-f0-9]{64}$`).MatchString(token) || !regexp.MustCompile(`^[a-f0-9]{64}$`).MatchString(fingerprint) {
		return "", "", errors.New("Verbindungsschlüssel ist unvollständig")
	}
	return token, fingerprint, nil
}

// ---------- identity (token + certificate) ----------

type Identity struct {
	Token       string
	Fingerprint string
	Cert        tls.Certificate
}

func randomHex(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// LoadIdentity reads or creates token and certificate in dir.
func LoadIdentity(dir string) (*Identity, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	tokPath := filepath.Join(dir, "token")
	tok, err := os.ReadFile(tokPath)
	if err != nil {
		tok = []byte(randomHex(32))
		if err := os.WriteFile(tokPath, tok, 0o600); err != nil {
			return nil, err
		}
	}
	certPath, keyPath := filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem")
	if _, err := os.Stat(certPath); err != nil {
		if err := newCert(certPath, keyPath); err != nil {
			return nil, err
		}
	}
	cert, err := tls.LoadX509KeyPair(certPath, keyPath)
	if err != nil {
		return nil, err
	}
	sum := sha256Hex(cert.Certificate[0])
	return &Identity{Token: strings.TrimSpace(string(tok)), Fingerprint: sum, Cert: cert}, nil
}

// RotateToken replaces the token; existing aspectraOS connections stop working.
func RotateToken(dir string) error {
	return os.WriteFile(filepath.Join(dir, "token"), []byte(randomHex(32)), 0o600)
}

func newCert(certPath, keyPath string) error {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}
	host, _ := os.Hostname()
	tpl := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()),
		Subject:      pkix.Name{CommonName: "aspectra-agent " + host},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().AddDate(20, 0, 0),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     []string{"aspectra-agent"},
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		return err
	}
	kb, _ := x509.MarshalECPrivateKey(key)
	if err := os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: kb}), 0o600); err != nil {
		return err
	}
	return os.WriteFile(certPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o644)
}

// ---------- allowlist ----------

type rule struct {
	method string
	path   *regexp.Regexp
	query  map[string]bool // nil = any query parameter (read-only endpoints)
}

var id = `[a-zA-Z0-9][a-zA-Z0-9_.-]{0,127}`

var rules = []rule{
	{"GET", regexp.MustCompile(`^/_ping$`), nil},
	{"GET", regexp.MustCompile(`^/version$`), nil},
	{"GET", regexp.MustCompile(`^/info$`), nil},
	{"GET", regexp.MustCompile(`^/containers/json$`), nil},
	{"GET", regexp.MustCompile(`^/containers/` + id + `/json$`), nil},
	{"GET", regexp.MustCompile(`^/containers/` + id + `/stats$`), nil},
	{"GET", regexp.MustCompile(`^/containers/` + id + `/logs$`), nil},
	{"GET", regexp.MustCompile(`^/images/json$`), nil},
	{"GET", regexp.MustCompile(`^/volumes$`), nil},
	{"GET", regexp.MustCompile(`^/networks$`), nil},
	// image metadata and registry digests: read-only, used for update checks
	{"GET", regexp.MustCompile(`^/images/[a-zA-Z0-9][a-zA-Z0-9._/:@-]{0,255}/json$`), nil},
	{"GET", regexp.MustCompile(`^/distribution/[a-zA-Z0-9][a-zA-Z0-9._/:@-]{0,255}/json$`), nil},
	{"POST", regexp.MustCompile(`^/containers/` + id + `/(start|stop|restart)$`), map[string]bool{"t": true}},
}

var versionPrefix = regexp.MustCompile(`^/v1\.\d{1,3}(/.*)$`)

// Allowed reports whether a request may be forwarded to the Docker engine.
func Allowed(method, path string, q url.Values) bool {
	if m := versionPrefix.FindStringSubmatch(path); m != nil {
		path = m[1]
	}
	if strings.Contains(path, "..") || strings.Contains(path, "//") {
		return false
	}
	for _, r := range rules {
		if r.method != method || !r.path.MatchString(path) {
			continue
		}
		if r.query != nil {
			for k := range q {
				if !r.query[k] {
					return false
				}
			}
		}
		return true
	}
	return false
}

// ---------- server ----------

type Server struct {
	Socket  string
	Token   func() string // re-read so a rotated token applies without restart
	Log     *slog.Logger
	Version string
	Self    string // own container id prefix (hostname), never updated by itself
	Stats   func() HostStats
	Secret  []byte // signs saved container configurations (see backup.go)

	updMu sync.Mutex

	mu    sync.Mutex
	fails map[string][]time.Time
}

const (
	maxFails   = 10
	failWindow = 10 * time.Minute
)

func (s *Server) limited(ip string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	cut := time.Now().Add(-failWindow)
	l := s.fails[ip][:0]
	for _, t := range s.fails[ip] {
		if t.After(cut) {
			l = append(l, t)
		}
	}
	s.fails[ip] = l
	return len(l) >= maxFails
}

func (s *Server) fail(ip string) {
	s.mu.Lock()
	s.fails[ip] = append(s.fails[ip], time.Now())
	s.mu.Unlock()
}

func (s *Server) Handler() http.Handler {
	s.fails = map[string][]time.Time{}
	proxy := &httputil.ReverseProxy{
		Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", s.Socket)
		}},
		Rewrite: func(r *httputil.ProxyRequest) {
			r.Out.URL.Scheme, r.Out.URL.Host, r.Out.Host = "http", "docker", "docker"
			r.Out.Header = http.Header{"User-Agent": {"aspectra-agent"}}
			r.Out.Body, r.Out.ContentLength = http.NoBody, 0
		},
		FlushInterval: -1, // log streams
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			s.Log.Warn("docker unreachable", "err", err)
			writeErr(w, http.StatusBadGateway, "Docker auf diesem Host nicht erreichbar")
		},
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip, _, _ := net.SplitHostPort(r.RemoteAddr)
		if s.limited(ip) {
			writeErr(w, http.StatusTooManyRequests, "zu viele fehlgeschlagene Anmeldungen")
			return
		}
		got := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if subtle.ConstantTimeCompare([]byte(got), []byte(s.Token())) != 1 {
			s.fail(ip)
			s.Log.Warn("rejected: bad token", "ip", ip)
			writeErr(w, http.StatusUnauthorized, "ungültiger Token")
			return
		}
		if strings.HasPrefix(r.URL.Path, "/aspectra/v1/") {
			s.native(w, r, ip)
			return
		}
		if !Allowed(r.Method, r.URL.Path, r.URL.Query()) {
			s.Log.Warn("rejected: not allowed", "ip", ip, "method", r.Method, "path", r.URL.Path)
			writeErr(w, http.StatusForbidden, "vom aspectra-agent nicht erlaubt")
			return
		}
		if r.Method != http.MethodGet {
			s.Log.Info("action", "ip", ip, "method", r.Method, "path", r.URL.Path)
		}
		proxy.ServeHTTP(w, r)
	})
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	fmt.Fprintf(w, `{"message":%q}`, msg)
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// HostStats: the host's resources as the agent sees them. In a container
// /proc/stat, meminfo and loadavg are the host's; the disk is the one the
// agent's data volume (Docker's data root) lives on; network rates only when
// the agent runs in the host network.
type HostStats struct {
	system.Stats
	Network bool   `json:"network"`
	Cores   int    `json:"cores"`
	Host    string `json:"host,omitempty"`
}

var backupPath = regexp.MustCompile(`^/aspectra/v1/containers/(` + id + `)/(backup|restore)$`)

// backup serves GET …/backup (a tar stream) and POST …/restore (takes one).
func (s *Server) backup(w http.ResponseWriter, r *http.Request, ip, name, op string) {
	if !BackupAllowed() {
		writeErr(w, http.StatusForbidden, "Sicherungen sind an diesem Agent abgeschaltet (AGENT_DISABLE_BACKUP=1)")
		return
	}
	s.updMu.Lock() // not while a container is being replaced
	defer s.updMu.Unlock()
	b := &Backup{DC: docker.New(s.Socket), Self: s.Self, Secret: s.Secret, Log: s.Log}
	s.Log.Info(op, "ip", ip, "container", name)
	switch {
	case op == "backup" && r.Method == http.MethodGet:
		w.Header().Set("Content-Type", "application/x-tar")
		out := &counting{w: w}
		if err := b.Stream(r.Context(), name, r.URL.Query().Get("stop") == "1", r.URL.Query()["skip"], out); err != nil {
			s.Log.Warn("backup failed", "container", name, "err", err)
			if out.n == 0 {
				writeErr(w, http.StatusConflict, err.Error())
				return
			}
			// the answer is under way: say why in the trailer and break it off, so
			// nobody takes half a backup for a whole one
			w.Header().Set(http.TrailerPrefix+"X-Aspectra-Error", url.QueryEscape(err.Error()))
			return
		}
		w.Header().Set(http.TrailerPrefix+"X-Aspectra-Complete", "1")
	case op == "restore" && r.Method == http.MethodPost:
		// not tied to the request: a dropped connection fails the read and brings
		// the old data back
		res := b.Restore(context.Background(), name, r.Body)
		io.Copy(io.Discard, r.Body)
		s.Log.Info("restore done", "container", name, "recreated", res.Recreated, "error", res.Error)
		json.NewEncoder(w).Encode(res)
	default:
		writeErr(w, http.StatusMethodNotAllowed, "Methode nicht erlaubt")
	}
}

type counting struct {
	w io.Writer
	n int64
}

func (c *counting) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n += int64(n)
	return n, err
}

// host serves the updates of the host's operating system (see host.go).
func (s *Server) host(w http.ResponseWriter, r *http.Request, ip, op string) {
	if !HostUpdatesAllowed() {
		writeErr(w, http.StatusForbidden, ErrHostUpdatesOff.Error())
		return
	}
	switch r.Method + " " + op {
	case "GET system":
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Minute)
		defer cancel()
		st, err := s.HostSystem(ctx, r.URL.Query().Get("refresh") == "1")
		if err != nil {
			writeErr(w, http.StatusBadGateway, err.Error())
			return
		}
		json.NewEncoder(w).Encode(st)
	case "POST upgrade", "POST reboot":
		s.Log.Warn("host "+op, "ip", ip)
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		step := map[string]string{"upgrade": "start", "reboot": "reboot"}[op]
		if err := s.hostDo(ctx, step); err != nil {
			writeErr(w, http.StatusBadGateway, err.Error())
			return
		}
		json.NewEncoder(w).Encode(map[string]bool{"ok": true})
	case "GET upgrade": // the log as text, from line ?skip= on, until the upgrade ended
		skip, _ := strconv.Atoi(r.URL.Query().Get("skip"))
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		fl, _ := w.(http.Flusher)
		n := 0
		err := s.hostRun(r.Context(), func(l string) error {
			n++
			if _, err := fmt.Fprintln(w, l); err != nil {
				return err
			}
			if fl != nil {
				fl.Flush()
			}
			return nil
		}, "follow", strconv.Itoa(max(skip, 0)))
		if err != nil && n == 0 {
			writeErr(w, http.StatusBadGateway, err.Error())
		}
	default:
		writeErr(w, http.StatusNotFound, "unbekannte Agent-Funktion")
	}
}

var updatePath = regexp.MustCompile(`^/aspectra/v1/containers/(` + id + `)/update$`)

// native serves the agent's own operations (not Docker API pass-through).
func (s *Server) native(w http.ResponseWriter, r *http.Request, ip string) {
	w.Header().Set("Content-Type", "application/json")
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/aspectra/v1/info":
		fs := append([]string{}, Features...)
		if PoweroffAllowed() {
			fs = append(fs, "poweroff")
		}
		if BackupAllowed() {
			fs = append(fs, "backup")
		}
		// "off": this agent could, but the host's owner has not allowed it
		if HostUpdatesAllowed() {
			fs = append(fs, "host-updates")
		} else {
			fs = append(fs, "host-updates-off")
		}
		json.NewEncoder(w).Encode(map[string]any{"version": s.Version, "features": fs})
	case r.Method == http.MethodPost && r.URL.Path == "/aspectra/v1/poweroff":
		s.Log.Warn("poweroff requested", "ip", ip)
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		if err := PoweroffHost(ctx, docker.New(s.Socket), s.Self); err != nil {
			writeErr(w, http.StatusForbidden, err.Error())
			return
		}
		json.NewEncoder(w).Encode(map[string]bool{"ok": true})
	case r.Method == http.MethodGet && r.URL.Path == "/aspectra/v1/stats":
		if s.Stats == nil {
			writeErr(w, http.StatusNotFound, "unbekannte Agent-Funktion")
			return
		}
		json.NewEncoder(w).Encode(s.Stats())
	case strings.HasPrefix(r.URL.Path, "/aspectra/v1/host/"):
		s.host(w, r, ip, strings.TrimPrefix(r.URL.Path, "/aspectra/v1/host/"))
	case backupPath.MatchString(r.URL.Path):
		mm := backupPath.FindStringSubmatch(r.URL.Path)
		s.backup(w, r, ip, mm[1], mm[2])
	case r.Method == http.MethodGet && r.URL.Path == "/aspectra/v1/backup" && BackupAllowed():
		list, err := (&Backup{DC: docker.New(s.Socket), Self: s.Self}).List(r.Context())
		if err != nil {
			writeErr(w, http.StatusBadGateway, err.Error())
			return
		}
		json.NewEncoder(w).Encode(list)
	case r.Method == http.MethodPost && updatePath.MatchString(r.URL.Path):
		cid := updatePath.FindStringSubmatch(r.URL.Path)[1]
		s.updMu.Lock() // one re-creation at a time on this host
		defer s.updMu.Unlock()
		s.Log.Info("update", "ip", ip, "container", cid)
		// not tied to the request: a dropped connection must not abort a half-done swap
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
		defer cancel()
		// ?progress=1: one JSON line per step ({"progress":…}), the result last ({"result":…})
		var report Progress
		enc := json.NewEncoder(w)
		if r.URL.Query().Get("progress") == "1" {
			w.Header().Set("Content-Type", "application/x-ndjson")
			fl, _ := w.(http.Flusher)
			last := -1
			report = func(step string, pct int) {
				if pct == last {
					return
				}
				last = pct
				if enc.Encode(map[string]any{"progress": UpdateStep{Step: step, Pct: pct}}) == nil && fl != nil {
					fl.Flush()
				}
			}
		}
		res := UpdateProgress(ctx, docker.New(s.Socket), cid, s.Self, report)
		s.Log.Info("update done", "container", cid, "updated", res.Updated, "rolledBack", res.RolledBack, "error", res.Error)
		if report != nil {
			enc.Encode(map[string]any{"result": res})
		} else {
			enc.Encode(res)
		}
	case r.Method == http.MethodPost && r.URL.Path == "/aspectra/v1/self-update":
		s.updMu.Lock()
		defer s.updMu.Unlock()
		s.Log.Info("self-update", "ip", ip)
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		res := SelfUpdate(ctx, docker.New(s.Socket), s.Self)
		s.Log.Info("self-update", "started", res.Started, "current", res.Current, "error", res.Error)
		json.NewEncoder(w).Encode(res)
	default:
		writeErr(w, http.StatusNotFound, "unbekannte Agent-Funktion")
	}
}

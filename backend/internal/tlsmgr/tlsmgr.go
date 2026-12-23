// Package tlsmgr gives aspectraOS HTTPS without fiddling with certificates:
//
//   - local:  aspectraOS creates its own small certificate authority and a
//     certificate for its host name, ".local" name and IP addresses. After the
//     CA is installed once on a device, the browser trusts the server.
//   - acme:   a certificate from Let's Encrypt for a public domain that points
//     to this server (HTTP-01 on port 80 or TLS-ALPN on 443), renewed itself.
//   - custom: a certificate and key the administrator uploads.
//
// The certificate is chosen per handshake, so changes apply without restart.
package tlsmgr

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/acme"
	"golang.org/x/crypto/acme/autocert"

	"aspectra.local/aspectrad/internal/store"
)

const mask = "••••"

type Config struct {
	Mode     string `json:"mode"` // off | local | acme | dns | custom
	Domain   string `json:"domain,omitempty"`
	Email    string `json:"email,omitempty"`
	Redirect bool   `json:"redirect"` // send http:// visitors to https://
	// extra names for the local certificate, e.g. "aspectra.fritz.box" as the router calls the server
	Names []string `json:"names,omitempty"`
	// dns: Let's Encrypt over DNS-01 (also wildcard)
	Provider string `json:"provider,omitempty"`
	DNSToken string `json:"dnsToken,omitempty"`
	Wildcard bool   `json:"wildcard,omitempty"`
}

type CertInfo struct {
	Subject  string    `json:"subject"`
	Issuer   string    `json:"issuer"`
	Names    []string  `json:"names"`
	NotAfter time.Time `json:"notAfter"`
}

type Status struct {
	Config
	Cert      *CertInfo `json:"cert,omitempty"`
	HTTPSPort int       `json:"httpsPort"`
	Listening bool      `json:"listening"`
	Error     string    `json:"error,omitempty"`
	Obtaining bool      `json:"obtaining,omitempty"`
}

type Manager struct {
	Store     *store.Store
	Dir       string          // <data>/tls
	HTTPSPort int             // port of the TLS listener (443)
	Hosts     func() []string // names and IPs for the local certificate
	Log       *slog.Logger
	ACMEURL   string                                              // tests; "" = Let's Encrypt production
	WaitTXT   func(ctx context.Context, fqdn, value string) error // tests; nil = public resolvers

	mu        sync.Mutex
	cert      *tls.Certificate
	acme      *autocert.Manager
	lastErr   string
	listening bool
	obtaining bool
}

func (m *Manager) config() Config {
	c := Config{Mode: "off"}
	json.Unmarshal([]byte(m.Store.Setting("tls.config", "{}")), &c)
	if c.Mode == "" {
		c.Mode = "off"
	}
	return c
}

// Init prepares the certificate of the stored mode (at start).
func (m *Manager) Init() {
	os.MkdirAll(m.Dir, 0o700)
	if err := m.apply(m.config()); err != nil {
		m.Log.Warn("tls", "err", err)
	}
	go m.renewLoop()
}

func (m *Manager) SetListening(ok bool) { m.mu.Lock(); m.listening = ok; m.mu.Unlock() }

var (
	domainRe = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$`)
	nameRe   = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)*$`)
	emailRe  = regexp.MustCompile(`^[^@\s]{1,64}@[^@\s]{1,190}$`)
)

// Configure switches the mode. For "custom" the files must have been uploaded.
func (m *Manager) Configure(c Config) (Status, error) {
	c.Domain = strings.ToLower(strings.TrimSpace(c.Domain))
	c.Email = strings.TrimSpace(c.Email)
	switch c.Mode {
	case "off", "local", "custom":
		c.Domain, c.Email, c.Provider, c.DNSToken, c.Wildcard = "", "", "", "", false
		if len(c.Names) > 10 {
			return Status{}, errors.New("Höchstens 10 weitere Namen")
		}
		names := []string{}
		for _, n := range c.Names {
			n = strings.ToLower(strings.TrimSpace(n))
			if n == "" {
				continue
			}
			if !nameRe.MatchString(n) {
				return Status{}, fmt.Errorf("„%s“ ist kein gültiger Name", n)
			}
			if !slices.Contains(names, n) {
				names = append(names, n)
			}
		}
		c.Names = names
	case "acme", "dns":
		if c.Mode == "acme" {
			c.Provider, c.DNSToken, c.Wildcard = "", "", false
		} else {
			if !slices.Contains(Providers, c.Provider) {
				return Status{}, errors.New("Bitte einen DNS-Anbieter wählen")
			}
			if old := m.config(); c.DNSToken == mask && old.Provider == c.Provider {
				c.DNSToken = old.DNSToken
			}
			c.DNSToken = strings.TrimSpace(c.DNSToken)
			if c.DNSToken == "" || len(c.DNSToken) > 512 || strings.ContainsAny(c.DNSToken, " \r\n") {
				return Status{}, errors.New("API-Token des DNS-Anbieters fehlt")
			}
			if c.Provider == "duckdns" && !strings.HasSuffix(c.Domain, ".duckdns.org") {
				return Status{}, errors.New("DuckDNS: die Domain endet auf .duckdns.org")
			}
		}
		if !domainRe.MatchString(c.Domain) || strings.HasSuffix(c.Domain, ".local") {
			return Status{}, errors.New("Bitte eine öffentliche Domain eintragen, z. B. home.example.de")
		}
		if c.Email != "" && !emailRe.MatchString(c.Email) {
			return Status{}, errors.New("ungültige E-Mail-Adresse")
		}
	default:
		return Status{}, errors.New("unbekannte Art")
	}
	if c.Mode == "off" {
		c.Redirect = false
	}
	if err := m.apply(c); err != nil {
		return Status{}, err
	}
	b, _ := json.Marshal(c)
	m.Store.SetSetting("tls.config", string(b))
	return m.Status(), nil
}

func (m *Manager) apply(c Config) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.lastErr = ""
	switch c.Mode {
	case "off":
		m.cert, m.acme = nil, nil
	case "local":
		cert, err := m.localCert(c.Names)
		if err != nil {
			return err
		}
		m.cert, m.acme = cert, nil
	case "custom":
		cert, err := loadPair(filepath.Join(m.Dir, "custom.pem"), filepath.Join(m.Dir, "custom-key.pem"))
		if err != nil {
			return errors.New("Noch kein gültiges eigenes Zertifikat hochgeladen")
		}
		m.cert, m.acme = cert, nil
	case "dns":
		cert, fresh := m.dnsCert(c)
		m.cert, m.acme = cert, nil
		if !fresh {
			m.mu.Unlock()
			m.renewDNS(c)
			m.mu.Lock()
		}
	case "acme":
		am := &autocert.Manager{Prompt: autocert.AcceptTOS, Cache: autocert.DirCache(filepath.Join(m.Dir, "acme")),
			HostPolicy: autocert.HostWhitelist(c.Domain), Email: c.Email}
		if m.ACMEURL != "" {
			am.Client = &acme.Client{DirectoryURL: m.ACMEURL}
		}
		m.cert, m.acme = nil, am
		go m.warmACME(am, c.Domain)
	}
	return nil
}

// warmACME asks for the certificate right away, so the first visitor does not wait.
func (m *Manager) warmACME(am *autocert.Manager, domain string) {
	// a hello with ECDSA support: the same certificate visitors get
	_, err := am.GetCertificate(&tls.ClientHelloInfo{ServerName: domain, SupportedCurves: []tls.CurveID{tls.CurveP256},
		SignatureSchemes: []tls.SignatureScheme{tls.ECDSAWithP256AndSHA256}, CipherSuites: []uint16{tls.TLS_ECDHE_ECDSA_WITH_AES_128_GCM_SHA256}})
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.acme != am {
		return
	}
	if err != nil {
		m.lastErr = "Let's Encrypt: " + err.Error()
		m.Log.Warn("acme", "domain", domain, "err", err)
	} else {
		m.lastErr = ""
		m.Log.Info("acme certificate ready", "domain", domain)
	}
}

// GetCertificate is the TLS listener's certificate source.
func (m *Manager) GetCertificate(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
	m.mu.Lock()
	cert, am := m.cert, m.acme
	m.mu.Unlock()
	if am != nil {
		return am.GetCertificate(hello)
	}
	if cert == nil {
		return nil, errors.New("HTTPS ist ausgeschaltet")
	}
	return cert, nil
}

// TLSConfig for the HTTPS listener (TLS 1.2+, ACME TLS-ALPN included).
func (m *Manager) TLSConfig() *tls.Config {
	return &tls.Config{MinVersion: tls.VersionTLS12, GetCertificate: m.GetCertificate, NextProtos: []string{"h2", "http/1.1", acme.ALPNProto}}
}

// HTTPHandler answers ACME challenges and, when wanted, sends visitors to https.
func (m *Manager) HTTPHandler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		m.mu.Lock()
		am := m.acme
		listening := m.listening
		m.mu.Unlock()
		if am != nil && strings.HasPrefix(r.URL.Path, "/.well-known/acme-challenge/") {
			am.HTTPHandler(nil).ServeHTTP(w, r)
			return
		}
		c := m.config()
		// the CA must stay downloadable over http, else no device could install it
		if r.TLS == nil && c.Redirect && c.Mode != "off" && listening && r.URL.Path != "/api/tls/ca.crt" && !strings.HasPrefix(r.URL.Path, "/api/health") {
			host := r.Host
			if h, _, err := net.SplitHostPort(host); err == nil {
				host = h
			}
			if strings.Contains(host, ":") {
				host = "[" + host + "]"
			}
			if m.HTTPSPort != 443 {
				host = fmt.Sprintf("%s:%d", host, m.HTTPSPort)
			}
			http.Redirect(w, r, "https://"+host+r.URL.RequestURI(), http.StatusPermanentRedirect)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (m *Manager) Status() Status {
	c := m.config()
	m.mu.Lock()
	if c.DNSToken != "" {
		c.DNSToken = mask // the token stays on the server
	}
	st := Status{Config: c, HTTPSPort: m.HTTPSPort, Listening: m.listening, Error: m.lastErr, Obtaining: m.obtaining}
	cert, am := m.cert, m.acme
	m.mu.Unlock()
	if am != nil {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		// from the cache only: Status must not start an order
		if data, err := am.Cache.Get(ctx, c.Domain); err == nil {
			if pc := firstCert(data); pc != nil {
				st.Cert = info(pc)
			}
		}
		cancel()
	} else if cert != nil && cert.Leaf != nil {
		st.Cert = info(cert.Leaf)
	}
	return st
}

func info(c *x509.Certificate) *CertInfo {
	names := append([]string{}, c.DNSNames...)
	for _, ip := range c.IPAddresses {
		names = append(names, ip.String())
	}
	return &CertInfo{Subject: c.Subject.CommonName, Issuer: c.Issuer.CommonName, Names: names, NotAfter: c.NotAfter}
}

func firstCert(data []byte) *x509.Certificate {
	for {
		var b *pem.Block
		b, data = pem.Decode(data)
		if b == nil {
			return nil
		}
		if b.Type == "CERTIFICATE" {
			c, _ := x509.ParseCertificate(b.Bytes)
			return c
		}
	}
}

// ---------- own upload ----------

// SetCustom checks and stores an uploaded certificate (chain) and key.
func (m *Manager) SetCustom(certPEM, keyPEM string) (*CertInfo, error) {
	pair, err := tls.X509KeyPair([]byte(certPEM), []byte(keyPEM))
	if err != nil {
		return nil, errors.New("Zertifikat und Schlüssel passen nicht zusammen oder sind kein PEM")
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		return nil, errors.New("Zertifikat nicht lesbar")
	}
	if time.Now().After(leaf.NotAfter) {
		return nil, errors.New("Das Zertifikat ist abgelaufen")
	}
	os.MkdirAll(m.Dir, 0o700)
	if err := os.WriteFile(filepath.Join(m.Dir, "custom.pem"), []byte(certPEM), 0o600); err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(m.Dir, "custom-key.pem"), []byte(keyPEM), 0o600); err != nil {
		return nil, err
	}
	if m.config().Mode == "custom" {
		m.apply(m.config())
	}
	return info(leaf), nil
}

func loadPair(certFile, keyFile string) (*tls.Certificate, error) {
	c, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		return nil, err
	}
	c.Leaf, _ = x509.ParseCertificate(c.Certificate[0])
	return &c, nil
}

// ---------- local certificate authority ----------

const leafDays = 397 // what browsers accept for one certificate

// CAPEM is the public certificate of aspectraOS' own CA (to install on devices).
func (m *Manager) CAPEM() ([]byte, error) {
	if _, _, err := m.ca(); err != nil {
		return nil, err
	}
	return os.ReadFile(filepath.Join(m.Dir, "ca.pem"))
}

func (m *Manager) ca() (*x509.Certificate, crypto.Signer, error) {
	if err := os.MkdirAll(m.Dir, 0o700); err != nil {
		return nil, nil, err
	}
	certFile, keyFile := filepath.Join(m.Dir, "ca.pem"), filepath.Join(m.Dir, "ca-key.pem")
	if pair, err := loadPair(certFile, keyFile); err == nil && pair.Leaf != nil && time.Until(pair.Leaf.NotAfter) > 30*24*time.Hour {
		return pair.Leaf, pair.PrivateKey.(crypto.Signer), nil
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	host, _ := os.Hostname()
	tpl := &x509.Certificate{
		SerialNumber: serial(), Subject: pkix.Name{CommonName: "aspectraOS " + host + " CA", Organization: []string{"aspectraOS"}},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().AddDate(10, 0, 0),
		IsCA: true, BasicConstraintsValid: true, MaxPathLenZero: true,
		KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		return nil, nil, err
	}
	if err := writePEM(certFile, "CERTIFICATE", der, 0o644); err != nil {
		return nil, nil, err
	}
	kb, _ := x509.MarshalECPrivateKey(key)
	if err := writePEM(keyFile, "EC PRIVATE KEY", kb, 0o600); err != nil {
		return nil, nil, err
	}
	os.Remove(filepath.Join(m.Dir, "local.pem")) // re-issue under the new CA
	c, _ := x509.ParseCertificate(der)
	return c, key, nil
}

// localCert returns the server certificate signed by the own CA, issuing a
// new one when names or addresses changed or it runs out within 30 days.
func (m *Manager) localCert(extra []string) (*tls.Certificate, error) {
	caCert, caKey, err := m.ca()
	if err != nil {
		return nil, err
	}
	hosts := m.Hosts()
	for _, n := range extra {
		if !slices.Contains(hosts, n) {
			hosts = append(hosts, n)
		}
	}
	certFile, keyFile := filepath.Join(m.Dir, "local.pem"), filepath.Join(m.Dir, "local-key.pem")
	if pair, err := loadPair(certFile, keyFile); err == nil && pair.Leaf != nil && time.Until(pair.Leaf.NotAfter) > 30*24*time.Hour &&
		covers(pair.Leaf, hosts) && pair.Leaf.CheckSignatureFrom(caCert) == nil {
		return pair, nil
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	tpl := &x509.Certificate{
		SerialNumber: serial(), Subject: pkix.Name{CommonName: hosts[0], Organization: []string{"aspectraOS"}},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().AddDate(0, 0, leafDays),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	for _, h := range hosts {
		if ip := net.ParseIP(h); ip != nil {
			tpl.IPAddresses = append(tpl.IPAddresses, ip)
		} else {
			tpl.DNSNames = append(tpl.DNSNames, h)
		}
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, caCert, &key.PublicKey, caKey)
	if err != nil {
		return nil, err
	}
	kb, _ := x509.MarshalECPrivateKey(key)
	if err := writePEM(keyFile, "EC PRIVATE KEY", kb, 0o600); err != nil {
		return nil, err
	}
	// chain: server certificate, then the CA
	chain := append(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caCert.Raw})...)
	if err := os.WriteFile(certFile, chain, 0o644); err != nil {
		return nil, err
	}
	m.Log.Info("local tls certificate issued", "names", strings.Join(hosts, ","))
	return loadPair(certFile, keyFile)
}

func covers(c *x509.Certificate, hosts []string) bool {
	for _, h := range hosts {
		if ip := net.ParseIP(h); ip != nil {
			if !slices.ContainsFunc(c.IPAddresses, func(x net.IP) bool { return x.Equal(ip) }) {
				return false
			}
		} else if !slices.Contains(c.DNSNames, h) {
			return false
		}
	}
	return true
}

func serial() *big.Int {
	n, _ := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 126))
	return n
}

func writePEM(path, typ string, der []byte, mode os.FileMode) error {
	return os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: typ, Bytes: der}), mode)
}

// renewLoop re-checks the local certificate daily (new IP, expiry).
func (m *Manager) renewLoop() {
	t := time.NewTicker(12 * time.Hour)
	defer t.Stop()
	for range t.C {
		if c := m.config(); c.Mode == "dns" {
			if _, fresh := m.dnsCert(c); !fresh {
				m.renewDNS(c)
			}
		} else if c.Mode == "local" {
			if err := m.apply(c); err != nil {
				m.Log.Warn("tls renew", "err", err)
			}
		}
	}
}

// Addresses: the names and IPs the local certificate covers (for the
// "how do I reach it" page), without localhost.
func (m *Manager) Addresses() []string {
	out := []string{}
	for _, h := range append(m.Hosts(), m.config().Names...) {
		if h != "localhost" && h != "127.0.0.1" && !slices.Contains(out, h) {
			out = append(out, h)
		}
	}
	return out
}

// DefaultHosts: host name, its .local name, localhost and every non-loopback address.
func DefaultHosts() []string {
	h, _ := os.Hostname()
	h = strings.ToLower(h)
	out := []string{}
	if h != "" {
		out = append(out, h, h+".local")
	}
	out = append(out, "localhost", "127.0.0.1")
	ifs, _ := net.Interfaces()
	ips := []string{}
	for _, ifc := range ifs {
		n := ifc.Name
		if ifc.Flags&net.FlagUp == 0 || strings.HasPrefix(n, "docker") || strings.HasPrefix(n, "br-") || strings.HasPrefix(n, "veth") {
			continue
		}
		addrs, _ := ifc.Addrs()
		for _, a := range addrs {
			if ipn, ok := a.(*net.IPNet); ok && !ipn.IP.IsLoopback() && !ipn.IP.IsLinkLocalUnicast() {
				ips = append(ips, ipn.IP.String())
			}
		}
	}
	slices.Sort(ips)
	return append(out, ips...)
}

// AppCert is the certificate apps with their own HTTPS use: the one of the web
// interface, or the local one when that has none.
func (m *Manager) AppCert() (cert, key []byte, err error) {
	c := m.config()
	m.mu.Lock()
	defer m.mu.Unlock()
	pair := m.cert
	if pair == nil {
		names := c.Names
		if c.Domain != "" {
			names = append([]string{c.Domain}, names...)
		}
		if pair, err = m.localCert(names); err != nil {
			return nil, nil, err
		}
	}
	for _, der := range pair.Certificate {
		cert = append(cert, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})...)
	}
	kb, err := x509.MarshalPKCS8PrivateKey(pair.PrivateKey)
	if err != nil {
		return nil, nil, err
	}
	return cert, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: kb}), nil
}

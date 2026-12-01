package tlsmgr

// Let's Encrypt over DNS-01: works without opening ports and gives wildcard
// certificates (*.home.example.de). The TXT record is set through the DNS
// provider's API with a token that stays on the server.

import (
	"bytes"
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
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"golang.org/x/crypto/acme"
)

// API addresses (tests point them at fakes).
var (
	cloudflareAPI = "https://api.cloudflare.com/client/v4"
	hetznerAPI    = "https://dns.hetzner.com/api/v1"
	desecAPI      = "https://desec.io/api/v1"
	duckdnsAPI    = "https://www.duckdns.org"
)

var dnsClient = &http.Client{Timeout: 30 * time.Second}

// dnsProvider sets and removes the _acme-challenge TXT record.
type dnsProvider interface {
	Present(ctx context.Context, fqdn, value string) error
	CleanUp(ctx context.Context, fqdn, value string) error
}

var Providers = []string{"cloudflare", "hetzner", "desec", "duckdns"}

func newProvider(name, token string) (dnsProvider, error) {
	switch name {
	case "cloudflare":
		return &cloudflare{token: token}, nil
	case "hetzner":
		return &hetzner{token: token}, nil
	case "desec":
		return &desec{token: token}, nil
	case "duckdns":
		return &duckdns{token: token}, nil
	}
	return nil, errors.New("unbekannter DNS-Anbieter")
}

func dnsCall(ctx context.Context, method, u string, hdr map[string]string, body any, out any) error {
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := dnsClient.Do(req)
	if err != nil {
		return errors.New("DNS-Anbieter nicht erreichbar")
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode == 401 || resp.StatusCode == 403 {
		return errors.New("DNS-Anbieter: Token abgelehnt oder ohne Rechte für diese Zone")
	}
	if resp.StatusCode >= 300 {
		return fmt.Errorf("DNS-Anbieter: Fehler %d", resp.StatusCode)
	}
	if out != nil {
		if err := json.Unmarshal(b, out); err != nil {
			return errors.New("DNS-Anbieter: unerwartete Antwort")
		}
	}
	return nil
}

// candidates: a.b.example.de → a.b.example.de, b.example.de, example.de
func candidates(name string) []string {
	parts := strings.Split(strings.TrimSuffix(name, "."), ".")
	var out []string
	for i := 0; i < len(parts)-1; i++ {
		out = append(out, strings.Join(parts[i:], "."))
	}
	return out
}

// ---- Cloudflare ----

type cloudflare struct {
	token string
	ids   map[string]string // fqdn+value -> record id
}

func (c *cloudflare) hdr() map[string]string {
	return map[string]string{"Authorization": "Bearer " + c.token}
}

func (c *cloudflare) zone(ctx context.Context, fqdn string) (string, error) {
	for _, z := range candidates(fqdn) {
		var out struct {
			Result []struct{ ID string } `json:"result"`
		}
		if err := dnsCall(ctx, "GET", cloudflareAPI+"/zones?name="+url.QueryEscape(z), c.hdr(), nil, &out); err != nil {
			return "", err
		}
		if len(out.Result) > 0 {
			return out.Result[0].ID, nil
		}
	}
	return "", errors.New("Cloudflare: keine passende Zone für diesen Token")
}

func (c *cloudflare) Present(ctx context.Context, fqdn, value string) error {
	z, err := c.zone(ctx, fqdn)
	if err != nil {
		return err
	}
	var out struct {
		Result struct{ ID string } `json:"result"`
	}
	if err := dnsCall(ctx, "POST", cloudflareAPI+"/zones/"+z+"/dns_records", c.hdr(), map[string]any{"type": "TXT", "name": fqdn, "content": value, "ttl": 60}, &out); err != nil {
		return err
	}
	if c.ids == nil {
		c.ids = map[string]string{}
	}
	c.ids[fqdn+value] = z + "/dns_records/" + out.Result.ID
	return nil
}

func (c *cloudflare) CleanUp(ctx context.Context, fqdn, value string) error {
	if id, ok := c.ids[fqdn+value]; ok {
		return dnsCall(ctx, "DELETE", cloudflareAPI+"/zones/"+id, c.hdr(), nil, nil)
	}
	return nil
}

// ---- Hetzner DNS ----

type hetzner struct {
	token string
	ids   map[string]string
}

func (h *hetzner) hdr() map[string]string { return map[string]string{"Auth-API-Token": h.token} }

func (h *hetzner) Present(ctx context.Context, fqdn, value string) error {
	for _, z := range candidates(fqdn) {
		var out struct {
			Zones []struct{ ID, Name string } `json:"zones"`
		}
		if err := dnsCall(ctx, "GET", hetznerAPI+"/zones?name="+url.QueryEscape(z), h.hdr(), nil, &out); err != nil {
			if strings.Contains(err.Error(), "404") {
				continue
			}
			return err
		}
		if len(out.Zones) == 0 {
			continue
		}
		rel := strings.TrimSuffix(strings.TrimSuffix(fqdn, "."+z), ".")
		var rec struct {
			Record struct{ ID string } `json:"record"`
		}
		if err := dnsCall(ctx, "POST", hetznerAPI+"/records", h.hdr(), map[string]any{"zone_id": out.Zones[0].ID, "type": "TXT", "name": rel, "value": value, "ttl": 60}, &rec); err != nil {
			return err
		}
		if h.ids == nil {
			h.ids = map[string]string{}
		}
		h.ids[fqdn+value] = rec.Record.ID
		return nil
	}
	return errors.New("Hetzner: keine passende Zone für diesen Token")
}

func (h *hetzner) CleanUp(ctx context.Context, fqdn, value string) error {
	if id, ok := h.ids[fqdn+value]; ok {
		return dnsCall(ctx, "DELETE", hetznerAPI+"/records/"+id, h.hdr(), nil, nil)
	}
	return nil
}

// ---- deSEC ----

type desec struct{ token string }

func (d *desec) hdr() map[string]string {
	return map[string]string{"Authorization": "Token " + d.token}
}

func (d *desec) split(ctx context.Context, fqdn string) (string, string, error) {
	var out []struct{ Name string }
	if err := dnsCall(ctx, "GET", desecAPI+"/domains/?owns_qname="+url.QueryEscape(fqdn), d.hdr(), nil, &out); err != nil {
		return "", "", err
	}
	if len(out) == 0 {
		return "", "", errors.New("deSEC: keine passende Domain für diesen Token")
	}
	return out[0].Name, strings.TrimSuffix(strings.TrimSuffix(fqdn, out[0].Name), "."), nil
}

func (d *desec) set(ctx context.Context, fqdn string, records []string) error {
	dom, sub, err := d.split(ctx, fqdn)
	if err != nil {
		return err
	}
	return dnsCall(ctx, "PUT", desecAPI+"/domains/"+dom+"/rrsets/", d.hdr(), []map[string]any{{"subname": sub, "type": "TXT", "ttl": 3600, "records": records}}, nil)
}

func (d *desec) Present(ctx context.Context, fqdn, value string) error {
	return d.set(ctx, fqdn, []string{`"` + value + `"`})
}

func (d *desec) CleanUp(ctx context.Context, fqdn, _ string) error {
	return d.set(ctx, fqdn, []string{})
}

// ---- DuckDNS (one TXT value per domain, so challenges run one after another) ----

type duckdns struct{ token string }

func (d *duckdns) call(ctx context.Context, fqdn, value string, clear bool) error {
	name := strings.TrimSuffix(strings.TrimPrefix(fqdn, "_acme-challenge."), ".duckdns.org")
	parts := strings.Split(name, ".")
	q := url.Values{"domains": {parts[len(parts)-1]}, "token": {d.token}, "txt": {value}}
	if clear {
		q.Set("clear", "true")
	}
	req, _ := http.NewRequestWithContext(ctx, "GET", duckdnsAPI+"/update?"+q.Encode(), nil)
	resp, err := dnsClient.Do(req)
	if err != nil {
		return errors.New("DuckDNS nicht erreichbar")
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
	if !strings.HasPrefix(string(b), "OK") {
		return errors.New("DuckDNS: Token oder Domain abgelehnt")
	}
	return nil
}

func (d *duckdns) Present(ctx context.Context, fqdn, value string) error {
	return d.call(ctx, fqdn, value, false)
}
func (d *duckdns) CleanUp(ctx context.Context, fqdn, value string) error {
	return d.call(ctx, fqdn, value, true)
}

// ---- propagation and ACME ----

// waitTXT polls public resolvers until the TXT value is visible (max. 6 min).
func waitTXT(ctx context.Context, fqdn, value string) error {
	resolvers := []string{"1.1.1.1:53", "8.8.8.8:53"}
	deadline := time.Now().Add(6 * time.Minute)
	for time.Now().Before(deadline) {
		seen := 0
		for _, srv := range resolvers {
			r := &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, "udp", srv)
			}}
			if txt, err := r.LookupTXT(ctx, fqdn); err == nil && slices.Contains(txt, value) {
				seen++
			}
		}
		if seen == len(resolvers) {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(10 * time.Second):
		}
	}
	return errors.New("Der TXT-Eintrag ist nach 6 Minuten noch nicht im DNS sichtbar")
}

func dnsNames(c Config) []string {
	names := []string{c.Domain}
	if c.Wildcard {
		names = append(names, "*."+c.Domain)
	}
	return names
}

func (m *Manager) accountKey() (crypto.Signer, error) {
	p := filepath.Join(m.Dir, "dns-account.pem")
	if b, err := os.ReadFile(p); err == nil {
		if blk, _ := pem.Decode(b); blk != nil {
			if k, err := x509.ParseECPrivateKey(blk.Bytes); err == nil {
				return k, nil
			}
		}
	}
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	der, _ := x509.MarshalECPrivateKey(k)
	return k, writePEM(p, "EC PRIVATE KEY", der, 0o600)
}

// obtainDNS gets a certificate for the domain (and wildcard) via DNS-01.
func (m *Manager) obtainDNS(ctx context.Context, c Config) (*tls.Certificate, error) {
	prov, err := newProvider(c.Provider, c.DNSToken)
	if err != nil {
		return nil, err
	}
	key, err := m.accountKey()
	if err != nil {
		return nil, err
	}
	cl := &acme.Client{Key: key, DirectoryURL: m.ACMEURL}
	if cl.DirectoryURL == "" {
		cl.DirectoryURL = acme.LetsEncryptURL
	}
	acct := &acme.Account{}
	if c.Email != "" {
		acct.Contact = []string{"mailto:" + c.Email}
	}
	if _, err := cl.Register(ctx, acct, acme.AcceptTOS); err != nil && !errors.Is(err, acme.ErrAccountAlreadyExists) {
		return nil, fmt.Errorf("Let's Encrypt-Konto: %w", err)
	}
	names := dnsNames(c)
	order, err := cl.AuthorizeOrder(ctx, acme.DomainIDs(names...))
	if err != nil {
		return nil, fmt.Errorf("Let's Encrypt: %w", err)
	}
	wait := m.WaitTXT
	if wait == nil {
		wait = waitTXT
	}
	for _, u := range order.AuthzURLs {
		z, err := cl.GetAuthorization(ctx, u)
		if err != nil {
			return nil, err
		}
		if z.Status == acme.StatusValid {
			continue
		}
		var ch *acme.Challenge
		for _, x := range z.Challenges {
			if x.Type == "dns-01" {
				ch = x
			}
		}
		if ch == nil {
			return nil, errors.New("Let's Encrypt bietet keine DNS-Prüfung an")
		}
		value, err := cl.DNS01ChallengeRecord(ch.Token)
		if err != nil {
			return nil, err
		}
		fqdn := "_acme-challenge." + z.Identifier.Value
		m.Log.Info("acme dns-01", "name", fqdn)
		if err := prov.Present(ctx, fqdn, value); err != nil {
			return nil, err
		}
		err = func() error {
			defer prov.CleanUp(context.Background(), fqdn, value)
			if err := wait(ctx, fqdn, value); err != nil {
				return err
			}
			if _, err := cl.Accept(ctx, ch); err != nil {
				return err
			}
			_, err := cl.WaitAuthorization(ctx, z.URI)
			return err
		}()
		if err != nil {
			return nil, fmt.Errorf("Prüfung von %s: %w", z.Identifier.Value, err)
		}
	}
	if _, err := cl.WaitOrder(ctx, order.URI); err != nil {
		return nil, fmt.Errorf("Let's Encrypt: %w", err)
	}
	certKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	csr, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{Subject: pkix.Name{CommonName: c.Domain}, DNSNames: names}, certKey)
	if err != nil {
		return nil, err
	}
	ders, _, err := cl.CreateOrderCert(ctx, order.FinalizeURL, csr, true)
	if err != nil {
		return nil, fmt.Errorf("Let's Encrypt: %w", err)
	}
	var certPEM bytes.Buffer
	for _, d := range ders {
		pem.Encode(&certPEM, &pem.Block{Type: "CERTIFICATE", Bytes: d})
	}
	kder, _ := x509.MarshalECPrivateKey(certKey)
	if err := os.WriteFile(filepath.Join(m.Dir, "dns.pem"), certPEM.Bytes(), 0o644); err != nil {
		return nil, err
	}
	if err := writePEM(filepath.Join(m.Dir, "dns-key.pem"), "EC PRIVATE KEY", kder, 0o600); err != nil {
		return nil, err
	}
	return loadPair(filepath.Join(m.Dir, "dns.pem"), filepath.Join(m.Dir, "dns-key.pem"))
}

// dnsCertOK: the stored certificate covers the names and is valid for 30 more days.
func (m *Manager) dnsCert(c Config) (*tls.Certificate, bool) {
	cert, err := loadPair(filepath.Join(m.Dir, "dns.pem"), filepath.Join(m.Dir, "dns-key.pem"))
	if err != nil || cert.Leaf == nil {
		return nil, false
	}
	for _, n := range dnsNames(c) {
		if cert.Leaf.VerifyHostname(strings.Replace(n, "*", "x", 1)) != nil {
			return cert, false
		}
	}
	return cert, time.Until(cert.Leaf.NotAfter) > 30*24*time.Hour
}

// renewDNS fetches a new certificate in the background when needed.
func (m *Manager) renewDNS(c Config) {
	m.mu.Lock()
	if m.obtaining {
		m.mu.Unlock()
		return
	}
	m.obtaining = true
	m.mu.Unlock()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
		defer cancel()
		cert, err := m.obtainDNS(ctx, c)
		m.mu.Lock()
		defer m.mu.Unlock()
		m.obtaining = false
		if m.config().Mode != "dns" {
			return
		}
		if err != nil {
			m.lastErr = "Let's Encrypt (DNS): " + err.Error()
			m.Log.Warn("acme dns-01", "err", err)
			return
		}
		m.cert, m.lastErr = cert, ""
		m.Log.Info("acme dns-01 certificate ready", "names", dnsNames(c))
	}()
}

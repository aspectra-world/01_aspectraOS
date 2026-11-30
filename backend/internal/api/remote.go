package api

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strings"

	"rsc.io/qr"

	"aspectra.local/aspectrad/internal/auth"
)

// Remote access through the user's own VPN (WireGuard on the router): the
// server shows where it can be reached and can refuse everything that does
// not come from the home network or the VPN.

type remoteCfg struct {
	LocalOnly bool     `json:"localOnly"` // only private networks (home, VPN) may connect
	ExtraNets []string `json:"extraNets"` // further allowed networks (CIDR)
}

// home networks, VPNs (WireGuard, Tailscale/CGNAT), loopback, link-local
var privateNets = mustNets("10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "100.64.0.0/10", "127.0.0.0/8", "169.254.0.0/16", "::1/128", "fc00::/7", "fe80::/10")

func mustNets(cidrs ...string) []*net.IPNet {
	out := []*net.IPNet{}
	for _, c := range cidrs {
		_, n, err := net.ParseCIDR(c)
		if err != nil {
			panic(err)
		}
		out = append(out, n)
	}
	return out
}

var cgnat = mustNets("100.64.0.0/10")[0]

func (s *Server) remoteConfig() remoteCfg {
	if c := s.remote.Load(); c != nil {
		return *c
	}
	c := remoteCfg{ExtraNets: []string{}}
	json.Unmarshal([]byte(s.Store.Setting("remote.access", "{}")), &c)
	if c.ExtraNets == nil {
		c.ExtraNets = []string{}
	}
	s.remote.Store(&c)
	return c
}

func clientIP(r *http.Request) net.IP {
	host, _, err := net.SplitHostPort(r.RemoteAddr) // never X-Forwarded-For: it can be faked
	if err != nil {
		host = r.RemoteAddr
	}
	return net.ParseIP(host)
}

func (c remoteCfg) allows(ip net.IP) bool {
	if ip == nil {
		return false
	}
	for _, n := range privateNets {
		if n.Contains(ip) {
			return true
		}
	}
	for _, cidr := range c.ExtraNets {
		if _, n, err := net.ParseCIDR(cidr); err == nil && n.Contains(ip) {
			return true
		}
	}
	return false
}

// localOnly refuses visitors from the internet when "only home network and VPN" is on.
func (s *Server) localOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if c := s.remoteConfig(); c.LocalOnly && !c.allows(clientIP(r)) && !strings.HasPrefix(r.URL.Path, "/.well-known/acme-challenge/") {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusForbidden)
			fmt.Fprint(w, `<!doctype html><meta charset="utf-8"><title>aspectraOS</title><body style="font-family:system-ui;background:#07080c;color:#eee;display:grid;place-items:center;height:100vh;margin:0"><div style="max-width:28rem;text-align:center"><h1 style="font-weight:600">Nur im Heimnetz</h1><p style="color:#9097a8">Dieser aspectraOS-Server ist nur aus dem Heimnetz oder über das VPN erreichbar. Verbinde dich mit deinem WireGuard-VPN und versuche es erneut.</p></div>`)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// where a client comes from, in words
func origin(ip net.IP) string {
	switch {
	case ip == nil:
		return "unbekannt"
	case ip.IsLoopback():
		return "dieser Server"
	case cgnat.Contains(ip):
		return "VPN (CGNAT/Tailscale)"
	case ip.IsPrivate() || ip.IsLinkLocalUnicast():
		return "Heimnetz oder VPN"
	}
	return "Internet"
}

type address struct {
	Host  string `json:"host"`
	HTTP  string `json:"http"`
	HTTPS string `json:"https,omitempty"`
}

func (s *Server) remoteStatus(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	c := s.remoteConfig()
	ip := clientIP(r)
	addrs := []address{}
	httpsOn := false
	if s.TLS != nil {
		st := s.TLS.Status()
		httpsOn = st.Mode != "off" && st.Cert != nil && st.Listening
		for _, h := range s.TLS.Addresses() {
			hostport := h
			if strings.Contains(h, ":") {
				hostport = "[" + h + "]"
			}
			a := address{Host: h, HTTP: "http://" + hostport + portSuffix(s.HTTPPort, 80) + "/"}
			if httpsOn {
				a.HTTPS = "https://" + hostport + portSuffix(st.HTTPSPort, 443) + "/"
			}
			addrs = append(addrs, a)
		}
	}
	return ok(w, map[string]any{"localOnly": c.LocalOnly, "extraNets": c.ExtraNets, "clientIP": ip.String(), "origin": origin(ip),
		"clientAllowed": c.allows(ip), "addresses": addrs, "https": httpsOn})
}

func portSuffix(p, def int) string {
	if p == 0 || p == def {
		return ""
	}
	return fmt.Sprintf(":%d", p)
}

func (s *Server) putRemote(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	var in remoteCfg
	if err := decode(r, &in); err != nil {
		return err
	}
	if len(in.ExtraNets) > 10 {
		return bad("Höchstens 10 weitere Netze")
	}
	nets := []string{}
	for _, c := range in.ExtraNets {
		c = strings.TrimSpace(c)
		if c == "" {
			continue
		}
		_, n, err := net.ParseCIDR(c)
		if err != nil {
			return bad(fmt.Sprintf("„%s“ ist kein Netz in CIDR-Schreibweise, z. B. 10.8.0.0/24", c))
		}
		if ones, bits := n.Mask.Size(); ones < 8 && bits == 32 || ones < 16 && bits == 128 {
			return bad(fmt.Sprintf("„%s“ ist zu groß – das wäre fast das ganze Internet", c))
		}
		nets = append(nets, n.String())
	}
	in.ExtraNets = nets
	// never lock out the administrator who is switching it on
	if in.LocalOnly && !in.allows(clientIP(r)) {
		return conflict(fmt.Sprintf("Du bist gerade über %s (%s) verbunden und würdest dich aussperren. Verbinde dich über Heimnetz oder VPN oder trage dein Netz zusätzlich ein.", origin(clientIP(r)), clientIP(r)))
	}
	b, _ := json.Marshal(in)
	if err := s.Store.SetSetting("remote.access", string(b)); err != nil {
		return err
	}
	s.remote.Store(&in)
	s.Audit.Record(user(sess), "remote.access", "", nil, string(b))
	return s.remoteStatus(w, r, sess)
}

// remoteQR draws a QR code for one of the addresses (to open on a phone).
func (s *Server) remoteQR(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	u := r.URL.Query().Get("u")
	if len(u) > 200 || !(strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://")) {
		return bad("ungültige Adresse")
	}
	code, err := qr.Encode(u, qr.M)
	if err != nil {
		return bad("QR-Code nicht möglich")
	}
	code.Scale = 8
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-store")
	w.Write(code.PNG())
	return nil
}

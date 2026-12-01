package tlsmgr

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"aspectra.local/aspectrad/internal/store"
)

type rec struct {
	mu   sync.Mutex
	hits []string
}

func (r *rec) add(s string) { r.mu.Lock(); r.hits = append(r.hits, s); r.mu.Unlock() }
func (r *rec) all() string  { r.mu.Lock(); defer r.mu.Unlock(); return strings.Join(r.hits, "|") }

func TestProviders(t *testing.T) {
	r := &rec{}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		b, _ := io.ReadAll(q.Body)
		auth := q.Header.Get("Authorization") + q.Header.Get("Auth-API-Token")
		r.add(q.Method + " " + q.URL.Path + "?" + q.URL.RawQuery + " " + auth + " " + string(b))
		switch {
		case strings.HasPrefix(q.URL.Path, "/cf/zones") && q.Method == "GET":
			if q.URL.Query().Get("name") == "example.de" {
				w.Write([]byte(`{"result":[{"id":"z1"}]}`))
			} else {
				w.Write([]byte(`{"result":[]}`))
			}
		case q.URL.Path == "/cf/zones/z1/dns_records":
			w.Write([]byte(`{"result":{"id":"r9"}}`))
		case q.URL.Path == "/hz/zones":
			if q.URL.Query().Get("name") == "example.de" {
				w.Write([]byte(`{"zones":[{"id":"hz1","name":"example.de"}]}`))
			} else {
				w.WriteHeader(404)
			}
		case q.URL.Path == "/hz/records" && q.Method == "POST":
			w.Write([]byte(`{"record":{"id":"hr1"}}`))
		case q.URL.Path == "/desec/domains/" && q.Method == "GET":
			w.Write([]byte(`[{"name":"example.de"}]`))
		case strings.HasPrefix(q.URL.Path, "/duck/update"):
			w.Write([]byte("OK"))
		default:
			w.Write([]byte(`{}`))
		}
	}))
	defer ts.Close()
	cloudflareAPI, hetznerAPI, desecAPI, duckdnsAPI = ts.URL+"/cf", ts.URL+"/hz", ts.URL+"/desec", ts.URL+"/duck"
	ctx := context.Background()
	fq := "_acme-challenge.home.example.de"
	for _, name := range []string{"cloudflare", "hetzner", "desec"} {
		p, _ := newProvider(name, "tok-"+name)
		if err := p.Present(ctx, fq, "VAL"); err != nil {
			t.Fatalf("%s present: %v", name, err)
		}
		if err := p.CleanUp(ctx, fq, "VAL"); err != nil {
			t.Fatalf("%s cleanup: %v", name, err)
		}
	}
	d, _ := newProvider("duckdns", "tok-duck")
	if err := d.Present(ctx, "_acme-challenge.meinhaus.duckdns.org", "VAL"); err != nil {
		t.Fatal(err)
	}
	all := r.all()
	for _, want := range []string{
		`POST /cf/zones/z1/dns_records? Bearer tok-cloudflare {"content":"VAL","name":"_acme-challenge.home.example.de","ttl":60,"type":"TXT"}`,
		`DELETE /cf/zones/z1/dns_records/r9?`,
		`POST /hz/records? tok-hetzner {"name":"_acme-challenge.home","ttl":60,"type":"TXT","value":"VAL","zone_id":"hz1"}`,
		`DELETE /hz/records/hr1?`,
		`PUT /desec/domains/example.de/rrsets/? Token tok-desec [{"records":["\"VAL\""],"subname":"_acme-challenge.home","ttl":3600,"type":"TXT"}]`,
		`[{"records":[],"subname":"_acme-challenge.home","ttl":3600,"type":"TXT"}]`,
		`GET /duck/update?domains=meinhaus&token=tok-duck&txt=VAL`,
	} {
		if !strings.Contains(all, want) {
			t.Errorf("missing %s\nin %s", want, strings.ReplaceAll(all, "|", "\n"))
		}
	}
}

func TestConfigureDNSMasksToken(t *testing.T) {
	st, _ := store.Open(filepath.Join(t.TempDir(), "db"))
	defer st.DB.Close()
	m := &Manager{Store: st, Dir: t.TempDir(), Log: slog.New(slog.NewTextHandler(io.Discard, nil)), ACMEURL: "http://127.0.0.1:1/directory", Hosts: func() []string { return []string{"localhost"} }}
	for name, c := range map[string]Config{
		"provider": {Mode: "dns", Domain: "home.example.de", Provider: "godaddy", DNSToken: "x"},
		"token":    {Mode: "dns", Domain: "home.example.de", Provider: "cloudflare"},
		"duck":     {Mode: "dns", Domain: "home.example.de", Provider: "duckdns", DNSToken: "x"},
		"domain":   {Mode: "dns", Domain: "server.local", Provider: "cloudflare", DNSToken: "x"},
	} {
		if _, err := m.Configure(c); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	st1, err := m.Configure(Config{Mode: "dns", Domain: "home.example.de", Provider: "cloudflare", DNSToken: "secret-token", Wildcard: true})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(st1)
	if strings.Contains(string(b), "secret-token") || st1.Config.DNSToken != mask {
		t.Errorf("token visible: %s", b)
	}
	// saving the masked form keeps the token
	if _, err := m.Configure(st1.Config); err != nil || m.config().DNSToken != "secret-token" {
		t.Errorf("token lost: %v", err)
	}
	if got := strings.Join(dnsNames(m.config()), ","); got != "home.example.de,*.home.example.de" {
		t.Error(got)
	}
	// switching to local forgets the token
	m.Configure(Config{Mode: "local"})
	if m.config().DNSToken != "" {
		t.Error("token kept")
	}
}

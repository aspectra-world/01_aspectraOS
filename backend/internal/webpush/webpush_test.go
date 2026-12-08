package webpush

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"aspectra.local/aspectrad/internal/store"
)

type device struct {
	key  *ecdh.PrivateKey
	auth []byte
}

func newDevice(t *testing.T) device {
	k, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	a := make([]byte, 16)
	rand.Read(a)
	return device{k, a}
}

func TestEncryptRoundTrip(t *testing.T) {
	d := newDevice(t)
	msg := []byte(`{"title":"Jemand klingelt","body":"Haustür"}`)
	body, err := Encrypt(b64.EncodeToString(d.key.PublicKey().Bytes()), b64.EncodeToString(d.auth), msg)
	if err != nil {
		t.Fatal(err)
	}
	got, err := decrypt(d.key, d.auth, body)
	if err != nil || string(got) != string(msg) {
		t.Fatalf("%v %q", err, got)
	}
	// another device cannot read it
	if _, err := decrypt(newDevice(t).key, d.auth, body); err == nil {
		t.Fatal("decrypted with a wrong key")
	}
}

func TestSendToDevices(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	got := map[string][]byte{}
	var pubKey string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		tok, k, _ := strings.Cut(strings.TrimPrefix(auth, "vapid t="), ", k=")
		pk, _ := b64.DecodeString(k)
		if r.Header.Get("Content-Encoding") != "aes128gcm" || k != pubKey || !verifyJWT(tok, pk) {
			w.WriteHeader(403)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/gone") {
			w.WriteHeader(410)
			return
		}
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		got[r.URL.Path] = b
		mu.Unlock()
		w.WriteHeader(201)
	}))
	defer srv.Close()
	s := &Service{St: st, HTTP: srv.Client(), AllowHost: func(h string) bool { return h == "127.0.0.1" }}
	pubKey, _ = s.PublicKey()
	again, _ := (&Service{St: st}).PublicKey()
	if again != pubKey {
		t.Fatal("VAPID key not kept")
	}
	admin, member, gone := newDevice(t), newDevice(t), newDevice(t)
	sub := func(d device, path string, user int64, scope string) DeviceView {
		v, err := s.Subscribe(Subscription{Endpoint: srv.URL + path, P256dh: b64.EncodeToString(d.key.PublicKey().Bytes()), Auth: b64.EncodeToString(d.auth), User: user, Name: path, Scope: scope})
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	sub(admin, "/admin", 1, "all")
	sub(member, "/member", 2, "all")
	sub(gone, "/gone", 1, "all")
	if _, err := s.Subscribe(Subscription{Endpoint: "https://evil.example/x", P256dh: b64.EncodeToString(admin.key.PublicKey().Bytes()), Auth: b64.EncodeToString(admin.auth)}); err == nil {
		t.Fatal("unknown push host accepted")
	}
	isAdmin := func(u int64) bool { return u == 1 }
	n, err := s.Send(context.Background(), Message{Title: "Container abgestürzt", Kind: "container.died", Level: "error"}, isAdmin)
	if n != 1 || err != nil {
		t.Fatalf("system event: %d %v", n, err)
	}
	if len(s.Devices(0)) != 2 {
		t.Fatal("gone device not removed")
	}
	n, _ = s.Send(context.Background(), Message{Title: "Jemand klingelt", Kind: "home.doorbell"}, isAdmin)
	if n != 2 {
		t.Fatalf("household event reached %d devices", n)
	}
	pt, err := decrypt(member.key, member.auth, got["/member"])
	var m Message
	json.Unmarshal(pt, &m)
	if err != nil || m.Title != "Jemand klingelt" {
		t.Fatalf("%v %q", err, pt)
	}
	if len(s.Devices(2)) != 1 || s.Remove(s.Devices(1)[0].ID, 2) == nil {
		t.Fatal("a user may only see and remove own devices")
	}
}

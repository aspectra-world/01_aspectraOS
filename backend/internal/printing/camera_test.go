package printing

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/binary"
	"errors"
	"io"
	"log/slog"
	"math/big"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

func rsaCert(t *testing.T) tls.Certificate {
	k, _ := rsa.GenerateKey(rand.Reader, 2048)
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "printer"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &k.PublicKey, k)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: k}
}

// fakeCamera: a port-6000 server like an embedded TLS stack that only speaks
// TLS 1.2 with RSA key exchange. mode: "frames", "silent", "reject".
func fakeCamera(t *testing.T, mode, code string) string {
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{rsaCert(t)}, MaxVersion: tls.VersionTLS12,
		CipherSuites: []uint16{tls.TLS_RSA_WITH_AES_128_GCM_SHA256}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				login := make([]byte, 80)
				if _, err := io.ReadFull(c, login); err != nil {
					return
				}
				if mode == "reject" || strings.TrimRight(string(login[48:80]), "\x00") != code {
					return
				}
				if mode == "silent" {
					time.Sleep(2 * time.Second)
					return
				}
				jpeg := append([]byte{0xff, 0xd8}, make([]byte, 2000)...)
				jpeg = append(jpeg, 0xff, 0xd9)
				for i := 0; i < 20; i++ {
					head := make([]byte, 16)
					binary.LittleEndian.PutUint32(head, uint32(len(jpeg)))
					if _, err := c.Write(append(head, jpeg...)); err != nil {
						return
					}
					time.Sleep(50 * time.Millisecond)
				}
			}(c)
		}
	}()
	return ln.Addr().String()
}

func cams(t *testing.T, addr string) (*Cameras, Access) {
	host, port, _ := net.SplitHostPort(addr)
	p := 0
	for _, ch := range port {
		p = p*10 + int(ch-'0')
	}
	a := Access{Host: host, CameraPort: p, AccessCode: "12345678"}
	c := newCameras(func(int64) *Access { return &a }, slog.New(slog.NewTextHandler(io.Discard, nil)))
	t.Cleanup(c.Stop)
	return c, a
}

func TestCameraRSAOnlyPrinter(t *testing.T) {
	c, _ := cams(t, fakeCamera(t, "frames", "12345678"))
	if j := c.Snapshot(1, 5*time.Second); len(j) < 1000 {
		t.Fatalf("no picture from an RSA-only camera: %d bytes", len(j))
	}
	if at, problem := c.State(1); at.IsZero() || problem != "" {
		t.Errorf("state %v %q", at, problem)
	}
}

func TestCameraProblemsAreNamed(t *testing.T) {
	old := cameraReadTimeout
	cameraReadTimeout = time.Second
	t.Cleanup(func() { cameraReadTimeout = old })
	// a closed port
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	closed := ln.Addr().String()
	ln.Close()
	for name, tc := range map[string]struct{ addr, want string }{
		"refused": {closed, "LAN Only Liveview"},
		"silent":  {fakeCamera(t, "silent", "12345678"), "sendet keine Bilder"},
		"reject":  {fakeCamera(t, "reject", "12345678"), "Zugangscode"},
	} {
		c, _ := cams(t, tc.addr)
		stop := c.Watch(1, func([]byte) {})
		var problem string
		for end := time.Now().Add(6 * time.Second); time.Now().Before(end) && problem == ""; time.Sleep(50 * time.Millisecond) {
			_, problem = c.State(1)
		}
		stop()
		if !strings.Contains(problem, tc.want) {
			t.Errorf("%s: %q", name, problem)
		}
	}
}

func TestRTSPError(t *testing.T) {
	for msg, want := range map[string]string{
		"[tcp @ 0x55] Connection to tcp://192.168.1.5:322?timeout=15000000 failed: No route to host\nError opening input files: No route to host": "erreicht den Drucker unter 192.168.1.5 nicht",
		"Connection to tcp://192.168.1.5:322 failed: Connection refused":                                                                          "LAN Only Liveview",
		"[rtsp @ 0x55] method DESCRIBE failed: 401 Unauthorized":                                                                                  "Zugangscode",
		"Invalid data found when processing input":                                                                                                "Invalid data",
	} {
		if got := rtspError(msg, "192.168.1.5").Error(); !strings.Contains(got, want) || strings.Contains(got, "tcp @") {
			t.Errorf("%s → %s", msg, got)
		}
	}
}

// The printer gets a new address while someone is watching: the next try goes there.
func TestCameraFollowsNewAddress(t *testing.T) {
	var mu sync.Mutex
	host, tried := "192.168.1.5", make(chan string, 20)
	c := newCameras(func(int64) *Access { mu.Lock(); defer mu.Unlock(); return &Access{Host: host} }, slog.New(slog.DiscardHandler))
	c.dial = func(a Access) (net.Conn, error) {
		tried <- a.Host
		mu.Lock()
		host = "192.168.1.9"
		mu.Unlock()
		return nil, errors.New("no route to host")
	}
	_, stop, _ := c.subscribe(1, func([]byte) {})
	defer stop()
	for _, want := range []string{"192.168.1.5", "192.168.1.9"} {
		select {
		case got := <-tried:
			if got != want {
				t.Fatalf("tried %s, want %s", got, want)
			}
		case <-time.After(20 * time.Second):
			t.Fatal("no further try")
		}
	}
}

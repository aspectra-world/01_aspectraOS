package printing

import (
	"context"
	"log/slog"
	"net"
	"os"
	"testing"
	"time"
)

const notifyP2S = "NOTIFY * HTTP/1.1\r\nHOST: 239.255.255.250:1990\r\nServer: UPnP/1.0\r\nLocation: 192.168.1.57\r\nNT: urn:bambulab-com:device:3dprinter:1\r\nUSN: 22E0AB000000001\r\nCache-Control: max-age=1800\r\nDevModel.bambu.com: N7\r\nDevName.bambu.com: Werkstatt\r\nDevConnect.bambu.com: cloud\r\n\r\n"

func TestParseNotify(t *testing.T) {
	f, ok := parseNotify([]byte(notifyP2S))
	if !ok || f.Serial != "22E0AB000000001" || f.Host != "192.168.1.57" || f.Name != "Werkstatt" || f.Model != "N7" {
		t.Fatalf("%+v %v", f, ok)
	}
	for _, bad := range []string{
		"M-SEARCH * HTTP/1.1\r\nST: ssdp:all\r\n\r\n",
		"NOTIFY * HTTP/1.1\r\nLocation: http://192.168.1.2/desc.xml\r\nNT: upnp:rootdevice\r\nUSN: uuid:x\r\n\r\n", // another device
		"NOTIFY * HTTP/1.1\r\nLocation: evil.example\r\nNT: urn:bambulab-com:device:3dprinter:1\r\nUSN: X\r\n\r\n",    // not an IP
	} {
		if _, ok := parseNotify([]byte(bad)); ok {
			t.Fatalf("accepted %q", bad)
		}
	}
}

// A printer from the account without an address gets it from the announcement;
// one with a fixed host name keeps it; a changed IP is followed.
func TestDiscoveryFillsAddress(t *testing.T) {
	s, err := New(Options{DataDir: t.TempDir(), Log: slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn})), Connect: fakeConnector()})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	cloud, _ := s.Printers.Save(PrinterInput{Name: "P2S", Serial: "22E0AB000000001", AccessCode: "12345678", Source: "cloud"}, 0)
	named, _ := s.Printers.Save(PrinterInput{Name: "A1", Host: "a1.fritz.box", Serial: "03919A3B0000001", AccessCode: "1", Source: "lan"}, 0)

	pc, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go s.found.serve(ctx, pc)
	send := func(msg string) {
		c, _ := net.Dial("udp4", pc.LocalAddr().String())
		c.Write([]byte(msg))
		c.Close()
	}
	host := func(id int64) string { return s.Printers.Get(id).Host }
	wait := func(what string, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
			if ok() {
				return
			}
		}
		t.Fatal(what)
	}

	if s.Printers.Access(cloud) != nil {
		t.Fatal("no address yet")
	}
	send(notifyP2S)
	wait("address filled in", func() bool { return host(cloud) == "192.168.1.57" })
	if a := s.Printers.Access(cloud); a == nil || a.AccessCode != "12345678" {
		t.Fatalf("access %+v", a)
	}
	if f := s.found.Get("22E0AB000000001"); f == nil || f.Host != "192.168.1.57" {
		t.Fatalf("found %+v", f)
	}

	// DHCP gave it a new address
	send(notifyP2S[:len("NOTIFY * HTTP/1.1\r\nHOST: 239.255.255.250:1990\r\nServer: UPnP/1.0\r\nLocation: ")] + "192.168.1.80" + notifyP2S[len("NOTIFY * HTTP/1.1\r\nHOST: 239.255.255.250:1990\r\nServer: UPnP/1.0\r\nLocation: 192.168.1.57"):])
	wait("new address followed", func() bool { return host(cloud) == "192.168.1.80" })

	// a host name set by hand stays
	send("NOTIFY * HTTP/1.1\r\nLocation: 192.168.1.99\r\nNT: urn:bambulab-com:device:3dprinter:1\r\nUSN: 03919A3B0000001\r\n\r\n")
	time.Sleep(200 * time.Millisecond)
	if host(named) != "a1.fritz.box" {
		t.Fatalf("host name replaced: %s", host(named))
	}
}

func fakeConnector() Connector {
	return func(a Access, _ *slog.Logger, on func(Snapshot)) Conn {
		return &fakeConn{on: on, snap: Snapshot{Connection: "online", Trays: []Tray{}}}
	}
}

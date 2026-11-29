package printing

import (
	"bufio"
	"bytes"
	"context"
	"log/slog"
	"net"
	"net/netip"
	"strings"
	"sync"
	"time"
)

// Bambu printers announce themselves in the home network every few seconds,
// in every mode (LAN-only or Bambu account): an SSDP-like NOTIFY by UDP
// broadcast to port 2021 (and multicast 239.255.255.250:1990) with the address
// in "Location" and the serial in "USN". A printer taken over from the account
// gets its address from that, so camera and files work without typing an IP.

type Found struct {
	Serial string `json:"serial"`
	Host   string `json:"host"`
	Model  string `json:"model"`
	Name   string `json:"name"`
	Seen   int64  `json:"seen"`
}

type discovery struct {
	mu    sync.Mutex
	found map[string]Found
	log   *slog.Logger
	onNew func(Found)
}

func newDiscovery(log *slog.Logger, onNew func(Found)) *discovery {
	return &discovery{found: map[string]Found{}, log: log, onNew: onNew}
}

// parseNotify reads one announcement; ok is false for anything else.
func parseNotify(b []byte) (Found, bool) {
	sc := bufio.NewScanner(bytes.NewReader(b))
	var f Found
	isBambu := false
	for sc.Scan() {
		k, v, ok := strings.Cut(sc.Text(), ":")
		if !ok {
			continue
		}
		v = strings.TrimSpace(v)
		switch strings.ToLower(strings.TrimSpace(k)) {
		case "location":
			f.Host = v
		case "usn":
			f.Serial = v
		case "nt":
			isBambu = isBambu || strings.Contains(v, "bambulab")
		case "devmodel.bambu.com":
			f.Model, isBambu = v, true
		case "devname.bambu.com":
			f.Name, isBambu = v, true
		}
	}
	if a, err := netip.ParseAddr(f.Host); err != nil || !a.Is4() || !isBambu || f.Serial == "" || len(f.Serial) > 32 {
		return Found{}, false
	}
	return f, true
}

func (d *discovery) seen(f Found) {
	f.Seen = time.Now().UnixMilli()
	d.mu.Lock()
	old, had := d.found[f.Serial]
	d.found[f.Serial] = f
	d.mu.Unlock()
	if (!had || old.Host != f.Host) && d.onNew != nil {
		d.onNew(f)
	}
}

// Get: the printer's address if it announced itself in the last 10 minutes.
func (d *discovery) Get(serial string) *Found {
	d.mu.Lock()
	defer d.mu.Unlock()
	f, ok := d.found[serial]
	if !ok || time.Since(time.UnixMilli(f.Seen)) > 10*time.Minute {
		return nil
	}
	return &f
}

func (d *discovery) serve(ctx context.Context, c net.PacketConn) {
	go func() { <-ctx.Done(); c.Close() }()
	buf := make([]byte, 2048)
	for {
		n, _, err := c.ReadFrom(buf)
		if err != nil {
			return
		}
		if f, ok := parseNotify(buf[:n]); ok {
			d.seen(f)
		}
	}
}

// Start listens on 2021 (broadcast) and 1990 (multicast); a port that is taken is skipped.
func (d *discovery) Start(ctx context.Context) {
	if c, err := net.ListenPacket("udp4", ":2021"); err == nil {
		go d.serve(ctx, c)
	} else {
		d.log.Info("printer discovery: port 2021 not available", "err", err)
	}
	if c, err := net.ListenMulticastUDP("udp4", nil, &net.UDPAddr{IP: net.IPv4(239, 255, 255, 250), Port: 1990}); err == nil {
		go d.serve(ctx, c)
	}
}

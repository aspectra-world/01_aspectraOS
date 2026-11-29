package system

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"strings"
	"time"
)

// NetworkFile is the systemd-networkd config aspectraOS manages for wired NICs.
const NetworkFile = "/etc/systemd/network/20-aspectra-wired.network"

type NetConfig struct {
	Mode    string   `json:"mode"`              // dhcp | static
	Address string   `json:"address,omitempty"` // CIDR, e.g. 192.168.1.20/24
	Gateway string   `json:"gateway,omitempty"`
	DNS     []string `json:"dns,omitempty"`
}

type Iface struct {
	Name  string   `json:"name"`
	MAC   string   `json:"mac"`
	Up    bool     `json:"up"`
	Addrs []string `json:"addrs"`
}

func Interfaces() []Iface {
	out := []Iface{}
	ifs, _ := net.Interfaces()
	for _, i := range ifs {
		if i.Flags&net.FlagLoopback != 0 || !physicalIface(i.Name) {
			continue
		}
		it := Iface{Name: i.Name, MAC: i.HardwareAddr.String(), Up: i.Flags&net.FlagUp != 0, Addrs: []string{}}
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			it.Addrs = append(it.Addrs, a.String())
		}
		out = append(out, it)
	}
	return out
}

func (h *Host) NetConfig() NetConfig {
	b, err := os.ReadFile(NetworkFile)
	if err != nil {
		return NetConfig{Mode: "dhcp"}
	}
	c := NetConfig{Mode: "dhcp"}
	for _, l := range strings.Split(string(b), "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(l), "=")
		if !ok {
			continue
		}
		switch k {
		case "Address":
			c.Mode, c.Address = "static", v
		case "Gateway":
			c.Gateway = v
		case "DNS":
			c.DNS = append(c.DNS, v)
		}
	}
	return c
}

func (c NetConfig) render() (string, error) {
	head := "# Managed by aspectraOS – changes are overwritten from the web UI.\n[Match]\nName=en* eth*\n\n[Network]\n"
	switch c.Mode {
	case "dhcp":
		return head + "DHCP=yes\nMulticastDNS=no\n\n[DHCPv4]\nUseHostname=no\n", nil
	case "static":
		p, err := netip.ParsePrefix(c.Address)
		if err != nil || !p.Addr().Is4() || p.Bits() < 8 || p.Bits() > 30 {
			return "", errors.New("Adresse muss IPv4 mit Präfix sein, z. B. 192.168.1.20/24")
		}
		gw, err := netip.ParseAddr(c.Gateway)
		if err != nil || !gw.Is4() || !p.Masked().Contains(gw) {
			return "", errors.New("Gateway muss eine IPv4-Adresse im selben Netz sein")
		}
		if len(c.DNS) == 0 || len(c.DNS) > 3 {
			return "", errors.New("1–3 DNS-Server angeben")
		}
		s := head + fmt.Sprintf("Address=%s\nGateway=%s\n", p, gw)
		for _, d := range c.DNS {
			a, err := netip.ParseAddr(strings.TrimSpace(d))
			if err != nil {
				return "", fmt.Errorf("ungültiger DNS-Server: %q", d)
			}
			s += "DNS=" + a.String() + "\n"
		}
		return s, nil
	}
	return "", errors.New("Modus muss dhcp oder static sein")
}

// ApplyNetConfig writes the networkd file and reloads networking. The old file
// is kept as .bak so a broken config can be restored from the console.
func (h *Host) ApplyNetConfig(ctx context.Context, c NetConfig) error {
	body, err := c.render()
	if err != nil {
		return err
	}
	if !h.Managed {
		return ErrUnavailable
	}
	if old, err := os.ReadFile(NetworkFile); err == nil {
		os.WriteFile(NetworkFile+".bak", old, 0o644)
	}
	if err := os.WriteFile(NetworkFile, []byte(body), 0o644); err != nil {
		return err
	}
	go func() { // after response is sent: the client may lose its connection
		time.Sleep(time.Second)
		Run(context.Background(), 30*time.Second, "networkctl", "reload")
		for _, i := range Interfaces() {
			Run(context.Background(), 30*time.Second, "networkctl", "reconfigure", i.Name)
		}
	}()
	return nil
}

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

// With the network bridge on (virtual machines get their own address in the
// home network), the wired NICs join br0 and the address config moves to br0.
var (
	BridgeNetdev  = "/etc/systemd/network/10-aspectra-br0.netdev"
	BridgeNetwork = "/etc/systemd/network/30-aspectra-br0.network"
	QemuBridgeACL = "/etc/qemu/bridge.conf"
)

// BridgeOn: virtual machines can use br0.
func BridgeOn() bool {
	_, err := os.Stat(BridgeNetdev)
	return err == nil
}

func (h *Host) ipFile() string {
	if BridgeOn() {
		return BridgeNetwork
	}
	return NetworkFile
}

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
	b, err := os.ReadFile(h.ipFile())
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

func (c NetConfig) render() (string, error) { return c.renderFor("en* eth*") }

func (c NetConfig) renderFor(match string) (string, error) {
	head := "# Managed by aspectraOS – changes are overwritten from the web UI.\n[Match]\nName=" + match + "\n\n[Network]\n"
	switch c.Mode {
	case "dhcp":
		dhcp := "[DHCPv4]\nUseHostname=no\n"
		if match == "br0" {
			dhcp += "ClientIdentifier=mac\n" // the bridge carries the NIC's MAC: same lease as before
		}
		return head + "DHCP=yes\nMulticastDNS=no\n\n" + dhcp, nil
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
	match := "en* eth*"
	if BridgeOn() {
		match = "br0"
	}
	body, err := c.renderFor(match)
	if err != nil {
		return err
	}
	if !h.Managed {
		return ErrUnavailable
	}
	file := h.ipFile()
	if old, err := os.ReadFile(file); err == nil {
		os.WriteFile(file+".bak", old, 0o644)
	}
	if err := os.WriteFile(file, []byte(body), 0o644); err != nil {
		return err
	}
	reloadNetwork()
	return nil
}

// BridgeFiles renders the networkd files for the bridge (tests check them).
func BridgeFiles(c NetConfig, mac string) (netdev, wired, bridge string, err error) {
	bridge, err = c.renderFor("br0")
	if err != nil {
		return
	}
	netdev = "# Managed by aspectraOS – network bridge for virtual machines.\n[NetDev]\nName=br0\nKind=bridge\n"
	if _, e := net.ParseMAC(mac); e == nil {
		netdev += "MACAddress=" + mac + "\n"
	}
	netdev += "\n[Bridge]\nSTP=no\n"
	wired = "# Managed by aspectraOS – the wired network cards are part of br0.\n[Match]\nName=en* eth*\n\n[Network]\nBridge=br0\n"
	return
}

// SetBridge switches the network bridge on or off. The address settings move
// with it; the old files stay as .bak for the console.
func (h *Host) SetBridge(ctx context.Context, on bool) error {
	if !h.Managed {
		return ErrUnavailable
	}
	if on == BridgeOn() {
		return nil
	}
	c := h.NetConfig()
	if on {
		mac := ""
		for _, i := range Interfaces() {
			if strings.HasPrefix(i.Name, "en") || strings.HasPrefix(i.Name, "eth") {
				mac = i.MAC
				break
			}
		}
		netdev, wired, bridge, err := BridgeFiles(c, mac)
		if err != nil {
			return err
		}
		if old, err := os.ReadFile(NetworkFile); err == nil {
			os.WriteFile(NetworkFile+".bak", old, 0o644)
		}
		os.MkdirAll("/etc/qemu", 0o755)
		os.WriteFile(QemuBridgeACL, []byte("# aspectraOS: virtual machines may use the network bridge\nallow br0\n"), 0o644)
		for f, b := range map[string]string{BridgeNetdev: netdev, BridgeNetwork: bridge, NetworkFile: wired} {
			if err := os.WriteFile(f, []byte(b), 0o644); err != nil {
				return err
			}
		}
	} else {
		body, err := c.renderFor("en* eth*")
		if err != nil {
			return err
		}
		if err := os.WriteFile(NetworkFile, []byte(body), 0o644); err != nil {
			return err
		}
		os.Remove(BridgeNetdev)
		os.Remove(BridgeNetwork)
		go Run(context.Background(), 30*time.Second, "ip", "link", "delete", "br0")
	}
	reloadNetwork()
	return nil
}

func reloadNetwork() {
	go func() { // after response is sent: the client may lose its connection
		time.Sleep(time.Second)
		Run(context.Background(), 30*time.Second, "networkctl", "reload")
		for _, i := range Interfaces() {
			Run(context.Background(), 30*time.Second, "networkctl", "reconfigure", i.Name)
		}
	}()
}

package system

import (
	"strings"
	"testing"
)

func TestNetConfigValidation(t *testing.T) {
	good := NetConfig{Mode: "static", Address: "192.168.1.20/24", Gateway: "192.168.1.1", DNS: []string{"1.1.1.1"}}
	if _, err := good.render(); err != nil {
		t.Fatal(err)
	}
	for _, c := range []NetConfig{
		{Mode: "static", Address: "192.168.1.20", Gateway: "192.168.1.1", DNS: []string{"1.1.1.1"}},
		{Mode: "static", Address: "192.168.1.20/24", Gateway: "10.0.0.1", DNS: []string{"1.1.1.1"}},
		{Mode: "static", Address: "192.168.1.20/24", Gateway: "192.168.1.1", DNS: []string{"1.1.1.1\nDNS=evil"}},
		{Mode: "bogus"},
	} {
		if _, err := c.render(); err == nil {
			t.Errorf("accepted invalid config %+v", c)
		}
	}
}

func TestBridgeFiles(t *testing.T) {
	netdev, wired, bridge, err := BridgeFiles(NetConfig{Mode: "dhcp"}, "52:54:00:12:34:56")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ got, want string }{
		{netdev, "Kind=bridge"}, {netdev, "MACAddress=52:54:00:12:34:56"}, {wired, "Bridge=br0"}, {bridge, "Name=br0"},
		{bridge, "DHCP=yes"}, {bridge, "ClientIdentifier=mac"},
	} {
		if !strings.Contains(c.got, c.want) {
			t.Errorf("missing %q in\n%s", c.want, c.got)
		}
	}
	_, _, st, err := BridgeFiles(NetConfig{Mode: "static", Address: "192.168.1.20/24", Gateway: "192.168.1.1", DNS: []string{"1.1.1.1"}}, "bogus")
	if err != nil || !strings.Contains(st, "Address=192.168.1.20/24") {
		t.Fatal(err, st)
	}
}

package system

import "testing"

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

package vm

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func newSvc(t *testing.T) (*Service, *[]string) {
	calls := &[]string{}
	s := &Service{Dir: t.TempDir(), Managed: true, HostMem: func() (int, int) { return 16384, 8 },
		Exec: func(ctx context.Context, _ time.Duration, name string, args ...string) (string, error) {
			*calls = append(*calls, name+" "+strings.Join(args, " "))
			if name == "systemctl" && args[0] == "is-active" {
				return "inactive\n", nil
			}
			return "", nil
		}}
	return s, calls
}

func TestValidate(t *testing.T) {
	s, _ := newSvc(t)
	v := VM{Name: "Home Assistant", CPUs: 2, MemoryMB: 2048, DiskGB: 32, Net: "nat", Ports: []Port{{Host: 8123, Guest: 8123}}}
	if err := s.validate(&v); err != nil {
		t.Fatal(err)
	}
	if v.Firmware != "uefi" || !macRe.MatchString(v.MAC) || v.Ports[0].Proto != "tcp" {
		t.Fatalf("%+v", v)
	}
	for _, bad := range []VM{
		{Name: "", CPUs: 1, MemoryMB: 512, DiskGB: 8},
		{Name: "x;rm -rf", CPUs: 1, MemoryMB: 512, DiskGB: 8},
		{Name: "a", CPUs: 9, MemoryMB: 512, DiskGB: 8},
		{Name: "a", CPUs: 1, MemoryMB: 99999, DiskGB: 8},
		{Name: "a", CPUs: 1, MemoryMB: 512, DiskGB: 8, Net: "nat", Ports: []Port{{Host: 80, Guest: 80}}},
		{Name: "a", CPUs: 1, MemoryMB: 512, DiskGB: 8, ISO: "../../etc/passwd.iso"},
		{Name: "a", CPUs: 1, MemoryMB: 512, DiskGB: 8, ISO: "missing.iso"},
	} {
		if err := s.validate(&bad); err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
}

func TestArgs(t *testing.T) {
	s, _ := newSvc(t)
	a := strings.Join(s.Args(VM{ID: "0a1b2c3d", Name: "HA", OS: "haos", CPUs: 2, MemoryMB: 2048, Firmware: "uefi", Net: "bridge", MAC: "52:54:00:aa:bb:cc"}, true), " ")
	for _, want := range []string{"-accel kvm", "-cpu host", "OVMF_CODE_4M.fd", "efivars.fd", "virtio-blk-pci", "bridge,id=n0,br=br0", "virtio-net-pci,netdev=n0,mac=52:54:00:aa:bb:cc", "-vnc unix:", "qmp.sock,server=on", "org.qemu.guest_agent.0"} {
		if !strings.Contains(a, want) {
			t.Errorf("missing %q in %s", want, a)
		}
	}
	os.MkdirAll(s.isoDir(), 0o755)
	w := strings.Join(s.Args(VM{ID: "0a1b2c3d", Name: "Win", OS: "windows", CPUs: 4, MemoryMB: 8192, Firmware: "bios", Net: "nat", MAC: "52:54:00:aa:bb:cc",
		ISO: "win.iso", Ports: []Port{{Host: 3389, Guest: 3389, Proto: "tcp"}}}, false), " ")
	for _, want := range []string{"-accel tcg", "ide-hd,drive=hd0", "e1000e", "hostfwd=tcp::3389-:3389", "win.iso", "bootindex=1", "base=localtime"} {
		if !strings.Contains(w, want) {
			t.Errorf("missing %q in %s", want, w)
		}
	}
	if strings.Contains(w, "pflash") {
		t.Error("BIOS VM with UEFI firmware")
	}
}

func TestLifecycleWithFakeHost(t *testing.T) {
	s, calls := newSvc(t)
	if _, err := s.Create(VM{Name: "x", CPUs: 1, MemoryMB: 512, DiskGB: 8}, "robin"); err == nil && !Available() {
		t.Fatal("create without QEMU")
	}
	// a VM as Create leaves it
	v := VM{ID: "0a1b2c3d", Name: "Debian", OS: "linux", CPUs: 2, MemoryMB: 2048, DiskGB: 20, Net: "nat", MAC: "52:54:00:01:02:03"}
	os.MkdirAll(s.vmDir(v.ID), 0o700)
	s.store(v)
	in := s.Info(context.Background())
	if len(in.VMs) != 1 || in.VMs[0].State != "stopped" {
		t.Fatalf("%+v", in.VMs)
	}
	n, err := s.Update(context.Background(), v.ID, VM{Name: "Debian 13", CPUs: 4, MemoryMB: 4096, DiskGB: 10, Net: "nat"})
	if err != nil || n.CPUs != 4 || n.DiskGB != 20 || n.MAC != v.MAC {
		t.Fatalf("%v %+v", err, n)
	}
	if _, err := s.Update(context.Background(), v.ID, VM{Name: "Debian 13", CPUs: 4, MemoryMB: 4096, DiskGB: 40, Net: "nat"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(*calls, "\n"), "qemu-img resize") {
		t.Fatal("disk not grown")
	}
	if err := s.Delete(context.Background(), v.ID, "Debian"); err == nil {
		t.Fatal("deleted with the wrong name")
	}
	if err := s.Delete(context.Background(), v.ID, "Debian 13"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(s.vmDir(v.ID)); err == nil {
		t.Fatal("dir left")
	}
	if _, err := s.load("../../etc"); err == nil {
		t.Fatal("path traversal")
	}
}

func TestQMPAndGuestIP(t *testing.T) {
	dir, _ := os.MkdirTemp("/tmp", "vm")
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "q.sock")
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	got := make(chan string, 2)
	go func() {
		c, _ := ln.Accept()
		defer c.Close()
		fmt.Fprintln(c, `{"QMP":{"version":{}}}`)
		rd := bufio.NewReader(c)
		l, _ := rd.ReadString('\n')
		got <- l
		fmt.Fprintln(c, `{"return":{}}`)
		l, _ = rd.ReadString('\n')
		got <- l
		fmt.Fprintln(c, `{"event":"POWERDOWN"}`)
		fmt.Fprintln(c, `{"return":{}}`)
	}()
	if _, err := qmp(path, "system_powerdown"); err != nil {
		t.Fatal(err)
	}
	if a, b := <-got, <-got; !strings.Contains(a, "qmp_capabilities") || !strings.Contains(b, "system_powerdown") {
		t.Fatal(a, b)
	}
	ip := pickIP([]byte(`{"return":[{"name":"lo","ip-addresses":[{"ip-address-type":"ipv4","ip-address":"127.0.0.1"}]},
		{"name":"hassio","ip-addresses":[{"ip-address-type":"ipv4","ip-address":"172.30.32.1"}]},
		{"name":"enp0s2","ip-addresses":[{"ip-address-type":"ipv6","ip-address":"fe80::1"},{"ip-address-type":"ipv4","ip-address":"192.168.1.57"}]}]}`))
	if ip != "192.168.1.57" {
		t.Fatal(ip)
	}
}

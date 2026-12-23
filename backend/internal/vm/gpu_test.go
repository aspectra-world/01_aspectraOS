package vm

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakePCI: a GeForce with sound in its own group, a card sharing its group with
// a network card, both behind bridges.
func fakePCI(t *testing.T) {
	root := t.TempDir()
	oldRoot, oldIDs, oldDir := pciRoot, pciIDs, iommuDir
	t.Cleanup(func() { pciRoot, pciIDs, iommuDir = oldRoot, oldIDs, oldDir })
	pciRoot, pciIDs, iommuDir = root, filepath.Join(root, "pci.ids"), filepath.Join(root, "groups")
	os.WriteFile(pciIDs, []byte("# list\n1002  Advanced Micro Devices\n\t2684  Wrong\n10de  NVIDIA Corporation\n\t2684  AD102 [GeForce RTX 4090]\n\t\t1043 1111  Sub\n10df  Next\n"), 0o644)
	add := func(addr, class, vendor, device, group string) {
		d := filepath.Join(root, "devices", addr)
		os.MkdirAll(d, 0o755)
		for f, v := range map[string]string{"class": class, "vendor": "0x" + vendor, "device": "0x" + device} {
			os.WriteFile(filepath.Join(d, f), []byte(v+"\n"), 0o644)
		}
		g := filepath.Join(root, "groups", group, "devices")
		os.MkdirAll(g, 0o755)
		os.Symlink(d, filepath.Join(g, addr))
		os.Symlink(filepath.Dir(g), filepath.Join(d, "iommu_group"))
	}
	add("0000:00:01.0", "0x060400", "8086", "0001", "1")
	add("0000:01:00.0", "0x030000", "10de", "2684", "1")
	add("0000:01:00.1", "0x040300", "10de", "22ba", "1")
	add("0000:02:00.0", "0x030000", "1002", "7550", "2")
	add("0000:03:00.0", "0x020000", "8086", "15f3", "2")
}

func TestGPU(t *testing.T) {
	fakePCI(t)
	l := HostGPUs()
	if len(l) != 2 || !l[0].OK || l[0].Name != "NVIDIA GeForce RTX 4090" || l[1].OK || l[1].Why == "" {
		t.Fatalf("%+v", l)
	}
	s, calls := newSvc(t)
	v := VM{ID: "0a1b2c3d", Name: "Spiele", OS: "windows", CPUs: 4, MemoryMB: 8192, Net: "nat", DiskGB: 50, GPU: &l[0].GPU}
	if err := s.validate(&v); err != nil {
		t.Fatal(err)
	}
	a := strings.Join(s.Args(v, true), " ")
	for _, want := range []string{"vfio-pci,host=0000:01:00.0,bus=gpu,addr=0x0.0,multifunction=on", "vfio-pci,host=0000:01:00.1,bus=gpu,addr=0x0.1"} {
		if !strings.Contains(a, want) {
			t.Errorf("missing %q in %s", want, a)
		}
	}
	if strings.Contains(a, "balloon") || strings.Contains(a, "00:01.0") {
		t.Errorf("%s", a)
	}
	// moved to another slot
	g := l[0].GPU
	g.Addr = "0000:09:00.0"
	if at, err := g.find(); err != nil || at != "0000:01:00.0" {
		t.Error(at, err)
	}
	g.ID = "10de:ffff"
	if _, err := g.find(); err == nil {
		t.Error("found a missing card")
	}
	for _, bad := range []GPU{{Addr: "../../x", ID: "10de:2684"}, {Addr: "0000:01:00.0", ID: "x,y"}} {
		v.GPU = &bad
		if s.validate(&v) == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
	// without KVM nothing is taken from the server
	os.MkdirAll(s.vmDir(v.ID), 0o700)
	v.GPU = &l[0].GPU
	if err := s.takeGPU(context.Background(), v, false); err == nil || len(*calls) != 0 {
		t.Error("started without KVM", *calls)
	}
}

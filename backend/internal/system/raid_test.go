package system

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func mdFixture(t *testing.T, files map[string]string) string {
	sys := t.TempDir()
	for k, v := range files {
		p := filepath.Join(sys, "block/md127/md", k)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(v+"\n"), 0o644)
	}
	return sys
}

func member(name, mount string) Disk {
	return Disk{Name: name, Type: "disk", Size: 4 << 40, Children: []Disk{{Name: name + "1", Type: "part", FSType: "linux_raid_member",
		Children: []Disk{{Name: "md127", Type: "raid1", Mountpoint: mount, Size: 3 << 40, FSUsed: 5}}}}}
}

func TestArrays(t *testing.T) {
	disks := []Disk{member("sdb", "/mnt/aspectra/daten"), member("sdc", "/mnt/aspectra/daten")}
	base := map[string]string{"level": "raid1", "raid_disks": "2", "sync_action": "idle", "sync_completed": "none", "array_state": "clean", "component_size": "1000", "dev-sdb1/state": "in_sync", "dev-sdc1/state": "in_sync"}
	a := Arrays(mdFixture(t, base), disks)
	if len(a) != 1 || a[0].State != "ok" || a[0].Name != "daten" || a[0].Tolerates != 1 || a[0].Members[1].Disk != "sdc" || a[0].Size != 3<<40 {
		t.Fatalf("%+v", a)
	}
	base["dev-sdc1/state"] = "faulty"
	if a = Arrays(mdFixture(t, base), disks); a[0].State != "degraded" || a[0].Tolerates != 0 || a[0].Missing != 1 {
		t.Errorf("%+v", a)
	}
	base["dev-sdc1/state"], base["sync_action"], base["sync_completed"] = "spare", "recover", "50 / 200"
	if a = Arrays(mdFixture(t, base), disks); a[0].State != "syncing" || a[0].Percent != 25 {
		t.Errorf("%+v", a)
	}
	base["dev-sdb1/state"] = "faulty"
	if a = Arrays(mdFixture(t, base), disks); a[0].State != "failed" {
		t.Errorf("%+v", a)
	}
}

func TestArrayDisksAreNeverFormatted(t *testing.T) {
	for _, m := range []string{"/mnt/aspectra/daten", "", "/"} {
		if ok, _ := DiskUse(member("sdb", m)); ok {
			t.Errorf("member of an array at %q may be formatted", m)
		}
	}
	f := &Formatter{Log: func(string, ...any) {}, Root: t.TempDir(), Run: func(_ context.Context, _ time.Duration, n string, a ...string) (string, error) {
		t.Errorf("ran %s %v", n, a)
		return "", nil
	}}
	free := func(n string, s uint64) Disk { return Disk{Name: n, Type: "disk", Size: s} }
	ctx := context.Background()
	for _, l := range [][]Disk{{free("sdb", 4<<40)}, {free("sdb", 4<<40), free("sdb", 4<<40)}, {free("sdb", 4<<40), member("sdc", "")}, {free("sdb", 4<<40), free("sdc", 5)}} {
		if _, err := f.CreateArray(ctx, l, "daten", 1); err == nil {
			t.Errorf("accepted %v", l)
		}
	}
	a := Array{Dev: "md127", State: "degraded", Missing: 1, component: 4 << 40}
	if err := f.ReplaceDisk(ctx, a, free("sdd", 3<<40), ""); err == nil {
		t.Error("smaller disk accepted")
	}
	a.State, a.Missing = "ok", 0
	if err := f.ReplaceDisk(ctx, a, free("sdd", 5<<40), ""); err == nil {
		t.Error("replaced nothing")
	}
}

func TestHolders(t *testing.T) {
	old := procRoot
	defer func() { procRoot = old }()
	procRoot = t.TempDir()
	add := func(pid, ns, info string) {
		os.MkdirAll(filepath.Join(procRoot, pid, "ns"), 0o755)
		os.Symlink("mnt:["+ns+"]", filepath.Join(procRoot, pid, "ns", "mnt"))
		os.WriteFile(filepath.Join(procRoot, pid, "mountinfo"), []byte("20 1 8:1 / / rw - ext4 /dev/sda1 rw\n"+info), 0o644)
	}
	add("1", "1", "36 20 9:127 / /mnt/aspectra/daten rw shared:1 - ext4 /dev/md127 rw\n")
	add("40", "2", "36 20 9:127 / /mnt/aspectra/daten rw master:1 - ext4 /dev/md127 rw\n")
	add("41", "2", "36 20 9:127 / /mnt/aspectra/daten rw master:1 - ext4 /dev/md127 rw\n")
	d := member("sdb", "/mnt/aspectra/daten")
	if h := holders(d); len(h) != 1 || h[0].pid != "40" || h[0].path != h[0].host {
		t.Fatalf("%+v", h)
	}
	add("50", "3", "36 20 9:127 /filme /media rw - ext4 /dev/md127 rw\n")
	f := &Formatter{Log: func(string, ...any) {}, Run: func(_ context.Context, _ time.Duration, n string, a ...string) (string, error) {
		t.Errorf("ran %s %v although a container uses the disk", n, a)
		return "", nil
	}}
	if err := f.free(context.Background(), d); err == nil {
		t.Error("freed a disk in use")
	}
}

// Real disks, inside the test machine of tests/system/raid only.
func TestRealArray(t *testing.T) {
	step := os.Getenv("AOS_RAID_STEP")
	if step == "" {
		t.Skip("only inside tests/system/raid")
	}
	ctx := context.Background()
	f := &Formatter{Run: Run, Fstab: "/etc/fstab", Log: t.Logf}
	h := &Host{}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	look := func() ([]Array, map[string]Disk, []Disk) {
		l, err := h.Disks(ctx)
		must(err)
		m := map[string]Disk{}
		for _, d := range l {
			m[d.Name] = d
		}
		return Arrays("/sys", l), m, l
	}
	settle := func(want string) Array {
		t.Helper()
		var a []Array
		for i := 0; i < 300; i++ {
			if a, _, _ = look(); len(a) == 1 && a[0].State == want {
				return a[0]
			}
			time.Sleep(300 * time.Millisecond)
		}
		t.Fatalf("no array %q: %+v", want, a)
		return Array{}
	}
	sum := func() string {
		b, err := exec.Command("sh", "-c", "echo 3 > /proc/sys/vm/drop_caches; sha256sum < /mnt/aspectra/daten/blob").CombinedOutput()
		must(err)
		return strings.TrimSpace(string(b))
	}
	switch step {
	case "create":
		_, m, _ := look()
		_, err := f.CreateArray(ctx, []Disk{m["vdb"], m["vdc"]}, "daten", 1)
		must(err)
		must(exec.Command("sh", "-c", "head -c 60000000 /dev/urandom > /mnt/aspectra/daten/blob; sync").Run())
		os.WriteFile("/root/sum", []byte(sum()), 0o600)
		a := settle("ok")
		if a.Name != "daten" || a.Mount != "/mnt/aspectra/daten" || a.Tolerates != 1 || len(a.Members) != 2 {
			t.Fatalf("%+v", a)
		}
		_, m, _ = look()
		if m["vdb"].Formattable || m["vda"].Formattable || !m["vdd"].Formattable {
			t.Fatalf("%+v", m)
		}
	case "degraded": // booted without one of the disks; the new one is empty
		want, _ := os.ReadFile("/root/sum")
		a := settle("degraded")
		if sum() != string(want) {
			t.Fatal("data differs without the disk")
		}
		_, m, _ := look()
		fresh := ""
		for n, d := range m {
			if d.Formattable && n != "vda" {
				fresh = n
			}
		}
		must(f.ReplaceDisk(ctx, a, m[fresh], ""))
		settle("ok")
		if sum() != string(want) {
			t.Fatal("data differs after the replacement")
		}
	case "swap": // replace a working disk, then dissolve and build a RAID 5 from three
		want, _ := os.ReadFile("/root/sum")
		a := settle("ok")
		_, m, _ := look()
		fresh := ""
		for n, d := range m {
			if d.Formattable {
				fresh = n
			}
		}
		must(f.ReplaceDisk(ctx, a, m[fresh], a.Members[0].Disk))
		for i := 0; ; i++ {
			a, _, _ := look()
			in := false
			for _, x := range a[0].Members {
				in = in || (x.Disk == fresh && x.State == "ok")
			}
			if in && a[0].State == "ok" {
				break
			}
			if i > 300 {
				t.Fatalf("%+v", a)
			}
			time.Sleep(300 * time.Millisecond)
		}
		if sum() != string(want) {
			t.Fatal("data differs after the swap")
		}
		l, _, disks := look()
		if err := f.DissolveArray(ctx, l[0], disks); err != nil {
			out, _ := exec.Command("sh", "-c", "grep -l md127 /proc/[0-9]*/mountinfo; grep md127 /proc/self/mountinfo; ls /sys/block/md127/holders; journalctl -n 15 --no-pager").CombinedOutput()
			t.Fatalf("%v\n%s", err, out)
		}
		l, m, _ = look()
		if len(l) != 0 {
			t.Fatalf("still there: %+v", l)
		}
		b, _ := os.ReadFile("/etc/fstab")
		if strings.Contains(string(b), "/mnt/aspectra") {
			t.Fatalf("fstab %s", b)
		}
		_, err := f.CreateArray(ctx, []Disk{m["vdb"], m["vdc"], m["vdd"]}, "gross", 1)
		must(err)
		if x := settle("ok"); x.Level != "raid5" || x.Name != "gross" {
			t.Fatalf("%+v", x)
		}
	}
	os.WriteFile("/dev/console", []byte("STEP "+step+" OK\n"), 0)
}

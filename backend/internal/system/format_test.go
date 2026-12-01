package system

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDiskUse(t *testing.T) {
	sys := Disk{Name: "vda", Type: "disk", Children: []Disk{{Name: "vda1", Type: "part", Mountpoint: "/boot/efi"}, {Name: "vda2", Type: "part", Mountpoint: "/"}}}
	swap := Disk{Name: "vdb", Type: "disk", Children: []Disk{{Name: "vdb1", Type: "part", Mountpoint: "[SWAP]"}}}
	busy := Disk{Name: "sdb", Type: "disk", Children: []Disk{{Name: "sdb1", Type: "part", Mountpoint: "/media/usb"}}}
	ours := Disk{Name: "sdc", Type: "disk", Size: 1 << 40, Children: []Disk{{Name: "sdc1", Type: "part", Mountpoint: "/mnt/aspectra/daten"}}}
	empty := Disk{Name: "nvme1n1", Type: "disk", Size: 1 << 40}
	for _, c := range []struct {
		d  Disk
		ok bool
	}{{sys, false}, {swap, false}, {busy, false}, {ours, true}, {empty, true}, {Disk{Name: "sr0", Type: "rom"}, false}, {Disk{Name: "vda2", Type: "part"}, false}} {
		if ok, why := DiskUse(c.d); ok != c.ok {
			t.Errorf("%s: %v %s", c.d.Name, ok, why)
		}
	}
}

func TestFormat(t *testing.T) {
	dir := t.TempDir()
	fstab := filepath.Join(dir, "fstab")
	os.WriteFile(fstab, []byte("UUID=root / ext4 defaults 0 1\nUUID=old /mnt/aspectra/alt ext4 defaults,nofail 0 2\n"), 0o644)
	var calls []string
	f := &Formatter{Fstab: fstab, Root: filepath.Join(dir, "mnt"), Log: func(string, ...any) {},
		Run: func(ctx context.Context, _ time.Duration, name string, args ...string) (string, error) {
			calls = append(calls, name+" "+strings.Join(args, " "))
			if name == "blkid" {
				return "1234-abcd-5678\n", nil
			}
			return "", nil
		}}
	disk := Disk{Name: "nvme1n1", Type: "disk", Size: 1 << 40, Children: []Disk{{Name: "nvme1n1p1", Type: "part", Mountpoint: "/mnt/aspectra/alt"}}}
	f.Root = "/mnt/aspectra" // mounts() looks for the real root
	if _, err := f.Format(context.Background(), disk, "Daten!"); err == nil {
		t.Error("bad name accepted")
	}
	f.Root = filepath.Join(dir, "mnt")
	path, err := f.Format(context.Background(), disk, "daten")
	if err != nil {
		t.Fatal(err)
	}
	all := strings.Join(calls, "\n")
	for _, want := range []string{"umount /mnt/aspectra/alt", "wipefs --all --force /dev/nvme1n1", "parted --script /dev/nvme1n1 mklabel gpt mkpart daten ext4 1MiB 100%", "mkfs.ext4 -F -q -L daten /dev/nvme1n1p1", "mount " + path} {
		if !strings.Contains(all, want) {
			t.Errorf("missing %q in\n%s", want, all)
		}
	}
	b, _ := os.ReadFile(fstab)
	if strings.Contains(string(b), "/mnt/aspectra/alt") || !strings.Contains(string(b), "UUID=1234-abcd-5678 "+path+" ext4 defaults,nofail") || !strings.Contains(string(b), "UUID=root / ext4") {
		t.Errorf("fstab:\n%s", b)
	}
	if _, err := f.Format(context.Background(), Disk{Name: "vda", Type: "disk", Children: []Disk{{Name: "vda2", Mountpoint: "/"}}}, "x"); err == nil {
		t.Error("system disk formatted")
	}
	if p := partition("/dev/sdb"); p != "/dev/sdb1" {
		t.Error(p)
	}
}

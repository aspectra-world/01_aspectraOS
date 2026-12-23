package system

// Formatting an additional disk: a whole disk becomes one ext4 partition,
// mounted for good under /mnt/aspectra/<name> (by UUID, nofail). The disks
// aspectraOS itself runs from are never offered.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const MountRoot = "/mnt/aspectra"

// systemMounts: a disk with one of these mounted (on any partition) carries the system.
var systemMounts = []string{"/", "/boot", "/boot/efi", "[SWAP]", "/usr", "/var", "/opt", "/home", "/srv", "/run/live/medium", "/var/lib/aspectra", "/var/lib/docker"}

// DiskUse: whether a disk may be formatted, and why not.
func DiskUse(d Disk) (formattable bool, reason string) {
	if d.Type != "disk" || d.Size == 0 {
		return false, "Kein ganzes Laufwerk"
	}
	var walk func(x Disk) string
	walk = func(x Disk) string {
		mp := x.Mountpoint
		if strings.HasPrefix(x.Type, "raid") || mdRe.MatchString(x.Name) {
			if strings.HasPrefix(mp, MountRoot+"/") {
				return "Gehört zum Verbund „" + filepath.Base(mp) + "“"
			}
			if mp == "" && len(x.Children) == 0 {
				return "Gehört zum Verbund „" + x.Name + "“"
			}
		}
		for _, s := range systemMounts {
			if mp == s || (s != "/" && strings.HasPrefix(mp, s+"/")) {
				return "Auf diesem Laufwerk läuft aspectraOS"
			}
		}
		if mp != "" && !strings.HasPrefix(mp, MountRoot+"/") {
			return "Ist unter " + mp + " eingehängt"
		}
		for _, c := range x.Children {
			if r := walk(c); r != "" {
				return r
			}
		}
		return ""
	}
	if r := walk(d); r != "" {
		return false, r
	}
	return true, ""
}

func mounts(d Disk) []string {
	var out []string
	if strings.HasPrefix(d.Mountpoint, MountRoot+"/") {
		out = append(out, d.Mountpoint)
	}
	for _, c := range d.Children {
		out = append(out, mounts(c)...)
	}
	return out
}

var labelRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,15}$`)

// Formatter does the work; Run and Fstab are replaceable in tests.
type Formatter struct {
	Run   func(ctx context.Context, timeout time.Duration, name string, args ...string) (string, error)
	Fstab string
	Root  string // mount root, MountRoot by default
	Log   func(format string, a ...any)
}

func partition(disk string) string {
	if last := disk[len(disk)-1]; last >= '0' && last <= '9' {
		return disk + "p1" // nvme0n1p1, mmcblk0p1
	}
	return disk + "1"
}

// Format erases disk d and mounts the new file system as name. Returns the mount path.
func (f *Formatter) Format(ctx context.Context, d Disk, name string) (string, error) {
	if ok, why := DiskUse(d); !ok {
		return "", errors.New(why)
	}
	target, err := f.target(name, mounts(d))
	if err != nil {
		return "", err
	}
	dev := "/dev/" + d.Name
	if err := f.free(ctx, d); err != nil {
		return "", err
	}
	for _, c := range d.Children { // signatures of what was there before
		f.run(ctx, time.Minute, "wipefs", "--all", "--force", "/dev/"+c.Name)
	}
	steps := [][]string{
		{"wipefs", "--all", "--force", dev},
		{"parted", "--script", dev, "mklabel", "gpt", "mkpart", name, "ext4", "1MiB", "100%"},
		{"udevadm", "settle"},
		{"mkfs.ext4", "-F", "-q", "-L", name, partition(dev)},
	}
	for _, s := range steps {
		if err := f.run(ctx, 10*time.Minute, s[0], s[1:]...); err != nil {
			return "", err
		}
	}
	return target, f.mountForGood(ctx, partition(dev), target, "10s")
}

// target is the mount path for name; own are mounts that are about to go.
func (f *Formatter) target(name string, own []string) (string, error) {
	if !labelRe.MatchString(name) {
		return "", errors.New("Name: 1–16 Zeichen, a–z, 0–9 und -")
	}
	root := f.Root
	if root == "" {
		root = MountRoot
	}
	target := filepath.Join(root, name)
	if _, err := os.Stat(target); err == nil && !containsStr(own, target) {
		if entries, _ := os.ReadDir(target); len(entries) > 0 {
			return "", errors.New("Unter diesem Namen ist schon ein anderes Laufwerk eingehängt")
		}
	}
	return target, nil
}

// mountForGood mounts dev at target now and at every start.
func (f *Formatter) mountForGood(ctx context.Context, dev, target, wait string) error {
	uuid, err := f.Run(ctx, time.Minute, "blkid", "-s", "UUID", "-o", "value", dev)
	uuid = strings.TrimSpace(uuid)
	if err != nil || !regexp.MustCompile(`^[0-9a-fA-F-]{8,64}$`).MatchString(uuid) {
		return errors.New("Neue Partition hat keine UUID")
	}
	if err := os.MkdirAll(target, 0o775); err != nil {
		return err
	}
	if err := f.dropFstab(target); err != nil {
		return err
	}
	line := fmt.Sprintf("UUID=%s %s ext4 defaults,nofail,x-systemd.device-timeout=%s 0 2\n", uuid, target, wait)
	fh, err := os.OpenFile(f.Fstab, os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0o644)
	if err != nil {
		return err
	}
	_, err = fh.WriteString(line)
	fh.Close()
	if err != nil {
		return err
	}
	f.Log("fstab: %s", strings.TrimSpace(line))
	f.run(ctx, time.Minute, "systemctl", "daemon-reload")
	if err := f.run(ctx, time.Minute, "mount", target); err != nil {
		return err
	}
	f.run(ctx, time.Minute, "chmod", "0775", target)
	return nil
}

// dropFstab removes the line mounting path (aspectraOS' own mounts only).
func (f *Formatter) dropFstab(path string) error {
	b, err := os.ReadFile(f.Fstab)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var keep []string
	for _, l := range strings.Split(strings.TrimRight(string(b), "\n"), "\n") {
		if fs := strings.Fields(l); len(fs) >= 2 && fs[1] == path && !strings.HasPrefix(l, "#") {
			continue
		}
		keep = append(keep, l)
	}
	return os.WriteFile(f.Fstab, []byte(strings.Join(keep, "\n")+"\n"), 0o644)
}

func containsStr(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

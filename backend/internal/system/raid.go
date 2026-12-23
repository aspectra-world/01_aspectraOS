package system

// Disks joined to an array (Linux md): the data survives a dead disk. Two disks
// mirror each other, three and more use parity. On top is the same ext4 as on
// single disks, so shares, apps and backups see no difference.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

type ArrayMember struct {
	Part  string `json:"part"`  // sdb1
	Disk  string `json:"disk"`  // sdb
	State string `json:"state"` // ok | faulty | spare (being filled)
}

type Array struct {
	Dev       string        `json:"dev"`   // md127
	Name      string        `json:"name"`  // "daten", else the device
	Level     string        `json:"level"` // raid1, raid5, raid6 …
	Mount     string        `json:"mount"`
	Size      uint64        `json:"size"`
	Used      uint64        `json:"used"`
	Disks     int           `json:"disks"`     // how many belong to it
	Missing   int           `json:"missing"`   // how many of them are gone or broken
	Tolerates int           `json:"tolerates"` // how many more may fail now
	State     string        `json:"state"`     // ok | syncing | degraded | failed
	Percent   int           `json:"percent"`   // of the sync
	Members   []ArrayMember `json:"members"`
	component uint64        // bytes used of each disk
}

var mdRe = regexp.MustCompile(`^md\d{1,4}$`)

func RaidInstalled() bool {
	_, err := exec.LookPath("mdadm")
	if err != nil {
		_, err = os.Stat("/usr/sbin/mdadm")
	}
	return err == nil
}

// Arrays reads the kernel's view; sys is /sys.
func Arrays(sys string, disks []Disk) []Array {
	out := []Array{}
	dirs, _ := filepath.Glob(filepath.Join(sys, "block", "md*"))
	for _, dir := range dirs {
		read := func(f string) string {
			b, _ := os.ReadFile(filepath.Join(dir, "md", f))
			return strings.TrimSpace(string(b))
		}
		a := Array{Dev: filepath.Base(dir), Level: read("level"), State: "ok", Members: []ArrayMember{}}
		if !mdRe.MatchString(a.Dev) {
			continue
		}
		a.Name = a.Dev
		a.Disks, _ = strconv.Atoi(strings.Fields(read("raid_disks") + " 0")[0])
		kb, _ := strconv.ParseUint(read("component_size"), 10, 64)
		a.component = kb * 1024
		good := 0
		devs, _ := filepath.Glob(filepath.Join(dir, "md", "dev-*"))
		if len(devs) == 0 && a.Disks == 0 {
			continue // left over after stopping
		}
		for _, d := range devs {
			part := strings.TrimPrefix(filepath.Base(d), "dev-")
			m := ArrayMember{Part: part, Disk: diskOf(disks, part), State: "spare"}
			b, _ := os.ReadFile(filepath.Join(d, "state"))
			switch st := string(b); {
			case strings.Contains(st, "faulty"):
				m.State = "faulty"
			case strings.Contains(st, "in_sync"):
				m.State = "ok"
				good++
			}
			a.Members = append(a.Members, m)
		}
		if md := findDisk(disks, a.Dev); md != nil {
			a.Mount, a.Size, a.Used = md.Mountpoint, md.Size, md.FSUsed
			if strings.HasPrefix(a.Mount, MountRoot+"/") {
				a.Name = filepath.Base(a.Mount)
			}
		}
		if a.Missing = a.Disks - good; a.Missing < 0 {
			a.Missing = 0
		}
		most := map[string]int{"raid1": a.Disks - 1, "raid4": 1, "raid5": 1, "raid6": 2, "raid10": 1}[a.Level]
		a.Tolerates = max(most-a.Missing, 0)
		action := read("sync_action")
		if done, of, ok := strings.Cut(read("sync_completed"), "/"); ok {
			x, _ := strconv.ParseFloat(strings.TrimSpace(done), 64)
			y, _ := strconv.ParseFloat(strings.TrimSpace(of), 64)
			if y > 0 {
				a.Percent = int(x * 100 / y)
			}
		}
		switch {
		case a.Missing > most || read("array_state") == "inactive":
			a.State = "failed"
		case action == "recover" || action == "resync":
			a.State = "syncing"
		case a.Missing > 0:
			a.State = "degraded"
		}
		out = append(out, a)
	}
	return out
}

func findDisk(l []Disk, name string) *Disk {
	for i := range l {
		if l[i].Name == name {
			return &l[i]
		}
		if d := findDisk(l[i].Children, name); d != nil {
			return d
		}
	}
	return nil
}

func diskOf(l []Disk, part string) string {
	for _, d := range l {
		if d.Name == part || findDisk(d.Children, part) != nil {
			return d.Name
		}
	}
	return ""
}

func (f *Formatter) run(ctx context.Context, timeout time.Duration, name string, args ...string) error {
	f.Log("$ %s %s", name, strings.Join(args, " "))
	out, err := f.Run(ctx, timeout, name, args...)
	if err != nil {
		if s := strings.TrimSpace(out); s != "" {
			f.Log("%s", s)
		}
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}

// free unmounts what aspectraOS mounted from d.
func (f *Formatter) free(ctx context.Context, d Disk) error {
	inUse := errors.New("Das Laufwerk wird gerade benutzt – Apps, VMs und Freigaben, die darauf liegen, vorher beenden")
	for _, h := range holders(d) {
		if h.path != h.host { // a container works with it under its own path
			return inUse
		}
	}
	for _, mp := range mounts(d) {
		// fstab first: systemd mounts what it still knows again at the next change of the device
		before, _ := os.ReadFile(f.Fstab)
		if err := f.dropFstab(mp); err != nil {
			return err
		}
		f.run(ctx, time.Minute, "systemctl", "daemon-reload")
		if err := f.run(ctx, time.Minute, "umount", mp); err != nil {
			os.WriteFile(f.Fstab, before, 0o644)
			f.run(ctx, time.Minute, "systemctl", "daemon-reload")
			return inUse
		}
	}
	// services with their own view of the file system (systemd-logind …) keep a
	// copy of the mount, and with it the disk
	for _, h := range holders(d) {
		f.run(ctx, time.Minute, "nsenter", "--target", h.pid, "--mount", "--", "umount", h.path)
	}
	return nil
}

// prepare erases d and leaves one partition for an array.
func (f *Formatter) prepare(ctx context.Context, d Disk) (string, error) {
	dev := "/dev/" + d.Name
	// signatures inside old partitions first: an old array would wake up as
	// soon as the new partition begins at the same place
	for _, c := range d.Children {
		f.run(ctx, time.Minute, "wipefs", "--all", "--force", "/dev/"+c.Name)
	}
	part := partition(dev)
	for _, s := range [][]string{
		{"wipefs", "--all", "--force", dev},
		// a little room at the end: a replacement of the "same" size is often some MB smaller
		{"parted", "--script", "--", dev, "mklabel", "gpt", "mkpart", "aspectra-raid", "1MiB", "-100MiB", "set", "1", "raid", "on"},
		{"udevadm", "settle"},
		{"wipefs", "--all", "--force", part},
	} {
		if err := f.run(ctx, 10*time.Minute, s[0], s[1:]...); err != nil {
			return "", err
		}
	}
	return part, nil
}

const minMember = 1 << 30

// CreateArray erases the disks and joins them. tolerate = how many may fail.
func (f *Formatter) CreateArray(ctx context.Context, disks []Disk, name string, tolerate int) (string, error) {
	n := len(disks)
	level := ""
	switch {
	case n == 2 && tolerate == 1:
		level = "1"
	case n >= 3 && n <= 16 && tolerate == 1:
		level = "5"
	case n >= 4 && n <= 16 && tolerate == 2:
		level = "6"
	default:
		return "", errors.New("Für einen Verbund braucht es mindestens zwei Laufwerke, für zwei erlaubte Ausfälle vier")
	}
	for i, d := range disks {
		if ok, why := DiskUse(d); !ok {
			return "", fmt.Errorf("%s: %s", d.Name, why)
		}
		if d.Size < minMember {
			return "", fmt.Errorf("%s ist zu klein", d.Name)
		}
		if slices.ContainsFunc(disks[:i], func(x Disk) bool { return x.Name == d.Name }) {
			return "", errors.New("Ein Laufwerk ist doppelt ausgewählt")
		}
	}
	var old []string
	for _, d := range disks {
		old = append(old, mounts(d)...)
	}
	target, err := f.target(name, old)
	if err != nil {
		return "", err
	}
	for _, d := range disks { // all of them, before the first one is erased
		if err := f.free(ctx, d); err != nil {
			return "", err
		}
	}
	if err := f.raidAtBoot(ctx); err != nil {
		return "", err
	}
	args := []string{"--create", "/dev/md/" + name, "--run", "--level=" + level, "--raid-devices=" + strconv.Itoa(n), "--metadata=1.2", "--bitmap=internal", "--name=" + name}
	for _, d := range disks {
		part, err := f.prepare(ctx, d)
		if err != nil {
			return "", err
		}
		args = append(args, part)
	}
	if err := f.run(ctx, 2*time.Minute, "mdadm", args...); err != nil {
		return "", err
	}
	f.run(ctx, time.Minute, "udevadm", "settle")
	if err := f.run(ctx, 30*time.Minute, "mkfs.ext4", "-F", "-q", "-L", name, "/dev/md/"+name); err != nil {
		return "", err
	}
	// aspectra-raid.service waits a while for a missing disk before it starts the array
	return target, f.mountForGood(ctx, "/dev/md/"+name, target, "120s")
}

// ReplaceDisk puts a new disk into the array, for a missing one or for old.
func (f *Formatter) ReplaceDisk(ctx context.Context, a Array, d Disk, old string) error {
	if ok, why := DiskUse(d); !ok {
		return errors.New(why)
	}
	if a.State == "failed" {
		return errors.New("Zu viele Laufwerke des Verbunds sind ausgefallen – er lässt sich so nicht mehr retten")
	}
	if a.State == "syncing" {
		return errors.New("Der Verbund gleicht gerade noch Daten ab – bitte danach")
	}
	if need := a.component + 103<<20; d.Size < need {
		return errors.New("Das neue Laufwerk ist kleiner als die bisherigen")
	}
	from := ""
	if a.Missing == 0 {
		for _, m := range a.Members {
			if m.Disk == old && old != "" && m.State == "ok" {
				from = "/dev/" + m.Part
			}
		}
		if from == "" {
			return errors.New("Bitte auswählen, welches Laufwerk ersetzt wird")
		}
	}
	if err := f.free(ctx, d); err != nil {
		return err
	}
	part, err := f.prepare(ctx, d)
	if err != nil {
		return err
	}
	md := "/dev/" + a.Dev
	f.Run(ctx, time.Minute, "mdadm", "--manage", md, "--remove", "failed")
	f.Run(ctx, time.Minute, "mdadm", "--manage", md, "--remove", "detached")
	if err := f.run(ctx, 2*time.Minute, "mdadm", "--manage", md, "--add", part); err != nil {
		return err
	}
	if from != "" { // copies first, the old disk leaves afterwards: never without protection
		return f.run(ctx, 2*time.Minute, "mdadm", "--manage", md, "--replace", from, "--with", part)
	}
	return nil
}

// DissolveArray ends an array; its data is gone and the disks are free again.
func (f *Formatter) DissolveArray(ctx context.Context, a Array, disks []Disk) error {
	if md := findDisk(disks, a.Dev); md != nil {
		for _, s := range systemMounts {
			if md.Mountpoint == s {
				return errors.New("Auf diesem Verbund läuft aspectraOS")
			}
		}
		if md.Mountpoint != "" && !strings.HasPrefix(md.Mountpoint, MountRoot+"/") {
			return errors.New("Ist unter " + md.Mountpoint + " eingehängt")
		}
		if len(md.Children) > 0 {
			return errors.New("Der Verbund wird anderweitig benutzt")
		}
		if err := f.free(ctx, *md); err != nil {
			return err
		}
	}
	// udev looks at the device once more after the unmount and holds it for a moment
	var err error
	for i := 0; i < 10; i++ {
		f.Run(ctx, time.Minute, "udevadm", "settle")
		if err = f.run(ctx, time.Minute, "mdadm", "--stop", "/dev/"+a.Dev); err == nil {
			break
		}
		time.Sleep(time.Second)
	}
	if err != nil {
		return err
	}
	for _, m := range a.Members {
		f.run(ctx, time.Minute, "mdadm", "--zero-superblock", "/dev/"+m.Part)
		if m.Disk != "" && m.Disk != m.Part {
			f.run(ctx, time.Minute, "wipefs", "--all", "--force", "/dev/"+m.Disk)
		}
	}
	f.run(ctx, time.Minute, "udevadm", "settle")
	return nil
}

type holder struct{ pid, path, host string }

var procRoot = "/proc"

// holders finds every mount of d outside this process' own mount namespace:
// one process each, the path there and the path on the server.
func holders(d Disk) []holder {
	hosts := map[string]string{} // device → mount path on the server
	var walk func(Disk)
	walk = func(x Disk) {
		hosts["/dev/"+x.Name] = x.Mountpoint
		for _, c := range x.Children {
			walk(c)
		}
	}
	walk(d)
	out, seen := []holder{}, map[string]bool{}
	if own, err := os.Readlink(filepath.Join(procRoot, "1", "ns", "mnt")); err == nil {
		seen[own] = true
	}
	files, _ := filepath.Glob(filepath.Join(procRoot, "[0-9]*", "mountinfo"))
	for _, p := range files {
		dir := filepath.Dir(p)
		ns, err := os.Readlink(filepath.Join(dir, "ns", "mnt"))
		if err != nil || seen[ns] {
			continue
		}
		seen[ns] = true
		b, _ := os.ReadFile(p)
		for _, l := range strings.Split(string(b), "\n") {
			// 36 35 98:0 / /mnt/x rw,noatime shared:1 - ext4 /dev/sdb1 rw
			left, right, ok := strings.Cut(l, " - ")
			fs, src := strings.Fields(left), strings.Fields(right)
			if !ok || len(fs) < 5 || len(src) < 2 {
				continue
			}
			if host, mine := hosts[src[1]]; mine {
				out = append(out, holder{filepath.Base(dir), fs[4], host})
			}
		}
	}
	return out
}

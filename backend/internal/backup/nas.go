package backup

// Network shares (SMB and NFS) as backup target. aspectraOS mounts the share
// itself, only while it is needed: outside a backup nothing on the server –
// also no malware – can reach the backups through a mounted folder.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
)

// DefaultMount is where the share is mounted while in use.
const DefaultMount = "/mnt/aspectra-backup"

// HostExec runs a command in the host's mount namespace (system.RunHost).
type HostExec func(ctx context.Context, timeout time.Duration, name string, args ...string) (string, error)

var (
	hostRe = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9.-]{0,251}[A-Za-z0-9])?$`)
	smbRe  = regexp.MustCompile(`^[\p{L}\p{N}_.$][^/\\:*?"<>|,\x00-\x1f]{0,79}$`)
	nfsRe  = regexp.MustCompile(`^/[A-Za-z0-9._/ -]{0,200}$`)
	nasMu  sync.Mutex
)

func isNAS(t Target) bool { return t.Type == "smb" || t.Type == "nfs" }

func hasTool(names ...string) bool {
	for _, n := range names {
		if _, err := exec.LookPath(n); err != nil {
			if _, err := os.Stat("/usr/sbin/" + n); err != nil {
				return false
			}
		}
	}
	return true
}

// NASReady: the programs to mount network shares are installed.
func NASReady() bool { return hasTool("mount.cifs", "mount.nfs") }

func checkNAS(t *Target) error {
	t.Host = strings.Trim(strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(t.Host), "smb://"), "nfs://"), `/\`)
	if !hostRe.MatchString(t.Host) {
		return errors.New("Bitte die Adresse des NAS angeben, z. B. 192.168.1.20 oder nas.local")
	}
	t.Share = strings.TrimSpace(t.Share)
	if t.Type == "smb" {
		t.Share = strings.Trim(t.Share, `/\`)
		if !smbRe.MatchString(t.Share) {
			return errors.New("Bitte den Namen der Freigabe angeben, z. B. backup (Unterordner gehören ins Feld Ordner)")
		}
		if strings.ContainsAny(t.User+t.Secret, "\r\n\x00") {
			return errors.New("Ungültige Zugangsdaten")
		}
	} else if t.Share = path.Clean(t.Share); !nfsRe.MatchString(t.Share) {
		return errors.New("Bitte den NFS-Pfad angeben, z. B. /volume1/backup")
	}
	p := strings.Trim(t.Path, "/ ")
	if p == "" {
		p = "aspectra-backup"
	}
	if !regexp.MustCompile(`^[\p{L}\p{N}_. /-]{1,200}$`).MatchString(p) || slices.Contains(strings.Split(p, "/"), "..") {
		return errors.New("Ungültiger Ordner")
	}
	t.Path = p
	return nil
}

// slots keep the mounts of the two targets and of a connection test apart
const (
	slotMain = iota
	slotCopy
	slotTest
)

type nasMount struct {
	users int    // open uses of the mounted share
	key   string // which share that is
}

func (s *Service) mountDir(t Target) string {
	d := s.d.MountDir
	if d == "" {
		d = DefaultMount
	}
	return d + [...]string{"", "-2", "-test"}[t.slot]
}

func mounted(dir string) bool {
	b, _ := os.ReadFile("/proc/self/mountinfo")
	for _, l := range strings.Split(string(b), "\n") {
		if f := strings.Fields(l); len(f) > 4 && f[4] == dir {
			return true
		}
	}
	return false
}

func (s *Service) credFile(t Target) string {
	return filepath.Join(s.d.DataDir, fmt.Sprintf("backup-nas%d.cred", t.slot))
}

func (s *Service) writeCred(t Target) error {
	user, domain := t.User, ""
	if d, u, ok := strings.Cut(user, `\`); ok {
		user, domain = u, d
	}
	b := "username=" + user + "\npassword=" + t.Secret + "\n"
	if domain != "" {
		b += "domain=" + domain + "\n"
	}
	os.Remove(s.credFile(t))
	return os.WriteFile(s.credFile(t), []byte(b), 0o600)
}

// mountArgs builds the mount command. "soft" makes a vanished NAS an error
// instead of a process that hangs forever.
func (s *Service) mountArgs(t Target, dir string) []string {
	if t.Type == "nfs" {
		return []string{"-t", "nfs", "-o", "soft,timeo=150,retrans=3,nosuid,nodev,noexec", t.Host + ":" + t.Share, dir}
	}
	o := "guest"
	if t.User != "" {
		o = "credentials=" + s.credFile(t)
	}
	return []string{"-t", "cifs", "-o", o + ",uid=0,gid=0,file_mode=0600,dir_mode=0700,soft,nobrl,nosuid,nodev,noexec", "//" + t.Host + "/" + t.Share, dir}
}

// open makes the target reachable; close must be called when done. Several
// users of the same share share one mount.
func (s *Service) open(ctx context.Context, t Target) (closeFn func(), err error) {
	if !isNAS(t) {
		return func() {}, nil
	}
	if !NASReady() && s.d.Host == nil {
		return nil, errors.New("Zum Einbinden von Netzlaufwerken fehlen Programme (cifs-utils, nfs-common)")
	}
	nasMu.Lock()
	defer nasMu.Unlock()
	key := t.Type + "|" + t.Host + "|" + t.Share + "|" + t.User + "|" + t.Secret
	n := &s.nas[t.slot]
	if n.users > 0 && n.key != key {
		return nil, errors.New("Das bisherige NAS wird gerade noch benutzt – bitte gleich noch einmal versuchen")
	}
	if n.users == 0 {
		if err := s.mount(ctx, t); err != nil {
			return nil, err
		}
		n.key = key
	}
	n.users++
	var once sync.Once
	return func() {
		once.Do(func() {
			nasMu.Lock()
			defer nasMu.Unlock()
			if n.users--; n.users == 0 {
				s.unmount(t)
			}
		})
	}, nil
}

func (s *Service) host() HostExec {
	if s.d.Host != nil {
		return s.d.Host
	}
	return func(ctx context.Context, timeout time.Duration, name string, args ...string) (string, error) {
		ctx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		b, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
		return string(b), err
	}
}

func (s *Service) mount(ctx context.Context, t Target) error {
	dir := s.mountDir(t)
	if mounted(dir) { // left over from a crash
		s.unmount(t)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if t.Type == "smb" {
		if err := s.writeCred(t); err != nil {
			return err
		}
		defer os.Remove(s.credFile(t)) // mount has read it
	}
	out, err := s.host()(ctx, 90*time.Second, "mount", s.mountArgs(t, dir)...)
	if err != nil {
		return errors.New(mountError(t, out+" "+err.Error()))
	}
	// without this check a failed mount would fill the server's own disk
	for i := 0; i < 20; i++ {
		if mounted(dir) {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	s.host()(context.Background(), time.Minute, "umount", dir)
	return errors.New("Das NAS wurde eingebunden, ist aber nicht sichtbar – bitte den Server neu starten")
}

func (s *Service) unmount(t Target) {
	dir := s.mountDir(t)
	for i := 0; i < 5 && mounted(dir); i++ {
		if _, err := s.host()(context.Background(), time.Minute, "umount", dir); err == nil {
			return
		}
		time.Sleep(time.Second)
	}
	if mounted(dir) {
		s.host()(context.Background(), time.Minute, "umount", "-l", dir)
	}
}

// mountError says in plain words what mount(8) reports.
func mountError(t Target, out string) string {
	l := strings.ToLower(out)
	has := func(xs ...string) bool {
		return slices.ContainsFunc(xs, func(x string) bool { return strings.Contains(l, x) })
	}
	where := t.Host + "/" + strings.Trim(t.Share, "/")
	switch {
	case has("error(13)", "permission denied", "access denied", "logon_failure"):
		if t.Type == "nfs" {
			return "Das NAS lässt diesen Server nicht auf " + t.Share + " zugreifen. In der NFS-Freigabe des NAS die IP-Adresse dieses Servers mit Lese- und Schreibrecht eintragen."
		}
		return "Anmeldung am NAS abgelehnt – Benutzername, Passwort und Rechte auf der Freigabe prüfen."
	case has("error(2)", "no such file", "bad_network_name", "does not exist"):
		return "Die Freigabe " + where + " gibt es nicht – Schreibweise prüfen."
	case has("could not resolve", "failed to resolve", "name or service not known"):
		return "Das NAS " + t.Host + " wurde nicht gefunden – am besten die IP-Adresse eintragen."
	case has("error(113)", "error(115)", "error(111)", "error(112)", "timed out", "zeitüberschreitung", "no route", "connection refused", "host is down", "unreachable"):
		return "Das NAS " + t.Host + " antwortet nicht – ist es eingeschaltet und " + map[string]string{"smb": "SMB", "nfs": "NFS"}[t.Type] + " dort aktiviert?"
	case has("error(95)", "not supported"):
		return "Das NAS spricht eine zu alte SMB-Version. Bitte dort SMB 2 oder 3 einschalten."
	case has("unknown filesystem", "bad option", "helper program"):
		return "Zum Einbinden fehlen Programme (cifs-utils, nfs-common) – bitte installieren."
	}
	return "NAS nicht eingebunden: " + strings.TrimSpace(lastLine(out, nil))
}

// TestResult is what the connection test found.
type TestResult struct {
	Free     int64 `json:"free"`     // bytes, 0 = unknown
	Total    int64 `json:"total"`    // bytes
	Existing bool  `json:"existing"` // there is already a backup in this folder
	Readable bool  `json:"readable"` // … and our key opens it
}

// Test checks a target before it is saved: reach it, write, read, delete.
func (s *Service) Test(ctx context.Context, t Target) (TestResult, error) {
	var r TestResult
	c := s.Config()
	c.Target = s.unmask(c, t)
	c.Target.slot = slotTest
	if err := checkTarget(&c.Target); err != nil {
		return r, err
	}
	if c.Target.Type == "" {
		return r, errors.New("Noch kein Backup-Ziel eingerichtet")
	}
	done, err := s.open(ctx, c.Target)
	if err != nil {
		return r, err
	}
	defer done()
	if dir := s.localRepo(c.Target); dir != "" {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return r, fmt.Errorf("Der Ordner lässt sich nicht anlegen – hat der Benutzer Schreibrechte? (%v)", errors.Unwrap(err))
		}
		probe := filepath.Join(dir, ".aspectra-test")
		if err := os.WriteFile(probe, []byte("ok"), 0o600); err != nil {
			return r, fmt.Errorf("Keine Schreibrechte auf dem Ziel (%v)", errors.Unwrap(err))
		}
		b, err := os.ReadFile(probe)
		os.Remove(probe)
		if err != nil || string(b) != "ok" {
			return r, errors.New("Das Ziel speichert Dateien nicht zuverlässig")
		}
		var fs syscall.Statfs_t
		if syscall.Statfs(dir, &fs) == nil {
			r.Free, r.Total = int64(fs.Bavail)*int64(fs.Bsize), int64(fs.Blocks)*int64(fs.Bsize)
		}
		if _, err := os.Stat(filepath.Join(dir, "config")); err != nil {
			return r, nil
		}
		r.Existing = true
	}
	switch out, err := s.restic(ctx, c, nil, "cat", "config"); {
	case err == nil:
		r.Existing, r.Readable = true, true
	case wrongKey(out, err):
		r.Existing = true
	case !r.Existing && noRepo(out, err):
	default:
		return r, errors.New(lastLine(out, err))
	}
	return r, nil
}

// Shares asks a NAS which shares it offers.
func (s *Service) Shares(ctx context.Context, t Target) ([]string, error) {
	t = s.unmask(s.Config(), t)
	t.slot = slotTest
	probe := t
	probe.Share = map[string]string{"smb": "x", "nfs": "/x"}[t.Type]
	if !isNAS(t) {
		return nil, errors.New("Nur für SMB und NFS")
	}
	if err := checkNAS(&probe); err != nil {
		return nil, err
	}
	t.Host = probe.Host
	var out string
	var err error
	list := []string{}
	if t.Type == "nfs" {
		if out, err = s.host()(ctx, 20*time.Second, "showmount", "--no-headers", "-e", t.Host); err != nil {
			return nil, errors.New("Das NAS nennt seine NFS-Freigaben nicht – bitte den Pfad von Hand eintragen")
		}
		for _, l := range strings.Split(out, "\n") {
			if f := strings.Fields(l); len(f) > 0 && nfsRe.MatchString(f[0]) {
				list = append(list, f[0])
			}
		}
		return list, nil
	}
	args := []string{"-g", "-L", "//" + t.Host, "-N"}
	if t.User != "" {
		nasMu.Lock()
		defer nasMu.Unlock()
		if err := s.writeCred(t); err != nil {
			return nil, err
		}
		defer os.Remove(s.credFile(t))
		args = []string{"-g", "-L", "//" + t.Host, "-A", s.credFile(t)}
	}
	if out, err = s.host()(ctx, 20*time.Second, "smbclient", args...); err != nil {
		return nil, errors.New(mountError(t, out+" "+err.Error()))
	}
	for _, l := range strings.Split(out, "\n") {
		if f := strings.Split(strings.TrimSpace(l), "|"); len(f) >= 2 && f[0] == "Disk" && !strings.HasSuffix(f[1], "$") {
			list = append(list, f[1])
		}
	}
	return list, nil
}

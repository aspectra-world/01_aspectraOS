package storage

// Network shares: SMB (Windows, macOS, phones; optionally a Time Machine
// target) and NFS (Linux) for folders on the formatted disks under
// /mnt/aspectra or in /var/lib/aspectra/shares. Everybody signs in with
// their aspectraOS user name and password: Samba cannot read aspectraOS'
// bcrypt hashes, so the Samba password is set whenever aspectraOS sees the
// plain password anyway (sign-in, new user, password change).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"aspectra.local/aspectrad/internal/store"
)

type Share struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"` // shown in the network: \\aspectra\name
	Path        string   `json:"path"`
	SMB         bool     `json:"smb"`
	NFS         bool     `json:"nfs"`
	ReadOnly    bool     `json:"readOnly"`
	Users       []string `json:"users"` // aspectraOS user names; empty = everybody
	Guest       bool     `json:"guest"` // SMB without password (read-only)
	TimeMachine bool     `json:"timeMachine"`
	NFSClients  string   `json:"nfsClients"` // e.g. 192.168.1.0/24
}

type Shares struct {
	St       *store.Store
	Etc      string // "/etc"; tests point elsewhere
	DataDir  string // /var/lib/aspectra
	Hostname func() string
	Run      Runner
	// RunIn runs a command with stdin (smbpasswd); nil = exec
	RunIn func(ctx context.Context, stdin string, name string, args ...string) (string, error)
	// IsInstalled: Samba/NFS present (nil = look for smbd)
	IsInstalled func() bool
	mu          sync.Mutex
}

func (s *Shares) installed() bool {
	if s.IsInstalled != nil {
		return s.IsInstalled()
	}
	return SharingInstalled()
}

const group = "aspectra-share" // owner of shared folders (user and group of the same name)

func SharingInstalled() bool { _, err := exec.LookPath("smbd"); return err == nil }

func (s *Shares) List() []Share {
	out := []Share{}
	json.Unmarshal([]byte(s.St.Setting("shares", "[]")), &out)
	for i := range out {
		if out[i].Users == nil {
			out[i].Users = []string{}
		}
	}
	return out
}

var (
	shareNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,31}$`)
	userRe      = regexp.MustCompile(`^[a-z0-9._-]{2,32}$`)
)

// Roots: where shared folders may live.
func (s *Shares) Roots() []string {
	return []string{"/mnt/aspectra/", filepath.Join(s.DataDir, "shares") + "/"}
}

func (s *Shares) Save(in []Share, known []string) ([]Share, error) {
	if len(in) > 30 {
		return nil, errors.New("Höchstens 30 Freigaben")
	}
	names := map[string]bool{}
	for i := range in {
		x := &in[i]
		x.Name = strings.TrimSpace(x.Name)
		if !shareNameRe.MatchString(x.Name) || slices.Contains([]string{"global", "homes", "printers", "print$", "ipc$"}, strings.ToLower(x.Name)) {
			return nil, fmt.Errorf("„%s“: Name 1–32 Zeichen, A–Z, 0–9, - und _", x.Name)
		}
		if names[strings.ToLower(x.Name)] {
			return nil, fmt.Errorf("Name „%s“ doppelt", x.Name)
		}
		names[strings.ToLower(x.Name)] = true
		if x.ID == "" {
			x.ID = strings.ToLower(x.Name)
		}
		x.Path = filepath.Clean(x.Path)
		ok := false
		for _, r := range s.Roots() {
			if strings.HasPrefix(x.Path+"/", r) && x.Path+"/" != r {
				ok = true
			}
		}
		if !ok || strings.ContainsAny(x.Path, "\"\n\\") {
			return nil, fmt.Errorf("„%s“: Ordner muss auf einer formatierten Platte (/mnt/aspectra/…) oder unter %s liegen", x.Name, filepath.Join(s.DataDir, "shares"))
		}
		if !x.SMB && !x.NFS {
			return nil, fmt.Errorf("„%s“: SMB oder NFS wählen", x.Name)
		}
		for _, u := range x.Users {
			if !slices.Contains(known, u) {
				return nil, fmt.Errorf("„%s“: unbekannter Benutzer %s", x.Name, u)
			}
		}
		if x.Users == nil {
			x.Users = []string{}
		}
		if x.Guest {
			x.ReadOnly = true // guests never write
		}
		if x.TimeMachine && (x.ReadOnly || !x.SMB) {
			return nil, fmt.Errorf("„%s“: Time Machine braucht eine beschreibbare SMB-Freigabe", x.Name)
		}
		if x.NFS {
			x.NFSClients = strings.TrimSpace(x.NFSClients)
			if _, _, err := net.ParseCIDR(x.NFSClients); err != nil {
				return nil, fmt.Errorf("„%s“: NFS-Netz wie 192.168.1.0/24 angeben", x.Name)
			}
		}
	}
	b, _ := json.Marshal(in)
	if err := s.St.SetSetting("shares", string(b)); err != nil {
		return nil, err
	}
	return in, nil
}

func unixName(user string) string { return "aos-" + user }

// SMBConf renders /etc/samba/smb.conf.
func SMBConf(host string, shares []Share) string {
	var b strings.Builder
	fmt.Fprintf(&b, `# Managed by aspectraOS – changes here are overwritten.
[global]
   server string = %s
   netbios name = %s
   workgroup = WORKGROUP
   server role = standalone server
   security = user
   map to guest = Bad User
   username map = /etc/samba/aspectra-users.map
   server min protocol = SMB2_10
   load printers = no
   printing = bsd
   printcap name = /dev/null
   disable spoolss = yes
   vfs objects = catia fruit streams_xattr
   fruit:metadata = stream
   fruit:model = MacSamba
   fruit:posix_rename = yes
   fruit:wipe_intentionally_left_blank_rfork = yes
   fruit:delete_empty_adfiles = yes
   log level = 1
`, host, strings.ToUpper(strings.SplitN(host, ".", 2)[0]))
	for _, x := range shares {
		if !x.SMB {
			continue
		}
		fmt.Fprintf(&b, "\n[%s]\n   path = %s\n   browseable = yes\n", x.Name, x.Path)
		if x.ReadOnly {
			b.WriteString("   read only = yes\n")
		} else {
			b.WriteString("   read only = no\n")
		}
		if x.Guest {
			b.WriteString("   guest ok = yes\n")
		} else if len(x.Users) > 0 {
			us := make([]string, len(x.Users))
			for i, u := range x.Users {
				us[i] = unixName(u)
			}
			fmt.Fprintf(&b, "   valid users = %s\n", strings.Join(us, " "))
		} else {
			fmt.Fprintf(&b, "   valid users = @%s\n", group)
		}
		fmt.Fprintf(&b, "   force user = %s\n   force group = %s\n   create mask = 0664\n   directory mask = 2775\n", group, group)
		if x.TimeMachine {
			b.WriteString("   fruit:time machine = yes\n")
		}
	}
	return b.String()
}

// Exports renders /etc/exports.d/aspectra.exports.
func Exports(shares []Share, uid, gid string) string {
	var b strings.Builder
	b.WriteString("# Managed by aspectraOS – changes here are overwritten.\n")
	for _, x := range shares {
		if !x.NFS {
			continue
		}
		mode := "rw"
		if x.ReadOnly {
			mode = "ro"
		}
		fmt.Fprintf(&b, "\"%s\" %s(%s,sync,no_subtree_check,all_squash,anonuid=%s,anongid=%s)\n", x.Path, x.NFSClients, mode, uid, gid)
	}
	return b.String()
}

func avahiService(shares []Share) string {
	smb, tm := false, ""
	for i, x := range shares {
		smb = smb || x.SMB
		if x.TimeMachine {
			tm += fmt.Sprintf(`<txt-record>dk%d=adVN=%s,adVF=0x82</txt-record>`, i, x.Name)
		}
	}
	if !smb {
		return ""
	}
	out := `<?xml version="1.0" standalone='no'?>
<!DOCTYPE service-group SYSTEM "avahi-service.dtd">
<service-group><name replace-wildcards="yes">%h</name>
<service><type>_smb._tcp</type><port>445</port></service>
<service><type>_device-info._tcp</type><port>0</port><txt-record>model=MacSamba</txt-record></service>`
	if tm != "" {
		out += `<service><type>_adisk._tcp</type><port>9</port><txt-record>sys=waMa=0,adVF=0x100</txt-record>` + tm + `</service>`
	}
	return out + "</service-group>\n"
}

func (s *Shares) run(ctx context.Context, name string, args ...string) error {
	out, err := s.Run(ctx, 2*time.Minute, name, args...)
	if err != nil {
		return fmt.Errorf("%s: %s", name, strings.TrimSpace(out))
	}
	return nil
}

func (s *Shares) ensureGroup(ctx context.Context) (uid, gid string, err error) {
	if _, err := s.Run(ctx, 10*time.Second, "id", "-u", group); err != nil {
		if err := s.run(ctx, "useradd", "--system", "--user-group", "--no-create-home", "--shell", "/usr/sbin/nologin", group); err != nil {
			return "", "", err
		}
	}
	u, _ := s.Run(ctx, 10*time.Second, "id", "-u", group)
	g, _ := s.Run(ctx, 10*time.Second, "id", "-g", group)
	return strings.TrimSpace(u), strings.TrimSpace(g), nil
}

// Apply writes the configuration and starts or stops the services.
func (s *Shares) Apply(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	shares := s.List()
	if !s.installed() && len(shares) > 0 {
		return errors.New("Samba/NFS sind noch nicht installiert")
	}
	uid, gid := "65534", "65534"
	if len(shares) > 0 {
		var err error
		if uid, gid, err = s.ensureGroup(ctx); err != nil {
			return err
		}
	}
	for _, x := range shares {
		if err := os.MkdirAll(x.Path, 0o2775); err != nil {
			return err
		}
		s.run(ctx, "chown", group+":"+group, x.Path)
		s.run(ctx, "chmod", "2775", x.Path)
	}
	host := "aspectra"
	if s.Hostname != nil {
		host = s.Hostname()
	}
	write := func(p, content string) error {
		p = filepath.Join(s.Etc, p)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if content == "" {
			os.Remove(p)
			return nil
		}
		return os.WriteFile(p, []byte(content), 0o644)
	}
	smb, nfs := false, false
	for _, x := range shares {
		smb, nfs = smb || x.SMB, nfs || x.NFS
	}
	{
		if err := write("samba/smb.conf", SMBConf(host, shares)); err != nil {
			return err
		}
		write("exports.d/aspectra.exports", map[bool]string{true: Exports(shares, uid, gid), false: ""}[nfs])
		write("avahi/services/aspectra-smb.service", avahiService(shares))
	}
	toggle := func(on bool, units ...string) {
		for _, u := range units {
			if on {
				s.run(ctx, "systemctl", "enable", "--now", u)
			} else {
				s.run(ctx, "systemctl", "disable", "--now", u)
			}
		}
	}
	if s.installed() {
		toggle(smb, "smbd", "nmbd", "wsdd2")
		if smb {
			s.run(ctx, "smbcontrol", "smbd", "reload-config")
		}
		toggle(nfs, "nfs-server")
		if nfs {
			s.run(ctx, "exportfs", "-ra")
		}
	}
	return nil
}

// SyncUser sets (or creates) the user's Samba account with this password.
func (s *Shares) SyncUser(ctx context.Context, user, password string) error {
	if !s.installed() || !userRe.MatchString(user) {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, _, err := s.ensureGroup(ctx); err != nil {
		return err
	}
	u := unixName(user)
	if _, err := s.Run(ctx, 10*time.Second, "id", "-u", u); err != nil {
		if err := s.run(ctx, "useradd", "--system", "--no-create-home", "--shell", "/usr/sbin/nologin", "--gid", group, u); err != nil {
			return err
		}
	}
	runIn := s.RunIn
	if runIn == nil {
		runIn = execIn
	}
	if out, err := runIn(ctx, password+"\n"+password+"\n", "smbpasswd", "-s", "-a", u); err != nil {
		return fmt.Errorf("smbpasswd: %s", strings.TrimSpace(out))
	}
	if err := s.writeMap(ctx); err != nil {
		return err
	}
	return nil
}

// RemoveUser deletes the Samba account and the system user of a deleted aspectraOS user.
func (s *Shares) RemoveUser(ctx context.Context, user string) {
	if !s.installed() || !userRe.MatchString(user) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	u := unixName(user)
	s.Run(ctx, time.Minute, "smbpasswd", "-x", u)
	s.Run(ctx, time.Minute, "userdel", u)
	s.writeMap(ctx)
}

// writeMap maps the names people type (robin) to the system users (aos-robin).
func (s *Shares) writeMap(ctx context.Context) error {
	pw, err := os.ReadFile(filepath.Join(s.Etc, "passwd"))
	if err != nil {
		return nil
	}
	var b strings.Builder
	b.WriteString("# Managed by aspectraOS\n")
	for _, l := range strings.Split(string(pw), "\n") {
		name, _, _ := strings.Cut(l, ":")
		if after, ok := strings.CutPrefix(name, "aos-"); ok && userRe.MatchString(after) {
			fmt.Fprintf(&b, "%s = %s\n", name, after)
		}
	}
	return os.WriteFile(filepath.Join(s.Etc, "samba/aspectra-users.map"), []byte(b.String()), 0o644)
}

func execIn(ctx context.Context, stdin, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdin = strings.NewReader(stdin)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// Status: are the services running?
func (s *Shares) Status(ctx context.Context) map[string]any {
	active := func(u string) bool {
		out, _ := s.Run(ctx, 5*time.Second, "systemctl", "is-active", u)
		return strings.TrimSpace(out) == "active"
	}
	inst := s.installed()
	return map[string]any{"installed": inst, "smb": inst && active("smbd"), "nfs": inst && active("nfs-server")}
}

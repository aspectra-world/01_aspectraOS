package storage

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"aspectra.local/aspectrad/internal/store"
)

func TestSharesConfigAndUsers(t *testing.T) {
	dir := t.TempDir()
	st, _ := store.Open(filepath.Join(dir, "db"))
	defer st.DB.Close()
	etc := filepath.Join(dir, "etc")
	os.MkdirAll(etc, 0o755)
	os.WriteFile(filepath.Join(etc, "passwd"), []byte("root:x:0:0::/root:/bin/bash\n"), 0o644)
	var mu sync.Mutex
	var calls []string
	users := map[string]bool{}
	s := &Shares{St: st, Etc: etc, DataDir: filepath.Join(dir, "data"), Hostname: func() string { return "aspectra" }, IsInstalled: func() bool { return true },
		Run: func(ctx context.Context, _ time.Duration, name string, args ...string) (string, error) {
			mu.Lock()
			defer mu.Unlock()
			calls = append(calls, name+" "+strings.Join(args, " "))
			switch name {
			case "id":
				u := args[len(args)-1]
				if !users[u] {
					return "id: no such user", errors.New("exit 1")
				}
				return "990\n", nil
			case "useradd":
				u := args[len(args)-1]
				users[u] = true
				f, _ := os.OpenFile(filepath.Join(etc, "passwd"), os.O_APPEND|os.O_WRONLY, 0)
				f.WriteString(u + ":x:990:990::/nonexistent:/usr/sbin/nologin\n")
				f.Close()
			case "systemctl":
				if args[0] == "is-active" {
					return "active\n", nil
				}
			}
			return "", nil
		},
		RunIn: func(ctx context.Context, stdin, name string, args ...string) (string, error) {
			mu.Lock()
			defer mu.Unlock()
			calls = append(calls, name+" "+strings.Join(args, " ")+" <"+strings.ReplaceAll(stdin, "\n", "|"))
			return "", nil
		}}
	known := []string{"robin", "anna"}
	bad := map[string]Share{
		"path":  {Name: "x", Path: "/etc", SMB: true},
		"root":  {Name: "x", Path: "/mnt/aspectra", SMB: true},
		"name":  {Name: "a b", Path: "/mnt/aspectra/daten/a", SMB: true},
		"none":  {Name: "x", Path: "/mnt/aspectra/daten/a"},
		"user":  {Name: "x", Path: "/mnt/aspectra/daten/a", SMB: true, Users: []string{"mallory"}},
		"nfs":   {Name: "x", Path: "/mnt/aspectra/daten/a", NFS: true, NFSClients: "everyone"},
		"tm":    {Name: "x", Path: "/mnt/aspectra/daten/a", SMB: true, ReadOnly: true, TimeMachine: true},
		"magic": {Name: "homes", Path: "/mnt/aspectra/daten/a", SMB: true},
	}
	for name, sh := range bad {
		if _, err := s.Save([]Share{sh}, known); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	filme := filepath.Join(dir, "data", "shares", "Filme")
	in := []Share{
		{Name: "Familie", Path: filepath.Join(dir, "data", "shares", "Familie"), SMB: true},
		{Name: "Filme", Path: filme, SMB: true, NFS: true, Guest: true, NFSClients: "192.168.1.0/24"},
		{Name: "Robin", Path: filepath.Join(dir, "data", "shares", "Robin"), SMB: true, Users: []string{"robin"}, TimeMachine: true},
	}
	s.DataDir = filepath.Join(dir, "data")
	saved, err := s.Save(in, known)
	if err != nil {
		t.Fatal(err)
	}
	if !saved[1].ReadOnly {
		t.Error("guest share writable")
	}
	if err := s.Apply(context.Background()); err != nil {
		t.Fatal(err)
	}
	conf, _ := os.ReadFile(filepath.Join(etc, "samba/smb.conf"))
	for _, want := range []string{"[Familie]", "valid users = @aspectra-share", "[Filme]", "guest ok = yes", "read only = yes", "[Robin]", "valid users = aos-robin", "fruit:time machine = yes", "username map = /etc/samba/aspectra-users.map", "force user = aspectra-share"} {
		if !strings.Contains(string(conf), want) {
			t.Errorf("smb.conf without %q:\n%s", want, conf)
		}
	}
	ex, _ := os.ReadFile(filepath.Join(etc, "exports.d/aspectra.exports"))
	if !strings.Contains(string(ex), "\""+filme+"\" 192.168.1.0/24(ro,sync,no_subtree_check,all_squash,anonuid=990,anongid=990)") || strings.Contains(string(ex), "Familie") {
		t.Errorf("exports:\n%s", ex)
	}
	av, _ := os.ReadFile(filepath.Join(etc, "avahi/services/aspectra-smb.service"))
	if !strings.Contains(string(av), "_adisk._tcp") || !strings.Contains(string(av), "adVN=Robin") {
		t.Errorf("avahi:\n%s", av)
	}
	if fi, err := os.Stat(filme); err != nil || !fi.IsDir() {
		t.Error("folder not created")
	}
	if err := s.SyncUser(context.Background(), "robin", "geheimes-passwort"); err != nil {
		t.Fatal(err)
	}
	m, _ := os.ReadFile(filepath.Join(etc, "samba/aspectra-users.map"))
	if !strings.Contains(string(m), "aos-robin = robin") {
		t.Errorf("map:\n%s", m)
	}
	all := strings.Join(calls, "\n")
	for _, want := range []string{"useradd --system --user-group --no-create-home --shell /usr/sbin/nologin aspectra-share", "useradd --system --no-create-home --shell /usr/sbin/nologin --gid aspectra-share aos-robin",
		"smbpasswd -s -a aos-robin <geheimes-passwort|geheimes-passwort|", "systemctl enable --now smbd", "systemctl enable --now nfs-server", "exportfs -ra"} {
		if !strings.Contains(all, want) {
			t.Errorf("missing %q in\n%s", want, all)
		}
	}
	if err := s.SyncUser(context.Background(), "Bad User", "x"); err != nil {
		t.Error(err)
	}
	// all shares gone: services off, files removed
	s.Save([]Share{}, known)
	calls = nil
	s.Apply(context.Background())
	if all := strings.Join(calls, "\n"); !strings.Contains(all, "systemctl disable --now smbd") || !strings.Contains(all, "systemctl disable --now nfs-server") {
		t.Errorf("not switched off:\n%s", all)
	}
	if _, err := os.Stat(filepath.Join(etc, "exports.d/aspectra.exports")); !os.IsNotExist(err) {
		t.Error("exports left")
	}
}

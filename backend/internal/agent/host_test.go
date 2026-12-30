package agent

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestParseHostSystem(t *testing.T) {
	h, err := parseHostSystem(strings.Split(`@@os Debian GNU/Linux 13 (trixie)
@@kernel 6.12.43+deb13-amd64
@@image 6.12.43+deb13-amd64
@@image 6.12.48+deb13-amd64
Inst libc6 [2.41-12] (2.41-12+deb13u1 Debian:13.2/stable [amd64])
Inst openssl [3.5.1-1] (3.5.1-1+deb13u1 Debian-Security:13/stable-security [amd64])
Inst linux-image-6.12.48+deb13-amd64 (6.12.48-1 Debian:13.2/stable [amd64])
Inst docker-ce [5:28.1.1-1] (5:29.0.0-1 Docker CE:trixie [amd64])
@@end`, "\n"))
	if err != nil || len(h.Packages) != 4 || !h.Docker || !h.Reboot || h.Running || !h.Supported {
		t.Fatalf("%+v %v", h, err)
	}
	if p := h.Packages[1]; p.Name != "openssl" || p.From != "3.5.1-1" || p.To != "3.5.1-1+deb13u1" || !p.Security {
		t.Errorf("%+v", p)
	}
	if p := h.Packages[2]; p.From != "" || p.To != "6.12.48-1" || p.Security {
		t.Errorf("new package: %+v", p)
	}
	if h, err := parseHostSystem([]string{"@@os Alpine", "@@unsupported"}); err != nil || h.Supported {
		t.Errorf("%+v %v", h, err)
	}
	if _, err := parseHostSystem([]string{"@@os Debian", "chroot failed"}); err == nil {
		t.Error("half an answer taken for a whole one")
	}
}

func TestNewerKernel(t *testing.T) {
	for _, c := range []struct {
		run    string
		images []string
		want   bool
	}{
		{"6.1.0-28-amd64", []string{"6.1.0-28-amd64", "6.1.0-30-amd64"}, true},
		{"6.1.0-30-amd64", []string{"6.1.0-28-amd64", "6.1.0-30-amd64"}, false},
		{"6.12.47+rpt-rpi-v8", []string{"6.12.47+rpt-rpi-2712", "6.12.47+rpt-rpi-v8", "6.12.62+rpt-rpi-2712"}, false}, // another kind of Pi
		{"6.12.43+deb13-cloud-amd64", []string{"6.12.43+deb13-cloud-amd64", "6.12.48+deb13-amd64"}, false},
		{"6.10.14-linuxkit", nil, false}, // kernel from elsewhere (container, WSL)
	} {
		if got := newerKernel(c.run, c.images); got != c.want {
			t.Errorf("%s %v: %v", c.run, c.images, got)
		}
	}
}

func TestFollowHost(t *testing.T) {
	p := filepath.Join(t.TempDir(), "log")
	os.WriteFile(p, []byte("eins\nzwei\ndr"), 0o600)
	go func() {
		time.Sleep(20 * time.Millisecond)
		f, _ := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0)
		f.WriteString("ei\n@@exit 0\nnie\n")
		f.Close()
	}()
	var b strings.Builder
	if err := followHost(&b, p, 1, func() bool { return true }, 5*time.Millisecond); err != nil || b.String() != "zwei\ndrei\n@@exit 0\n" {
		t.Errorf("%q %v", b.String(), err)
	}
	// ended without a word (power cut, killed)
	os.WriteFile(p, []byte("eins\n"), 0o600)
	b.Reset()
	followHost(&b, p, 0, func() bool { return false }, time.Millisecond)
	if b.String() != "eins\n@@exit 255\n" {
		t.Errorf("%q", b.String())
	}
}

func TestHostUpdatesNeedPermission(t *testing.T) {
	t.Setenv("AGENT_ALLOW_HOST_UPDATES", "")
	s := &Server{Socket: "/nonexistent", Token: func() string { return "t" }, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	h := s.Handler()
	for _, c := range [][2]string{{"GET", "system"}, {"POST", "upgrade"}, {"GET", "upgrade"}, {"POST", "reboot"}} {
		r := httptest.NewRequest(c[0], "/aspectra/v1/host/"+c[1], nil)
		r.Header.Set("Authorization", "Bearer t")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != http.StatusForbidden {
			t.Errorf("%v: %d", c, w.Code)
		}
	}
	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/aspectra/v1/info", nil)
	r.Header.Set("Authorization", "Bearer t")
	h.ServeHTTP(w, r)
	if !strings.Contains(w.Body.String(), `"host-updates-off"`) {
		t.Error(w.Body.String())
	}
}

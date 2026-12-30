package agent

// Updates of the host's own operating system (Debian, Ubuntu, Raspberry Pi OS).
//
// The agent runs in a container, the packages are the host's. A short-lived
// privileged helper container in the host's PID namespace therefore changes
// into the host's file system and runs one of the fixed steps below; nothing
// in them comes from the network. The upgrade itself is a systemd unit of the
// host: it goes on when Docker, and with it this agent, restarts under it.
//
// The owner of the host allows this once with AGENT_ALLOW_HOST_UPDATES=1.

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"aspectra.local/aspectrad/internal/docker"
)

// HostUpdatesAllowed: the host owner opted in.
func HostUpdatesAllowed() bool { return os.Getenv("AGENT_ALLOW_HOST_UPDATES") == "1" }

var ErrHostUpdatesOff = errors.New("Systemupdates sind für diesen Agent nicht freigegeben (Agent mit -e AGENT_ALLOW_HOST_UPDATES=1 starten)")

// HostPackage is one package of the host with a newer version.
type HostPackage struct {
	Name     string `json:"name"`
	From     string `json:"from"`
	To       string `json:"to"`
	Security bool   `json:"security,omitempty"`
}

// HostSystem is the state of the host's operating system.
type HostSystem struct {
	OS        string        `json:"os"`
	Kernel    string        `json:"kernel"`
	Supported bool          `json:"supported"` // apt and systemd found
	Packages  []HostPackage `json:"packages"`
	Reboot    bool          `json:"reboot"`  // a restart is due (new kernel or libraries)
	Running   bool          `json:"running"` // an upgrade started here is under way
	Docker    bool          `json:"docker"`  // Docker itself is among the packages: containers restart
	Error     string        `json:"error,omitempty"`
}

const (
	hostUnit   = "aspectra-host-upgrade.service"
	hostLog    = "/var/log/aspectra-host-upgrade.log"
	hostPrefix = "aspectra-agent-host-"
	hostExit   = "@@exit "
)

const hostEnv = "export PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin LC_ALL=C DEBIAN_FRONTEND=noninteractive\n"

// what the helper prints is read by parseHostSystem
const hostCheck = hostEnv + `
. /etc/os-release 2>/dev/null; echo "@@os ${PRETTY_NAME:-Linux}"; echo "@@kernel $(uname -r)"
command -v apt-get >/dev/null && [ -d /run/systemd/system ] || { echo @@unsupported; exit 0; }
systemctl -q is-active ` + hostUnit + ` && echo @@running
ls /boot/vmlinuz-* 2>/dev/null | sort -V | sed 's|^/boot/vmlinuz-|@@image |'
[ -e /run/reboot-required ] && echo @@reboot
if [ "$1" = refresh ]; then E=$(apt-get -o DPkg::Lock::Timeout=60 -o APT::Update::Error-Mode=any -q update 2>&1) || echo "@@error $(echo "$E" | grep '^[EW]:' | head -1 | cut -c4-)"; fi
apt-get -s -o Debug::NoLocking=1 --with-new-pkgs upgrade 2>/dev/null | grep '^Inst '
echo @@end`

const hostUpgrade = hostEnv + `
umask 077; exec >` + hostLog + ` 2>&1 </dev/null
O="-q -o DPkg::Lock::Timeout=300 -o APT::Status-Fd=1 -o Dpkg::Use-Pty=0"
echo "@@step update"
apt-get $O update || { R=$?; echo "` + hostExit + `$R"; exit $R; }
dpkg --configure -a
echo "@@step upgrade"
apt-get $O -y -o Dpkg::Options::=--force-confdef -o Dpkg::Options::=--force-confold --with-new-pkgs upgrade; R=$?
echo "` + hostExit + `$R"; exit $R`

// HostStep runs in the helper container: root of the host's file system, then
// one of the fixed steps. It prints to stdout; the agent reads it.
func HostStep(args []string) error {
	if len(args) == 0 {
		return errors.New("host: step missing")
	}
	if err := syscall.Chroot("/proc/1/root"); err != nil {
		return err
	}
	if err := os.Chdir("/"); err != nil {
		return err
	}
	sh := func(script string, a ...string) error {
		c := exec.Command("/bin/sh", append([]string{"-c", script, "sh"}, a...)...)
		c.Stdout, c.Stderr = os.Stdout, os.Stderr
		return c.Run()
	}
	switch args[0] {
	case "check", "refresh":
		return sh(hostCheck, args[0])
	case "start":
		// without --wait: systemd is reached directly, a host without D-Bus works too
		return sh(hostEnv+`systemctl -q is-active `+hostUnit+` && exit 0
rm -f `+hostLog+`; systemd-run -q --unit=`+hostUnit+` --collect --description="Systemupdate durch aspectraOS" /bin/sh -c "$1"`, hostUpgrade)
	case "follow":
		skip := 0
		if len(args) > 1 {
			skip, _ = strconv.Atoi(args[1])
		}
		return followHost(os.Stdout, hostLog, skip, func() bool {
			c := exec.Command("/bin/sh", "-c", hostEnv+"systemctl -q is-active "+hostUnit)
			return c.Run() == nil
		}, 700*time.Millisecond)
	case "reboot":
		// a moment later, so that the answer still gets out
		return sh(hostEnv + "systemd-run -q --collect --on-active=3 --timer-property=AccuracySec=100ms systemctl --no-block reboot")
	}
	return errors.New("host: unknown step")
}

// followHost prints the upgrade's log from line skip on until it says how it
// ended, or until the unit is gone without a word (then the exit code is 255).
func followHost(w io.Writer, path string, skip int, active func() bool, every time.Duration) error {
	var f *os.File
	var r *bufio.Reader
	line, part := 0, ""
	gone := 0
	for {
		if f == nil {
			if x, err := os.Open(path); err == nil {
				f, r = x, bufio.NewReader(x)
				defer f.Close()
			}
		}
		for r != nil {
			s, err := r.ReadString('\n')
			part += s
			if err != nil {
				break
			}
			if line++; line > skip {
				if _, err := io.WriteString(w, part); err != nil {
					return err
				}
			}
			end := strings.HasPrefix(part, hostExit)
			part = ""
			if end {
				return nil
			}
		}
		// read once more after the unit ended: its last lines may be new
		if active() {
			gone = 0
		} else if gone++; gone > 3 {
			_, err := io.WriteString(w, hostExit+"255\n")
			return err
		}
		time.Sleep(every)
	}
}

var instRe = regexp.MustCompile(`^Inst (\S+) (?:\[([^\]]*)\] )?\((\S+) ?([^\[)]*)`)

// dockerPackages restart Docker, and every container with it, when upgraded.
var dockerPackages = map[string]bool{"docker-ce": true, "docker.io": true, "containerd.io": true, "containerd": true, "runc": true, "moby-engine": true}

func parseHostSystem(lines []string) (HostSystem, error) {
	h := HostSystem{Supported: true, Packages: []HostPackage{}}
	images, ended := []string{}, false
	for _, l := range lines {
		key, val, _ := strings.Cut(l, " ")
		switch key {
		case "@@os":
			h.OS = val
		case "@@kernel":
			h.Kernel = val
		case "@@image":
			images = append(images, val)
		case "@@unsupported":
			h.Supported, ended = false, true
		case "@@running":
			h.Running = true
		case "@@reboot":
			h.Reboot = true
		case "@@error":
			h.Error = "Paketquellen konnten nicht aktualisiert werden: " + val
		case "@@end":
			ended = true
		case "Inst":
			if mm := instRe.FindStringSubmatch(l); mm != nil {
				h.Packages = append(h.Packages, HostPackage{Name: mm[1], From: mm[2], To: mm[3], Security: strings.Contains(strings.ToLower(mm[4]), "security")})
				h.Docker = h.Docker || dockerPackages[mm[1]]
			}
		}
	}
	if !ended {
		return h, errors.New("Der Host hat nicht vollständig geantwortet: " + strings.Join(lines[max(0, len(lines)-3):], " · "))
	}
	h.Reboot = h.Reboot || newerKernel(h.Kernel, images)
	return h, nil
}

var flavourRe = regexp.MustCompile(`^\d[^-]*-(?:\d+-)?(.+)$`)

// newerKernel: a newer kernel of the running one's kind is installed (Debian
// itself leaves no note about that). images are sorted, oldest first.
func newerKernel(running string, images []string) bool {
	kind := func(v string) string {
		if mm := flavourRe.FindStringSubmatch(v); mm != nil {
			return mm[1]
		}
		return ""
	}
	last, found := "", false
	for _, i := range images {
		if kind(i) != "" && kind(i) == kind(running) {
			last = i
			found = found || i == running
		}
	}
	return found && last != running
}

// hostRun starts the helper container for one step and hands its lines to fn.
func (s *Server) hostRun(ctx context.Context, fn func(string) error, args ...string) error {
	if !HostUpdatesAllowed() {
		return ErrHostUpdatesOff
	}
	dc := docker.New(s.Socket)
	var self obj
	if s.Self == "" || dc.Raw(ctx, "GET", docker.V+"/containers/"+url.PathEscape(s.Self)+"/json", nil, nil, &self) != nil {
		return errors.New("Der Agent läuft nicht als Docker-Container")
	}
	helper := obj{"Image": self["Image"], "Cmd": append([]string{"host"}, args...), "User": "0:0", "Labels": obj{"world.aspectra.agent-helper": "1"},
		"HostConfig": obj{"Privileged": true, "PidMode": "host", "NetworkMode": "host", "RestartPolicy": obj{"Name": "no"},
			"LogConfig": obj{"Type": "json-file"}}}
	var created struct{ Id string }
	if err := dc.Raw(ctx, "POST", docker.V+"/containers/create", url.Values{"name": {hostPrefix + randomHex(4)}}, helper, &created); err != nil {
		return fmt.Errorf("Helfer-Container: %w", err)
	}
	defer func() {
		c, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		dc.Raw(c, "DELETE", docker.V+"/containers/"+created.Id, url.Values{"force": {"1"}, "v": {"1"}}, nil, nil)
	}()
	if err := dc.Raw(ctx, "POST", docker.V+"/containers/"+created.Id+"/start", nil, nil, nil); err != nil {
		return fmt.Errorf("Helfer-Container: %w", err)
	}
	if err := dc.Logs(ctx, created.Id, 1_000_000, true, func(_, line string) error {
		if _, l, ok := strings.Cut(line, " "); ok { // Docker's timestamp
			return fn(strings.TrimRight(l, "\r"))
		}
		return nil
	}); err != nil {
		return err
	}
	var st struct{ StatusCode int }
	if err := dc.Raw(ctx, "POST", docker.V+"/containers/"+created.Id+"/wait", nil, nil, &st); err != nil {
		return err
	}
	if st.StatusCode != 0 {
		return fmt.Errorf("Schritt „%s“ auf dem Host fehlgeschlagen (Code %d)", args[0], st.StatusCode)
	}
	return nil
}

// HostSystem asks the host for its updates; refresh reads the package sources first.
func (s *Server) HostSystem(ctx context.Context, refresh bool) (HostSystem, error) {
	step := "check"
	if refresh {
		step = "refresh"
	}
	lines := []string{}
	if err := s.hostRun(ctx, func(l string) error { lines = append(lines, l); return nil }, step); err != nil {
		return HostSystem{}, err
	}
	return parseHostSystem(lines)
}

// hostDo runs a step that says nothing when all went well.
func (s *Server) hostDo(ctx context.Context, step string) error {
	out := []string{}
	err := s.hostRun(ctx, func(l string) error { out = append(out, l); return nil }, step)
	if err != nil && len(out) > 0 {
		return fmt.Errorf("%w: %s", err, strings.Join(out[max(0, len(out)-3):], " · "))
	}
	return err
}

// CleanHostHelpers removes helpers a restart of Docker left behind.
func CleanHostHelpers(ctx context.Context, dc *docker.Client, log *slog.Logger) {
	cs, err := dc.Containers(ctx)
	if err != nil {
		return
	}
	for _, c := range cs {
		if len(c.Names) > 0 && strings.HasPrefix(strings.TrimPrefix(c.Names[0], "/"), hostPrefix) && c.Labels["world.aspectra.agent-helper"] == "1" {
			if err := dc.Raw(ctx, "DELETE", docker.V+"/containers/"+c.ID, url.Values{"force": {"1"}, "v": {"1"}}, nil, nil); err != nil {
				log.Warn("helper container not removed", "err", err)
			}
		}
	}
}

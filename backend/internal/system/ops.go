package system

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"syscall"
	"time"
)

// ErrUnavailable is returned for host operations when aspectrad does not run on
// an aspectraOS host (e.g. in the development container).
var ErrUnavailable = errors.New("Auf diesem Host nicht verfügbar (Entwicklungsmodus)")

type Host struct {
	Managed bool // true on a real aspectraOS installation
	Version string
}

// Run executes a fixed command (never through a shell) with a timeout.
func Run(ctx context.Context, timeout time.Duration, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = append(os.Environ(), "LC_ALL=C", "DEBIAN_FRONTEND=noninteractive")
	out, err := cmd.CombinedOutput()
	if ctx.Err() == context.DeadlineExceeded {
		return string(out), fmt.Errorf("%s: Zeitüberschreitung", name)
	}
	if err != nil {
		return string(out), fmt.Errorf("%s: %v: %s", name, err, lastLines(string(out), 5))
	}
	return string(out), nil
}

// RunHost runs a package command (apt-get, apt-mark) outside aspectrad's systemd
// sandbox. aspectrad.service forbids setuid files (RestrictSUIDSGID) and kernel
// module paths (ProtectKernelModules); dpkg needs both when it upgrades packages
// such as sudo or the kernel. systemd-run starts a transient unit without these
// limits and passes the output back. Without systemd (development) it runs directly.
func RunHost(ctx context.Context, timeout time.Duration, name string, args ...string) (string, error) {
	if _, err := exec.LookPath("systemd-run"); err != nil || !systemdRunning() {
		return Run(ctx, timeout, name, args...)
	}
	full := []string{"--wait", "--pipe", "--collect", "--quiet", "--service-type=exec",
		fmt.Sprintf("--unit=aspectra-pkg-%d", time.Now().UnixNano()),
		fmt.Sprintf("--property=RuntimeMaxSec=%d", int(timeout.Seconds())),
		"--setenv=DEBIAN_FRONTEND=noninteractive", "--setenv=LC_ALL=C",
		"--", name}
	return Run(ctx, timeout+time.Minute, "systemd-run", append(full, args...)...)
}

// RunHostLines is RunHost that also hands each output line to onLine while the
// command runs (for progress); the whole output is returned as with RunHost.
func RunHostLines(ctx context.Context, timeout time.Duration, onLine func(string), name string, args ...string) (string, error) {
	cmdName, cmdArgs, wait := name, args, timeout
	if _, err := exec.LookPath("systemd-run"); err == nil && systemdRunning() {
		cmdName = "systemd-run"
		cmdArgs = append([]string{"--wait", "--pipe", "--collect", "--quiet", "--service-type=exec",
			fmt.Sprintf("--unit=aspectra-pkg-%d", time.Now().UnixNano()),
			fmt.Sprintf("--property=RuntimeMaxSec=%d", int(timeout.Seconds())),
			"--setenv=DEBIAN_FRONTEND=noninteractive", "--setenv=LC_ALL=C",
			"--", name}, args...)
		wait = timeout + time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	cmd := exec.CommandContext(ctx, cmdName, cmdArgs...)
	cmd.Env = append(os.Environ(), "LC_ALL=C", "DEBIAN_FRONTEND=noninteractive")
	pr, pw := io.Pipe()
	cmd.Stdout, cmd.Stderr = pw, pw
	var out strings.Builder
	done := make(chan struct{})
	go func() {
		defer close(done)
		sc := bufio.NewScanner(pr)
		sc.Buffer(make([]byte, 64<<10), 1<<20)
		for sc.Scan() {
			line := sc.Text()
			out.WriteString(line + "\n")
			if onLine != nil {
				onLine(line)
			}
		}
		io.Copy(io.Discard, pr)
	}()
	err := cmd.Run()
	pw.Close()
	<-done
	if ctx.Err() == context.DeadlineExceeded {
		return out.String(), fmt.Errorf("%s: Zeitüberschreitung", name)
	}
	if err != nil {
		return out.String(), fmt.Errorf("%s: %v: %s", name, err, lastLines(out.String(), 5))
	}
	return out.String(), nil
}

func systemdRunning() bool {
	_, err := os.Stat("/run/systemd/system")
	return err == nil
}

func lastLines(s string, n int) string {
	l := strings.Split(strings.TrimSpace(s), "\n")
	if len(l) > n {
		l = l[len(l)-n:]
	}
	return strings.Join(l, " | ")
}

type Info struct {
	Hostname string   `json:"hostname"`
	OS       string   `json:"os"`
	Kernel   string   `json:"kernel"`
	Arch     string   `json:"arch"`
	CPUModel string   `json:"cpuModel"`
	CPUCores int      `json:"cpuCores"`
	IPs      []string `json:"ips"`
	Version  string   `json:"version"`
	Managed  bool     `json:"managed"`
	Timezone string   `json:"timezone"`
}

func (h *Host) Info() Info {
	in := Info{Arch: runtime.GOARCH, CPUCores: runtime.NumCPU(), Version: h.Version, Managed: h.Managed}
	in.Hostname, _ = os.Hostname()
	in.OS = osRelease()
	var u syscall.Utsname
	if syscall.Uname(&u) == nil {
		in.Kernel = utsString(u.Release[:])
	}
	in.CPUModel = cpuModel()
	in.IPs = LocalIPs()
	if tz, err := os.Readlink("/etc/localtime"); err == nil {
		in.Timezone = strings.TrimPrefix(tz, "/usr/share/zoneinfo/")
	}
	return in
}

func utsString[T int8 | uint8](b []T) string {
	var sb strings.Builder
	for _, c := range b {
		if c == 0 {
			break
		}
		sb.WriteByte(byte(c))
	}
	return sb.String()
}

func osRelease() string {
	f, err := os.Open("/etc/os-release")
	if err != nil {
		return "Linux"
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if v, ok := strings.CutPrefix(sc.Text(), "PRETTY_NAME="); ok {
			return strings.Trim(v, `"`)
		}
	}
	return "Linux"
}

func cpuModel() string {
	f, err := os.Open("/proc/cpuinfo")
	if err != nil {
		return ""
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		k, v, ok := strings.Cut(sc.Text(), ":")
		if ok && strings.TrimSpace(k) == "model name" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func LocalIPs() []string {
	out := []string{}
	ifs, _ := net.Interfaces()
	for _, i := range ifs {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 || !physicalIface(i.Name) {
			continue
		}
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			if ipn, ok := a.(*net.IPNet); ok && ipn.IP.To4() != nil {
				out = append(out, ipn.IP.String())
			}
		}
	}
	return out
}

var hostnameRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

func (h *Host) SetHostname(ctx context.Context, name string) error {
	name = strings.ToLower(strings.TrimSpace(name))
	if !hostnameRe.MatchString(name) {
		return errors.New("Ungültiger Hostname (a–z, 0–9, Bindestrich, max. 63 Zeichen)")
	}
	if !h.Managed {
		return ErrUnavailable
	}
	if _, err := Run(ctx, 15*time.Second, "hostnamectl", "set-hostname", name); err != nil {
		return err
	}
	hosts := fmt.Sprintf("127.0.0.1\tlocalhost\n127.0.1.1\t%s %s.local\n::1\tlocalhost ip6-localhost ip6-loopback\n", name, name)
	if err := os.WriteFile("/etc/hosts", []byte(hosts), 0o644); err != nil {
		return err
	}
	Run(ctx, 15*time.Second, "systemctl", "try-restart", "avahi-daemon.service")
	return nil
}

func (h *Host) Power(ctx context.Context, action string) error {
	if action != "reboot" && action != "poweroff" {
		return errors.New("unbekannte Aktion")
	}
	if !h.Managed {
		return ErrUnavailable
	}
	// Delay so the HTTP response reaches the browser first.
	go func() {
		time.Sleep(1500 * time.Millisecond)
		Run(context.Background(), 30*time.Second, "systemctl", action)
	}()
	return nil
}

type Disk struct {
	Name       string `json:"name"`
	Model      string `json:"model"`
	Size       uint64 `json:"size"`
	Type       string `json:"type"`
	Mountpoint string `json:"mountpoint"`
	FSType     string `json:"fstype"`
	FSUsed     uint64 `json:"fsUsed"`
	FSSize     uint64 `json:"fsSize"`
	Children   []Disk `json:"children,omitempty"`
	// whole disks only: may it be formatted for aspectraOS, and why not
	Formattable bool   `json:"formattable"`
	Reason      string `json:"reason,omitempty"`
}

func (h *Host) Disks(ctx context.Context) ([]Disk, error) {
	out, err := Run(ctx, 10*time.Second, "lsblk", "-J", "-b", "-o", "NAME,MODEL,SIZE,TYPE,MOUNTPOINT,FSTYPE,FSUSED,FSSIZE")
	if err != nil {
		return nil, err
	}
	var raw struct {
		Blockdevices []json.RawMessage `json:"blockdevices"`
	}
	if err := json.Unmarshal([]byte(out), &raw); err != nil {
		return nil, err
	}
	res := []Disk{}
	for _, r := range raw.Blockdevices {
		d := parseDisk(r)
		// virtual block devices without media (nbd, ram, zram, loop) are no disks
		if d.Type == "loop" || d.Size == 0 || virtualDisk.MatchString(d.Name) {
			continue
		}
		d.Formattable, d.Reason = DiskUse(d)
		res = append(res, d)
	}
	return res, nil
}

var virtualDisk = regexp.MustCompile(`^(nbd|ram|zram|loop)\d+$`)

func parseDisk(r json.RawMessage) Disk {
	var m map[string]any
	json.Unmarshal(r, &m)
	str := func(k string) string { s, _ := m[k].(string); return strings.TrimSpace(s) }
	num := func(k string) uint64 {
		switch v := m[k].(type) {
		case float64:
			return uint64(v)
		case string:
			var n uint64
			fmt.Sscan(v, &n)
			return n
		}
		return 0
	}
	d := Disk{Name: str("name"), Model: str("model"), Size: num("size"), Type: str("type"),
		Mountpoint: str("mountpoint"), FSType: str("fstype"), FSUsed: num("fsused"), FSSize: num("fssize")}
	if ch, ok := m["children"].([]any); ok {
		for _, c := range ch {
			b, _ := json.Marshal(c)
			d.Children = append(d.Children, parseDisk(b))
		}
	}
	return d
}

// AllowedLogUnits are the only units whose journal can be read from the UI.
var AllowedLogUnits = map[string]bool{"aspectrad": true, "docker": true, "containerd": true, "systemd-networkd": true, "ssh": true, "aspectra-firstboot": true}

func (h *Host) Journal(ctx context.Context, unit string, lines int) (string, error) {
	if !AllowedLogUnits[unit] {
		return "", errors.New("Unit nicht freigegeben")
	}
	if !h.Managed {
		return "", ErrUnavailable
	}
	if lines <= 0 || lines > 2000 {
		lines = 300
	}
	return Run(ctx, 15*time.Second, "journalctl", "-u", unit+".service", "-n", fmt.Sprint(lines), "--no-pager", "-o", "short-iso")
}

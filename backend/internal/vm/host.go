package vm

// What keeps virtual machines running well on the host: clean shutdown with
// the server, restart after a crash, TPM for Windows 11, USB devices, pinned
// machine types, live snapshots, clones, resource use and the log.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"aspectra.local/aspectrad/internal/jobs"
)

const (
	// ShutdownWait: how long a guest may take to shut down when the server does.
	ShutdownWait = 90 * time.Second
	// VirtioISO: the Windows drivers; attached to every Windows VM when present.
	VirtioISO = "virtio-win.iso"
	// VirtioURL: Fedora's stable build of the drivers (the official download).
	VirtioURL = "https://fedorapeople.org/groups/virt/virtio-win/direct-downloads/stable-virtio/virtio-win.iso"
)

// Secure Boot firmware with Microsoft's keys enrolled (Debian's ovmf package).
var (
	OVMFSecCode = "/usr/share/OVMF/OVMF_CODE_4M.ms.fd"
	OVMFSecVars = "/usr/share/OVMF/OVMF_VARS_4M.ms.fd"
	startGap    = 5 * time.Second
	usbRe       = regexp.MustCompile(`^[0-9a-f]{4}:[0-9a-f]{4}$`)
	errTPM      = errors.New("Für TPM und Secure Boot fehlt das Paket swtpm – in den Einstellungen der VM „Installieren“ antippen")
	// QEMU run states in which the guest stands still although its process runs
	pausedStates = map[string]string{
		"io-error": "Angehalten: Die Festplatte des Servers ist voll. Platz schaffen, dann fortsetzen.",
		"paused":   "Angehalten", "internal-error": "Angehalten: Fehler in der Virtualisierung", "guest-panicked": "Das Gastsystem ist abgestürzt",
	}
)

func fileExists(p string) bool { _, err := os.Stat(p); return err == nil }

func diskFree(dir string) int64 {
	var fs syscall.Statfs_t
	if syscall.Statfs(dir, &fs) != nil {
		return 0
	}
	return int64(fs.Bavail) * int64(fs.Bsize)
}

// TPMAvailable: swtpm and the Secure Boot firmware are installed.
func TPMAvailable() bool {
	_, err := exec.LookPath("swtpm")
	return err == nil && fileExists(OVMFSecCode) && fileExists(OVMFSecVars)
}

// helper is this very program; systemd calls it to shut a guest down.
func (s *Service) helper() string {
	if p, err := os.Executable(); err == nil && !strings.ContainsAny(p, " \t%$\"'") {
		return strings.TrimSuffix(p, " (deleted)")
	}
	return "/opt/aspectra/bin/aspectrad"
}

// ShutdownMain is "aspectrad vm-shutdown <dir>", run by systemd when a VM's
// unit is stopped (server shutdown or reboot): it presses the power button and
// waits until the guest is off. systemd ends what is left afterwards.
func ShutdownMain(dir string) int {
	q := filepath.Join(dir, "qmp.sock")
	end := time.Now().Add(ShutdownWait)
	for i := 0; time.Now().Before(end); i++ {
		if i%20 == 0 { // again every 10 s: some guests miss the first press while booting
			if _, err := qmp(q, "system_powerdown"); err != nil {
				return 0 // already off
			}
		} else if _, err := qmp(q, "query-status"); err != nil {
			return 0
		}
		time.Sleep(500 * time.Millisecond)
	}
	fmt.Fprintln(os.Stderr, "Die VM reagiert nicht auf den Ein-/Ausschalter und wird ausgeschaltet")
	return 0
}

// pull switches a VM off at once. QEMU still writes its caches to disk.
func (s *Service) pull(ctx context.Context, id string) error {
	if s.state(ctx, id) == "running" {
		qmp(s.sock(id, "qmp"), "quit")
		for i := 0; i < 40 && s.state(ctx, id) == "running"; i++ {
			time.Sleep(250 * time.Millisecond)
		}
		if s.state(ctx, id) == "running" { // hangs
			s.Exec(ctx, 10*time.Second, "systemctl", "kill", "--signal=SIGKILL", unit(id))
			if out, err := s.Exec(ctx, ShutdownWait+40*time.Second, "systemctl", "stop", unit(id)); err != nil {
				return fmt.Errorf("VM lässt sich nicht ausschalten: %s", strings.TrimSpace(out))
			}
		}
	}
	s.Exec(ctx, 10*time.Second, "systemctl", "stop", tpmUnit(id))
	return nil
}

// ---- machine type ----

var machineRe = regexp.MustCompile(`^pc-q35-\d+\.\d+$`)

func (s *Service) machines(ctx context.Context) string {
	out, err := s.Exec(ctx, 20*time.Second, "qemu-system-x86_64", "-machine", "help")
	if err != nil {
		return ""
	}
	return out
}

// currentMachine is the versioned name behind "q35" (pc-q35-10.0).
func (s *Service) currentMachine(ctx context.Context) string {
	for _, l := range strings.Split(s.machines(ctx), "\n") {
		if i := strings.Index(l, "(alias of "); i > 0 && strings.HasPrefix(l, "q35 ") {
			if m := strings.TrimRight(strings.TrimSpace(l[i+len("(alias of "):]), ")"); machineRe.MatchString(m) {
				return m
			}
		}
	}
	return ""
}

// knowsMachine: old types disappear from QEMU after some years.
func (s *Service) knowsMachine(ctx context.Context, m string) bool {
	all := s.machines(ctx)
	return machineRe.MatchString(m) && (all == "" || strings.Contains(all, "\n"+m+" "))
}

// ---- UEFI variables and TPM ----

func (s *Service) newEFIVars(v VM) error {
	src := OVMFVars
	if v.TPM {
		src = OVMFSecVars
	}
	if err := copyFile(src, filepath.Join(s.vmDir(v.ID), "efivars.fd")); err != nil {
		return fmt.Errorf("UEFI-Firmware fehlt (Paket ovmf): %v", err)
	}
	return nil
}

func tpmUnit(id string) string { return "aspectra-tpm-" + id }

const swtpmRule = "owner /var/lib/aspectra/vms/** rwk,"

// startTPM runs the software TPM of a VM; its state lives next to the disk.
func (s *Service) startTPM(ctx context.Context, id string) error {
	if !TPMAvailable() {
		return errTPM
	}
	// Debian's AppArmor profile only allows libvirt's folders
	if local := "/etc/apparmor.d/local/usr.bin.swtpm"; fileExists("/etc/apparmor.d/usr.bin.swtpm") {
		if b, _ := os.ReadFile(local); !strings.Contains(string(b), swtpmRule) {
			if err := os.WriteFile(local, append(b, []byte("\n# aspectraOS\n"+swtpmRule+"\n")...), 0o644); err == nil {
				s.Exec(ctx, time.Minute, "apparmor_parser", "-r", "/etc/apparmor.d/usr.bin.swtpm")
			}
		}
	}
	dir := filepath.Join(s.vmDir(id), "tpm")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	s.Exec(ctx, 10*time.Second, "systemctl", "stop", tpmUnit(id))
	s.Exec(ctx, 10*time.Second, "systemctl", "reset-failed", tpmUnit(id))
	os.Remove(s.sock(id, "tpm"))
	if out, err := s.Exec(ctx, 20*time.Second, "systemd-run", "--unit="+tpmUnit(id), "--collect", "--quiet", "--property=Restart=always", "--property=RestartSec=1",
		"--", "swtpm", "socket", "--tpm2", "--tpmstate", "dir="+dir+",mode=0600", "--ctrl", "type=unixio,path="+s.sock(id, "tpm")); err != nil {
		return fmt.Errorf("TPM startet nicht: %s", strings.TrimSpace(out))
	}
	for i := 0; i < 50; i++ {
		if fileExists(s.sock(id, "tpm")) {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return errors.New("TPM startet nicht")
}

// ---- USB ----

// USBDevices lists what is plugged into the server, without hubs.
func USBDevices(root string) []USB {
	out := []USB{}
	ents, _ := os.ReadDir(root)
	read := func(dev, f string) string {
		b, _ := os.ReadFile(filepath.Join(root, dev, f))
		return strings.TrimSpace(string(b))
	}
	for _, e := range ents {
		id := read(e.Name(), "idVendor") + ":" + read(e.Name(), "idProduct")
		if !usbRe.MatchString(id) || read(e.Name(), "bDeviceClass") == "09" || slices.ContainsFunc(out, func(u USB) bool { return u.ID == id }) {
			continue
		}
		name := strings.TrimSpace(read(e.Name(), "manufacturer") + " " + read(e.Name(), "product"))
		if name == "" {
			name = "USB-Gerät " + id
		}
		out = append(out, USB{ID: id, Name: name})
	}
	return out
}

// ---- state and use ----

func (s *Service) runState(id string) string {
	raw, err := qmp(s.sock(id, "qmp"), "query-status")
	if err != nil {
		return ""
	}
	var st struct{ Status string }
	json.Unmarshal(raw, &st)
	return st.Status
}

type usageSample struct {
	at   time.Time
	usec int64
	pct  int
}

var cgroupRoot = "/sys/fs/cgroup/system.slice"

// measure reads CPU and memory of a VM from its control group.
func (s *Service) measure(v VM) (cpu int, mem, since int64) {
	dir := filepath.Join(cgroupRoot, unit(v.ID)+".service")
	if b, err := os.ReadFile(filepath.Join(dir, "memory.current")); err == nil {
		mem, _ = strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
	}
	if fi, err := os.Stat(s.sock(v.ID, "qmp")); err == nil {
		since = fi.ModTime().Unix()
	}
	b, err := os.ReadFile(filepath.Join(dir, "cpu.stat"))
	if err != nil {
		return 0, mem, since
	}
	var usec int64
	fmt.Sscanf(string(b), "usage_usec %d", &usec)
	now := time.Now()
	prev, _ := s.usage.Load(v.ID)
	p, ok := prev.(usageSample)
	if ok && now.Sub(p.at) < time.Second { // several browsers ask at once
		return p.pct, mem, since
	}
	if ok && usec >= p.usec {
		cpu = min(100, int(float64(usec-p.usec)/float64(now.Sub(p.at).Microseconds())/float64(max(v.CPUs, 1))*100+0.5))
	}
	s.usage.Store(v.ID, usageSample{now, usec, cpu})
	return cpu, mem, since
}

// LogText returns the last lines QEMU and systemd wrote about a VM.
func (s *Service) LogText(ctx context.Context, id string) (string, error) {
	if _, err := s.load(id); err != nil {
		return "", err
	}
	if s.Exec == nil {
		return "", nil
	}
	out, err := s.Exec(ctx, 20*time.Second, "journalctl", "--no-pager", "--quiet", "-n", "200", "-o", "short-iso", "-u", unit(id), "-u", tpmUnit(id))
	if err != nil {
		return "", errors.New("Protokoll nicht lesbar")
	}
	return out, nil
}

// Watch reports crashed and paused VMs once per incident.
func (s *Service) Watch(ctx context.Context) {
	restarts, bad := map[string]int{}, map[string]string{}
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if s.need() == nil {
				s.watchOnce(ctx, restarts, bad)
			}
		}
	}
}

func (s *Service) watchOnce(ctx context.Context, restarts map[string]int, bad map[string]string) {
	tell := func(v VM, title, body string) {
		if s.Problem != nil {
			s.Problem(v.ID, v.Name, title, body)
		}
		s.publish()
	}
	for _, v := range s.list() {
		st := s.state(ctx, v.ID)
		out, _ := s.Exec(ctx, 5*time.Second, "systemctl", "show", "--property=NRestarts", "--value", unit(v.ID))
		n, _ := strconv.Atoi(strings.TrimSpace(out))
		if last, seen := restarts[v.ID]; seen && n > last && st == "running" {
			tell(v, "VM „"+v.Name+"“ war abgestürzt", "Sie wurde automatisch neu gestartet.")
		}
		restarts[v.ID] = n
		now := ""
		if st == "failed" {
			now = "failed"
		} else if st == "running" {
			if _, busy := s.held.Load(v.ID); !busy {
				if q := s.runState(v.ID); q == "io-error" || q == "internal-error" || q == "guest-panicked" {
					now = q
				}
			}
		}
		if now != "" && now != bad[v.ID] {
			if now == "failed" {
				tell(v, "VM „"+v.Name+"“ läuft nicht mehr", "Sie ist mehrmals abgestürzt und wurde nicht wieder gestartet. Mehr steht im Protokoll der VM.")
			} else {
				tell(v, "VM „"+v.Name+"“ steht still", pausedStates[now])
			}
		}
		bad[v.ID] = now
		if st != "running" && v.TPM {
			s.Exec(ctx, 10*time.Second, "systemctl", "stop", tpmUnit(v.ID))
		}
	}
}

// ---- live snapshots ----

func (s *Service) waitQMP(ctx context.Context, id string) error {
	for i := 0; i < 60 && ctx.Err() == nil; i++ {
		if s.runState(id) != "" {
			return nil
		}
		time.Sleep(250 * time.Millisecond)
	}
	return errors.New("Die VM antwortet nicht")
}

// liveSnapshot runs snapshot-save, -load or -delete in the running QEMU.
func (s *Service) liveSnapshot(ctx context.Context, id, command, name string) error {
	q := s.sock(id, "qmp")
	raw, err := qmp(q, "query-block")
	if err != nil {
		return err
	}
	var devs []struct {
		Device   string `json:"device"`
		Inserted struct {
			Node string `json:"node-name"`
		} `json:"inserted"`
	}
	json.Unmarshal(raw, &devs)
	node := ""
	for _, d := range devs {
		if d.Device == "hd0" {
			node = d.Inserted.Node
		}
	}
	if node == "" {
		return errors.New("Festplatte der VM nicht gefunden")
	}
	const job = "aspectra-snapshot"
	qmpArgs(q, "job-dismiss", map[string]any{"id": job}) // left over from an interrupted run
	args := map[string]any{"job-id": job, "tag": name, "devices": []string{node}}
	if command != "snapshot-delete" {
		args["vmstate"] = node
	}
	if _, err := qmpArgs(q, command, args); err != nil {
		return fmt.Errorf("Snapshot: %v", err)
	}
	misses := 0
	for ctx.Err() == nil {
		time.Sleep(300 * time.Millisecond)
		raw, err := qmp(q, "query-jobs")
		if err != nil { // QEMU is busy writing the memory; only a dead one stays silent
			if misses++; misses > 60 || s.state(ctx, id) != "running" {
				return fmt.Errorf("Snapshot: %v", err)
			}
			continue
		}
		misses = 0
		var list []struct{ ID, Status, Error string }
		json.Unmarshal(raw, &list)
		i := slices.IndexFunc(list, func(j struct{ ID, Status, Error string }) bool { return j.ID == job })
		if i < 0 {
			return errors.New("Snapshot abgebrochen")
		}
		if list[i].Status != "concluded" {
			continue
		}
		qmpArgs(q, "job-dismiss", map[string]any{"id": job})
		if list[i].Error != "" {
			return fmt.Errorf("Snapshot: %s", list[i].Error)
		}
		if st := s.runState(id); st == "paused" || st == "restore-vm" || st == "save-vm" {
			qmp(q, "cont")
		}
		return nil
	}
	return ctx.Err()
}

// ---- clone ----

// Clone copies a switched-off VM under a new name (own MAC address, no snapshots).
func (s *Service) Clone(ctx context.Context, id, name, user string) (jobs.Info, error) {
	if err := s.need(); err != nil {
		return jobs.Info{}, err
	}
	v, err := s.load(id)
	if err != nil {
		return jobs.Info{}, err
	}
	if s.state(ctx, id) == "running" {
		return jobs.Info{}, errors.New("Zum Duplizieren die VM erst herunterfahren")
	}
	if len(s.list()) >= 20 {
		return jobs.Info{}, errors.New("Höchstens 20 virtuelle Maschinen")
	}
	n := v
	n.ID, n.Name, n.MAC, n.Created, n.Autostart, n.USB, n.Ports, n.GPU, n.Moved = newID(), name, newMAC(), time.Now().Unix(), false, nil, nil, nil, ""
	if err := s.validate(&n); err != nil {
		return jobs.Info{}, err
	}
	src := filepath.Join(s.vmDir(id), "disk.qcow2")
	if fi, err := os.Stat(src); err == nil {
		if free := diskFree(s.Dir); free > 0 && free < diskUsage(fi)+(1<<30) {
			return jobs.Info{}, errors.New("Zu wenig Platz auf dem Server für eine Kopie")
		}
	}
	release, err := s.Hold(ctx, id, nil) // it must not start while its disk is read
	if err != nil {
		return jobs.Info{}, err
	}
	dir := s.vmDir(n.ID)
	info, err := s.Jobs.Start("vm-clone", "vm:"+n.ID, "manual", user, func(j *jobs.Job) (err error) {
		ctx := context.Background()
		s.creating.Store(n.ID, true)
		defer func() {
			if err != nil {
				os.RemoveAll(dir)
			}
			s.creating.Delete(n.ID)
			release(ctx)
			s.publish()
		}()
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
		if err := s.store(n); err != nil {
			return err
		}
		s.publish()
		j.Step("Festplatte kopieren", 10)
		if out, err := s.Exec(ctx, 6*time.Hour, "qemu-img", "convert", "-O", "qcow2", src, filepath.Join(dir, "disk.qcow2")); err != nil {
			j.Logf("%s", out)
			return errors.New("Festplatte nicht kopiert")
		}
		if n.Firmware == "uefi" {
			if err := copyFile(filepath.Join(s.vmDir(id), "efivars.fd"), filepath.Join(dir, "efivars.fd")); err != nil {
				return err
			}
		}
		j.Step("Fertig", 100)
		return nil
	})
	if err != nil {
		release(ctx)
	}
	return info, err
}

// PowerDown shuts a VM down for a restore: cleanly if the guest answers within
// two minutes, otherwise at once. It reports whether the VM was running.
func (s *Service) PowerDown(ctx context.Context, id string) (bool, error) {
	if s.Exec == nil || s.state(ctx, id) != "running" {
		return false, nil
	}
	if _, err := qmp(s.sock(id, "qmp"), "system_powerdown"); err == nil {
		for i := 0; i < 120 && ctx.Err() == nil && s.state(ctx, id) == "running"; i++ {
			time.Sleep(time.Second)
		}
	}
	return true, s.pull(ctx, id)
}

// Package vm runs virtual machines with QEMU/KVM next to the containers –
// for example Home Assistant OS, a Windows or a Linux desktop. Every VM is a
// transient systemd unit (aspectra-vm-<id>), so it keeps running while
// aspectrad restarts or updates. aspectrad talks to QEMU through its QMP
// socket (power button, reset), reads the guest's address through the QEMU
// guest agent and passes the screen (VNC on a unix socket) to the browser.
package vm

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"aspectra.local/aspectrad/internal/jobs"
)

type Port struct {
	Host  int    `json:"host"`
	Guest int    `json:"guest"`
	Proto string `json:"proto"` // tcp | udp
}

type VM struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	OS        string `json:"os"` // haos | linux | windows | other
	CPUs      int    `json:"cpus"`
	MemoryMB  int    `json:"memoryMB"`
	DiskGB    int    `json:"diskGB"`
	Firmware  string `json:"firmware"` // uefi | bios
	Net       string `json:"net"`      // bridge | nat | none
	Ports     []Port `json:"ports"`    // nat only
	ISO       string `json:"iso"`      // file in the ISO folder, "" = none
	Autostart bool   `json:"autostart"`
	TPM       bool   `json:"tpm"`     // TPM 2.0 and Secure Boot (Windows 11), UEFI only
	Virtio    bool   `json:"virtio"`  // Windows: fast virtio disk and network (needs the virtio drivers)
	USB       []USB  `json:"usb"`     // USB devices of the server handed to the VM
	GPU       *GPU   `json:"gpu"`     // graphics card of the server handed to the VM
	Machine   string `json:"machine"` // pinned QEMU machine type, set at the first start
	MAC       string `json:"mac"`
	Created   int64  `json:"created"`
	Moved     string `json:"moved"` // now lives on this other server; "" = here
}

// USB is a device of the server, found again by vendor:product.
type USB struct {
	ID   string `json:"id"` // 10c4:ea60
	Name string `json:"name"`
}

type Status struct {
	VM
	State    string `json:"state"`    // running | paused | stopped | creating | failed
	IP       string `json:"ip"`       // from the guest agent, if the guest has one
	DiskUsed int64  `json:"diskUsed"` // bytes on the host
	Snaps    []Snap `json:"snapshots"`
	Backup   bool   `json:"backup"`  // a backup is reading it right now
	CPU      int    `json:"cpu"`     // percent of its cores
	Memory   int64  `json:"memory"`  // bytes it really uses on the host
	Since    int64  `json:"since"`   // running since (unix)
	Problem  string `json:"problem"` // why it is paused or failed
}

type Info struct {
	Available bool       `json:"available"` // QEMU installed
	KVM       bool       `json:"kvm"`       // hardware virtualisation
	Bridge    bool       `json:"bridge"`    // br0 is set up
	Managed   bool       `json:"managed"`
	ISOs      []ISO      `json:"isos"`
	VMs       []Status   `json:"vms"`
	MemoryMB  int        `json:"memoryMB"` // host memory
	CPUs      int        `json:"cpus"`
	FreeMB    int        `json:"freeMB"`    // memory available right now
	DiskFree  int64      `json:"diskFree"`  // bytes free where the VMs live
	TPM       bool       `json:"tpm"`       // swtpm is installed (Windows 11)
	USB       []USB      `json:"usb"`       // devices plugged into the server
	GPUs      []HostGPU  `json:"gpus"`      // its graphics cards
	Receiving *Receiving `json:"receiving"` // waiting for a VM from another server
	IOMMU     bool       `json:"iommu"`     // on: cards can be passed to a VM
}

type ISO struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
}

type Publisher interface{ Publish(typ string, data any) }

type Service struct {
	Dir     string // <data>/vms
	Jobs    *jobs.Manager
	Hub     Publisher
	Log     *slog.Logger
	Managed bool
	Bridge  func() bool
	HTTP    *http.Client
	// Exec runs a host command (systemd-run, systemctl, qemu-img, xz); tests replace it.
	Exec     func(ctx context.Context, timeout time.Duration, name string, args ...string) (string, error)
	HostMem  func() (mb, cpus int)
	HostFree func() int                         // available memory in MB; nil = no check
	Problem  func(id, name, title, body string) // a VM crashed or was paused (events)
	usage    sync.Map                           // id → usageSample
	creating sync.Map                           // id → true while the disk is created
	held     sync.Map                           // id → true while a backup reads the VM
	door     *door                              // open while a VM from another server is awaited
	doorMu   sync.Mutex                         // its own: mu is held for minutes by snapshots
	mu       sync.Mutex
}

var (
	idRe   = regexp.MustCompile(`^[0-9a-f]{8}$`)
	isoRe  = regexp.MustCompile(`^[A-Za-z0-9._ -]{1,80}\.(iso|ISO|img|IMG)$`)
	nameRe = regexp.MustCompile(`^[\p{L}\p{N} ._-]{1,40}$`)
	macRe  = regexp.MustCompile(`^52:54:00(:[0-9a-f]{2}){3}$`)
)

// OVMF (UEFI firmware) from Debian's ovmf package.
var (
	OVMFCode = "/usr/share/OVMF/OVMF_CODE_4M.fd"
	OVMFVars = "/usr/share/OVMF/OVMF_VARS_4M.fd"
)

func (s *Service) isoDir() string           { return filepath.Join(s.Dir, "isos") }
func (s *Service) vmDir(id string) string   { return filepath.Join(s.Dir, id) }
func unit(id string) string                 { return "aspectra-vm-" + id }
func (s *Service) sock(id, n string) string { return filepath.Join(s.vmDir(id), n+".sock") }

func (s *Service) publish() {
	if s.Hub != nil {
		s.Hub.Publish("vms", map[string]bool{"changed": true})
	}
}

func Available() bool {
	_, e1 := exec.LookPath("qemu-system-x86_64")
	_, e2 := exec.LookPath("qemu-img")
	return e1 == nil && e2 == nil
}

func KVM() bool {
	f, err := os.OpenFile("/dev/kvm", os.O_RDWR, 0)
	if err != nil {
		return false
	}
	f.Close()
	return true
}

func (s *Service) load(id string) (VM, error) {
	if !idRe.MatchString(id) {
		return VM{}, errors.New("VM nicht gefunden")
	}
	b, err := os.ReadFile(filepath.Join(s.vmDir(id), "vm.json"))
	if err != nil {
		return VM{}, errors.New("VM nicht gefunden")
	}
	var v VM
	if err := json.Unmarshal(b, &v); err != nil {
		return VM{}, err
	}
	return v, nil
}

// store replaces vm.json in one step: a power cut never leaves half a file.
func (s *Service) store(v VM) error {
	b, _ := json.MarshalIndent(v, "", " ")
	p := filepath.Join(s.vmDir(v.ID), "vm.json")
	f, err := os.OpenFile(p+".tmp", os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return os.Rename(p+".tmp", p)
}

func (s *Service) list() []VM {
	out := []VM{}
	ents, _ := os.ReadDir(s.Dir)
	for _, e := range ents {
		if e.IsDir() && idRe.MatchString(e.Name()) {
			if v, err := s.load(e.Name()); err == nil {
				out = append(out, v)
			}
		}
	}
	slices.SortFunc(out, func(a, b VM) int { return int(a.Created - b.Created) })
	return out
}

func (s *Service) state(ctx context.Context, id string) string {
	if _, ok := s.creating.Load(id); ok {
		return "creating"
	}
	if s.Exec == nil {
		return "stopped"
	}
	out, _ := s.Exec(ctx, 5*time.Second, "systemctl", "is-active", unit(id))
	switch strings.TrimSpace(out) {
	case "active", "activating", "deactivating":
		return "running"
	case "failed":
		return "failed"
	}
	return "stopped"
}

// Info lists VMs, ISO images and what the host can do.
func (s *Service) Info(ctx context.Context) Info {
	in := Info{Available: Available(), KVM: KVM(), Managed: s.Managed, ISOs: s.ISOs(), VMs: []Status{}}
	if s.Bridge != nil {
		in.Bridge = s.Bridge()
	}
	if s.HostMem != nil {
		in.MemoryMB, in.CPUs = s.HostMem()
	}
	if s.HostFree != nil {
		in.FreeMB = s.HostFree()
	}
	in.DiskFree, in.TPM, in.USB = diskFree(s.Dir), TPMAvailable(), USBDevices("/sys/bus/usb/devices")
	in.GPUs, in.IOMMU, in.Receiving = HostGPUs(), IOMMU(), s.receiving()
	for _, v := range s.list() {
		st := Status{VM: v, State: s.state(ctx, v.ID)}
		if fi, err := os.Stat(filepath.Join(s.vmDir(v.ID), "disk.qcow2")); err == nil {
			st.DiskUsed = diskUsage(fi)
		}
		switch st.State {
		case "running":
			if q := s.runState(v.ID); pausedStates[q] != "" {
				st.State, st.Problem = "paused", pausedStates[q]
			} else {
				st.IP = s.guestIP(v.ID)
			}
			st.CPU, st.Memory, st.Since = s.measure(v)
		case "failed":
			st.Problem = "Abgestürzt und nicht wieder angelaufen – mehr steht im Protokoll"
		}
		if st.State != "creating" {
			st.Snaps, _ = s.Snapshots(ctx, v.ID)
		}
		_, st.Backup = s.held.Load(v.ID)
		in.VMs = append(in.VMs, st)
	}
	return in
}

func (s *Service) ISOs() []ISO {
	out := []ISO{}
	ents, _ := os.ReadDir(s.isoDir())
	for _, e := range ents {
		if fi, err := e.Info(); err == nil && !e.IsDir() && isoRe.MatchString(e.Name()) {
			out = append(out, ISO{Name: e.Name(), Size: fi.Size()})
		}
	}
	return out
}

func newID() string {
	b := make([]byte, 4)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func newMAC() string {
	b := make([]byte, 3)
	rand.Read(b)
	return fmt.Sprintf("52:54:00:%02x:%02x:%02x", b[0], b[1], b[2])
}

// validate checks a VM's settings (also when changing a stopped one).
func (s *Service) validate(v *VM) error {
	v.Name = strings.TrimSpace(v.Name)
	if !nameRe.MatchString(v.Name) {
		return errors.New("Name: 1–40 Zeichen (Buchstaben, Ziffern, Leerzeichen, . _ -)")
	}
	if !slices.Contains([]string{"haos", "linux", "windows", "other"}, v.OS) {
		v.OS = "other"
	}
	mem, cpus := 0, 0
	if s.HostMem != nil {
		mem, cpus = s.HostMem()
	}
	if v.CPUs < 1 || (cpus > 0 && v.CPUs > cpus) || v.CPUs > 64 {
		return fmt.Errorf("Prozessorkerne: 1–%d", max(cpus, 1))
	}
	if v.MemoryMB < 256 || (mem > 0 && v.MemoryMB > mem) {
		return fmt.Errorf("Arbeitsspeicher: 256 MB bis %d MB", mem)
	}
	if v.DiskGB < 1 || v.DiskGB > 16384 {
		return errors.New("Festplatte: 1 GB bis 16 TB")
	}
	if v.Firmware != "bios" {
		v.Firmware = "uefi"
	}
	switch v.Net {
	case "bridge", "nat", "none":
	default:
		v.Net = "nat"
	}
	if v.Net != "nat" {
		v.Ports = nil
	}
	if len(v.Ports) > 20 {
		return errors.New("Höchstens 20 Portweiterleitungen")
	}
	for i := range v.Ports {
		p := &v.Ports[i]
		if p.Proto != "udp" {
			p.Proto = "tcp"
		}
		if p.Host < 1024 || p.Host > 65535 || p.Guest < 1 || p.Guest > 65535 {
			return errors.New("Portweiterleitung: Port auf dem Server 1024–65535, in der VM 1–65535")
		}
	}
	if v.ISO != "" {
		if !isoRe.MatchString(v.ISO) {
			return errors.New("Ungültiges ISO-Abbild")
		}
		if _, err := os.Stat(filepath.Join(s.isoDir(), v.ISO)); err != nil {
			return errors.New("ISO-Abbild nicht gefunden")
		}
	}
	if v.OS != "windows" {
		v.Virtio = false // every other system uses virtio anyway
	}
	if v.Firmware != "uefi" || v.OS == "haos" {
		v.TPM = false
	}
	if len(v.USB) > 8 {
		return errors.New("Höchstens 8 USB-Geräte")
	}
	for i := range v.USB {
		if !usbRe.MatchString(v.USB[i].ID) {
			return errors.New("Ungültiges USB-Gerät")
		}
		if n := []rune(v.USB[i].Name); len(n) > 80 {
			v.USB[i].Name = string(n[:80])
		}
	}
	if v.GPU != nil {
		if v.GPU.Addr == "" {
			v.GPU = nil
		} else if !pciRe.MatchString(v.GPU.Addr) || !usbRe.MatchString(v.GPU.ID) {
			return errors.New("Ungültige Grafikkarte")
		} else if n := []rune(v.GPU.Name); len(n) > 80 {
			v.GPU.Name = string(n[:80])
		}
	}
	if !macRe.MatchString(v.MAC) {
		v.MAC = newMAC()
	}
	return nil
}

func (s *Service) need() error {
	if !s.Managed || s.Exec == nil {
		return errors.New("Virtuelle Maschinen gehen nur auf einem installierten aspectraOS")
	}
	if !Available() {
		return errors.New("QEMU ist noch nicht installiert")
	}
	return nil
}

// Create sets up a new VM: an empty disk, or Home Assistant OS downloaded and resized.
func (s *Service) Create(in VM, user string) (jobs.Info, error) {
	if err := s.need(); err != nil {
		return jobs.Info{}, err
	}
	in.ID, in.Created = newID(), time.Now().Unix()
	if in.OS == "haos" {
		in.Firmware, in.ISO = "uefi", ""
		in.DiskGB = max(in.DiskGB, 32)
		in.MemoryMB = max(in.MemoryMB, 2048)
		in.CPUs = max(in.CPUs, 2)
	}
	if err := s.validate(&in); err != nil {
		return jobs.Info{}, err
	}
	if in.TPM && !TPMAvailable() {
		return jobs.Info{}, errTPM
	}
	if len(s.list()) >= 20 {
		return jobs.Info{}, errors.New("Höchstens 20 virtuelle Maschinen")
	}
	if free := diskFree(s.Dir); free > 0 && free < 5<<30 {
		return jobs.Info{}, fmt.Errorf("Auf dem Server sind nur noch %.1f GB frei – für eine VM sollten es mindestens 5 GB sein", float64(free)/(1<<30))
	}
	if err := os.MkdirAll(s.vmDir(in.ID), 0o700); err != nil {
		return jobs.Info{}, err
	}
	if err := s.store(in); err != nil {
		return jobs.Info{}, err
	}
	s.creating.Store(in.ID, true)
	s.publish()
	return s.Jobs.Start("vm-create", "vm:"+in.ID, "manual", user, func(j *jobs.Job) error {
		defer func() { s.creating.Delete(in.ID); s.publish() }()
		ctx := context.Background()
		disk := filepath.Join(s.vmDir(in.ID), "disk.qcow2")
		if in.OS == "haos" {
			if err := s.fetchHAOS(ctx, j, disk); err != nil {
				os.RemoveAll(s.vmDir(in.ID))
				return err
			}
			j.Step("Festplatte vergrößern", 85)
			if out, err := s.Exec(ctx, 5*time.Minute, "qemu-img", "resize", disk, fmt.Sprintf("%dG", in.DiskGB)); err != nil {
				j.Logf("%s", out)
				return err
			}
		} else {
			j.Step("Festplatte anlegen", 40)
			if out, err := s.Exec(ctx, 5*time.Minute, "qemu-img", "create", "-f", "qcow2", disk, fmt.Sprintf("%dG", in.DiskGB)); err != nil {
				j.Logf("%s", out)
				os.RemoveAll(s.vmDir(in.ID))
				return err
			}
		}
		if in.Firmware == "uefi" {
			if err := s.newEFIVars(in); err != nil {
				return err
			}
		}
		j.Logf("VM %s angelegt", in.Name)
		if in.Autostart || in.OS == "haos" {
			j.Step("Starten", 95)
			s.creating.Delete(in.ID)
			return s.Start(ctx, in.ID)
		}
		return nil
	})
}

// fetchHAOS downloads the newest Home Assistant OS image (qcow2.xz) from GitHub.
func (s *Service) fetchHAOS(ctx context.Context, j *jobs.Job, disk string) error {
	j.Step("Neueste Version von Home Assistant OS suchen", 5)
	c := s.HTTP
	if c == nil {
		c = &http.Client{Timeout: 2 * time.Hour}
	}
	nc := *c
	nc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	req, _ := http.NewRequestWithContext(ctx, "GET", "https://github.com/home-assistant/operating-system/releases/latest", nil)
	resp, err := nc.Do(req)
	if err != nil {
		return errors.New("GitHub nicht erreichbar")
	}
	resp.Body.Close()
	loc := resp.Header.Get("Location")
	ver := loc[strings.LastIndex(loc, "/")+1:]
	if !regexp.MustCompile(`^\d+\.\d+(\.\d+)?$`).MatchString(ver) {
		return errors.New("Version von Home Assistant OS nicht gefunden")
	}
	url := fmt.Sprintf("https://github.com/home-assistant/operating-system/releases/download/%s/haos_ova-%s.qcow2.xz", ver, ver)
	j.Logf("Home Assistant OS %s", ver)
	j.Step("Home Assistant OS "+ver+" herunterladen", 10)
	xz := disk + ".xz"
	if err := s.download(ctx, j, url, xz, 10, 70); err != nil {
		return err
	}
	j.Step("Entpacken", 75)
	if out, err := s.Exec(ctx, 20*time.Minute, "xz", "-d", "-f", xz); err != nil {
		j.Logf("%s", out)
		return err
	}
	return nil
}

func (s *Service) download(ctx context.Context, j *jobs.Job, url, dst string, from, to int) error {
	c := s.HTTP
	if c == nil {
		c = &http.Client{Timeout: 6 * time.Hour}
	}
	req, _ := http.NewRequestWithContext(ctx, "GET", url, nil)
	resp, err := c.Do(req)
	if err != nil {
		return errors.New("Download nicht erreichbar")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("Download: Antwort %d", resp.StatusCode)
	}
	f, err := os.Create(dst + ".part")
	if err != nil {
		return err
	}
	pr := &progress{r: resp.Body, total: resp.ContentLength, step: func(p int) {
		j.Step(fmt.Sprintf("Herunterladen (%d %%)", p), from+(to-from)*p/100)
	}}
	_, err = io.Copy(f, pr)
	f.Close()
	if err != nil {
		os.Remove(dst + ".part")
		return errors.New("Download abgebrochen")
	}
	return os.Rename(dst+".part", dst)
}

type progress struct {
	r     io.Reader
	total int64
	n     int64
	last  int
	step  func(int)
}

func (p *progress) Read(b []byte) (int, error) {
	n, err := p.r.Read(b)
	p.n += int64(n)
	if p.total > 0 {
		if pc := int(p.n * 100 / p.total); pc != p.last {
			p.last = pc
			p.step(pc)
		}
	}
	return n, err
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// Args builds the QEMU command line.
func (s *Service) Args(v VM, kvm bool) []string {
	dir := s.vmDir(v.ID)
	a := []string{"qemu-system-x86_64", "-name", v.Name + ",debug-threads=off", "-nodefaults", "-no-user-config",
		"-smp", fmt.Sprintf("%d,sockets=1,cores=%d,threads=1", v.CPUs, v.CPUs), "-m", fmt.Sprint(v.MemoryMB)}
	win := v.OS == "windows"
	machine := v.Machine
	if machine == "" {
		machine = "q35"
	}
	if v.TPM { // Secure Boot keeps its keys in system management mode
		machine += ",smm=on"
		a = append(a, "-global", "driver=cfi.pflash01,property=secure,value=on")
	}
	a = append(a, "-machine", machine)
	if kvm {
		cpu := "host"
		if win { // lets Windows know it is a guest: calmer clock, far less idle load
			cpu += ",hv_relaxed,hv_vapic,hv_spinlocks=0x1fff,hv_vpindex,hv_runtime,hv_time,hv_synic,hv_stimer,hv_frequencies"
		}
		a = append(a, "-accel", "kvm", "-cpu", cpu)
	} else {
		a = append(a, "-accel", "tcg", "-cpu", "max")
	}
	if v.Firmware == "uefi" {
		code := OVMFCode
		if v.TPM {
			code = OVMFSecCode
		}
		a = append(a, "-drive", "if=pflash,format=raw,readonly=on,file="+code,
			"-drive", "if=pflash,format=raw,file="+filepath.Join(dir, "efivars.fd"))
	}
	if v.TPM {
		a = append(a, "-chardev", "socket,id=tpm0,path="+s.sock(v.ID, "tpm"), "-tpmdev", "emulator,id=tpm0,chardev=tpm0", "-device", "tpm-crb,tpmdev=tpm0")
	}
	slow := win && !v.Virtio
	// a full server disk pauses the VM (werror=enospc) instead of damaging its file system
	a = append(a, "-drive", "file="+filepath.Join(dir, "disk.qcow2")+",if=none,id=hd0,format=qcow2,discard=unmap,detect-zeroes=unmap,cache=writeback,werror=enospc,rerror=report")
	if slow { // Windows has no virtio driver out of the box
		a = append(a, "-device", "ide-hd,drive=hd0,bootindex=2")
	} else {
		a = append(a, "-device", "virtio-blk-pci,drive=hd0,bootindex=2")
	}
	if v.ISO != "" {
		a = append(a, "-drive", "file="+filepath.Join(s.isoDir(), v.ISO)+",if=none,id=cd0,media=cdrom,readonly=on",
			"-device", "ide-cd,drive=cd0,bootindex=1")
	}
	if drv := filepath.Join(s.isoDir(), VirtioISO); win && v.ISO != VirtioISO && fileExists(drv) { // drivers and guest agent for Windows
		a = append(a, "-drive", "file="+drv+",if=none,id=cd1,media=cdrom,readonly=on", "-device", "ide-cd,drive=cd1")
	}
	nic := "virtio-net-pci"
	if slow {
		nic = "e1000e"
	}
	switch v.Net {
	case "bridge":
		a = append(a, "-netdev", "bridge,id=n0,br=br0", "-device", nic+",netdev=n0,mac="+v.MAC)
	case "nat":
		nd := "user,id=n0"
		for _, p := range v.Ports {
			nd += fmt.Sprintf(",hostfwd=%s::%d-:%d", p.Proto, p.Host, p.Guest)
		}
		a = append(a, "-netdev", nd, "-device", nic+",netdev=n0,mac="+v.MAC)
	}
	a = append(a, "-device", "qemu-xhci", "-device", "usb-tablet", "-vga", "std",
		"-vnc", "unix:"+s.sock(v.ID, "vnc"),
		"-qmp", "unix:"+s.sock(v.ID, "qmp")+",server=on,wait=off",
		"-chardev", "socket,path="+s.sock(v.ID, "qga")+",server=on,wait=off,id=qga0",
		"-device", "virtio-serial", "-device", "virtserialport,chardev=qga0,name=org.qemu.guest_agent.0",
		"-device", "virtio-rng-pci")
	if v.GPU == nil {
		a = append(a, "-device", "virtio-balloon,free-page-reporting=on,deflate-on-oom=on")
	} else if at, err := v.GPU.find(); err == nil { // the card writes into the memory itself: it must all stay
		a = append(a, gpuArgs(at)...)
	}
	for i, u := range v.USB { // attached whenever it is plugged in, also later
		vendor, product, _ := strings.Cut(u.ID, ":")
		a = append(a, "-device", fmt.Sprintf("usb-host,id=usb%d,vendorid=0x%s,productid=0x%s", i, vendor, product))
	}
	if win {
		a = append(a, "-rtc", "base=localtime")
	}
	return a
}

// Start runs the VM as transient systemd unit.
func (s *Service) Start(ctx context.Context, id string) error {
	if err := s.need(); err != nil {
		return err
	}
	v, err := s.load(id)
	if err != nil {
		return err
	}
	if _, ok := s.creating.Load(id); ok {
		return errors.New("Die VM wird noch angelegt")
	}
	if s.state(ctx, id) == "running" {
		return nil
	}
	if err := s.busy(id); err != nil {
		return err
	}
	if err := s.mergeOverlay(ctx, id); err != nil { // after an interrupted backup
		return err
	}
	if v.Net == "bridge" && (s.Bridge == nil || !s.Bridge()) {
		return errors.New("Die Netzwerkbrücke ist aus – unter Einstellungen → VMs einschalten oder die VM auf NAT stellen")
	}
	if s.HostFree != nil {
		if free := s.HostFree(); free > 0 && v.MemoryMB > free-256 {
			return fmt.Errorf("Zu wenig freier Arbeitsspeicher: „%s“ braucht %d MB, frei sind %d MB. Eine andere VM herunterfahren oder dieser weniger geben.", v.Name, v.MemoryMB, free)
		}
	}
	if free := diskFree(s.Dir); free > 0 && free < 1<<30 {
		return errors.New("Die Festplatte des Servers ist voll – erst Platz schaffen, dann die VM starten")
	}
	if v.Machine == "" || !s.knowsMachine(ctx, v.Machine) {
		// pinned from now on: QEMU updates no longer change the guest's hardware
		if v.Machine = s.currentMachine(ctx); v.Machine != "" {
			if err := s.store(v); err != nil {
				return err
			}
		}
	}
	if v.Moved != "" { // the user wants it here again
		v.Moved = ""
		if err := s.store(v); err != nil {
			return err
		}
	}
	s.Exec(ctx, 10*time.Second, "systemctl", "reset-failed", unit(id))
	if err := s.takeGPU(ctx, v, KVM()); err != nil {
		return err
	}
	if v.TPM {
		if err := s.startTPM(ctx, id); err != nil {
			return err
		}
	}
	for _, n := range []string{"vnc", "qmp", "qga"} {
		os.Remove(s.sock(id, n))
	}
	args := append([]string{"--unit=" + unit(id), "--quiet", "--description=aspectraOS VM " + v.Name,
		// a crash restarts it, five in ten minutes are a real problem; when the
		// server shuts down the guest gets the power button and time to finish
		"--property=Restart=on-failure", "--property=RestartSec=5",
		"--property=StartLimitIntervalSec=600", "--property=StartLimitBurst=5",
		"--property=ExecStop=" + s.helper() + " vm-shutdown " + s.vmDir(id),
		fmt.Sprintf("--property=TimeoutStopSec=%d", int(ShutdownWait/time.Second)+30),
		"--property=OOMScoreAdjust=-300"}, s.gpuUnit(v)...)
	args = append(append(args, "--"), s.Args(v, KVM())...)
	if out, err := s.Exec(ctx, 30*time.Second, "systemd-run", args...); err != nil {
		return fmt.Errorf("VM startet nicht: %s", strings.TrimSpace(out))
	}
	s.publish()
	return nil
}

// Power: shutdown (ACPI power button), stop (pull the plug), reset.
func (s *Service) Power(ctx context.Context, id, action string) error {
	if _, err := s.load(id); err != nil {
		return err
	}
	defer s.publish()
	switch action {
	case "shutdown":
		_, err := qmp(s.sock(id, "qmp"), "system_powerdown")
		return err
	case "reset":
		_, err := qmp(s.sock(id, "qmp"), "system_reset")
		return err
	case "resume":
		_, err := qmp(s.sock(id, "qmp"), "cont")
		return err
	case "stop":
		return s.pull(ctx, id)
	}
	return errors.New("unbekannte Aktion")
}

// Update changes a VM's settings; disk only grows, hardware changes need it stopped.
func (s *Service) Update(ctx context.Context, id string, in VM) (VM, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, err := s.load(id)
	if err != nil {
		return VM{}, err
	}
	if err := s.busy(id); err != nil {
		return VM{}, err
	}
	running := s.state(ctx, id) == "running"
	n := v
	n.Name, n.Autostart = in.Name, in.Autostart
	if !running {
		n.CPUs, n.MemoryMB, n.Net, n.Ports, n.ISO, n.Firmware = in.CPUs, in.MemoryMB, in.Net, in.Ports, in.ISO, v.Firmware
		n.TPM, n.Virtio, n.USB, n.GPU = in.TPM, in.Virtio, in.USB, in.GPU
		if in.DiskGB > v.DiskGB {
			n.DiskGB = in.DiskGB
		}
	}
	if err := s.validate(&n); err != nil {
		return VM{}, err
	}
	if n.DiskGB > v.DiskGB && s.Exec != nil {
		if snaps, _ := s.Snapshots(ctx, id); len(snaps) > 0 {
			return VM{}, errors.New("Eine Festplatte mit Snapshots lässt sich nicht vergrößern – erst die Snapshots löschen")
		}
		if out, err := s.Exec(ctx, 5*time.Minute, "qemu-img", "resize", filepath.Join(s.vmDir(id), "disk.qcow2"), fmt.Sprintf("%dG", n.DiskGB)); err != nil {
			return VM{}, fmt.Errorf("Festplatte nicht vergrößert: %s", strings.TrimSpace(out))
		}
	}
	if n.TPM != v.TPM {
		if n.TPM && !TPMAvailable() {
			return VM{}, errTPM
		}
		if err := s.newEFIVars(n); err != nil { // the Secure Boot firmware keeps its own variables
			return VM{}, err
		}
	}
	if running && v.ISO != "" && in.ISO == "" { // eject after the installation
		if _, err := qmpArgs(s.sock(id, "qmp"), "eject", map[string]any{"device": "cd0", "force": true}); err != nil {
			return VM{}, fmt.Errorf("ISO nicht ausgeworfen: %v", err)
		}
		n.ISO = ""
	}
	if err := s.store(n); err != nil {
		return VM{}, err
	}
	s.publish()
	return n, nil
}

// Delete stops the VM and removes its disk.
func (s *Service) Delete(ctx context.Context, id, confirm string) error {
	v, err := s.load(id)
	if err != nil {
		return err
	}
	if confirm != v.Name {
		return errors.New("Zur Bestätigung den Namen der VM eintippen")
	}
	if err := s.busy(id); err != nil {
		return err
	}
	if s.Exec != nil {
		if err := s.pull(ctx, id); err != nil {
			return err
		}
	}
	err = os.RemoveAll(s.vmDir(id))
	s.publish()
	return err
}

// AddISOFromURL downloads an installation image (https only).
func (s *Service) AddISOFromURL(rawURL, user string) (jobs.Info, error) {
	if !strings.HasPrefix(rawURL, "https://") || strings.ContainsAny(rawURL, " \n") || len(rawURL) > 2000 {
		return jobs.Info{}, errors.New("Bitte einen https-Link auf eine .iso-Datei angeben")
	}
	name := rawURL[strings.LastIndex(rawURL, "/")+1:]
	if i := strings.IndexAny(name, "?#"); i >= 0 {
		name = name[:i]
	}
	if !isoRe.MatchString(name) {
		return jobs.Info{}, errors.New("Der Link muss auf eine .iso- oder .img-Datei zeigen")
	}
	os.MkdirAll(s.isoDir(), 0o755)
	return s.Jobs.Start("vm-iso", "vm-iso:"+name, "manual", user, func(j *jobs.Job) error {
		defer s.publish()
		j.Step("Herunterladen", 1)
		return s.download(context.Background(), j, rawURL, filepath.Join(s.isoDir(), name), 0, 100)
	})
}

// SaveISO stores an uploaded installation image.
func (s *Service) SaveISO(name string, r io.Reader) error {
	if !isoRe.MatchString(name) {
		return errors.New("Bitte eine .iso- oder .img-Datei")
	}
	os.MkdirAll(s.isoDir(), 0o755)
	dst := filepath.Join(s.isoDir(), name)
	f, err := os.Create(dst + ".part")
	if err != nil {
		return err
	}
	_, err = io.Copy(f, io.LimitReader(r, 32<<30))
	f.Close()
	if err != nil {
		os.Remove(dst + ".part")
		return errors.New("Hochladen abgebrochen")
	}
	defer s.publish()
	return os.Rename(dst+".part", dst)
}

func (s *Service) DeleteISO(name string) error {
	if !isoRe.MatchString(name) {
		return errors.New("Ungültiges ISO-Abbild")
	}
	for _, v := range s.list() {
		if v.ISO == name {
			return fmt.Errorf("„%s“ nutzt dieses Abbild noch", v.Name)
		}
	}
	defer s.publish()
	return os.Remove(filepath.Join(s.isoDir(), name))
}

// StartAll starts the VMs marked for autostart (after boot).
func (s *Service) StartAll(ctx context.Context) {
	if s.need() != nil {
		return
	}
	for _, v := range s.list() {
		if v.Autostart && s.state(ctx, v.ID) != "running" {
			if err := s.Start(ctx, v.ID); err != nil && s.Log != nil {
				s.Log.Warn("vm autostart", "vm", v.Name, "err", err)
				if s.Problem != nil {
					s.Problem(v.ID, v.Name, "VM „"+v.Name+"“ nicht gestartet", err.Error())
				}
			}
			select { // one after the other: booting all at once overloads small servers
			case <-ctx.Done():
				return
			case <-time.After(startGap):
			}
		}
	}
}

// VNC connects to the VM's screen (for the browser console).
func (s *Service) VNC(id string) (net.Conn, error) {
	if !idRe.MatchString(id) {
		return nil, errors.New("VM nicht gefunden")
	}
	c, err := net.DialTimeout("unix", s.sock(id, "vnc"), 3*time.Second)
	if err != nil {
		return nil, errors.New("Die VM läuft nicht")
	}
	return c, nil
}

// qmp sends one command over the QEMU monitor socket.
func qmp(path, command string) (json.RawMessage, error) { return qmpArgs(path, command, nil) }

// qmpArgs sends one command with arguments over the QEMU monitor socket.
func qmpArgs(path, command string, args any) (json.RawMessage, error) {
	c, err := net.DialTimeout("unix", path, 3*time.Second)
	if err != nil {
		return nil, errors.New("Die VM läuft nicht")
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(5 * time.Second))
	rd := bufio.NewReader(c)
	if _, err := rd.ReadBytes('\n'); err != nil { // greeting
		return nil, err
	}
	read := func() (json.RawMessage, error) {
		for {
			line, err := rd.ReadBytes('\n')
			if err != nil {
				return nil, err
			}
			var m struct {
				Return json.RawMessage `json:"return"`
				Error  *struct {
					Desc string `json:"desc"`
				} `json:"error"`
			}
			json.Unmarshal(line, &m)
			if m.Error != nil {
				return nil, errors.New(m.Error.Desc)
			}
			if m.Return != nil {
				return m.Return, nil
			}
		}
	}
	fmt.Fprintf(c, `{"execute":"qmp_capabilities"}`+"\n")
	if _, err := read(); err != nil {
		return nil, err
	}
	req, _ := json.Marshal(map[string]any{"execute": command, "arguments": args})
	if args == nil {
		req, _ = json.Marshal(map[string]any{"execute": command})
	}
	c.Write(append(req, '\n'))
	return read()
}

// guestIP asks the guest agent for the first IPv4 address (empty without agent).
func (s *Service) guestIP(id string) string {
	c, err := net.DialTimeout("unix", s.sock(id, "qga"), time.Second)
	if err != nil {
		return ""
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(1500 * time.Millisecond))
	fmt.Fprintf(c, `{"execute":"guest-network-get-interfaces"}`+"\n")
	line, err := bufio.NewReader(c).ReadBytes('\n')
	if err != nil {
		return ""
	}
	return pickIP(line)
}

func pickIP(line []byte) string {
	var m struct {
		Return []struct {
			Name string `json:"name"`
			IPs  []struct {
				Type string `json:"ip-address-type"`
				Addr string `json:"ip-address"`
			} `json:"ip-addresses"`
		} `json:"return"`
	}
	json.Unmarshal(line, &m)
	for _, i := range m.Return {
		if i.Name == "lo" || strings.HasPrefix(i.Name, "docker") || strings.HasPrefix(i.Name, "hassio") || strings.HasPrefix(i.Name, "veth") {
			continue
		}
		for _, a := range i.IPs {
			if a.Type == "ipv4" && !strings.HasPrefix(a.Addr, "127.") && !strings.HasPrefix(a.Addr, "172.30.") {
				return a.Addr
			}
		}
	}
	return ""
}

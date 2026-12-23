package vm

// Graphics cards handed to a VM (PCI passthrough with vfio). While the VM runs
// the card belongs to it alone; afterwards the server gets it back.
//
// The processor's IOMMU keeps a passed device inside the memory of its VM. It
// works in groups: everything in one group goes to the VM or nothing, so a card
// that shares its group with, say, the network card cannot be passed on.

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// GPU names a card. The address can change when hardware is added, so the
// vendor:device id must match as well.
type GPU struct {
	Addr string `json:"addr"` // 0000:01:00.0
	ID   string `json:"id"`   // 10de:2684
	Name string `json:"name"`
}

// HostGPU is a card of the server and whether it can be passed on.
type HostGPU struct {
	GPU
	OK      bool   `json:"ok"`
	Why     string `json:"why"`     // why not
	Primary bool   `json:"primary"` // the server's own screen hangs on it
}

var (
	pciRoot  = "/sys/bus/pci"
	pciIDs   = "/usr/share/misc/pci.ids"
	iommuDir = "/sys/kernel/iommu_groups"
	pciRe    = regexp.MustCompile(`^[0-9a-f]{4}:[0-9a-f]{2}:[0-9a-f]{2}\.[0-7]$`)
)

func pciRead(addr, file string) string {
	b, _ := os.ReadFile(filepath.Join(pciRoot, "devices", addr, file))
	return strings.TrimSpace(string(b))
}

func pciID(addr string) string {
	return strings.TrimPrefix(pciRead(addr, "vendor"), "0x") + ":" + strings.TrimPrefix(pciRead(addr, "device"), "0x")
}

func pciDriver(addr string) string {
	l, err := os.Readlink(filepath.Join(pciRoot, "devices", addr, "driver"))
	if err != nil {
		return ""
	}
	return filepath.Base(l)
}

// IOMMU: the processor and firmware can keep devices apart, and Linux uses it.
func IOMMU() bool {
	ents, _ := os.ReadDir(iommuDir)
	return len(ents) > 0
}

// gpuParts lists what has to go to the VM together with the card (its sound
// output, USB-C), or says why that is impossible.
func gpuParts(addr string) ([]string, error) {
	ents, err := os.ReadDir(filepath.Join(pciRoot, "devices", addr, "iommu_group", "devices"))
	if err != nil || len(ents) == 0 {
		return nil, errors.New("Im BIOS/UEFI ist „VT-d“ bzw. „AMD-Vi/IOMMU“ nicht eingeschaltet")
	}
	card := addr[:len(addr)-2]
	out := []string{}
	for _, e := range ents {
		n := e.Name()
		switch {
		case strings.HasPrefix(pciRead(n, "class"), "0x0604"): // a bridge stays with the server
		case strings.HasPrefix(n, card+"."):
			out = append(out, n)
		default:
			return nil, errors.New("Teilt sich den Anschluss mit einem anderen Gerät des Servers – ein anderer Steckplatz hilft oft")
		}
	}
	slices.Sort(out)
	return out, nil
}

// HostGPUs lists the graphics cards of the server.
func HostGPUs() []HostGPU {
	out := []HostGPU{}
	ents, _ := os.ReadDir(filepath.Join(pciRoot, "devices"))
	for _, e := range ents {
		a := e.Name()
		if !pciRe.MatchString(a) || !strings.HasPrefix(pciRead(a, "class"), "0x03") {
			continue
		}
		g := HostGPU{GPU: GPU{Addr: a, ID: pciID(a)}, Primary: pciRead(a, "boot_vga") == "1"}
		g.Name = pciName(g.ID)
		if _, err := gpuParts(a); err != nil {
			g.Why = err.Error()
		} else {
			g.OK = true
		}
		out = append(out, g)
	}
	return out
}

// pciName looks a device up in the list of the pci.ids package.
func pciName(id string) string {
	vendor, device, _ := strings.Cut(id, ":")
	name := map[string]string{"10de": "NVIDIA", "1002": "AMD", "8086": "Intel"}[vendor]
	if name == "" {
		name = "Grafikkarte"
	}
	f, err := os.Open(pciIDs)
	if err != nil {
		return name + " (" + id + ")"
	}
	defer f.Close()
	in := false
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		l := sc.Text()
		if l == "" || l[0] == '#' {
			continue
		}
		if l[0] != '\t' {
			if in {
				break
			}
			in = strings.HasPrefix(l, vendor+" ")
			continue
		}
		if in && strings.HasPrefix(l, "\t"+device+" ") {
			d := strings.TrimSpace(l[len(device)+1:])
			// "AD102 [GeForce RTX 4090]": the part people know
			if i, j := strings.Index(d, "["), strings.LastIndex(d, "]"); i >= 0 && j > i {
				d = d[i+1 : j]
			}
			return name + " " + d
		}
	}
	return name + " (" + id + ")"
}

// find returns the card's current address.
func (g GPU) find() (string, error) {
	if pciRe.MatchString(g.Addr) && pciID(g.Addr) == g.ID {
		return g.Addr, nil
	}
	for _, h := range HostGPUs() {
		if h.ID == g.ID {
			return h.Addr, nil
		}
	}
	return "", fmt.Errorf("Die Grafikkarte „%s“ steckt nicht in diesem Server – in den Einstellungen der VM abwählen", g.Name)
}

func gpuArgs(addr string) []string {
	parts, err := gpuParts(addr)
	if err != nil {
		return nil
	}
	a := []string{"-device", "pcie-root-port,id=gpu,chassis=1,slot=1"}
	for i, p := range parts {
		d := fmt.Sprintf("vfio-pci,host=%s,bus=gpu,addr=0x0.%s", p, p[len(p)-1:])
		if i == 0 && len(parts) > 1 {
			d += ",multifunction=on"
		}
		a = append(a, "-device", d)
	}
	return a
}

func write(path, text string) error {
	// a driver that is busy can block for good: do not hang with it
	done := make(chan error, 1)
	go func() { done <- os.WriteFile(path, []byte(text), 0o200) }()
	select {
	case err := <-done:
		return err
	case <-time.After(20 * time.Second):
		return errors.New("keine Antwort")
	}
}

// setDriver moves a device to vfio-pci, or back to its own driver ("").
func setDriver(addr, driver string) error {
	dev := filepath.Join(pciRoot, "devices", addr)
	if driver != "" && pciDriver(addr) == driver {
		return nil
	}
	if err := write(filepath.Join(dev, "driver_override"), driver+"\n"); err != nil {
		return err
	}
	if pciDriver(addr) != "" {
		if err := write(filepath.Join(dev, "driver", "unbind"), addr); err != nil {
			return err
		}
	}
	if err := write(filepath.Join(pciRoot, "drivers_probe"), addr); err != nil {
		return err
	}
	if driver != "" && pciDriver(addr) != driver {
		return errors.New("Treiber nicht gewechselt")
	}
	return nil
}

// GPUMain is "aspectrad vm-gpu take|give <address>". systemd runs it around
// each start of the VM, also when it restarts one after a crash.
func GPUMain(action, addr string, modprobe func() error) int {
	fail := func(err error) int { fmt.Fprintln(os.Stderr, err); return 1 }
	if !pciRe.MatchString(addr) || !strings.HasPrefix(pciRead(addr, "class"), "0x03") {
		return fail(errors.New("Keine Grafikkarte"))
	}
	parts, err := gpuParts(addr)
	if err != nil {
		return fail(err)
	}
	if action == "give" {
		for _, p := range parts {
			if err := setDriver(p, ""); err != nil {
				fmt.Fprintln(os.Stderr, p, err)
			}
		}
		return 0
	}
	if err := modprobe(); err != nil {
		return fail(fmt.Errorf("vfio-pci: %w", err))
	}
	for _, p := range parts {
		if err := setDriver(p, "vfio-pci"); err != nil {
			for _, q := range parts {
				setDriver(q, "")
			}
			return fail(fmt.Errorf("Die Grafikkarte wird noch benutzt (%s: %v) – Apps mit Hardware-Beschleunigung stoppen oder den Server neu starten", p, err))
		}
	}
	return 0
}

// IOMMUConfig switches the IOMMU on at the next boot (Intel has it off by default).
const IOMMUConfig = `# Written by aspectraOS for graphics cards in virtual machines.
GRUB_CMDLINE_LINUX="$GRUB_CMDLINE_LINUX intel_iommu=on iommu=pt"
`

// takeGPU prepares the card before the VM starts, so a problem has a clear message.
func (s *Service) takeGPU(ctx context.Context, v VM, kvm bool) error {
	if v.GPU == nil {
		return nil
	}
	if !kvm {
		return errors.New("Eine Grafikkarte lässt sich nur mit Hardware-Virtualisierung (KVM) weitergeben")
	}
	addr, err := v.GPU.find()
	if err != nil {
		return err
	}
	for _, o := range s.list() {
		if o.ID != v.ID && o.GPU != nil && s.state(ctx, o.ID) == "running" {
			if at, err := o.GPU.find(); err == nil && at == addr {
				return fmt.Errorf("Die Grafikkarte benutzt gerade die VM „%s“", o.Name)
			}
		}
	}
	if out, err := s.Exec(ctx, 2*time.Minute, s.helper(), "vm-gpu", "take", addr); err != nil {
		if out = strings.TrimSpace(out); out == "" {
			out = err.Error()
		}
		return errors.New(out)
	}
	return nil
}

// gpuUnit: systemd takes the card again after a crash and gives it back at the end.
func (s *Service) gpuUnit(v VM) []string {
	if v.GPU == nil {
		return nil
	}
	addr, err := v.GPU.find()
	if err != nil {
		return nil
	}
	return []string{"--property=LimitMEMLOCK=infinity",
		"--property=ExecStartPre=" + s.helper() + " vm-gpu take " + addr,
		"--property=ExecStopPost=" + s.helper() + " vm-gpu give " + addr}
}

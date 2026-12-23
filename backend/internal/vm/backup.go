package vm

// Backups and snapshots of virtual machines.
//
// For a backup the files of a VM are read while it keeps running: QEMU
// switches the disk to a temporary overlay (writes go there), so disk.qcow2
// stays unchanged while restic reads it; afterwards the overlay is merged back
// (block-commit). With the QEMU guest agent the guest's file systems are frozen
// for the moment of the switch, so the copy is as clean as after a shutdown.
// If aspectrad stops in between, the overlay is merged the next time the VM starts.
//
// Snapshots are qcow2-internal snapshots of the disk: made with qemu-img while
// the VM is off, or by QEMU itself while it runs – then including the memory,
// so going back continues exactly where the VM was.

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

const overlayName = "backup-overlay.qcow2"

// Ref names a VM (for backups).
type Ref struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Snap is an internal snapshot of a VM disk.
type Snap struct {
	Name    string `json:"name"`
	Created int64  `json:"created"`
	Live    bool   `json:"live"` // includes the memory of the running VM
}

var snapNameRe = regexp.MustCompile(`^[\p{L}\p{N} ._:-]{1,40}$`)

// Refs lists the VMs (id and name).
func (s *Service) Refs() []Ref {
	out := []Ref{}
	for _, v := range s.list() {
		out = append(out, Ref{v.ID, v.Name})
	}
	return out
}

// VMDir is the directory holding a VM's settings, disk and UEFI variables.
func (s *Service) VMDir(id string) string { return s.vmDir(id) }

func (s *Service) overlay(id string) string { return filepath.Join(s.vmDir(id), overlayName) }

func (s *Service) busy(id string) error {
	if _, ok := s.held.Load(id); ok {
		return errors.New("Die VM wird gerade gesichert – bitte gleich noch einmal versuchen")
	}
	return nil
}

// Hold prepares a VM so its files can be read consistently. A running VM
// writes into an overlay until release; a stopped VM cannot be started,
// changed or deleted meanwhile. release must always be called.
func (s *Service) Hold(ctx context.Context, id string, logf func(string, ...any)) (release func(context.Context) error, err error) {
	if !idRe.MatchString(id) {
		return nil, errors.New("VM nicht gefunden")
	}
	if _, loaded := s.held.LoadOrStore(id, true); loaded {
		return nil, errors.New("Die VM wird schon gesichert")
	}
	done := func() { s.held.Delete(id) }
	if s.state(ctx, id) != "running" {
		if err := s.mergeOverlay(ctx, id); err != nil { // left over from an interrupted backup
			done()
			return nil, err
		}
		return func(context.Context) error { done(); return nil }, nil
	}
	ov := s.overlay(id)
	if _, err := os.Stat(ov); err == nil {
		// an interrupted backup left the running VM on its overlay: everything
		// written since is in there, so merge it before anything else
		if err := s.commit(ctx, id); err != nil {
			done()
			return nil, err
		}
	}
	frozen := s.guest(id, "guest-fsfreeze-freeze", 20*time.Second) == nil
	_, err = qmpArgs(s.sock(id, "qmp"), "blockdev-snapshot-sync", map[string]any{"device": "hd0", "snapshot-file": ov, "format": "qcow2"})
	if frozen {
		if e := s.guest(id, "guest-fsfreeze-thaw", 20*time.Second); e != nil && logf != nil {
			logf("  %s: Dateisysteme nicht wieder freigegeben: %v", id, e)
		}
	}
	if err != nil {
		os.Remove(ov)
		done()
		return nil, fmt.Errorf("Festplatte der VM nicht umgeschaltet: %v", err)
	}
	if logf != nil {
		if frozen {
			logf("  VM %s läuft weiter, Dateisysteme kurz angehalten (Gast-Agent)", id)
		} else {
			logf("  VM %s läuft weiter (ohne Gast-Agent: Stand wie nach einem Stromausfall)", id)
		}
	}
	return func(ctx context.Context) error {
		defer done()
		if s.state(ctx, id) != "running" { // stopped meanwhile: merge offline
			return s.mergeOverlay(ctx, id)
		}
		return s.commit(ctx, id)
	}, nil
}

// commit merges the overlay of a running VM back into disk.qcow2.
func (s *Service) commit(ctx context.Context, id string) error {
	q := s.sock(id, "qmp")
	raw, _ := qmpArgs(q, "query-block-jobs", nil)
	if strings.Contains(string(raw), `"aspectra-commit"`) {
		// already running (aspectrad restarted meanwhile)
	} else if _, err := qmpArgs(q, "block-commit", map[string]any{"device": "hd0", "job-id": "aspectra-commit"}); err != nil {
		return fmt.Errorf("Zwischenstand der VM nicht zurückgeschrieben: %v", err)
	}
	completed := false
	for ctx.Err() == nil {
		raw, err := qmpArgs(q, "query-block-jobs", nil)
		if err != nil {
			return fmt.Errorf("Zwischenstand der VM: %v", err)
		}
		var jobs []struct {
			Device string `json:"device"`
			Ready  bool   `json:"ready"`
		}
		json.Unmarshal(raw, &jobs)
		i := slices.IndexFunc(jobs, func(j struct {
			Device string `json:"device"`
			Ready  bool   `json:"ready"`
		}) bool {
			return j.Device == "aspectra-commit"
		})
		if i < 0 {
			if !completed {
				return errors.New("Zurückschreiben des Zwischenstands abgebrochen")
			}
			os.Remove(s.overlay(id))
			return nil
		}
		if jobs[i].Ready && !completed {
			if _, err := qmpArgs(q, "block-job-complete", map[string]any{"device": "aspectra-commit"}); err != nil {
				return fmt.Errorf("Zwischenstand der VM: %v", err)
			}
			completed = true
		}
		time.Sleep(300 * time.Millisecond)
	}
	return ctx.Err()
}

// mergeOverlay merges a left-over overlay into the disk of a stopped VM.
func (s *Service) mergeOverlay(ctx context.Context, id string) error {
	ov := s.overlay(id)
	if _, err := os.Stat(ov); err != nil {
		return nil
	}
	if s.Exec == nil {
		return nil
	}
	if out, err := s.Exec(ctx, 30*time.Minute, "qemu-img", "commit", ov); err != nil {
		return fmt.Errorf("Zwischenstand der VM nicht zurückgeschrieben: %s", strings.TrimSpace(out))
	}
	return os.Remove(ov)
}

// guest sends one command to the QEMU guest agent.
func (s *Service) guest(id, command string, timeout time.Duration) error {
	c, err := net.DialTimeout("unix", s.sock(id, "qga"), time.Second)
	if err != nil {
		return err
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(timeout))
	// sync first: the agent may be missing or busy; without an answer we don't freeze
	fmt.Fprintf(c, `{"execute":"guest-sync","arguments":{"id":4711}}`+"\n")
	rd := bufio.NewReader(c)
	c.SetReadDeadline(time.Now().Add(3 * time.Second))
	if _, err := rd.ReadBytes('\n'); err != nil {
		return errors.New("kein Gast-Agent")
	}
	c.SetDeadline(time.Now().Add(timeout))
	fmt.Fprintf(c, `{"execute":%q}`+"\n", command)
	line, err := rd.ReadBytes('\n')
	if err != nil {
		return err
	}
	var m struct {
		Error *struct {
			Desc string `json:"desc"`
		} `json:"error"`
	}
	json.Unmarshal(line, &m)
	if m.Error != nil {
		return errors.New(m.Error.Desc)
	}
	return nil
}

// RestoreFrom puts a VM restored from a backup (a directory with vm.json and
// disk.qcow2) in place. An existing VM with the same ID must be off and is replaced.
func (s *Service) RestoreFrom(ctx context.Context, id, dir string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !idRe.MatchString(id) {
		return errors.New("VM nicht gefunden")
	}
	if _, err := os.Stat(filepath.Join(dir, "vm.json")); err != nil {
		return errors.New("Diese Sicherung enthält die VM nicht")
	}
	if err := s.busy(id); err != nil {
		return err
	}
	if _, ok := s.creating.Load(id); ok {
		return errors.New("Die VM wird noch angelegt")
	}
	for _, n := range []string{"vnc", "qmp", "qga", "tpm"} {
		os.Remove(filepath.Join(dir, n+".sock"))
	}
	os.Remove(filepath.Join(dir, overlayName))
	dst := s.vmDir(id)
	if _, err := os.Stat(dst); err == nil {
		if s.state(ctx, id) == "running" {
			return errors.New("Die VM läuft – erst herunterfahren, dann wiederherstellen")
		}
		old := dst + ".old"
		os.RemoveAll(old)
		if err := os.Rename(dst, old); err != nil {
			return err
		}
		if err := os.Rename(dir, dst); err != nil {
			os.Rename(old, dst)
			return err
		}
		os.RemoveAll(old)
	} else {
		os.MkdirAll(s.Dir, 0o755)
		if err := os.Rename(dir, dst); err != nil {
			return err
		}
	}
	s.publish()
	return nil
}

// Snapshots lists the internal snapshots of a VM disk, oldest first.
func (s *Service) Snapshots(ctx context.Context, id string) ([]Snap, error) {
	if _, err := s.load(id); err != nil {
		return nil, err
	}
	out := []Snap{}
	if s.Exec == nil {
		return out, nil
	}
	raw, err := s.Exec(ctx, 30*time.Second, "qemu-img", "info", "-U", "--output=json", filepath.Join(s.vmDir(id), "disk.qcow2"))
	if err != nil {
		return nil, fmt.Errorf("Festplatte nicht lesbar: %s", strings.TrimSpace(raw))
	}
	var info struct {
		Snapshots []struct {
			Name string `json:"name"`
			Sec  int64  `json:"date-sec"`
			RAM  int64  `json:"vm-state-size"`
		} `json:"snapshots"`
	}
	if i := strings.Index(raw, "{"); i >= 0 {
		raw = raw[i:]
	}
	if err := json.Unmarshal([]byte(raw), &info); err != nil {
		return nil, fmt.Errorf("qemu-img info: %v", err)
	}
	for _, x := range info.Snapshots {
		out = append(out, Snap{x.Name, x.Sec, x.RAM > 0})
	}
	slices.SortFunc(out, func(a, b Snap) int { return int(a.Created - b.Created) })
	return out, nil
}

// Snapshot creates (create), returns to (apply) or deletes (delete) a snapshot.
// It works in every state of the VM: returning a running VM to a snapshot made
// while it was off restarts it.
func (s *Service) Snapshot(ctx context.Context, id, action, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.need(); err != nil {
		return err
	}
	v, err := s.load(id)
	if err != nil {
		return err
	}
	if err := s.busy(id); err != nil {
		return err
	}
	name = strings.TrimSpace(name)
	if !snapNameRe.MatchString(name) {
		return errors.New("Name des Snapshots: 1–40 Zeichen (Buchstaben, Ziffern, Leerzeichen, . _ : -)")
	}
	running := s.state(ctx, id) == "running"
	if !running {
		if err := s.mergeOverlay(ctx, id); err != nil {
			return err
		}
	} else if fileExists(s.overlay(id)) {
		if err := s.commit(ctx, id); err != nil {
			return err
		}
	}
	list, err := s.Snapshots(ctx, id)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(list, func(x Snap) bool { return x.Name == name })
	switch {
	case action != "create" && action != "apply" && action != "delete":
		return errors.New("unbekannte Aktion")
	case action == "create" && i >= 0:
		return errors.New("Diesen Namen gibt es schon")
	case action == "create" && len(list) >= 20:
		return errors.New("Höchstens 20 Snapshots pro VM")
	case action != "create" && i < 0:
		return errors.New("Snapshot nicht gefunden")
	}
	if running && v.GPU != nil && action != "delete" {
		return errors.New("Eine VM mit eigener Grafikkarte erst herunterfahren – der Speicher der Karte lässt sich nicht festhalten")
	}
	if action == "create" {
		need := int64(1 << 30)
		if running {
			need += int64(v.MemoryMB) << 20
		}
		if free := diskFree(s.Dir); free > 0 && free < need {
			return fmt.Errorf("Zu wenig Platz auf dem Server für einen Snapshot (%.1f GB nötig)", float64(need)/(1<<30))
		}
	}
	s.held.Store(id, true) // no start, change or backup meanwhile
	defer func() { s.held.Delete(id); s.publish() }()
	s.publish()
	disk := filepath.Join(s.vmDir(id), "disk.qcow2")
	offline := func(flag string) error {
		if out, err := s.Exec(ctx, 30*time.Minute, "qemu-img", "snapshot", flag, name, disk); err != nil {
			return fmt.Errorf("qemu-img snapshot: %s", strings.TrimSpace(out))
		}
		return nil
	}
	switch action {
	case "create":
		if running {
			return s.liveSnapshot(ctx, id, "snapshot-save", name)
		}
		return offline("-c")
	case "delete":
		if running {
			return s.liveSnapshot(ctx, id, "snapshot-delete", name)
		}
		return offline("-d")
	}
	// apply
	if running && list[i].Live {
		return s.liveSnapshot(ctx, id, "snapshot-load", name)
	}
	if running {
		if err := s.pull(ctx, id); err != nil {
			return err
		}
	}
	if err := offline("-a"); err != nil {
		return err
	}
	if !running && !list[i].Live {
		return nil
	}
	s.held.Delete(id) // Start refuses a held VM
	if err := s.Start(ctx, id); err != nil {
		return fmt.Errorf("Zurückgesetzt, aber nicht gestartet: %v", err)
	}
	if list[i].Live { // continue exactly where the snapshot was taken
		if err := s.waitQMP(ctx, id); err != nil {
			return err
		}
		return s.liveSnapshot(ctx, id, "snapshot-load", name)
	}
	return nil
}

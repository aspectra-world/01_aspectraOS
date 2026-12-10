package vm

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestHoldAndSnapshotList(t *testing.T) {
	s, calls := newSvc(t)
	exec := s.Exec
	s.Exec = func(ctx context.Context, d time.Duration, name string, args ...string) (string, error) {
		if name == "qemu-img" && args[0] == "info" {
			return `{"snapshots":[{"id":"2","name":"vor Update","date-sec":1700000200},{"id":"1","name":"frisch","date-sec":1700000100}],"format":"qcow2"}`, nil
		}
		return exec(ctx, d, name, args...)
	}
	v := VM{ID: "0a1b2c3d", Name: "Debian", OS: "linux", CPUs: 1, MemoryMB: 512, DiskGB: 8, Net: "nat", MAC: "52:54:00:01:02:03"}
	os.MkdirAll(s.vmDir(v.ID), 0o700)
	s.store(v)
	snaps, err := s.Snapshots(context.Background(), v.ID)
	if err != nil || len(snaps) != 2 || snaps[0].Name != "frisch" || snaps[1].Created != 1700000200 {
		t.Fatalf("snapshots %v %v", snaps, err)
	}
	// an overlay left by an interrupted backup is merged before the VM is used
	os.WriteFile(s.overlay(v.ID), []byte("x"), 0o600)
	release, err := s.Hold(context.Background(), v.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(*calls, "qemu-img commit "+s.overlay(v.ID)) {
		t.Errorf("overlay not merged: %v", *calls)
	}
	if _, err := s.Hold(context.Background(), v.ID, nil); err == nil {
		t.Error("held twice")
	}
	if err := s.Delete(context.Background(), v.ID, "Debian"); err == nil || !strings.Contains(err.Error(), "gesichert") {
		t.Errorf("delete while held: %v", err)
	}
	if _, err := s.Update(context.Background(), v.ID, VM{Name: "Debian", CPUs: 1, MemoryMB: 512, DiskGB: 8}); err == nil {
		t.Error("update while held")
	}
	if in := s.Info(context.Background()); !in.VMs[0].Backup || len(in.VMs[0].Snaps) != 2 {
		t.Errorf("info %+v", in.VMs[0])
	}
	release(context.Background())
	// growing a disk with snapshots is refused (qemu-img can't)
	if _, err := s.Update(context.Background(), v.ID, VM{Name: "Debian", CPUs: 1, MemoryMB: 512, DiskGB: 16}); err == nil || !strings.Contains(err.Error(), "Snapshots") {
		t.Errorf("resize with snapshots: %v", err)
	}
	if err := s.Delete(context.Background(), v.ID, "Debian"); err != nil {
		t.Errorf("delete after release: %v", err)
	}
}

func TestRestoreFrom(t *testing.T) {
	s, _ := newSvc(t)
	src := filepath.Join(t.TempDir(), "restored")
	os.MkdirAll(src, 0o700)
	if err := s.RestoreFrom(context.Background(), "0a1b2c3d", src); err == nil {
		t.Error("restored a directory without vm.json")
	}
	os.WriteFile(filepath.Join(src, "vm.json"), []byte(`{"id":"0a1b2c3d","name":"Debian"}`), 0o600)
	os.WriteFile(filepath.Join(src, "qmp.sock"), nil, 0o600)
	if err := s.RestoreFrom(context.Background(), "0a1b2c3d", src); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(s.vmDir("0a1b2c3d"), "qmp.sock")); !os.IsNotExist(err) {
		t.Error("stale socket restored")
	}
	if refs := s.Refs(); len(refs) != 1 || refs[0].Name != "Debian" {
		t.Errorf("refs %v", refs)
	}
	if err := s.RestoreFrom(context.Background(), "../etc", src); err == nil {
		t.Error("bad id accepted")
	}
}

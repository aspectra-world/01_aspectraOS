package vm

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aspectra.local/aspectrad/internal/hub"
	"aspectra.local/aspectrad/internal/jobs"
	"aspectra.local/aspectrad/internal/store"
)

func mover(t *testing.T) *Service {
	if !Available() {
		t.Skip("needs QEMU")
	}
	st, err := store.Open(filepath.Join(t.TempDir(), "x.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.DB.Close() })
	s, _ := newSvc(t)
	s.Jobs = jobs.New(st.DB, hub.New())
	fake := s.Exec
	s.Exec = func(ctx context.Context, d time.Duration, name string, args ...string) (string, error) {
		if name == "qemu-img" {
			out, err := exec.Command(name, args...).CombinedOutput()
			return string(out), err
		}
		return fake(ctx, d, name, args...)
	}
	return s
}

func wait(t *testing.T, s *Service, kind string) jobs.Info {
	t.Helper()
	for i := 0; i < 200; i++ {
		l, _ := s.Jobs.List(5, kind)
		if len(l) > 0 && l[0].FinishedAt > 0 {
			return l[0]
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("no end of " + kind)
	return jobs.Info{}
}

func TestMove(t *testing.T) {
	MovePort = 0
	from, to := mover(t), mover(t)
	v := VM{ID: "0a1b2c3d", Name: "Debian", OS: "linux", CPUs: 2, MemoryMB: 2048, DiskGB: 1, Net: "bridge", MAC: "52:54:00:01:02:03", Autostart: true,
		Firmware: "uefi", USB: []USB{{ID: "10c4:ea60", Name: "Stick"}}, GPU: &GPU{Addr: "0000:01:00.0", ID: "10de:2684", Name: "x"}}
	os.MkdirAll(filepath.Join(from.vmDir(v.ID), "tpm"), 0o700)
	from.store(v)
	disk := filepath.Join(from.vmDir(v.ID), "disk.qcow2")
	run := func(a ...string) {
		t.Helper()
		if out, err := exec.Command(a[0], a[1:]...).CombinedOutput(); err != nil {
			t.Fatalf("%s: %s", a, out)
		}
	}
	run("qemu-img", "create", "-f", "qcow2", disk, "1G")
	run("qemu-io", "-c", "write -P 7 0 5M", disk)
	os.WriteFile(filepath.Join(from.vmDir(v.ID), "efivars.fd"), []byte("vars"), 0o600)
	os.WriteFile(filepath.Join(from.vmDir(v.ID), "tpm", "tpm2-00.permall"), []byte("tpm"), 0o600)
	os.WriteFile(filepath.Join(from.vmDir(v.ID), "log.txt"), []byte("not part of it"), 0o600)
	ctx := context.Background()

	r, err := to.Receive([]string{"127.0.0.1"}, "anna")
	if err != nil {
		t.Fatal(err)
	}
	c, _ := parseMoveCode(r.Code)
	wrong := c
	wrong.Token = strings.Repeat("0", 64)
	if _, err := from.Move(ctx, v.ID, wrong.String(), "anna"); err == nil || !strings.Contains(err.Error(), "gilt nicht") {
		t.Error("wrong token:", err)
	}
	wrong = c
	wrong.Print = strings.Repeat("0", 64)
	if _, err := from.Move(ctx, v.ID, wrong.String(), "anna"); err == nil {
		t.Error("wrong certificate accepted")
	}
	if _, err := to.Move(ctx, v.ID, r.Code, "anna"); err == nil {
		t.Error("moved to itself")
	}
	if _, err := from.Move(ctx, v.ID, " "+r.Code[:20]+"\n"+r.Code[20:], "anna"); err != nil { // pasted with a line break
		t.Fatal(err)
	}
	if j := wait(t, from, "vm-move"); j.Status != "succeeded" {
		t.Fatalf("%+v", j)
	}
	got, err := to.load(v.ID)
	if err != nil || got.Name != "Debian" || got.MAC != v.MAC || got.Net != "nat" || got.GPU != nil || len(got.USB) != 0 || !got.Autostart || got.Moved != "" {
		t.Fatalf("%v %+v", err, got)
	}
	for _, f := range []string{"disk.qcow2", "efivars.fd", "tpm/tpm2-00.permall"} {
		a, _ := os.ReadFile(filepath.Join(from.vmDir(v.ID), f))
		b, _ := os.ReadFile(filepath.Join(to.vmDir(v.ID), f))
		if len(a) == 0 || !bytes.Equal(a, b) {
			t.Error(f, "differs")
		}
	}
	if fileExists(filepath.Join(to.vmDir(v.ID), "log.txt")) {
		t.Error("sent too much")
	}
	old, _ := from.load(v.ID)
	if old.Autostart || old.Moved == "" {
		t.Errorf("old VM %+v", old)
	}
	for i := 0; to.receiving() != nil; i++ {
		if i > 40 {
			t.Fatal("door still open")
		}
		time.Sleep(50 * time.Millisecond)
	}
	if _, err := from.Move(ctx, v.ID, r.Code, "anna"); err == nil {
		t.Error("code worked twice")
	}

	// a disk that points at a file of the receiving server
	run("qemu-img", "create", "-f", "qcow2", "-b", "/etc/passwd", "-F", "raw", disk, "1G")
	r, _ = to.Receive([]string{"127.0.0.1"}, "anna")
	if _, err := from.Move(ctx, v.ID, r.Code, "anna"); err != nil {
		t.Fatal(err)
	}
	for i := 0; ; i++ {
		l, _ := from.Jobs.List(1, "vm-move")
		if l[0].FinishedAt > 0 {
			if l[0].Status != "failed" || !strings.Contains(l[0].Error, "verweist") {
				t.Errorf("%+v", l[0])
			}
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if n := len(to.list()); n != 1 {
		t.Error("VMs on the other server:", n)
	}
	if left, _ := filepath.Glob(filepath.Join(to.Dir, ".incoming-*")); len(left) != 0 {
		t.Error("left over", left)
	}
	to.StopReceiving()
}

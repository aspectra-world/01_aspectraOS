package backup

import (
	"context"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"aspectra.local/aspectrad/internal/hub"
	"aspectra.local/aspectrad/internal/jobs"
	"aspectra.local/aspectrad/internal/store"
)

// TestRealRestic runs backup, restore test and app restore with the real
// restic binary (skipped when it is not installed).
func TestRealRestic(t *testing.T) {
	if _, err := exec.LookPath("restic"); err != nil {
		t.Skip("restic not installed")
	}
	dir := t.TempDir()
	data := filepath.Join(dir, "data")
	st, err := store.Open(data)
	if err != nil {
		t.Fatal(err)
	}
	defer st.DB.Close()
	st.SetSetting("marker", "vor der Sicherung")
	appDir := filepath.Join(data, "apps", "notes")
	os.MkdirAll(filepath.Join(appDir, "data"), 0o755)
	os.WriteFile(filepath.Join(appDir, "data", "note.txt"), []byte("original"), 0o644)
	jm := jobs.New(st.DB, hub.New())
	var compose []string
	s := New(st, slog.New(slog.NewTextHandler(io.Discard, nil)), Deps{DB: st.DB, Jobs: jm, DataDir: data,
		Apps: func() []string { return []string{"notes"} }, AppDir: func(id string) string { return filepath.Join(data, "apps", id) },
		Compose: func(ctx context.Context, id string, args ...string) error {
			compose = append(compose, strings.Join(args, " "))
			return nil
		}})
	if _, err := s.Save(Config{Target: Target{Type: "local", Path: filepath.Join(dir, "repo")}, StopApps: true, Keep: Keep{Daily: 3}}); err != nil {
		t.Fatal(err)
	}
	run := func(info jobs.Info, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		jm.Wait()
		got, log, _ := jm.Get(info.ID)
		if got.Status != "succeeded" {
			t.Fatalf("%s: %s\n%s", got.Kind, got.Error, log)
		}
	}
	run(s.Run("manual", "test"))
	if s.State().Warning != "" || s.State().LastTotal == 0 {
		t.Errorf("state %+v", s.State())
	}
	run(s.Check("manual", "test"))
	if !s.State().CheckOK {
		t.Error("check not ok")
	}
	snaps, err := s.Snapshots(context.Background(), false)
	if err != nil || len(snaps) != 1 || len(snaps[0].Apps) != 1 {
		t.Fatalf("%v %+v", err, snaps)
	}
	os.WriteFile(filepath.Join(appDir, "data", "note.txt"), []byte("kaputt"), 0o644)
	run(s.RestoreApp(snaps[0].ID, "notes", "test"))
	if b, _ := os.ReadFile(filepath.Join(appDir, "data", "note.txt")); string(b) != "original" {
		t.Errorf("restored %q", b)
	}
	if strings.Join(compose, ",") != "stop,start,down,up -d" {
		t.Errorf("compose %v", compose)
	}
}

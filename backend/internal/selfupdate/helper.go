package selfupdate

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Swap holds everything the helper touches, so tests can run it in a temp dir.
type Swap struct {
	Root     string // /opt/aspectra (bin/aspectrad, catalog/)
	Stage    string // unpacked package
	From, To string
	Restart  func() error
	Health   func() (string, error) // returns the running version
	Wait     time.Duration
	log      strings.Builder
}

func (w *Swap) logf(format string, a ...any) {
	fmt.Fprintf(&w.log, time.Now().Format("15:04:05 ")+format+"\n", a...)
}

func (w *Swap) path(p ...string) string { return filepath.Join(append([]string{w.Root}, p...)...) }

func copyFile(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".new"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, dst) // atomic: the running binary keeps its old inode
}

// waitFor polls the health endpoint until it reports version v.
func (w *Swap) waitFor(v string) error {
	deadline := time.Now().Add(w.Wait)
	last := ""
	for time.Now().Before(deadline) {
		got, err := w.Health()
		if err == nil && got == v {
			return nil
		}
		if err != nil {
			last = err.Error()
		} else {
			last = "meldet Version " + got
		}
		time.Sleep(time.Second)
	}
	return fmt.Errorf("aspectrad %s antwortet nicht (%s)", v, last)
}

// Run performs swap → restart → health check, rolling back on failure.
func (w *Swap) Run() Result {
	rb := w.path("rollback")
	os.RemoveAll(rb)
	if err := os.MkdirAll(rb, 0o755); err != nil {
		return Result{Status: "failed", Error: err.Error(), Log: w.log.String()}
	}
	// 1. keep the current version for rollback
	if err := copyFile(w.path("bin", "aspectrad"), filepath.Join(rb, "aspectrad"), 0o755); err != nil {
		return Result{Status: "failed", Error: "Sicherung des alten aspectrad fehlgeschlagen: " + err.Error(), Log: w.log.String()}
	}
	catalogMoved := os.Rename(w.path("catalog"), filepath.Join(rb, "catalog")) == nil
	w.logf("vorherige Version %s gesichert", w.From)

	restore := func(cause error) Result {
		w.logf("✗ %v – stelle %s wieder her", cause, w.From)
		copyFile(filepath.Join(rb, "aspectrad"), w.path("bin", "aspectrad"), 0o755)
		if catalogMoved {
			os.RemoveAll(w.path("catalog"))
			os.Rename(filepath.Join(rb, "catalog"), w.path("catalog"))
		}
		if err := w.Restart(); err != nil {
			w.logf("Neustart nach Rollback fehlgeschlagen: %v", err)
		}
		if err := w.waitFor(w.From); err != nil {
			return Result{Status: "failed", Error: cause.Error() + "; Rollback: " + err.Error(), Log: w.log.String()}
		}
		w.logf("↺ Version %s läuft wieder", w.From)
		return Result{Status: "rolled_back", Error: cause.Error(), Recovery: "Vorherige Version " + w.From + " (Daemon und App-Katalog) wiederhergestellt", Log: w.log.String()}
	}

	// 2. install the new files
	if err := copyFile(filepath.Join(w.Stage, "aspectrad"), w.path("bin", "aspectrad"), 0o755); err != nil {
		return restore(fmt.Errorf("neues aspectrad konnte nicht installiert werden: %w", err))
	}
	if err := os.Rename(filepath.Join(w.Stage, "catalog"), w.path("catalog")); err != nil {
		return restore(fmt.Errorf("neuer App-Katalog konnte nicht installiert werden: %w", err))
	}
	w.logf("Version %s installiert, starte aspectrad neu", w.To)

	// 3. restart and verify
	if err := w.Restart(); err != nil {
		return restore(fmt.Errorf("Neustart fehlgeschlagen: %w", err))
	}
	if err := w.waitFor(w.To); err != nil {
		return restore(err)
	}
	w.logf("✓ aspectraOS %s läuft", w.To)
	return Result{Status: "succeeded", Log: w.log.String()}
}

// HelperMain is "aspectrad selfupdate-apply …", started via systemd-run.
func HelperMain(args []string) int {
	fs := flag.NewFlagSet("selfupdate-apply", flag.ContinueOnError)
	job := fs.Int64("job", 0, "")
	stage := fs.String("stage", "", "")
	from := fs.String("from", "", "")
	to := fs.String("to", "", "")
	root := fs.String("root", "/opt/aspectra", "")
	data := fs.String("data", "/var/lib/aspectra", "")
	listen := fs.String("listen", ":80", "")
	if err := fs.Parse(args); err != nil || *job == 0 || *stage == "" || *to == "" {
		fmt.Fprintln(os.Stderr, "usage: aspectrad selfupdate-apply --job N --stage DIR --from V --to V")
		return 2
	}
	port := *listen
	if i := strings.LastIndex(port, ":"); i >= 0 {
		port = port[i+1:]
	}
	hc := &http.Client{Timeout: 3 * time.Second}
	w := &Swap{Root: *root, Stage: *stage, From: *from, To: *to, Wait: 150 * time.Second,
		Restart: func() error {
			out, err := exec.Command("systemctl", "restart", "aspectrad.service").CombinedOutput()
			if err != nil {
				return fmt.Errorf("%v: %s", err, strings.TrimSpace(string(out)))
			}
			return nil
		},
		Health: func() (string, error) {
			resp, err := hc.Get("http://127.0.0.1:" + port + "/api/health")
			if err != nil {
				return "", err
			}
			defer resp.Body.Close()
			var h struct{ Version string }
			if err := json.NewDecoder(resp.Body).Decode(&h); err != nil {
				return "", errors.New("ungültige Health-Antwort")
			}
			return h.Version, nil
		},
	}
	res := w.Run()
	res.Job = *job
	b, _ := json.Marshal(res)
	dst := filepath.Join(*data, "selfupdate", "result.json")
	os.WriteFile(dst+".tmp", b, 0o600)
	os.Rename(dst+".tmp", dst)
	fmt.Println(res.Status, res.Error)
	if res.Status != "succeeded" {
		return 1
	}
	return 0
}

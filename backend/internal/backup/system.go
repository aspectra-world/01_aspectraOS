package backup

// aspectraOS itself: what belongs to its backup, restoring it, and local
// restore points for a quick way back.
//
// The database cannot be swapped under a running aspectrad. A restore
// therefore prepares <data>/restore-pending and restarts the daemon, which
// puts it in place before it opens anything (ApplyPending). What was there
// before becomes a restore point, so every restore can be undone.

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"aspectra.local/aspectrad/internal/jobs"
	"aspectra.local/aspectrad/internal/store"
)

const (
	pendingName = "restore-pending"
	pointsName  = "restore-points"
	keepPoints  = 10
)

// notSystem: folders and files in the data directory that are backed up
// separately, are rebuilt on their own, or must not be copied while in use.
func notSystem(name string) bool {
	return slices.Contains([]string{"apps", "vms", "shares", "cache", "selfupdate", "credentials.txt"}, name) ||
		strings.HasPrefix(name, "aspectra.db") || strings.HasPrefix(name, "backup-") || strings.HasPrefix(name, "restore-") || strings.HasPrefix(name, ".")
}

// systemPaths are aspectraOS' own files next to the database (profile
// pictures, print archive, certificates …) and the server's configuration.
func (s *Service) systemPaths() []string {
	var out []string
	ents, _ := os.ReadDir(s.d.DataDir)
	for _, e := range ents {
		if !notSystem(e.Name()) {
			out = append(out, filepath.Join(s.d.DataDir, e.Name()))
		}
	}
	if s.d.Etc != "" {
		out = append(out, s.d.Etc)
	}
	return out
}

func (s *Service) printingDB() string { return filepath.Join(s.d.DataDir, "printing", "printing.db") }

// copyDBs writes consistent copies of the databases into dir.
func (s *Service) copyDBs(dir string) error {
	if _, err := s.d.DB.Exec("VACUUM INTO ?", filepath.Join(dir, "aspectra.db")); err != nil {
		return fmt.Errorf("Datenbank-Kopie: %w", err)
	}
	if _, err := os.Stat(s.printingDB()); err == nil {
		db, err := sql.Open("sqlite", "file:"+s.printingDB()+"?_pragma=busy_timeout(10000)")
		if err != nil {
			return err
		}
		defer db.Close()
		if _, err := db.Exec("VACUUM INTO ?", filepath.Join(dir, "printing.db")); err != nil {
			return fmt.Errorf("Druck-Datenbank: %w", err)
		}
	}
	return nil
}

// ---- restore points ----

// Point is a local restore point of aspectraOS' settings.
type Point struct {
	ID      string `json:"id"`
	Time    int64  `json:"time"`
	Reason  string `json:"reason"` // daily | manual | update | before-restore
	Version string `json:"version"`
	Size    int64  `json:"size"`
}

type pendingMeta struct {
	Time   int64    `json:"time"`   // of the state being restored
	Apps   []string `json:"apps"`   // apps whose data was restored along with it
	Source string   `json:"source"` // snapshot or restore point
}

var pointID = regexp.MustCompile(`^\d{10}-[a-z-]{1,20}$`)

func (s *Service) pointsDir() string { return filepath.Join(s.d.DataDir, pointsName) }

func newPoint(dataDir, reason, version string, now time.Time) (string, error) {
	dir := filepath.Join(dataDir, pointsName, fmt.Sprintf("%d-%s", now.Unix(), reason))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	b, _ := json.Marshal(Point{Time: now.Unix(), Reason: reason, Version: version})
	return dir, os.WriteFile(filepath.Join(dir, "meta.json"), b, 0o600)
}

// SavePoint stores the present settings as a local restore point.
func (s *Service) SavePoint(reason string) error {
	dir, err := newPoint(s.d.DataDir, reason, s.d.Version, s.Now())
	if err != nil {
		return err
	}
	os.Remove(filepath.Join(dir, "aspectra.db"))
	os.Remove(filepath.Join(dir, "printing.db"))
	if err := s.copyDBs(dir); err != nil {
		os.RemoveAll(dir)
		return err
	}
	for i, p := range s.Points() {
		if i >= keepPoints {
			os.RemoveAll(filepath.Join(s.pointsDir(), p.ID))
		}
	}
	return nil
}

// Points lists the restore points, newest first.
func (s *Service) Points() []Point {
	out := []Point{}
	ents, _ := os.ReadDir(s.pointsDir())
	for _, e := range ents {
		dir := filepath.Join(s.pointsDir(), e.Name())
		b, err := os.ReadFile(filepath.Join(dir, "meta.json"))
		if err != nil || !pointID.MatchString(e.Name()) {
			continue
		}
		if _, err := os.Stat(filepath.Join(dir, "aspectra.db")); err != nil {
			continue
		}
		var p Point
		json.Unmarshal(b, &p)
		p.ID = e.Name()
		filepath.WalkDir(dir, func(_ string, d os.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				if fi, err := d.Info(); err == nil {
					p.Size += fi.Size()
				}
			}
			return nil
		})
		out = append(out, p)
	}
	slices.SortFunc(out, func(a, b Point) int { return int(b.Time - a.Time) })
	return out
}

// Rollback returns aspectraOS' settings to a restore point.
func (s *Service) Rollback(id, user string) (jobs.Info, error) {
	if s.d.Restart == nil {
		return jobs.Info{}, errors.New("Nur auf einem installierten aspectraOS möglich")
	}
	dir := filepath.Join(s.pointsDir(), id)
	if !pointID.MatchString(id) || !slices.ContainsFunc(s.Points(), func(p Point) bool { return p.ID == id }) {
		return jobs.Info{}, errors.New("Wiederherstellungspunkt nicht gefunden")
	}
	return s.d.Jobs.Start("backup-restore", "aspectraos", "manual", user, func(j *jobs.Job) error {
		j.Step("Stand vorbereiten", 30)
		tmp, err := s.newPending()
		if err != nil {
			return err
		}
		for _, n := range []string{"aspectra.db", "printing.db"} {
			b, err := os.ReadFile(filepath.Join(dir, n))
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				return err
			}
			if err := os.WriteFile(filepath.Join(tmp, n), b, 0o600); err != nil {
				return err
			}
		}
		// a point made before a restore also holds the files that restore replaced
		if ents, _ := os.ReadDir(filepath.Join(dir, "files")); len(ents) > 0 {
			if out, err := s.host()(context.Background(), time.Hour, "cp", "-a", filepath.Join(dir, "files"), filepath.Join(tmp, "files")); err != nil {
				return fmt.Errorf("Dateien nicht kopiert: %s", lastLine(out, err))
			}
		}
		ts, _ := strconv.ParseInt(id[:10], 10, 64)
		return s.commitPending(j, tmp, pendingMeta{Time: ts, Source: id})
	})
}

func (s *Service) newPending() (string, error) {
	tmp := filepath.Join(s.d.DataDir, "restore-prepare")
	os.RemoveAll(tmp)
	return tmp, os.MkdirAll(tmp, 0o700)
}

// commitPending checks the prepared state and restarts aspectrad into it.
func (s *Service) commitPending(j *jobs.Job, tmp string, meta pendingMeta) error {
	j.Step("Datenbank prüfen", 90)
	if err := store.Check(filepath.Join(tmp, "aspectra.db")); err != nil {
		return err
	}
	b, _ := json.Marshal(meta)
	if err := os.WriteFile(filepath.Join(tmp, "meta.json"), b, 0o600); err != nil {
		return err
	}
	final := filepath.Join(s.d.DataDir, pendingName)
	os.RemoveAll(final)
	if err := os.Rename(tmp, final); err != nil {
		return err
	}
	j.Step("aspectraOS startet neu", 100)
	go func() {
		time.Sleep(1500 * time.Millisecond) // let the browser see the end of this job
		if err := s.d.Restart(); err != nil {
			s.log.Error("restart for restore", "err", err)
		}
	}()
	return nil
}

// ---- applying it at startup ----

// Applied describes a restore ApplyPending put in place.
type Applied struct {
	dataDir, point string
	files          []string
	meta           pendingMeta
}

// ApplyPending runs before the database is opened. It returns nil if nothing
// is pending.
func ApplyPending(dataDir, version string) (*Applied, error) {
	pend := filepath.Join(dataDir, pendingName)
	if _, err := os.Stat(filepath.Join(pend, "aspectra.db")); err != nil {
		os.RemoveAll(pend)
		return nil, nil
	}
	a := &Applied{dataDir: dataDir}
	b, _ := os.ReadFile(filepath.Join(pend, "meta.json"))
	json.Unmarshal(b, &a.meta)
	point, err := newPoint(dataDir, "before-restore", version, time.Now())
	if err != nil {
		return nil, err
	}
	a.point = point
	swap := func(cur, keep, next string) error { // current state → point, next → current
		if _, err := os.Lstat(cur); err == nil && keep != "" {
			if err := os.MkdirAll(filepath.Dir(keep), 0o700); err != nil {
				return err
			}
			if err := os.Rename(cur, keep); err != nil {
				return err
			}
		}
		if next == "" {
			return nil
		}
		if err := os.MkdirAll(filepath.Dir(cur), 0o700); err != nil {
			return err
		}
		return os.Rename(next, cur)
	}
	ents, _ := os.ReadDir(filepath.Join(pend, "files"))
	pdb := filepath.Join(dataDir, "printing", "printing.db")
	if _, err := os.Stat(filepath.Join(pend, "printing.db")); err == nil {
		for _, x := range []string{"-wal", "-shm", ""} { // out of the folder before it moves
			if err := swap(pdb+x, filepath.Join(point, "printing.db"+x), ""); err != nil {
				return a, err
			}
		}
	}
	for _, e := range ents {
		if err := swap(filepath.Join(dataDir, e.Name()), filepath.Join(point, "files", e.Name()), filepath.Join(pend, "files", e.Name())); err != nil {
			return a, err
		}
		a.files = append(a.files, e.Name())
	}
	if _, err := os.Stat(filepath.Join(pend, "printing.db")); err == nil {
		if err := swap(pdb, "", filepath.Join(pend, "printing.db")); err != nil {
			return a, err
		}
	}
	db := filepath.Join(dataDir, "aspectra.db")
	for _, x := range []string{"-wal", "-shm"} {
		if err := swap(db+x, filepath.Join(point, "aspectra.db"+x), ""); err != nil {
			return a, err
		}
	}
	if err := swap(db, filepath.Join(point, "aspectra.db"), filepath.Join(pend, "aspectra.db")); err != nil {
		return a, err
	}
	return a, os.RemoveAll(pend)
}

// Revert brings the previous state back when the restored one does not open.
func (a *Applied) Revert() error {
	db := filepath.Join(a.dataDir, "aspectra.db")
	for _, x := range []string{"-wal", "-shm", ""} {
		os.Remove(db + x)
		if err := os.Rename(filepath.Join(a.point, "aspectra.db"+x), db+x); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	for _, f := range a.files {
		os.RemoveAll(filepath.Join(a.dataDir, f))
		if err := os.Rename(filepath.Join(a.point, "files", f), filepath.Join(a.dataDir, f)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	pdb := filepath.Join(a.dataDir, "printing", "printing.db")
	for _, x := range []string{"-wal", "-shm", ""} {
		if _, err := os.Stat(filepath.Join(a.point, "printing.db"+x)); err == nil {
			os.Remove(pdb + x)
			os.Rename(filepath.Join(a.point, "printing.db"+x), pdb+x)
		}
	}
	return os.RemoveAll(a.point)
}

// Finish carries over what must not go back in time: the backup settings (they
// just worked) and which apps are really installed on this server.
func (a *Applied) Finish(st *store.Store, appsDir string) error {
	conn, err := st.DB.Conn(context.Background())
	if err != nil {
		return err
	}
	ctx := context.Background()
	run := func(q string, args ...any) error { _, err := conn.ExecContext(ctx, q, args...); return err }
	if err := run(`ATTACH ? AS old`, filepath.Join(a.point, "aspectra.db")); err != nil {
		conn.Close()
		return err
	}
	err = func() error {
		if err := run(`INSERT OR REPLACE INTO settings(key,value) SELECT key,value FROM old.settings WHERE key IN (?,?,?)`, configKey, stateKey, keyKey); err != nil {
			return err
		}
		restored := map[string]bool{}
		for _, x := range a.meta.Apps {
			restored[x] = true
		}
		rows, err := conn.QueryContext(ctx, `SELECT id FROM old.apps UNION SELECT id FROM main.apps`)
		if err != nil {
			return err
		}
		var ids []string
		for rows.Next() {
			var id string
			if rows.Scan(&id) == nil {
				ids = append(ids, id)
			}
		}
		rows.Close()
		for _, id := range ids {
			if _, err := os.Stat(filepath.Join(appsDir, id, "compose.yml")); err != nil {
				if err := run(`DELETE FROM main.apps WHERE id=?`, id); err != nil {
					return err
				}
			} else if !restored[id] {
				if err := run(`INSERT OR REPLACE INTO main.apps SELECT * FROM old.apps WHERE id=?`, id); err != nil {
					return err
				}
			}
		}
		return nil
	}()
	run(`DETACH old`)
	conn.Close()
	st.Notify("success", "aspectraOS zurückgesetzt", "Stand vom "+time.Unix(a.meta.Time, 0).Format("02.01.2006 15:04")+
		". Der Stand davor liegt als Wiederherstellungspunkt unter Einstellungen → Sicherungen.", time.Now().Unix())
	return err
}

// ---- restoring from a snapshot ----

func (s *Service) find(ctx context.Context, c Config, id string) (Snapshot, error) {
	list, err := s.snapshots(ctx, c)
	if err != nil {
		return Snapshot{}, err
	}
	for _, x := range list {
		if x.ID == id || x.Short == id {
			return x, nil
		}
	}
	return Snapshot{}, errors.New("Snapshot nicht gefunden")
}

// RestoreSystem restores aspectraOS' settings and files from a snapshot; with
// all, every app, virtual machine and folder in it as well – for a new or
// broken server.
func (s *Service) RestoreSystem(snapshot string, all bool, user string) (jobs.Info, error) {
	c, snapshot := s.pick(snapshot)
	if !snapID.MatchString(snapshot) {
		return jobs.Info{}, errors.New("Ungültiger Snapshot")
	}
	if s.d.Restart == nil {
		return jobs.Info{}, errors.New("Nur auf einem installierten aspectraOS möglich")
	}
	return s.d.Jobs.Start("backup-restore", "aspectraos", "manual", user, func(j *jobs.Job) error {
		ctx := context.Background()
		j.Step("Backup-Ziel verbinden", 3)
		done, err := s.open(ctx, c.Target)
		if err != nil {
			return err
		}
		defer done()
		snap, err := s.find(ctx, c, snapshot)
		if err != nil {
			return err
		}
		tmp, err := s.newPending()
		if err != nil {
			return err
		}
		defer os.RemoveAll(tmp)
		j.Step("Einstellungen aus der Sicherung holen", 8)
		raw := filepath.Join(tmp, "raw")
		args := []string{"restore", snap.ID, "--retry-lock", "10m", "--target", raw}
		var staged, files []string
		for _, p := range snap.Paths {
			dir, name := filepath.Split(p)
			switch {
			case name == "backup-staging":
				staged = append(staged, p)
			case filepath.Clean(dir) == filepath.Clean(s.d.DataDir) && !notSystem(name):
				files = append(files, p)
			default:
				continue
			}
			args = append(args, "--include", p)
		}
		if len(staged) != 1 {
			return errors.New("Dieser Snapshot enthält aspectraOS nicht")
		}
		if out, err := s.restic(ctx, c, nil, args...); err != nil {
			return fmt.Errorf("restic restore: %s", lastLine(out, err))
		}
		for _, n := range []string{"aspectra.db", "printing.db"} {
			err := os.Rename(filepath.Join(raw, staged[0], n), filepath.Join(tmp, n))
			if err != nil && (n == "aspectra.db" || !errors.Is(err, os.ErrNotExist)) {
				return errors.New("Die Datenbank fehlt in diesem Snapshot")
			}
		}
		os.MkdirAll(filepath.Join(tmp, "files"), 0o700)
		for _, p := range files {
			if err := os.Rename(filepath.Join(raw, p), filepath.Join(tmp, "files", filepath.Base(p))); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
		os.RemoveAll(raw)
		if err := store.Check(filepath.Join(tmp, "aspectra.db")); err != nil {
			return err // before anything else is touched
		}
		meta := pendingMeta{Time: snap.Time.Unix(), Source: snap.Short}
		if all {
			var failed []string
			own := s.ownContainers(ctx, c, snap)
			n := len(snap.Apps) + len(snap.VMs) + len(snap.Folders) + len(own)
			i := 0
			at := func(what string) {
				j.Step(fmt.Sprintf("%s (%d von %d)", what, i+1, n), 10+75*i/max(n, 1))
				i++
			}
			for _, a := range snap.Apps {
				at("App " + a)
				if err := s.restoreApp(ctx, c, j, snap.ID, a, false, nil); err != nil {
					j.Logf("  %s: %v", a, err)
					failed = append(failed, a)
					continue
				}
				meta.Apps = append(meta.Apps, a)
			}
			for _, v := range snap.VMs {
				at("VM " + v.Name)
				if s.d.VMs == nil {
					continue
				}
				if err := s.restoreVM(ctx, c, snap.ID, v.ID, nil); err != nil {
					j.Logf("  VM %s: %v", v.Name, err)
					failed = append(failed, "VM "+v.Name)
				}
			}
			for _, f := range snap.Folders {
				at("Ordner " + f)
				if err := s.restoreFolder(ctx, c, snap.ID, f, nil); err != nil {
					j.Logf("  %s: %v", f, err)
					failed = append(failed, f)
				}
			}
			for _, x := range own {
				at("Container " + x.Container)
				if err := s.restoreContainer(ctx, c, j, x.ID, LocalID, x.Container, false); err != nil {
					j.Logf("  %s: %v", x.Container, err)
					failed = append(failed, x.Container)
				}
			}
			if len(failed) > 0 {
				j.Logf("Nicht wiederhergestellt: %s – einzeln noch einmal versuchen", strings.Join(failed, ", "))
			}
		}
		return s.commitPending(j, tmp, meta)
	})
}

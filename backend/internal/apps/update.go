package apps

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"aspectra.local/aspectrad/internal/docker"
	"aspectra.local/aspectrad/internal/jobs"
)

// AppUpdate describes an available update for one installed app.
type AppUpdate struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	Installed     string   `json:"installedVersion"`
	Available     string   `json:"availableVersion"`
	CatalogUpdate bool     `json:"catalogUpdate"` // new manifest/compose version
	ImageUpdates  []string `json:"imageUpdates"`  // image refs whose registry digest changed
	Notice        string   `json:"notice"`
	Critical      bool     `json:"critical"`
	Changelog     string   `json:"changelog"`
	CheckErrors   []string `json:"checkErrors"`
}

// CheckUpdates compares installed apps with the catalog and asks the registry
// (through the Docker engine) whether tag-based images have new digests.
// Images pinned by digest only change with a catalog update.
func (m *Manager) CheckUpdates(ctx context.Context) []AppUpdate {
	out := []AppUpdate{}
	for id, inst := range m.InstalledApps() {
		man, ok := m.Cat().Apps[id]
		if !ok {
			continue
		}
		u := AppUpdate{ID: id, Name: man.Name, Installed: inst.Version, Available: man.Version,
			ImageUpdates: []string{}, CheckErrors: []string{}, Critical: man.Critical}
		if CompareVersions(man.Version, inst.Version) > 0 {
			u.CatalogUpdate, u.Notice, u.Changelog = true, man.UpdateNotice, man.Changelog
		}
		for _, ref := range m.images(ctx, id) {
			if strings.Contains(ref, "@sha256:") {
				continue
			}
			remote, err := m.Docker.RemoteDigest(ctx, ref)
			if err != nil {
				u.CheckErrors = append(u.CheckErrors, fmt.Sprintf("%s: %v", ref, err))
				continue
			}
			local, _, err := m.Docker.ImageDigests(ctx, ref)
			if err != nil {
				u.CheckErrors = append(u.CheckErrors, fmt.Sprintf("%s: lokales Image nicht gefunden", ref))
				continue
			}
			found := false
			for _, d := range local {
				if strings.HasSuffix(d, "@"+remote) {
					found = true
				}
			}
			if !found {
				u.ImageUpdates = append(u.ImageUpdates, ref)
			}
		}
		if u.CatalogUpdate || len(u.ImageUpdates) > 0 || len(u.CheckErrors) > 0 {
			out = append(out, u)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

const keepBackups = 5

func (m *Manager) backup(id string, digests string) (string, error) {
	dir := filepath.Join(m.appDir(id), "backups", time.Now().Format("20060102-150405"))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	src := m.appDir(id)
	if err := copyFile(filepath.Join(src, "compose.yml"), filepath.Join(dir, "compose.yml"), 0o644); err != nil {
		return "", err
	}
	if err := copyFile(filepath.Join(src, ".env"), filepath.Join(dir, ".env"), 0o600); err != nil {
		return "", err
	}
	var inst Installed
	m.DB.QueryRow(`SELECT id,version,installed_at,auto_update FROM apps WHERE id=?`, id).Scan(&inst.ID, &inst.Version, &inst.InstalledAt, &inst.AutoUpdate)
	meta, _ := json.MarshalIndent(map[string]any{"version": inst.Version, "digests": json.RawMessage(digestsOrEmpty(digests)), "createdAt": time.Now().Unix()}, "", "  ")
	os.WriteFile(filepath.Join(dir, "meta.json"), meta, 0o600)
	// prune old backups
	entries, _ := os.ReadDir(filepath.Dir(dir))
	if len(entries) > keepBackups {
		for _, e := range entries[:len(entries)-keepBackups] {
			os.RemoveAll(filepath.Join(filepath.Dir(dir), e.Name()))
		}
	}
	return dir, nil
}

func digestsOrEmpty(s string) string {
	if s == "" {
		return "{}"
	}
	return s
}

type UpdateOptions struct {
	Trigger      string // manual | auto
	User         string
	Acknowledged bool // user confirmed the update notice
	BackupData   bool // copy the data dir before updating (critical apps)
}

var ErrNeedsAck = errors.New("Dieses Update enthält wichtige Hinweise und muss bestätigt werden")

func (m *Manager) Update(id string, o UpdateOptions) (jobs.Info, error) {
	man, ok := m.Cat().Apps[id]
	if !ok {
		return jobs.Info{}, errors.New("App nicht im Katalog")
	}
	inst, ok := m.InstalledApps()[id]
	if !ok {
		return jobs.Info{}, errors.New("App ist nicht installiert")
	}
	catalogUpdate := CompareVersions(man.Version, inst.Version) > 0
	if catalogUpdate && man.UpdateNotice != "" && !o.Acknowledged {
		return jobs.Info{}, ErrNeedsAck
	}
	return m.Jobs.Start("app-update", id, o.Trigger, o.User, func(j *jobs.Job) error {
		return m.runUpdate(j, man, inst, catalogUpdate, o)
	})
}

func (m *Manager) runUpdate(j *jobs.Job, man *Manifest, inst Installed, catalogUpdate bool, o UpdateOptions) error {
	ctx := context.Background()
	id := man.ID
	dir := m.appDir(id)
	j.SetVersions(inst.Version, man.Version)

	j.Step("Aktuellen Stand sichern", 5)
	oldDigestsJSON, oldDigests := m.currentDigests(ctx, id)
	j.SetDigests(oldDigestsJSON, "")
	bdir, err := m.backup(id, oldDigestsJSON)
	if err != nil {
		return fmt.Errorf("Sicherung der Konfiguration fehlgeschlagen: %w", err)
	}
	j.Logf("Konfiguration gesichert: %s", bdir)

	j.Step("Speicherplatz prüfen", 10)
	if free := freeBytes(m.DataDir); free < 2<<30 {
		return fmt.Errorf("Zu wenig freier Speicher (%.1f GB, mindestens 2 GB nötig)", float64(free)/(1<<30))
	}

	if o.BackupData && man.Backup == "data-dir" {
		j.Step("App stoppen und Daten sichern", 15)
		if _, err := m.compose(ctx, j, id, "stop"); err != nil {
			return err
		}
		if _, err := runCmd(ctx, "cp", "-a", "--reflink=auto", filepath.Join(dir, "data"), filepath.Join(bdir, "data")); err != nil {
			m.compose(ctx, j, id, "start")
			return fmt.Errorf("Datensicherung fehlgeschlagen: %w", err)
		}
		j.Logf("Daten gesichert nach %s", filepath.Join(bdir, "data"))
	}

	if catalogUpdate {
		j.Step("Neue App-Konfiguration übernehmen", 20)
		env, err := m.buildEnv(man, readEnv(filepath.Join(dir, ".env")), nil)
		if err != nil {
			return err
		}
		if err := copyFile(filepath.Join(man.dir, man.Compose), filepath.Join(dir, "compose.yml"), 0o644); err != nil {
			return err
		}
		if err := writeEnv(filepath.Join(dir, ".env"), env); err != nil {
			return err
		}
		if _, err := m.writeCert(man); err != nil {
			return err
		}
	}

	rollback := func(cause error) error {
		j.Step("Fehler – stelle vorherigen Stand wieder her (best effort)", 90)
		copyFile(filepath.Join(bdir, "compose.yml"), filepath.Join(dir, "compose.yml"), 0o644)
		copyFile(filepath.Join(bdir, ".env"), filepath.Join(dir, ".env"), 0o600)
		// re-point tags to the previous image IDs so "up" uses the old images
		for ref, v := range oldDigests {
			if i := strings.LastIndex(v, "("); i > 0 {
				short := strings.TrimSuffix(v[i+1:], ")")
				name, tag := docker.SplitRef(ref)
				if !strings.HasPrefix(tag, "sha256:") {
					if _, err := runCmd(ctx, "docker", "image", "tag", short, name+":"+tag); err != nil {
						j.Logf("Tag %s konnte nicht zurückgesetzt werden: %v", ref, err)
					}
				}
			}
		}
		if _, err := m.compose(ctx, j, id, "up", "-d", "--pull", "never"); err != nil {
			j.Recovered("Rollback versucht, Container starten aber nicht: " + err.Error())
			return fmt.Errorf("%v – Rollback ebenfalls fehlgeschlagen", cause)
		}
		j.Recovered("Vorherige Konfiguration und Images wiederhergestellt. Hinweis: Datenbank- und Dateiänderungen der neuen Version werden dadurch NICHT rückgängig gemacht." +
			map[bool]string{true: " Datensicherung liegt in " + filepath.Join(bdir, "data"), false: ""}[o.BackupData && man.Backup == "data-dir"])
		return cause
	}

	j.Step("Neue Images herunterladen", 30)
	if _, err := m.compose(ctx, j, id, "pull"); err != nil {
		if catalogUpdate {
			return rollback(err)
		}
		return err // nothing changed yet
	}
	j.Step("Container kontrolliert ersetzen", 60)
	if _, err := m.compose(ctx, j, id, "up", "-d", "--remove-orphans"); err != nil {
		return rollback(err)
	}
	j.Step("Healthcheck", 80)
	if err := m.waitHealthy(ctx, j, man); err != nil {
		return rollback(fmt.Errorf("App nach Update nicht bereit: %w", err))
	}
	newJSON, _ := m.currentDigests(ctx, id)
	j.SetDigests("", newJSON)
	m.DB.Exec(`UPDATE apps SET version=? WHERE id=?`, man.Version, id)
	j.Logf("Vorherige Images bleiben für einen möglichen Rollback erhalten.")
	return nil
}

func runCmd(ctx context.Context, name string, args ...string) (string, error) {
	cctx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()
	out, err := execCommand(cctx, name, args...).CombinedOutput()
	if err != nil {
		return string(out), fmt.Errorf("%v: %s", err, lastLine(string(out)))
	}
	return string(out), nil
}

var execCommand = exec.CommandContext

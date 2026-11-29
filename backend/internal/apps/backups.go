package apps

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
)

type Backup struct {
	App       string `json:"app"`
	Name      string `json:"name"`
	Version   string `json:"version"`
	CreatedAt int64  `json:"createdAt"`
	HasData   bool   `json:"hasData"`
	Size      int64  `json:"size"`
}

var backupNameRe = regexp.MustCompile(`^\d{8}-\d{6}$`)

// Backups lists the safety copies created before app updates.
func (m *Manager) Backups() []Backup {
	out := []Backup{}
	apps, _ := os.ReadDir(m.DataDir)
	for _, a := range apps {
		if !a.IsDir() || !ValidAppID(a.Name()) {
			continue
		}
		dir := filepath.Join(m.DataDir, a.Name(), "backups")
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			if !e.IsDir() || !backupNameRe.MatchString(e.Name()) {
				continue
			}
			b := Backup{App: a.Name(), Name: e.Name()}
			p := filepath.Join(dir, e.Name())
			var meta struct {
				Version   string `json:"version"`
				CreatedAt int64  `json:"createdAt"`
			}
			if raw, err := os.ReadFile(filepath.Join(p, "meta.json")); err == nil {
				json.Unmarshal(raw, &meta)
			}
			b.Version, b.CreatedAt = meta.Version, meta.CreatedAt
			_, err := os.Stat(filepath.Join(p, "data"))
			b.HasData = err == nil
			filepath.WalkDir(p, func(_ string, d fs.DirEntry, err error) error {
				if err == nil && !d.IsDir() {
					if i, e := d.Info(); e == nil {
						b.Size += i.Size()
					}
				}
				return nil
			})
			out = append(out, b)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt > out[j].CreatedAt })
	return out
}

func (m *Manager) DeleteBackup(app, name string) error {
	if !ValidAppID(app) || !backupNameRe.MatchString(name) {
		return errors.New("ungültige Sicherung")
	}
	p := filepath.Join(m.DataDir, app, "backups", name)
	if _, err := os.Stat(p); err != nil {
		return errors.New("Sicherung nicht gefunden")
	}
	return os.RemoveAll(p)
}

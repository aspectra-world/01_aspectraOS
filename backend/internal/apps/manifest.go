// Package apps implements the aspectraOS app catalog and the lifecycle of
// installed apps (install, start, stop, update, uninstall) via Docker Compose.
package apps

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// ManifestVersion is the schema version this build understands.
const ManifestVersion = 1

var appIDRe = regexp.MustCompile(`^[a-z][a-z0-9-]{1,40}$`)

func ValidAppID(id string) bool { return appIDRe.MatchString(id) }

type EnvField struct {
	Key         string `yaml:"key" json:"key"`
	Label       string `yaml:"label" json:"label"`
	Description string `yaml:"description" json:"description,omitempty"`
	Default     string `yaml:"default" json:"default"`
	Required    bool   `yaml:"required" json:"required"`
	Secret      bool   `yaml:"secret" json:"secret"` // user-provided but hidden
	Pattern     string `yaml:"pattern" json:"pattern,omitempty"`
}

type GeneratedSecret struct {
	Key    string `yaml:"key" json:"key"`
	Length int    `yaml:"length" json:"length"`
}

type Manifest struct {
	ManifestVersion int      `yaml:"manifestVersion" json:"manifestVersion"`
	ID              string   `yaml:"id" json:"id"`
	Name            string   `yaml:"name" json:"name"`
	Version         string   `yaml:"version" json:"version"`
	Tagline         string   `yaml:"tagline" json:"tagline"`
	Description     string   `yaml:"description" json:"description"`
	Category        string   `yaml:"category" json:"category"`
	Developer       string   `yaml:"developer" json:"developer"`
	Website         string   `yaml:"website" json:"website"`
	Source          string   `yaml:"source" json:"source"`
	License         string   `yaml:"license" json:"license"`
	Icon            string   `yaml:"icon" json:"icon"`
	Screenshots     []string `yaml:"screenshots" json:"screenshots"`
	Featured        bool     `yaml:"featured" json:"featured"`
	Architectures   []string `yaml:"architectures" json:"architectures"`
	Port            int      `yaml:"port" json:"port"`
	Path            string   `yaml:"path" json:"path"`
	HTTPS           bool     `yaml:"https" json:"https"` // serves TLS itself, with the server's certificate from ${APP_TLS_DIR}
	Compose         string   `yaml:"compose" json:"compose"`
	Requires        struct {
		MemoryMB int `yaml:"memoryMB" json:"memoryMB"`
		DiskGB   int `yaml:"diskGB" json:"diskGB"`
	} `yaml:"requires" json:"requires"`
	Dependencies []string          `yaml:"dependencies" json:"dependencies"`
	Conflicts    []string          `yaml:"conflicts" json:"conflicts"`
	Env          []EnvField        `yaml:"env" json:"env"`
	Secrets      []GeneratedSecret `yaml:"secrets" json:"-"`
	Health       struct {
		HTTPPath   string `yaml:"httpPath" json:"httpPath"`
		TimeoutSec int    `yaml:"timeoutSec" json:"timeoutSec"`
	} `yaml:"health" json:"health"`
	Critical     bool   `yaml:"critical" json:"critical"` // holds user data that matters → backup prompt
	Backup       string `yaml:"backup" json:"backup"`     // "" | "data-dir"
	Changelog    string `yaml:"changelog" json:"changelog"`
	UpdateNotice string `yaml:"updateNotice" json:"updateNotice"` // shown before updating; requires acknowledgement
	DefaultLogin string `yaml:"defaultLogin" json:"defaultLogin"`
	Notes        string `yaml:"notes" json:"notes"`

	// set for apps from additional store sources (never read from app.yml)
	SourceID   string `yaml:"-" json:"sourceId,omitempty"`
	SourceName string `yaml:"-" json:"sourceName,omitempty"`
	Unverified bool   `yaml:"-" json:"unverified"`

	dir string
}

func (m *Manifest) Dir() string { return m.dir }

func (m *Manifest) validate() error {
	var errs []string
	if m.ManifestVersion != ManifestVersion {
		errs = append(errs, fmt.Sprintf("manifestVersion %d nicht unterstützt", m.ManifestVersion))
	}
	if !ValidAppID(m.ID) {
		errs = append(errs, "ungültige id")
	}
	if m.Name == "" || m.Version == "" || m.Category == "" {
		errs = append(errs, "name/version/category fehlen")
	}
	if m.Compose == "" {
		m.Compose = "compose.yml"
	}
	if strings.Contains(m.Compose, "/") || strings.Contains(m.Icon, "/") {
		errs = append(errs, "compose/icon müssen Dateinamen im App-Ordner sein")
	}
	if m.Port < 0 || m.Port > 65535 {
		errs = append(errs, "ungültiger port")
	}
	envKey := regexp.MustCompile(`^[A-Z][A-Z0-9_]{0,63}$`)
	for _, e := range m.Env {
		if !envKey.MatchString(e.Key) || strings.HasPrefix(e.Key, "APP_") {
			errs = append(errs, "ungültiger env key "+e.Key)
		}
		if e.Pattern != "" {
			if _, err := regexp.Compile(e.Pattern); err != nil {
				errs = append(errs, "ungültiges pattern für "+e.Key)
			}
		}
	}
	for _, s := range m.Secrets {
		if !envKey.MatchString(s.Key) || s.Length < 16 || s.Length > 128 {
			errs = append(errs, "ungültiges secret "+s.Key)
		}
	}
	if m.Health.TimeoutSec <= 0 {
		m.Health.TimeoutSec = 180
	}
	if len(errs) > 0 {
		return errors.New(strings.Join(errs, "; "))
	}
	return nil
}

type Catalog struct {
	Dir    string
	Apps   map[string]*Manifest
	Errors map[string]string // invalid manifests are reported, never offered
}

func LoadCatalog(dir string) (*Catalog, error) {
	c := &Catalog{Dir: dir, Apps: map[string]*Manifest{}, Errors: map[string]string{}}
	entries, err := os.ReadDir(filepath.Join(dir, "apps"))
	if err != nil {
		return nil, fmt.Errorf("Katalog nicht lesbar: %w", err)
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		d := filepath.Join(dir, "apps", e.Name())
		b, err := os.ReadFile(filepath.Join(d, "app.yml"))
		if err != nil {
			c.Errors[e.Name()] = err.Error()
			continue
		}
		var m Manifest
		if err := yaml.Unmarshal(b, &m); err != nil {
			c.Errors[e.Name()] = err.Error()
			continue
		}
		if err := m.validate(); err != nil {
			c.Errors[e.Name()] = err.Error()
			continue
		}
		if m.ID != e.Name() {
			c.Errors[e.Name()] = "id passt nicht zum Ordnernamen"
			continue
		}
		if _, err := os.Stat(filepath.Join(d, m.Compose)); err != nil {
			c.Errors[e.Name()] = "compose-Datei fehlt"
			continue
		}
		m.dir = d
		c.Apps[m.ID] = &m
	}
	return c, nil
}

func (c *Catalog) Sorted() []*Manifest {
	out := make([]*Manifest, 0, len(c.Apps))
	for _, m := range c.Apps {
		out = append(out, m)
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out
}

// CompareVersions compares dotted versions numerically where possible
// ("v1.2.10" > "v1.2.9"). Returns -1, 0, 1.
func CompareVersions(a, b string) int {
	pa := strings.FieldsFunc(strings.TrimPrefix(a, "v"), func(r rune) bool { return r == '.' || r == '-' || r == '+' })
	pb := strings.FieldsFunc(strings.TrimPrefix(b, "v"), func(r rune) bool { return r == '.' || r == '-' || r == '+' })
	for i := 0; i < len(pa) || i < len(pb); i++ {
		var x, y string
		if i < len(pa) {
			x = pa[i]
		}
		if i < len(pb) {
			y = pb[i]
		}
		var nx, ny int
		_, ex := fmt.Sscanf(x, "%d", &nx)
		_, ey := fmt.Sscanf(y, "%d", &ny)
		if ex == nil && ey == nil {
			if nx != ny {
				if nx < ny {
					return -1
				}
				return 1
			}
			continue
		}
		if x != y {
			if x < y {
				return -1
			}
			return 1
		}
	}
	return 0
}

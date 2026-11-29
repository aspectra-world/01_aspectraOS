package apps

// Additional app store sources ("Fremdquellen"): an administrator adds an
// https link to a ZIP or tar.gz archive of an app catalog (or a GitHub
// repository, which is fetched as its ZIP archive). Two layouts are understood:
//
//   - the aspectraOS layout: <any>/apps/<id>/{app.yml,compose.yml,icon}
//   - the CasaOS AppStore layout: <any>/Apps/<Name>/docker-compose.yml with
//     x-casaos metadata; converted into an aspectraOS manifest on import
//     (format compatibility only, no CasaOS code is used).
//
// Imported apps are never trusted: they are marked unverified, their compose
// files must pass checkForeignCompose, and an app id that already exists
// (built-in or from an earlier source) is skipped.

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"

	"aspectra.local/aspectrad/internal/imaging"
)

// limits; variables so tests can lower them
var (
	maxArchiveBytes int64 = 150 << 20 // download limit
	fetchTimeout          = 3 * time.Minute
)

const (
	maxSources       = 12
	maxExtractTotal  = 300 << 20 // sum of all extracted files
	maxEntries       = 60000     // entries looked at in one archive
	maxComposeBytes  = 512 << 10
	maxImageBytes    = 4 << 20
	maxAppsPerSource = 600
	sourcesKey       = "store.sources"
)

var (
	ErrUnsafePath = errors.New("Archiv enthält unsichere Pfade (absolut oder mit ..)")
	ErrTooBig     = errors.New("Archiv überschreitet die Größengrenze (150 MB Download, 300 MB entpackt) – viele Kataloge bieten ein schlankes Archiv ohne Screenshots an")
)

// Source is one additional app store source.
type Source struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	URL       string `json:"url"`
	Format    string `json:"format"` // aspectra | casaos | mixed | ""
	AddedAt   int64  `json:"addedAt"`
	UpdatedAt int64  `json:"updatedAt"`
	Apps      int    `json:"apps"`
	Skipped   int    `json:"skipped"`
	Error     string `json:"error,omitempty"`
}

// SettingStore is the part of the database the sources need.
type SettingStore interface {
	Setting(key, def string) string
	SetSetting(key, value string) error
}

type Sources struct {
	Manager *Manager
	Store   SettingStore
	Dir     string       // <data>/store-sources
	HTTP    *http.Client // nil = default client with https-only redirects
	Now     func() time.Time

	mu   sync.Mutex
	base *Catalog
}

// Init remembers the built-in catalog and publishes it merged with all sources.
func (s *Sources) Init(base *Catalog) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.base = base
	s.rebuild(s.load())
}

func (s *Sources) load() []Source {
	out := []Source{}
	json.Unmarshal([]byte(s.Store.Setting(sourcesKey, "[]")), &out)
	return out
}

func (s *Sources) save(list []Source) error {
	b, _ := json.Marshal(list)
	return s.Store.SetSetting(sourcesKey, string(b))
}

func (s *Sources) List() []Source {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.load()
}

func (s *Sources) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// rebuild merges the built-in catalog with every imported source, first come first served.
func (s *Sources) rebuild(list []Source) []Source {
	merged := &Catalog{Apps: map[string]*Manifest{}, Errors: map[string]string{}}
	if s.base != nil {
		merged.Dir = s.base.Dir
		for k, v := range s.base.Apps {
			merged.Apps[k] = v
		}
		for k, v := range s.base.Errors {
			merged.Errors[k] = v
		}
	}
	for i := range list {
		src := &list[i]
		src.Apps, src.Skipped = 0, 0
		c, err := LoadCatalog(filepath.Join(s.Dir, src.ID))
		if err != nil {
			if src.Error == "" {
				src.Error = "Katalog nicht lesbar"
			}
			continue
		}
		for id, e := range c.Errors {
			merged.Errors[src.Name+"/"+id] = e
			src.Skipped++
		}
		failed := map[string]string{}
		if b, err := os.ReadFile(filepath.Join(s.Dir, src.ID, importErrorsFile)); err == nil {
			json.Unmarshal(b, &failed)
		}
		for name, e := range failed {
			merged.Errors[src.Name+"/"+name] = e
			src.Skipped++
		}
		for _, m := range c.Sorted() {
			if _, taken := merged.Apps[m.ID]; taken {
				merged.Errors[src.Name+"/"+m.ID] = "App-ID ist bereits vergeben – übersprungen"
				src.Skipped++
				continue
			}
			m.SourceID, m.SourceName, m.Unverified = src.ID, src.Name, true
			merged.Apps[m.ID] = m
			src.Apps++
		}
	}
	if s.Manager != nil {
		s.Manager.SetCatalog(merged)
	}
	return list
}

// NormalizeSourceURL checks a source link and turns GitHub repository links
// into their ZIP archive. Only https is allowed, and no credentials in the URL
// (they would end up in the settings and the audit log).
func NormalizeSourceURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if len(raw) > 2048 {
		return "", errors.New("Link ist zu lang")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "", errors.New("Ungültiger Link")
	}
	if u.Scheme != "https" {
		return "", errors.New("Nur https-Links sind erlaubt")
	}
	if u.User != nil {
		return "", errors.New("Zugangsdaten im Link sind nicht erlaubt")
	}
	u.Fragment = ""
	if strings.EqualFold(u.Hostname(), "github.com") {
		parts := strings.Split(strings.Trim(u.Path, "/"), "/")
		if len(parts) == 2 {
			u.Path = "/" + parts[0] + "/" + strings.TrimSuffix(parts[1], ".git") + "/archive/HEAD.zip"
			u.RawQuery = ""
		} else if len(parts) >= 4 && parts[2] == "tree" {
			u.Path = "/" + parts[0] + "/" + parts[1] + "/archive/refs/heads/" + strings.Join(parts[3:], "/") + ".zip"
			u.RawQuery = ""
		}
	}
	return u.String(), nil
}

func sourceID(u string) string {
	h := sha256.Sum256([]byte(u))
	return hex.EncodeToString(h[:6])
}

func sourceName(u string) string {
	p, _ := url.Parse(u)
	parts := strings.Split(strings.Trim(p.Path, "/"), "/")
	if strings.EqualFold(p.Hostname(), "github.com") && len(parts) >= 2 {
		return parts[0] + "/" + parts[1]
	}
	last := strings.TrimSuffix(strings.TrimSuffix(path.Base(p.Path), ".zip"), ".tar.gz")
	if last == "" || last == "." || last == "/" {
		return p.Hostname()
	}
	return p.Hostname() + "/" + last
}

// Add downloads and imports a new source.
func (s *Sources) Add(ctx context.Context, raw string) (Source, error) {
	u, err := NormalizeSourceURL(raw)
	if err != nil {
		return Source{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	list := s.load()
	if len(list) >= maxSources {
		return Source{}, fmt.Errorf("Höchstens %d Quellen", maxSources)
	}
	id := sourceID(u)
	for _, x := range list {
		if x.ID == id {
			return Source{}, errors.New("Diese Quelle ist bereits hinzugefügt")
		}
	}
	src := Source{ID: id, Name: sourceName(u), URL: u, AddedAt: s.now().Unix()}
	format, err := s.fetchAndImport(ctx, src)
	if err != nil {
		return Source{}, err
	}
	src.Format, src.UpdatedAt = format, s.now().Unix()
	list = s.rebuild(append(list, src))
	if err := s.save(list); err != nil {
		return Source{}, err
	}
	return list[len(list)-1], nil
}

// Refresh downloads a source again. On failure the previous import stays active.
func (s *Sources) Refresh(ctx context.Context, id string) (Source, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := s.load()
	i := slices.IndexFunc(list, func(x Source) bool { return x.ID == id })
	if i < 0 {
		return Source{}, errors.New("Quelle nicht gefunden")
	}
	format, err := s.fetchAndImport(ctx, list[i])
	if err != nil {
		list[i].Error = err.Error()
	} else {
		list[i].Format, list[i].UpdatedAt, list[i].Error = format, s.now().Unix(), ""
	}
	list = s.rebuild(list)
	if serr := s.save(list); serr != nil && err == nil {
		err = serr
	}
	return list[i], err
}

// Remove deletes a source. Installed apps from it must be uninstalled first,
// otherwise they could no longer be updated or reinstalled.
func (s *Sources) Remove(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := s.load()
	i := slices.IndexFunc(list, func(x Source) bool { return x.ID == id })
	if i < 0 {
		return errors.New("Quelle nicht gefunden")
	}
	if s.Manager != nil {
		inst := s.Manager.InstalledApps()
		for _, m := range s.Manager.Cat().Apps {
			if _, ok := inst[m.ID]; ok && m.SourceID == id {
				return fmt.Errorf("„%s“ aus dieser Quelle ist installiert – bitte zuerst deinstallieren", m.Name)
			}
		}
	}
	list = slices.Delete(list, i, i+1)
	if err := s.save(list); err != nil {
		return err
	}
	s.rebuild(list)
	return os.RemoveAll(filepath.Join(s.Dir, id))
}

func (s *Sources) client() *http.Client {
	if s.HTTP != nil {
		return s.HTTP
	}
	return &http.Client{Timeout: fetchTimeout, CheckRedirect: httpsOnlyRedirect}
}

func httpsOnlyRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 5 {
		return errors.New("zu viele Weiterleitungen")
	}
	if req.URL.Scheme != "https" {
		return errors.New("Weiterleitung auf einen Nicht-https-Link abgelehnt")
	}
	return nil
}

// fetchAndImport downloads the archive to a temp file, extracts the relevant
// files into a staging dir, converts them and swaps the result in.
func (s *Sources) fetchAndImport(ctx context.Context, src Source) (string, error) {
	if err := os.MkdirAll(s.Dir, 0o755); err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, src.URL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "aspectraOS-store")
	res, err := s.client().Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return "", errors.New("Zeitüberschreitung beim Herunterladen")
		}
		return "", errors.New("Quelle nicht erreichbar")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("Quelle antwortet mit HTTP %d", res.StatusCode)
	}
	if res.ContentLength > maxArchiveBytes {
		return "", ErrTooBig
	}
	tmp, err := os.CreateTemp(s.Dir, ".download-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	n, err := io.Copy(tmp, io.LimitReader(res.Body, maxArchiveBytes+1))
	if err != nil {
		return "", errors.New("Download abgebrochen")
	}
	if n > maxArchiveBytes {
		return "", ErrTooBig
	}
	stage, err := os.MkdirTemp(s.Dir, ".stage-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(stage)
	raw := filepath.Join(stage, "raw")
	if err := extractArchive(tmp, n, raw); err != nil {
		return "", err
	}
	out := filepath.Join(stage, "out")
	format, count, err := convertTree(raw, out)
	if err != nil {
		return "", err
	}
	s.fetchIcons(ctx, out)
	if count == 0 {
		return "", errors.New("Keine Apps im Archiv gefunden (erwartet: apps/<id>/app.yml oder CasaOS-docker-compose.yml)")
	}
	final := filepath.Join(s.Dir, src.ID)
	old := final + ".old"
	os.RemoveAll(old)
	if _, err := os.Stat(final); err == nil {
		if err := os.Rename(final, old); err != nil {
			return "", err
		}
	}
	if err := os.Rename(out, final); err != nil {
		os.Rename(old, final)
		return "", err
	}
	os.RemoveAll(old)
	return format, nil
}

// ---- archive extraction ----

// safeRel validates one archive member name and returns it as a clean relative path.
func safeRel(name string) (string, error) {
	if strings.Contains(name, `\`) || strings.ContainsRune(name, 0) || strings.HasPrefix(name, "/") || len(name) > 1024 {
		return "", ErrUnsafePath
	}
	for _, seg := range strings.Split(name, "/") {
		if seg == ".." {
			return "", ErrUnsafePath
		}
	}
	clean := path.Clean(name)
	if !filepath.IsLocal(clean) {
		return "", ErrUnsafePath
	}
	return clean, nil
}

// wanted reports whether an archive member is needed for the import and its size limit.
func wanted(rel string) (bool, int64) {
	base := strings.ToLower(path.Base(rel))
	switch base {
	case "app.yml", "app.yaml", "compose.yml", "compose.yaml", "docker-compose.yml", "docker-compose.yaml":
		return true, maxComposeBytes
	}
	switch strings.ToLower(path.Ext(base)) {
	case ".png", ".jpg", ".jpeg", ".webp", ".svg":
		return true, maxImageBytes
	}
	return false, 0
}

type extractor struct {
	dest    string
	total   int64
	entries int
}

func (x *extractor) file(name string, size int64, regular bool, open func() (io.ReadCloser, error)) error {
	x.entries++
	if x.entries > maxEntries {
		return errors.New("Archiv enthält zu viele Einträge")
	}
	rel, err := safeRel(name)
	if err != nil {
		return err
	}
	if !regular { // directories, symlinks, devices: never materialized
		return nil
	}
	ok, limit := wanted(rel)
	if !ok || size > limit {
		return nil
	}
	x.total += size
	if x.total > maxExtractTotal {
		return ErrTooBig
	}
	dst := filepath.Join(x.dest, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	rc, err := open()
	if err != nil {
		return err
	}
	defer rc.Close()
	f, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return nil // duplicate member: first one wins
	}
	defer f.Close()
	// never trust the declared size
	n, err := io.Copy(f, io.LimitReader(rc, limit+1))
	if err != nil {
		return errors.New("Archiv ist beschädigt")
	}
	if n > limit {
		f.Close()
		os.Remove(dst)
	}
	return nil
}

func extractArchive(f *os.File, size int64, dest string) error {
	if err := os.MkdirAll(dest, 0o755); err != nil {
		return err
	}
	head := make([]byte, 4)
	if _, err := f.ReadAt(head, 0); err != nil {
		return errors.New("Leere oder ungültige Datei")
	}
	x := &extractor{dest: dest}
	switch {
	case bytes.HasPrefix(head, []byte("PK\x03\x04")) || bytes.HasPrefix(head, []byte("PK\x05\x06")):
		zr, err := zip.NewReader(f, size)
		if err != nil {
			return errors.New("ZIP-Archiv ist beschädigt")
		}
		for _, zf := range zr.File {
			if err := x.file(zf.Name, int64(zf.UncompressedSize64), zf.Mode().IsRegular(), zf.Open); err != nil {
				return err
			}
		}
		return nil
	case head[0] == 0x1f && head[1] == 0x8b:
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			return err
		}
		gz, err := gzip.NewReader(f)
		if err != nil {
			return errors.New("tar.gz-Archiv ist beschädigt")
		}
		defer gz.Close()
		tr := tar.NewReader(gz)
		for {
			h, err := tr.Next()
			if err == io.EOF {
				return nil
			}
			if err != nil {
				return errors.New("tar.gz-Archiv ist beschädigt")
			}
			if h.Typeflag == tar.TypeXGlobalHeader { // pax header from git archive
				continue
			}
			body := io.NopCloser(tr)
			if err := x.file(h.Name, h.Size, h.Typeflag == tar.TypeReg, func() (io.ReadCloser, error) { return body, nil }); err != nil {
				return err
			}
		}
	}
	return errors.New("Kein ZIP- oder tar.gz-Archiv")
}

// ---- conversion ----

// convertTree finds app folders below raw and writes a valid aspectraOS
// catalog (out/apps/<id>/...) from them.
func convertTree(raw, out string) (format string, count int, err error) {
	if err := os.MkdirAll(filepath.Join(out, "apps"), 0o755); err != nil {
		return "", 0, err
	}
	var dirs []string
	filepath.WalkDir(raw, func(p string, d os.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			dirs = append(dirs, p)
		}
		return nil
	})
	sort.Strings(dirs)
	native, casa := 0, 0
	failed := map[string]string{}
	defer func() {
		if len(failed) > 0 {
			b, _ := json.Marshal(failed)
			os.WriteFile(filepath.Join(out, importErrorsFile), b, 0o644)
		}
	}()
	for _, d := range dirs {
		if count >= maxAppsPerSource {
			break
		}
		var cerr error
		if b, rerr := readFirst(d, "app.yml", "app.yaml"); rerr == nil {
			_, cerr = importNative(d, b, out)
			if cerr == nil {
				native++
			}
		} else if b, rerr := readFirst(d, "docker-compose.yml", "docker-compose.yaml", "compose.yml", "compose.yaml"); rerr == nil && bytes.Contains(b, []byte("x-casaos")) {
			_, cerr = importCasaOS(d, b, out)
			if cerr == nil {
				casa++
			}
		} else {
			continue
		}
		if cerr != nil {
			if len(failed) < 200 {
				failed[filepath.Base(d)] = cerr.Error()
			}
			continue
		}
		count++
	}
	switch {
	case native > 0 && casa > 0:
		format = "mixed"
	case casa > 0:
		format = "casaos"
	case native > 0:
		format = "aspectra"
	}
	return format, count, nil
}

func readFirst(dir string, names ...string) ([]byte, error) {
	for _, n := range names {
		if b, err := os.ReadFile(filepath.Join(dir, n)); err == nil {
			return b, nil
		}
	}
	return nil, os.ErrNotExist
}

var (
	invalidNameRe = regexp.MustCompile(`[^a-z0-9-]+`)
	casaDataRe    = regexp.MustCompile(`/DATA\b`)
)

// importErrorsFile lists app folders that could not be imported, with the reason.
const importErrorsFile = "import-errors.json"

// copyAppFiles copies the compose file and the referenced images (flat, no subfolders).
func copyAppFiles(src, dst string, files map[string]string) error {
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return err
	}
	for from, to := range files {
		if from == "" {
			continue
		}
		b, err := os.ReadFile(filepath.Join(src, from))
		if err != nil {
			return fmt.Errorf("Datei %s fehlt", from)
		}
		if err := os.WriteFile(filepath.Join(dst, to), b, 0o644); err != nil {
			return err
		}
	}
	return nil
}

func importNative(dir string, b []byte, out string) (string, error) {
	var m Manifest
	if err := yaml.Unmarshal(b, &m); err != nil {
		return "", errors.New("app.yml ist kein gültiges YAML")
	}
	if err := m.validate(); err != nil {
		return "", err
	}
	if !isFlatName(m.Icon) {
		return "", errors.New("ungültiger Icon-Dateiname")
	}
	compose, err := os.ReadFile(filepath.Join(dir, m.Compose))
	if err != nil {
		return "", errors.New("compose-Datei fehlt")
	}
	if err := checkForeignCompose(compose); err != nil {
		return "", err
	}
	files := map[string]string{m.Compose: m.Compose}
	if m.Icon != "" {
		if _, err := os.Stat(filepath.Join(dir, m.Icon)); err == nil {
			files[m.Icon] = m.Icon
		} else {
			m.Icon = ""
		}
	}
	shots := []string{}
	for _, sname := range m.Screenshots {
		if isFlatName(sname) {
			if _, err := os.Stat(filepath.Join(dir, sname)); err == nil && len(shots) < 6 {
				files[sname] = sname
				shots = append(shots, sname)
			}
		}
	}
	m.Screenshots = shots
	dst := filepath.Join(out, "apps", m.ID)
	if _, err := os.Stat(dst); err == nil {
		return "", errors.New("App-ID kommt im Archiv doppelt vor")
	}
	if err := copyAppFiles(dir, dst, files); err != nil {
		return "", err
	}
	if m.Icon == "" {
		m.Icon = "icon.svg"
		os.WriteFile(filepath.Join(dst, "icon.svg"), placeholderIcon(m.Name), 0o644)
	}
	mb, _ := yaml.Marshal(&m)
	return m.ID, os.WriteFile(filepath.Join(dst, "app.yml"), mb, 0o644)
}

func isFlatName(n string) bool {
	return n == "" || (!strings.ContainsAny(n, `/\`) && !strings.HasPrefix(n, "."))
}

// casaosMeta is the subset of the x-casaos block that aspectraOS uses.
type casaosMeta struct {
	Architectures []string          `yaml:"architectures"`
	Main          string            `yaml:"main"`
	Author        string            `yaml:"author"`
	Developer     string            `yaml:"developer"`
	Category      string            `yaml:"category"`
	Description   map[string]string `yaml:"description"`
	Tagline       map[string]string `yaml:"tagline"`
	Title         map[string]string `yaml:"title"`
	PortMap       string            `yaml:"port_map"`
	Index         string            `yaml:"index"`
	Tips          map[string]any    `yaml:"tips"`
	Icon          string            `yaml:"icon"`
}

type casaosCompose struct {
	Name     string                    `yaml:"name"`
	Services map[string]map[string]any `yaml:"services"`
	X        casaosMeta                `yaml:"x-casaos"`
}

func pickLang(m map[string]string) string {
	for _, k := range []string{"de_de", "de_DE", "en_us", "en_US", "en_gb"} {
		if v := strings.TrimSpace(m[k]); v != "" {
			return v
		}
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if v := strings.TrimSpace(m[k]); v != "" {
			return v
		}
	}
	return ""
}

var casaCategories = map[string]string{
	"media": "media", "entertainment": "media", "music": "media", "video": "media", "photography": "files", "gallery": "files",
	"cloud": "files", "file sync": "files", "backup": "files", "files": "files", "documents": "files", "storage": "files",
	"home automation": "home", "smart home": "home", "iot": "home",
	"utilities": "tools", "developer": "tools", "downloader": "media", "photos": "files", "cloud storage": "files",
	"network": "network", "networking": "network", "vpn": "network", "dns": "network", "security": "network", "adblock": "network",
}

func appIDFrom(s string) string {
	id := strings.Trim(invalidNameRe.ReplaceAllString(strings.ToLower(s), "-"), "-")
	if len(id) > 41 {
		id = strings.Trim(id[:41], "-")
	}
	if id != "" && (id[0] < 'a' || id[0] > 'z') {
		id = "app-" + id
		if len(id) > 41 {
			id = strings.Trim(id[:41], "-")
		}
	}
	return id
}

func imageVersion(image string) string {
	image, _, _ = strings.Cut(image, "@")
	if i := strings.LastIndex(image, ":"); i > strings.LastIndex(image, "/") {
		return image[i+1:]
	}
	return "latest"
}

func importCasaOS(dir string, b []byte, out string) (string, error) {
	var c casaosCompose
	if err := yaml.Unmarshal(b, &c); err != nil {
		return "", errors.New("docker-compose.yml ist kein gültiges YAML")
	}
	if len(c.Services) == 0 {
		return "", errors.New("keine Services")
	}
	id := appIDFrom(c.Name)
	if !ValidAppID(id) {
		id = appIDFrom(filepath.Base(dir))
	}
	if !ValidAppID(id) {
		return "", errors.New("keine gültige App-ID ableitbar")
	}
	// CasaOS keeps app data under /DATA/AppData/<app>; aspectraOS under ${APP_DATA_DIR}.
	text := string(b)
	froms := []string{"/DATA/AppData/$AppID", "/DATA/AppData/${AppID}"}
	if c.Name != "" {
		froms = append(froms, "/DATA/AppData/"+c.Name)
	}
	for _, from := range froms {
		text = strings.ReplaceAll(text, from, "${APP_DATA_DIR}")
	}
	text = casaDataRe.ReplaceAllLiteralString(text, "${APP_DATA_DIR}") // /DATA and /DATA/… (not /DATABASE)
	text = strings.ReplaceAll(text, "${AppID}", id)
	text = strings.ReplaceAll(text, "$AppID", id)
	compose := []byte(text)
	if err := checkForeignCompose(compose); err != nil {
		return "", err
	}

	main := c.X.Main
	if _, ok := c.Services[main]; !ok {
		keys := make([]string, 0, len(c.Services))
		for k := range c.Services {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		main = keys[0]
	}
	img, _ := c.Services[main]["image"].(string)
	name := pickLang(c.X.Title)
	if name == "" {
		name = c.Name
	}
	if name == "" {
		name = id
	}
	m := Manifest{
		ManifestVersion: ManifestVersion, ID: id, Name: truncate(name, 60), Version: truncate(imageVersion(img), 40),
		Tagline: truncate(pickLang(c.X.Tagline), 140), Description: truncate(pickLang(c.X.Description), 4000),
		Category: "tools", Developer: truncate(firstNonEmpty(c.X.Developer, c.X.Author), 80),
		Architectures: c.X.Architectures, Compose: "compose.yml", Path: c.X.Index,
	}
	if cat, ok := casaCategories[strings.ToLower(strings.TrimSpace(c.X.Category))]; ok {
		m.Category = cat
	}
	if p, err := parsePort(c.X.PortMap); err == nil {
		m.Port = p
	}
	if m.Path != "" && !strings.HasPrefix(m.Path, "/") {
		m.Path = "/" + m.Path
	}
	if strings.Contains(text, "$PUID") || strings.Contains(text, "${PUID") {
		m.Env = append(m.Env, EnvField{Key: "PUID", Label: "Benutzer-ID (PUID)", Default: "1000", Pattern: `^[0-9]{1,6}$`})
	}
	if strings.Contains(text, "$PGID") || strings.Contains(text, "${PGID") {
		m.Env = append(m.Env, EnvField{Key: "PGID", Label: "Gruppen-ID (PGID)", Default: "1000", Pattern: `^[0-9]{1,6}$`})
	}
	m.Notes = "Importiert aus einem CasaOS-App-Katalog. Nicht von aspectraOS geprüft."
	if err := m.validate(); err != nil {
		return "", err
	}
	dst := filepath.Join(out, "apps", id)
	if _, err := os.Stat(dst); err == nil {
		return "", errors.New("App-ID kommt im Archiv doppelt vor")
	}
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(dst, "compose.yml"), compose, 0o644); err != nil {
		return "", err
	}
	files := map[string]string{}
	for _, n := range []string{"icon.png", "icon.svg", "icon.jpg", "icon.webp", "logo.png", "logo.svg"} {
		if _, err := os.Stat(filepath.Join(dir, n)); err == nil {
			m.Icon = "icon" + filepath.Ext(n)
			files[n] = m.Icon
			break
		}
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		n := e.Name()
		if strings.HasPrefix(strings.ToLower(n), "screenshot") && len(m.Screenshots) < 6 {
			if ok, _ := wanted(n); ok && strings.ToLower(filepath.Ext(n)) != ".svg" {
				files[n] = n
				m.Screenshots = append(m.Screenshots, n)
			}
		}
	}
	if err := copyAppFiles(dir, dst, files); err != nil {
		return "", err
	}
	if m.Icon == "" {
		m.Icon = "icon.svg"
		os.WriteFile(filepath.Join(dst, "icon.svg"), placeholderIcon(m.Name), 0o644)
		// CasaOS stores usually reference the icon by URL; fetched after the import
		if u, err := url.Parse(strings.TrimSpace(c.X.Icon)); err == nil && u.Scheme == "https" && u.Host != "" && u.User == nil {
			os.WriteFile(filepath.Join(dst, iconURLFile), []byte(u.String()), 0o644)
		}
	}
	mb, _ := yaml.Marshal(&m)
	return id, os.WriteFile(filepath.Join(dst, "app.yml"), mb, 0o644)
}

const (
	iconURLFile     = ".icon-url"
	maxIconBytes    = 1 << 20
	iconConcurrency = 8
)

// fetchIcons downloads icons referenced by URL (https only, small, re-encoded
// as PNG by internal/imaging). Failures keep the placeholder icon.
func (s *Sources) fetchIcons(ctx context.Context, out string) {
	dirs, _ := filepath.Glob(filepath.Join(out, "apps", "*", iconURLFile))
	sem := make(chan struct{}, iconConcurrency)
	var wg sync.WaitGroup
	for _, f := range dirs {
		b, err := os.ReadFile(f)
		os.Remove(f)
		if err != nil {
			continue
		}
		dir := filepath.Dir(f)
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			img, err := s.fetchIcon(ctx, string(b))
			if err != nil {
				return
			}
			mf := filepath.Join(dir, "app.yml")
			mb, err := os.ReadFile(mf)
			var m Manifest
			if err != nil || yaml.Unmarshal(mb, &m) != nil {
				return
			}
			if os.WriteFile(filepath.Join(dir, "icon.png"), img, 0o644) != nil {
				return
			}
			m.Icon = "icon.png"
			nb, _ := yaml.Marshal(&m)
			os.WriteFile(mf, nb, 0o644)
			os.Remove(filepath.Join(dir, "icon.svg"))
		}()
	}
	wg.Wait()
}

func (s *Sources) fetchIcon(ctx context.Context, u string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "aspectraOS-store")
	res, err := s.client().Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", res.StatusCode)
	}
	return imaging.Process(res.Body, imaging.Options{MaxBytes: maxIconBytes, MaxW: 256, MaxH: 256, MinSide: 16, PNG: true})
}

func parsePort(s string) (int, error) {
	var p int
	if _, err := fmt.Sscanf(strings.TrimSpace(s), "%d", &p); err != nil || p <= 0 || p > 65535 {
		return 0, errors.New("kein Port")
	}
	return p, nil
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

// placeholderIcon draws the app's first letter on a neutral tile.
func placeholderIcon(name string) []byte {
	letter := "?"
	for _, r := range strings.ToUpper(name) {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			letter = string(r)
			break
		}
	}
	return []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 128 128"><defs><linearGradient id="g" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="#4b5163"/><stop offset="1" stop-color="#262a35"/></linearGradient></defs><rect width="128" height="128" rx="28" fill="url(#g)"/><text x="64" y="84" font-family="system-ui,sans-serif" font-size="56" font-weight="600" text-anchor="middle" fill="#fff">` + letter + `</text></svg>`)
}

// ---- compose safety check for foreign apps ----

var allowedHostBinds = map[string]bool{"/etc/localtime": true, "/etc/timezone": true}

var forbiddenCaps = map[string]bool{"ALL": true, "SYS_ADMIN": true, "SYS_MODULE": true, "SYS_RAWIO": true, "SYS_PTRACE": true, "SYS_BOOT": true}

// checkForeignCompose rejects compose files that would give an unverified app
// control over the host: the Docker socket, privileged mode, host PID/IPC/user
// namespaces, dangerous capabilities, unconfined security profiles, image
// builds, includes and bind mounts of host paths outside the app's data folder.
func checkForeignCompose(b []byte) error {
	if len(b) > maxComposeBytes {
		return errors.New("compose-Datei ist zu groß")
	}
	if bytes.Contains(b, []byte("docker.sock")) {
		return errors.New("Zugriff auf den Docker-Socket ist für Apps aus Fremdquellen nicht erlaubt")
	}
	var doc map[string]any
	if err := yaml.Unmarshal(b, &doc); err != nil {
		return errors.New("compose-Datei ist kein gültiges YAML")
	}
	for k := range doc {
		switch {
		case k == "services" || k == "volumes" || k == "networks" || k == "name" || k == "version" || strings.HasPrefix(k, "x-"):
		default:
			return fmt.Errorf("compose: Abschnitt „%s“ ist für Fremd-Apps nicht erlaubt", k)
		}
	}
	services, _ := doc["services"].(map[string]any)
	if len(services) == 0 {
		return errors.New("compose: keine Services")
	}
	for name, raw := range services {
		svc, _ := raw.(map[string]any)
		if svc == nil {
			return fmt.Errorf("compose: Service %s ist ungültig", name)
		}
		if v, _ := svc["privileged"].(bool); v {
			return fmt.Errorf("compose: %s verlangt privileged – nicht erlaubt", name)
		}
		for _, k := range []string{"pid", "ipc", "userns_mode", "cgroup"} {
			if v, _ := svc[k].(string); v == "host" {
				return fmt.Errorf("compose: %s: %s: host ist nicht erlaubt", name, k)
			}
		}
		if _, has := svc["build"]; has {
			return fmt.Errorf("compose: %s: build ist nicht erlaubt (nur fertige Images)", name)
		}
		if _, has := svc["extends"]; has {
			return fmt.Errorf("compose: %s: extends ist nicht erlaubt", name)
		}
		if img, _ := svc["image"].(string); strings.TrimSpace(img) == "" {
			return fmt.Errorf("compose: %s hat kein Image", name)
		}
		for _, c := range stringList(svc["cap_add"]) {
			if forbiddenCaps[strings.TrimPrefix(strings.ToUpper(c), "CAP_")] {
				return fmt.Errorf("compose: %s: Capability %s ist nicht erlaubt", name, c)
			}
		}
		for _, o := range stringList(svc["security_opt"]) {
			if strings.Contains(o, "unconfined") {
				return fmt.Errorf("compose: %s: security_opt %s ist nicht erlaubt", name, o)
			}
		}
		for _, f := range stringList(svc["env_file"]) {
			if strings.HasPrefix(f, "/") || strings.Contains(f, "..") {
				return fmt.Errorf("compose: %s: env_file außerhalb des App-Ordners", name)
			}
		}
		vols, _ := svc["volumes"].([]any)
		for _, v := range vols {
			src := ""
			switch vv := v.(type) {
			case string:
				src, _, _ = strings.Cut(vv, ":")
			case map[string]any:
				src, _ = vv["source"].(string)
				if t, _ := vv["type"].(string); t != "" && t != "bind" && t != "volume" && t != "tmpfs" {
					return fmt.Errorf("compose: %s: Volume-Typ %s ist nicht erlaubt", name, t)
				}
			}
			if err := checkBindSource(src); err != nil {
				return fmt.Errorf("compose: %s: %v", name, err)
			}
		}
	}
	return nil
}

func checkBindSource(src string) error {
	src = strings.TrimSpace(src)
	switch {
	case src == "":
		return nil
	case strings.HasPrefix(src, "${APP_DATA_DIR}") || strings.HasPrefix(src, "$APP_DATA_DIR"):
		if strings.Contains(src, "..") {
			return errors.New("Pfad verlässt den App-Datenordner")
		}
		return nil
	case strings.HasPrefix(src, "/"):
		if allowedHostBinds[path.Clean(src)] {
			return nil
		}
		return fmt.Errorf("Host-Pfad %s ist nicht erlaubt (nur ${APP_DATA_DIR})", src)
	case strings.HasPrefix(src, ".") || strings.HasPrefix(src, "~") || strings.HasPrefix(src, "$"):
		return fmt.Errorf("Pfad %s ist nicht erlaubt (nur ${APP_DATA_DIR})", src)
	}
	return nil // named volume
}

func stringList(v any) []string {
	switch x := v.(type) {
	case string:
		return []string{x}
	case []any:
		out := []string{}
		for _, e := range x {
			if s, ok := e.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

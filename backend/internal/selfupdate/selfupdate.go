// Package selfupdate updates aspectraOS itself (daemon + app catalog) from the
// GitHub releases of a configured repository.
//
// Flow: the daemon finds the newest release, downloads the update package,
// checks its Ed25519 signature against the public key built into this binary,
// unpacks it into a staging directory and test-runs the new binary. It then
// starts a helper ("aspectrad selfupdate-apply") as a separate systemd unit,
// because restarting aspectrad kills everything in its own cgroup. The helper
// swaps binary and catalog, restarts aspectrad, waits for the new version to
// answer /api/health and rolls back to the previous files if it does not.
// The restarted daemon picks up the helper's result and finishes the job.
package selfupdate

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"aspectra.local/aspectrad/internal/apps"
	"aspectra.local/aspectrad/internal/jobs"
	"aspectra.local/aspectrad/internal/store"
)

// PublicKey is the base64 Ed25519 key release packages must be signed with.
// Set at build time (-ldflags -X); without it updates cannot be installed.
var PublicKey = ""

// DefaultRepo is the GitHub repository preset at build time (owner/name).
var DefaultRepo = ""

const (
	Target    = "aspectraos"
	sigPrefix = "aspectraos-update-v1:"
	maxSize   = 400 << 20
)

func AssetName() string { return "aspectraos-update-" + runtime.GOARCH + ".tar.gz" }

// SignMessage is what the release key signs: a domain prefix plus the
// SHA-256 of the package, so the package can be hashed while streaming.
func SignMessage(sha256hex string) []byte { return []byte(sigPrefix + sha256hex) }

func Verify(pubB64, sha256hex, sigB64 string) error {
	pub, err := base64.StdEncoding.DecodeString(strings.TrimSpace(pubB64))
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return errors.New("kein gültiger Signaturschlüssel in diesem Build")
	}
	sig, err := base64.StdEncoding.DecodeString(strings.TrimSpace(sigB64))
	if err != nil || len(sig) != ed25519.SignatureSize {
		return errors.New("Signaturdatei ist ungültig")
	}
	if !ed25519.Verify(pub, SignMessage(sha256hex), sig) {
		return errors.New("Signatur passt nicht – Paket wurde nicht mit dem aspectraOS-Schlüssel signiert")
	}
	return nil
}

// ---------- configuration ----------

type Config struct {
	Repo    string `json:"repo"`
	Channel string `json:"channel"` // stable | beta
	Token   string `json:"token,omitempty"`
	// APIBase overrides https://api.github.com (GitHub Enterprise, mirrors,
	// tests). Integrity does not depend on it: packages must be signed.
	APIBase string `json:"apiBase,omitempty"`
}

var repoRe = regexp.MustCompile(`^[A-Za-z0-9-]{1,39}/[A-Za-z0-9._-]{1,100}$`)

func (c Config) Validate() error {
	if c.Repo != "" && !repoRe.MatchString(c.Repo) {
		return errors.New("Repository bitte als besitzer/name angeben, z. B. robin/aspectraOS")
	}
	if c.Channel != "stable" && c.Channel != "beta" {
		return errors.New("unbekannter Kanal")
	}
	if c.APIBase != "" && !regexp.MustCompile(`^https?://[A-Za-z0-9.:\[\]-]+(/[A-Za-z0-9._/-]*)?$`).MatchString(c.APIBase) {
		return errors.New("ungültige API-Adresse")
	}
	if strings.ContainsAny(c.Token, " \n\r\t") || len(c.Token) > 255 {
		return errors.New("ungültiger Token")
	}
	return nil
}

type Service struct {
	Before      func() // called right before the new version is installed
	Store       *store.Store
	Jobs        *jobs.Manager
	Version     string
	Managed     bool
	DataDir     string // /var/lib/aspectra
	InstallRoot string // /opt/aspectra
	Listen      string // daemon listen address, for the helper's health check
	APIBase     string // https://api.github.com (overridable for tests)
	HTTP        *http.Client
	// Launch starts the helper outside aspectrad's cgroup.
	Launch func(name string, args []string) error
}

func (s *Service) Config() Config {
	c := Config{Repo: DefaultRepo, Channel: "stable"}
	json.Unmarshal([]byte(s.Store.Setting("selfupdate.config", "{}")), &c)
	return c
}

func (s *Service) SaveConfig(c Config) error {
	if err := c.Validate(); err != nil {
		return err
	}
	b, _ := json.Marshal(c)
	s.Store.SetSetting("selfupdate.cache", "")
	return s.Store.SetSetting("selfupdate.config", string(b))
}

// ---------- GitHub releases ----------

type Release struct {
	Version    string `json:"version"`
	Tag        string `json:"tag"`
	Name       string `json:"name"`
	Notes      string `json:"notes"`
	URL        string `json:"url"`
	Published  string `json:"published"`
	Prerelease bool   `json:"prerelease"`
	Size       int64  `json:"size"`
	asset      string
	sig        string
}

type ghRelease struct {
	TagName     string `json:"tag_name"`
	Name        string `json:"name"`
	Body        string `json:"body"`
	HTMLURL     string `json:"html_url"`
	Draft       bool   `json:"draft"`
	Prerelease  bool   `json:"prerelease"`
	PublishedAt string `json:"published_at"`
	Assets      []struct {
		Name string `json:"name"`
		URL  string `json:"url"`
		Size int64  `json:"size"`
	} `json:"assets"`
}

func (s *Service) get(ctx context.Context, url, accept string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", accept)
	req.Header.Set("User-Agent", "aspectraOS/"+s.Version)
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	if t := s.Config().Token; t != "" {
		req.Header.Set("Authorization", "Bearer "+t)
	}
	resp, err := s.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("GitHub nicht erreichbar: %w", err)
	}
	if resp.StatusCode != 200 {
		resp.Body.Close()
		switch resp.StatusCode {
		case 401:
			return nil, errors.New("GitHub lehnt den Token ab")
		case 403, 429:
			return nil, errors.New("GitHub-Abfragelimit erreicht – später erneut versuchen oder einen Token hinterlegen")
		case 404:
			return nil, errors.New("Repository nicht gefunden (privat? dann einen Token mit Lesezugriff hinterlegen)")
		}
		return nil, fmt.Errorf("GitHub antwortet mit Status %d", resp.StatusCode)
	}
	return resp, nil
}

// Latest returns the newest release that carries an update package for this
// architecture (nil if the repository has none).
func (s *Service) Latest(ctx context.Context) (*Release, error) {
	c := s.Config()
	if c.Repo == "" {
		return nil, errors.New("Kein GitHub-Repository für aspectraOS-Updates eingerichtet")
	}
	base := s.APIBase
	if c.APIBase != "" {
		base = strings.TrimRight(c.APIBase, "/")
	}
	resp, err := s.get(ctx, fmt.Sprintf("%s/repos/%s/releases?per_page=20", base, c.Repo), "application/vnd.github+json")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var rels []ghRelease
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&rels); err != nil {
		return nil, fmt.Errorf("unerwartete Antwort von GitHub: %w", err)
	}
	var best *Release
	for _, r := range rels {
		if r.Draft || (r.Prerelease && c.Channel != "beta") {
			continue
		}
		v := strings.TrimPrefix(r.TagName, "v")
		if !versionRe.MatchString(v) {
			continue
		}
		rel := &Release{Version: v, Tag: r.TagName, Name: r.Name, Notes: r.Body, URL: r.HTMLURL, Published: r.PublishedAt, Prerelease: r.Prerelease}
		for _, a := range r.Assets {
			switch a.Name {
			case AssetName():
				rel.asset, rel.Size = a.URL, a.Size
			case AssetName() + ".sig":
				rel.sig = a.URL
			}
		}
		if rel.asset == "" || rel.sig == "" {
			continue
		}
		if best == nil || apps.CompareVersions(rel.Version, best.Version) > 0 {
			best = rel
		}
	}
	return best, nil
}

var versionRe = regexp.MustCompile(`^\d+\.\d+\.\d+([.-][0-9A-Za-z.-]+)?$`)

// Status is what the Updates page shows for aspectraOS itself.
type Status struct {
	Installed  string   `json:"installed"`
	Release    *Release `json:"release"`
	Update     bool     `json:"update"`
	Repo       string   `json:"repo"`
	Channel    string   `json:"channel"`
	TokenSet   bool     `json:"tokenSet"`
	Signed     bool     `json:"signed"`  // a release key is built in
	Managed    bool     `json:"managed"` // running on an installed system
	Error      string   `json:"error,omitempty"`
	CheckedAt  int64    `json:"checkedAt"`
	CanInstall bool     `json:"canInstall"`
}

func (s *Service) Check(ctx context.Context) Status {
	c := s.Config()
	st := Status{Installed: s.Version, Repo: c.Repo, Channel: c.Channel, TokenSet: c.Token != "", Signed: PublicKey != "", Managed: s.Managed, CheckedAt: time.Now().Unix()}
	rel, err := s.Latest(ctx)
	switch {
	case err != nil:
		st.Error = err.Error()
	case rel == nil:
		st.Error = "Im Repository gibt es noch kein Release mit Update-Paket (" + AssetName() + ")"
	default:
		st.Release = rel
		st.Update = apps.CompareVersions(rel.Version, s.Version) > 0
	}
	st.CanInstall = st.Update && st.Signed && st.Managed
	b, _ := json.Marshal(st)
	s.Store.SetSetting("selfupdate.cache", string(b))
	return st
}

// Cached returns the last check result without network access.
func (s *Service) Cached() Status {
	c := s.Config()
	var st Status
	json.Unmarshal([]byte(s.Store.Setting("selfupdate.cache", "{}")), &st)
	st.Installed, st.Repo, st.Channel, st.TokenSet = s.Version, c.Repo, c.Channel, c.Token != ""
	st.Signed, st.Managed = PublicKey != "", s.Managed
	if st.Release != nil {
		st.Update = apps.CompareVersions(st.Release.Version, s.Version) > 0
	} else {
		st.Update = false
	}
	if st.CheckedAt == 0 && c.Repo == "" {
		st.Error = "Kein GitHub-Repository für aspectraOS-Updates eingerichtet"
	}
	st.CanInstall = st.Update && st.Signed && st.Managed
	return st
}

// ---------- apply ----------

type pending struct {
	Job  int64  `json:"job"`
	From string `json:"from"`
	To   string `json:"to"`
}

type Result struct {
	Job      int64  `json:"job"`
	Status   string `json:"status"` // succeeded | rolled_back | failed
	Error    string `json:"error,omitempty"`
	Recovery string `json:"recovery,omitempty"`
	Log      string `json:"log,omitempty"`
}

func (s *Service) dir() string { return filepath.Join(s.DataDir, "selfupdate") }

// Apply starts the self-update job for the newest release.
func (s *Service) Apply(user string) (jobs.Info, error) {
	if !s.Managed {
		return jobs.Info{}, errors.New("aspectraOS-Updates sind nur auf einem installierten System möglich")
	}
	if PublicKey == "" {
		return jobs.Info{}, errors.New("Dieser Build enthält keinen Signaturschlüssel – Updates sind deaktiviert")
	}
	return s.Jobs.Start("aspectra-update", Target, "manual", user, func(j *jobs.Job) error {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
		defer cancel()
		j.Step("Neueste Version abfragen", 5)
		rel, err := s.Latest(ctx)
		if err != nil {
			return err
		}
		if rel == nil || apps.CompareVersions(rel.Version, s.Version) <= 0 {
			return errors.New("Keine neuere aspectraOS-Version verfügbar")
		}
		j.SetVersions(s.Version, rel.Version)
		stage := filepath.Join(s.dir(), "stage-"+rel.Version)
		os.RemoveAll(stage)
		if err := os.MkdirAll(stage, 0o700); err != nil {
			return err
		}
		pkg := filepath.Join(s.dir(), AssetName())
		defer os.Remove(pkg)

		j.Step(fmt.Sprintf("Update-Paket herunterladen (%d MB)", rel.Size>>20), 15)
		sum, err := s.download(ctx, rel.asset, pkg)
		if err != nil {
			return err
		}
		j.Logf("SHA-256 %s", sum)

		j.Step("Signatur prüfen", 40)
		if _, err := s.download(ctx, rel.sig, pkg+".sig"); err != nil {
			return err
		}
		sigB, _ := os.ReadFile(pkg + ".sig")
		os.Remove(pkg + ".sig")
		if err := Verify(PublicKey, sum, string(sigB)); err != nil {
			return err
		}
		j.Logf("Signatur gültig")

		j.Step("Paket entpacken und prüfen", 55)
		if err := Extract(pkg, stage); err != nil {
			return err
		}
		if err := CheckStage(ctx, stage, rel.Version); err != nil {
			return err
		}

		j.Step("aspectraOS wird neu gestartet", 75)
		if s.Before != nil {
			s.Before() // a restore point of the settings
		}
		p, _ := json.Marshal(pending{Job: j.ID(), From: s.Version, To: rel.Version})
		os.Remove(filepath.Join(s.dir(), "result.json"))
		if err := os.WriteFile(filepath.Join(s.dir(), "pending.json"), p, 0o600); err != nil {
			return err
		}
		self, err := os.Executable()
		if err != nil {
			return err
		}
		args := []string{"selfupdate-apply", "--job", fmt.Sprint(j.ID()), "--stage", stage, "--from", s.Version, "--to", rel.Version,
			"--root", s.InstallRoot, "--data", s.DataDir, "--listen", s.Listen}
		if err := s.Launch(self, args); err != nil {
			os.Remove(filepath.Join(s.dir(), "pending.json"))
			return fmt.Errorf("Update-Helfer konnte nicht gestartet werden: %w", err)
		}
		j.Logf("Helfer gestartet, aspectrad wird ersetzt und neu gestartet")
		// The helper restarts this process; the new daemon finishes the job.
		time.Sleep(5 * time.Minute)
		os.Remove(filepath.Join(s.dir(), "pending.json"))
		return errors.New("aspectrad wurde vom Update-Helfer nicht neu gestartet")
	})
}

func (s *Service) download(ctx context.Context, url, dst string) (string, error) {
	resp, err := s.get(ctx, url, "application/octet-stream")
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	f, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(resp.Body, maxSize+1))
	if err != nil {
		return "", fmt.Errorf("Download abgebrochen: %w", err)
	}
	if n > maxSize {
		return "", errors.New("Update-Paket ist zu groß")
	}
	return hex.EncodeToString(h.Sum(nil)), f.Close()
}

// Extract unpacks the update package. Only regular files and directories below
// the stage directory are accepted.
func Extract(pkg, stage string) error {
	f, err := os.Open(pkg)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("Paket ist kein gültiges tar.gz: %w", err)
	}
	tr := tar.NewReader(gz)
	var total int64
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return fmt.Errorf("Paket beschädigt: %w", err)
		}
		name := filepath.Clean(strings.TrimPrefix(h.Name, "./"))
		if name == "." {
			continue
		}
		if filepath.IsAbs(name) || name == ".." || strings.HasPrefix(name, "../") {
			return fmt.Errorf("unzulässiger Pfad im Paket: %s", h.Name)
		}
		dst := filepath.Join(stage, name)
		switch h.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(dst, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			total += h.Size
			if total > maxSize*3 {
				return errors.New("Paketinhalt ist zu groß")
			}
			if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
				return err
			}
			mode := os.FileMode(0o644)
			if h.Mode&0o111 != 0 {
				mode = 0o755
			}
			out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
			if err != nil {
				return err
			}
			_, err = io.Copy(out, io.LimitReader(tr, h.Size))
			out.Close()
			if err != nil {
				return err
			}
		default:
			return fmt.Errorf("unzulässiger Eintrag im Paket: %s", h.Name)
		}
	}
}

// CheckStage verifies the unpacked package: expected files, matching VERSION,
// and a binary that actually runs on this machine.
func CheckStage(ctx context.Context, stage, version string) error {
	v, err := os.ReadFile(filepath.Join(stage, "VERSION"))
	if err != nil || strings.TrimSpace(string(v)) != version {
		return fmt.Errorf("VERSION im Paket passt nicht zum Release %s", version)
	}
	if st, err := os.Stat(filepath.Join(stage, "catalog", "apps")); err != nil || !st.IsDir() {
		return errors.New("Paket enthält keinen App-Katalog")
	}
	if _, err := apps.LoadCatalog(filepath.Join(stage, "catalog")); err != nil {
		return fmt.Errorf("App-Katalog im Paket ist ungültig: %w", err)
	}
	cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	out, err := exec.CommandContext(cctx, filepath.Join(stage, "aspectrad"), "version").Output()
	if err != nil {
		return fmt.Errorf("neues aspectrad startet nicht: %w", err)
	}
	if strings.TrimSpace(string(out)) != version {
		return fmt.Errorf("neues aspectrad meldet Version %q statt %s", strings.TrimSpace(string(out)), version)
	}
	return nil
}

// Resume finishes a self-update job after the restart. It runs in the
// background at startup: the helper writes its result only once the new
// daemon answers, so the result may arrive a little later.
func (s *Service) Resume(ctx context.Context) {
	pb, err := os.ReadFile(filepath.Join(s.dir(), "pending.json"))
	if err != nil {
		return
	}
	var p pending
	if json.Unmarshal(pb, &p) != nil || p.Job == 0 {
		os.Remove(filepath.Join(s.dir(), "pending.json"))
		return
	}
	s.Jobs.Resolve(p.Job, "running", "Neue Version wird geprüft", "", "", "aspectrad neu gestartet (Version "+s.Version+")")
	deadline := time.Now().Add(4 * time.Minute)
	for time.Now().Before(deadline) {
		rb, err := os.ReadFile(filepath.Join(s.dir(), "result.json"))
		if err == nil {
			var r Result
			if json.Unmarshal(rb, &r) == nil && r.Job == p.Job {
				step := map[string]string{"succeeded": "Fertig", "rolled_back": "Zurückgerollt", "failed": "Fehlgeschlagen"}[r.Status]
				s.Jobs.Resolve(p.Job, r.Status, step, r.Error, r.Recovery, r.Log)
				os.Remove(filepath.Join(s.dir(), "pending.json"))
				os.Remove(filepath.Join(s.dir(), "result.json"))
				os.RemoveAll(filepath.Join(s.dir(), "stage-"+p.To))
				s.Store.SetSetting("selfupdate.cache", "")
				return
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
	}
	os.Remove(filepath.Join(s.dir(), "pending.json"))
	s.Jobs.Resolve(p.Job, "failed", "Fehlgeschlagen", "Kein Ergebnis vom Update-Helfer erhalten. Laufende Version: "+s.Version, "", "")
}

// SystemdLaunch runs the helper as a transient systemd unit so it survives
// the restart of aspectrad.service.
func SystemdLaunch(name string, args []string) error {
	unit := fmt.Sprintf("aspectra-selfupdate-%d", time.Now().Unix())
	full := append([]string{"--unit=" + unit, "--collect", "--quiet", "--service-type=exec", name}, args...)
	out, err := exec.Command("systemd-run", full...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

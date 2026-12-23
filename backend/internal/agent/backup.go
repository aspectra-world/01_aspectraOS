package agent

// Backup and restore of the containers on this host.
//
// aspectraOS fetches one tar stream per container: container.json (its
// complete configuration), container.sig, and the content of its writable
// volumes and folders (m/<n>/…). Where the backup goes and its keys stay with
// aspectraOS; nothing of that reaches this host.
//
// The agent image is empty (FROM scratch) and does not see the host's files.
// Docker itself reads and writes the data: through its archive API on a helper
// container that has nothing but the container's own mounts.
//
// What a token holder can do with this is limited on purpose: only mounts of
// existing containers are read and written, only those the container could
// write itself, and a deleted container is only re-created from a
// configuration this very agent has signed.

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"aspectra.local/aspectrad/internal/docker"
)

// BackupAllowed: on unless the host's owner started the agent with AGENT_DISABLE_BACKUP=1.
func BackupAllowed() bool { return os.Getenv("AGENT_DISABLE_BACKUP") != "1" }

// BackupMount is a volume or folder of a container.
type BackupMount struct {
	Path   string `json:"path"`   // inside the container
	Type   string `json:"type"`   // volume | bind
	Source string `json:"source"` // volume name or folder on the host
	Reason string `json:"reason"` // why it is not backed up, "" = it is
}

// BackupContainer is one container as the backup sees it.
type BackupContainer struct {
	Name    string        `json:"name"`
	Image   string        `json:"image"`
	Project string        `json:"project"` // compose project
	Running bool          `json:"running"`
	Mounts  []BackupMount `json:"mounts"`
}

// savedContainer is container.json.
type savedContainer struct {
	Format    int      `json:"format"`
	Container obj      `json:"container"`
	Image     obj      `json:"image"`  // the image's metadata (for its defaults)
	Mounts    []string `json:"mounts"` // paths in the container, in the order of m/<n>
	Files     []int    `json:"files"`  // which of them are single files
}

// RestoreResult is the agent's answer to a restore.
type RestoreResult struct {
	Error     string `json:"error,omitempty"`
	Recreated bool   `json:"recreated"`
	Log       string `json:"log"`
}

// Backup does the work for one host.
type Backup struct {
	DC     *docker.Client
	Self   string // hostname of the agent's container
	Secret []byte // signs container.json; only this agent knows it
	Log    *slog.Logger
	Image  func(context.Context) (string, error) // image for the helper; nil = the agent's own
}

// BackupSecret derives the signing key from the agent's private TLS key.
func BackupSecret(dir string) []byte {
	b, err := os.ReadFile(filepath.Join(dir, "key.pem"))
	if err != nil {
		return nil
	}
	sum := sha256.Sum256(append([]byte("aspectra-agent backup\n"), b...))
	return sum[:]
}

func (b *Backup) sign(data []byte) string {
	h := hmac.New(sha256.New, b.Secret)
	h.Write(data)
	return hex.EncodeToString(h.Sum(nil))
}

// systemSource: parts of the host that are not the container's data.
func systemSource(p string) bool {
	p = path.Clean(p)
	if p == "/" || p == "/etc/localtime" || p == "/etc/timezone" || strings.HasSuffix(p, ".sock") {
		return true
	}
	// the host's own folders as a whole; a container's folder inside them
	// (/etc/pihole, /home/me/photos) is its data
	if slices.Contains([]string{"/etc", "/usr", "/var", "/var/lib", "/var/log", "/opt", "/srv", "/mnt", "/media", "/home", "/root", "/tmp"}, p) {
		return true
	}
	for _, d := range []string{"/proc", "/sys", "/dev", "/run", "/var/run", "/var/lib/docker", "/var/lib/containerd", "/boot", "/bin", "/sbin", "/lib", "/lib64", "/usr/bin", "/usr/sbin", "/usr/lib"} {
		if p == d || strings.HasPrefix(p, d+"/") {
			return true
		}
	}
	return false
}

func mountsOf(c obj) []BackupMount {
	out := []BackupMount{}
	for _, x := range asList(c["Mounts"]) {
		mm := m(x)
		bm := BackupMount{Path: str(mm["Destination"]), Type: str(mm["Type"]), Source: str(mm["Source"])}
		if bm.Type == "volume" {
			bm.Source = str(mm["Name"])
		}
		rw, _ := mm["RW"].(bool)
		switch {
		case bm.Type != "volume" && bm.Type != "bind":
			continue
		case bm.Type == "bind" && systemSource(bm.Source):
			bm.Reason = "system"
		case !rw:
			bm.Reason = "readonly"
		}
		out = append(out, bm)
	}
	slices.SortFunc(out, func(a, b BackupMount) int { return strings.Compare(a.Path, b.Path) })
	return out
}

func str(v any) string { s, _ := v.(string); return s }

func (b *Backup) inspect(ctx context.Context, name string) (obj, error) {
	var c obj
	err := b.DC.Raw(ctx, "GET", docker.V+"/containers/"+url.PathEscape(name)+"/json", nil, nil, &c)
	return c, err
}

func running(c obj) bool { r, _ := m(c["State"])["Running"].(bool); return r }

// List shows the containers and what of them can be backed up.
func (b *Backup) List(ctx context.Context) ([]BackupContainer, error) {
	var list []struct {
		ID     string `json:"Id"`
		Names  []string
		Labels map[string]string
	}
	if err := b.DC.Raw(ctx, "GET", docker.V+"/containers/json", url.Values{"all": {"1"}}, nil, &list); err != nil {
		return nil, err
	}
	out := []BackupContainer{}
	for _, l := range list {
		if (b.Self != "" && strings.HasPrefix(l.ID, b.Self)) || l.Labels["world.aspectra.agent-helper"] != "" || len(l.Names) == 0 {
			continue
		}
		c, err := b.inspect(ctx, l.ID)
		if err != nil {
			continue // removed meanwhile
		}
		out = append(out, BackupContainer{Name: strings.TrimPrefix(str(c["Name"]), "/"), Image: str(m(c["Config"])["Image"]),
			Project: l.Labels["com.docker.compose.project"], Running: running(c), Mounts: mountsOf(c)})
	}
	slices.SortFunc(out, func(a, b BackupContainer) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

// sharing returns the running containers that use one of the mounts, name first.
func (b *Backup) sharing(ctx context.Context, name string, mounts []BackupMount) []string {
	var ids []string
	list, err := b.List(ctx)
	if err != nil {
		return []string{name}
	}
	for _, c := range list {
		if !c.Running {
			continue
		}
		if c.Name == name {
			ids = append([]string{c.Name}, ids...)
			continue
		}
		if slices.ContainsFunc(c.Mounts, func(x BackupMount) bool {
			return x.Reason == "" && slices.ContainsFunc(mounts, func(y BackupMount) bool { return y.Type == x.Type && y.Source == x.Source })
		}) {
			ids = append(ids, c.Name)
		}
	}
	return ids
}

func (b *Backup) stop(ctx context.Context, names []string) (start func()) {
	var stopped []string
	for _, n := range names {
		if err := b.DC.Raw(ctx, "POST", docker.V+"/containers/"+url.PathEscape(n)+"/stop", url.Values{"t": {"60"}}, nil, nil); err == nil {
			stopped = append(stopped, n)
		} else if b.Log != nil {
			b.Log.Warn("stop for backup", "container", n, "err", err)
		}
	}
	return func() {
		for _, n := range slices.Backward(stopped) {
			// not tied to the request: whatever happened, the container must run again
			c, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			if err := b.DC.Raw(c, "POST", docker.V+"/containers/"+url.PathEscape(n)+"/start", nil, nil, nil); err != nil && b.Log != nil {
				b.Log.Error("start after backup", "container", n, "err", err)
			}
			cancel()
		}
	}
}

// helper creates (but does not start) a container with the given mounts at /m/<n>.
func (b *Backup) helper(ctx context.Context, mounts map[int]BackupMount, mode string) (id string, remove func(), err error) {
	var image any
	if b.Image != nil {
		if image, err = b.Image(ctx); err != nil {
			return "", nil, err
		}
	} else {
		self, err := b.inspect(ctx, b.Self)
		if b.Self == "" || err != nil {
			return "", nil, errors.New("Der Agent läuft nicht als Docker-Container")
		}
		image = self["Image"]
	}
	binds := []string{}
	for i, x := range mounts {
		if strings.Contains(x.Source, ":") {
			return "", nil, fmt.Errorf("Ordner mit Doppelpunkt im Namen wird nicht unterstützt: %s", x.Source)
		}
		binds = append(binds, fmt.Sprintf("%s:/m/%d:%s", x.Source, i, mode))
	}
	body := obj{"Image": image, "Cmd": []string{"restore-step"}, "User": "0:0", "Labels": obj{"world.aspectra.agent-helper": "1"},
		"HostConfig": obj{"Binds": binds, "NetworkMode": "none", "RestartPolicy": obj{"Name": "no"}}}
	var created struct{ Id string }
	if err := b.DC.Raw(ctx, "POST", docker.V+"/containers/create", url.Values{"name": {"aspectra-agent-backup-" + randomHex(4)}}, body, &created); err != nil {
		return "", nil, fmt.Errorf("Helfer-Container: %w", err)
	}
	return created.Id, func() {
		c, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		b.DC.Raw(c, "DELETE", docker.V+"/containers/"+created.Id, url.Values{"force": {"1"}, "v": {"1"}}, nil, nil)
	}, nil
}

// tail remembers the last bytes of a stream: a complete tar ends with zeros.
type tail struct {
	r   io.Reader
	buf []byte
}

func (t *tail) Read(p []byte) (int, error) {
	n, err := t.r.Read(p)
	t.buf = append(t.buf, p[:n]...)
	if len(t.buf) > 1024 {
		t.buf = append(t.buf[:0], t.buf[len(t.buf)-1024:]...)
	}
	return n, err
}

func (t *tail) complete() bool {
	return len(t.buf) == 1024 && bytes.Count(t.buf, []byte{0}) == 1024
}

// ErrChanged: Docker stopped reading because a file changed under it.
var ErrChanged = errors.New("Dateien haben sich während des Lesens geändert – für diesen Container „anhalten“ einschalten")

// Stream writes the backup of one container. With stop it (and every container
// sharing its data) stands still meanwhile, so databases are consistent. skip
// lists paths the user excluded.
func (b *Backup) Stream(ctx context.Context, name string, stop bool, skip []string, w io.Writer) error {
	c, err := b.inspect(ctx, name)
	if err != nil {
		return err
	}
	name = strings.TrimPrefix(str(c["Name"]), "/")
	saved := savedContainer{Format: 1, Container: c, Mounts: []string{}, Files: []int{}}
	b.DC.Raw(ctx, "GET", docker.V+"/images/"+str(c["Image"])+"/json", nil, nil, &saved.Image)
	mounts := map[int]BackupMount{}
	var used []BackupMount
	for _, x := range mountsOf(c) {
		if x.Reason == "" && !slices.Contains(skip, x.Path) {
			mounts[len(saved.Mounts)] = x
			used = append(used, x)
			saved.Mounts = append(saved.Mounts, x.Path)
		}
	}
	var id string
	if len(mounts) > 0 {
		var remove func()
		if id, remove, err = b.helper(ctx, mounts, "ro"); err != nil {
			return err
		}
		defer remove()
		for i := range saved.Mounts {
			if file, err := b.isFile(ctx, id, i); err != nil {
				return err
			} else if file {
				saved.Files = append(saved.Files, i)
			}
		}
	}
	if stop && len(mounts) > 0 {
		defer b.stop(ctx, b.sharing(ctx, name, used))()
	}
	tw := tar.NewWriter(w)
	cfg, _ := json.Marshal(saved)
	for _, f := range []struct {
		name string
		data []byte
	}{{"container.json", cfg}, {"container.sig", []byte(b.sign(cfg))}} {
		// a fixed time: an unchanged container gives an identical stream
		if err := tw.WriteHeader(&tar.Header{Name: f.name, Mode: 0o600, Size: int64(len(f.data)), ModTime: time.Unix(0, 0)}); err != nil {
			return err
		}
		if _, err := tw.Write(f.data); err != nil {
			return err
		}
	}
	order := append([]int{}, saved.Files...) // files first: they are restored before the folders
	for i := range saved.Mounts {
		if !slices.Contains(saved.Files, i) {
			order = append(order, i)
		}
	}
	for _, i := range order {
		if err := b.copyMount(ctx, id, i, tw); err != nil {
			return fmt.Errorf("%s: %w", saved.Mounts[i], err)
		}
	}
	return tw.Close()
}

func (b *Backup) isFile(ctx context.Context, id string, i int) (bool, error) {
	resp, err := b.DC.Stream(ctx, "HEAD", docker.V+"/containers/"+id+"/archive", url.Values{"path": {fmt.Sprintf("/m/%d", i)}})
	if err != nil {
		return false, err
	}
	resp.Body.Close()
	raw, _ := base64.StdEncoding.DecodeString(resp.Header.Get("X-Docker-Container-Path-Stat"))
	var st struct {
		Mode os.FileMode `json:"mode"`
	}
	if err := json.Unmarshal(raw, &st); err != nil {
		return false, errors.New("Docker nennt die Art des Ordners nicht")
	}
	return !st.Mode.IsDir(), nil
}

func (b *Backup) copyMount(ctx context.Context, id string, i int, tw *tar.Writer) error {
	resp, err := b.DC.Stream(ctx, "GET", docker.V+"/containers/"+id+"/archive", url.Values{"path": {fmt.Sprintf("/m/%d", i)}})
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	src := &tail{r: resp.Body}
	tr := tar.NewReader(src)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("%w (%v)", ErrChanged, err)
		}
		h.Name = "m/" + h.Name
		if h.Typeflag == tar.TypeLink {
			h.Linkname = "m/" + h.Linkname
		}
		h.Format = tar.FormatPAX
		if err := tw.WriteHeader(h); err != nil {
			return err
		}
		if _, err := io.Copy(tw, tr); err != nil {
			if errors.Is(err, io.ErrUnexpectedEOF) {
				return ErrChanged
			}
			return err
		}
	}
	io.Copy(io.Discard, src)
	if !src.complete() {
		return ErrChanged
	}
	return nil
}

// ---- restore ----

type steps struct{ b strings.Builder }

func (s *steps) f(format string, a ...any) { fmt.Fprintf(&s.b, format+"\n", a...) }

// Restore puts a container back to the state in the stream: its data, and the
// container itself if it no longer exists. If anything fails the previous data
// comes back.
func (b *Backup) Restore(ctx context.Context, name string, r io.Reader) (res RestoreResult) {
	lg := &steps{}
	defer func() { res.Log = lg.b.String() }()
	fail := func(err error) RestoreResult { res.Error = err.Error(); return res }
	tr := tar.NewReader(r)
	cfg, err := smallFile(tr, "container.json", 8<<20)
	if err != nil {
		return fail(err)
	}
	sig, err := smallFile(tr, "container.sig", 1<<10)
	if err != nil {
		return fail(err)
	}
	var saved savedContainer
	if json.Unmarshal(cfg, &saved) != nil || saved.Format != 1 {
		return fail(errors.New("Unbekanntes Format der Sicherung"))
	}
	c, err := b.inspect(ctx, name)
	wasRunning := running(c)
	switch {
	case docker.IsNotFound(err):
		if !hmac.Equal([]byte(b.sign(cfg)), bytes.TrimSpace(sig)) && os.Getenv("AGENT_ALLOW_RECREATE") != "1" {
			return fail(errors.New("Der Container fehlt, und diese Sicherung stammt von einem anderen oder neu eingerichteten Agent. Den Container von Hand anlegen und dann wiederherstellen, oder den Agent mit -e AGENT_ALLOW_RECREATE=1 starten."))
		}
		if strings.TrimPrefix(str(saved.Container["Name"]), "/") != name {
			return fail(errors.New("Die Sicherung gehört zu einem anderen Container"))
		}
		lg.f("Container %s fehlt und wird neu angelegt", name)
		if c, err = b.recreate(ctx, name, saved, lg); err != nil {
			return fail(err)
		}
		res.Recreated, wasRunning = true, running(saved.Container)
	case err != nil:
		return fail(err)
	}
	if id, _ := c["Id"].(string); b.Self != "" && strings.HasPrefix(id, b.Self) {
		return fail(errors.New("Der Agent selbst lässt sich so nicht wiederherstellen"))
	}

	// where the saved paths are mounted today
	mounts := map[int]BackupMount{}
	var used []BackupMount
	for _, x := range mountsOf(c) {
		i := slices.Index(saved.Mounts, x.Path)
		if i < 0 {
			continue
		}
		if x.Reason != "" {
			lg.f("%s übersprungen: heute nur lesend eingebunden", x.Path)
			continue
		}
		mounts[i] = x
		used = append(used, x)
	}
	for i, p := range saved.Mounts {
		if _, ok := mounts[i]; !ok {
			lg.f("%s übersprungen: der Container hat diesen Ordner nicht mehr", p)
		}
	}
	start := func() {}
	if names := b.sharing(ctx, name, used); len(names) > 0 {
		lg.f("Angehalten: %s", strings.Join(names, ", "))
		start = b.stop(ctx, names)
	}
	defer func() {
		start()
		if wasRunning { // also a container that was just created
			b.DC.Raw(ctx, "POST", docker.V+"/containers/"+url.PathEscape(name)+"/start", nil, nil, nil)
		}
	}()
	if len(mounts) == 0 {
		lg.f("Keine Daten zurückzuspielen")
		return res
	}
	id, remove, err := b.helper(ctx, mounts, "rw")
	if err != nil {
		return fail(err)
	}
	defer remove()
	if err := b.putData(ctx, id, tr, saved, mounts, lg); err != nil {
		if e := b.step(id, "undo"); e != nil {
			lg.f("Vorherige Daten nicht zurückgeholt: %v", e)
			return fail(fmt.Errorf("%v – die vorherigen Daten liegen noch im Ordner %s", err, asideName))
		}
		lg.f("Vorherige Daten sind wieder da")
		return fail(err)
	}
	if err := b.step(id, "finish"); err != nil {
		lg.f("Alte Daten nicht entfernt (Ordner %s): %v", asideName, err)
	}
	lg.f("Daten zurückgespielt")
	return res
}

func smallFile(tr *tar.Reader, name string, limit int64) ([]byte, error) {
	h, err := tr.Next()
	if err != nil || h.Name != name || h.Size > limit {
		return nil, errors.New("Die Sicherung ist unvollständig oder beschädigt")
	}
	return io.ReadAll(tr)
}

// putData streams the entries into the helper: single files are staged first,
// then the old content moves aside and the folders are written.
func (b *Backup) putData(ctx context.Context, id string, tr *tar.Reader, saved savedContainer, mounts map[int]BackupMount, lg *steps) error {
	put := func(dir string, fill func(*tar.Writer) error) error {
		pr, pw := io.Pipe()
		go func() {
			tw := tar.NewWriter(pw)
			err := fill(tw)
			if err == nil {
				err = tw.Close()
			}
			pw.CloseWithError(err)
		}()
		resp, err := b.DC.Upload(ctx, "PUT", docker.V+"/containers/"+id+"/archive", url.Values{"path": {dir}}, pr)
		pr.CloseWithError(errors.New("Docker nimmt keine Daten mehr an"))
		if err != nil {
			return fmt.Errorf("Zurückschreiben: %w", err)
		}
		return resp.Body.Close()
	}
	index := func(n string) (int, bool) {
		rest, ok := strings.CutPrefix(n, "m/")
		first, _, _ := strings.Cut(rest, "/")
		i, err := strconv.Atoi(first)
		if !ok || err != nil || path.Clean("/"+n) != "/"+strings.TrimSuffix(n, "/") {
			return 0, false
		}
		return i, true
	}
	h, err := tr.Next()
	for ; err == nil; h, err = tr.Next() { // files
		i, ok := index(h.Name)
		if !ok {
			return errors.New("Die Sicherung enthält einen ungültigen Pfad")
		}
		if !slices.Contains(saved.Files, i) {
			break
		}
		if _, ok := mounts[i]; !ok || h.Typeflag != tar.TypeReg {
			continue
		}
		if e := put("/", func(tw *tar.Writer) error {
			if err := tw.WriteHeader(&tar.Header{Name: fmt.Sprintf("stage/%d", i), Mode: 0o600, Size: h.Size}); err != nil {
				return err
			}
			_, err := io.Copy(tw, tr)
			return err
		}); e != nil {
			return e
		}
	}
	if err != nil && err != io.EOF {
		return fmt.Errorf("Sicherung nicht lesbar: %w", err)
	}
	if e := b.step(id, "prepare"); e != nil {
		return e
	}
	if err == io.EOF {
		return nil
	}
	return put("/m", func(tw *tar.Writer) error {
		for ; err == nil; h, err = tr.Next() {
			i, ok := index(h.Name)
			if !ok {
				return errors.New("Die Sicherung enthält einen ungültigen Pfad")
			}
			if _, ok := mounts[i]; !ok || slices.Contains(saved.Files, i) {
				continue
			}
			h.Name = strings.TrimPrefix(h.Name, "m/")
			if h.Typeflag == tar.TypeLink {
				if _, ok := index(h.Linkname); !ok {
					return errors.New("Die Sicherung enthält einen ungültigen Verweis")
				}
				h.Linkname = strings.TrimPrefix(h.Linkname, "m/")
			}
			h.Format = tar.FormatPAX
			if err := tw.WriteHeader(h); err != nil {
				return err
			}
			if _, err := io.Copy(tw, tr); err != nil {
				return err
			}
		}
		if err != io.EOF {
			return fmt.Errorf("Sicherung nicht lesbar: %w", err)
		}
		return nil
	})
}

// step runs one action of RestoreStep in the helper container.
func (b *Backup) step(id, action string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Hour)
	defer cancel()
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	tw.WriteHeader(&tar.Header{Name: "step", Mode: 0o600, Size: int64(len(action))})
	tw.Write([]byte(action))
	tw.Close()
	resp, err := b.DC.Upload(ctx, "PUT", docker.V+"/containers/"+id+"/archive", url.Values{"path": {"/"}}, &buf)
	if err != nil {
		return err
	}
	resp.Body.Close()
	if err := b.DC.Raw(ctx, "POST", docker.V+"/containers/"+id+"/start", nil, nil, nil); err != nil {
		return err
	}
	var done struct{ StatusCode int }
	if err := b.DC.Raw(ctx, "POST", docker.V+"/containers/"+id+"/wait", nil, nil, &done); err != nil {
		return err
	}
	if done.StatusCode != 0 {
		return fmt.Errorf("Ordner nicht vorbereitet (Schritt %s, Code %d) – ist die Festplatte voll?", action, done.StatusCode)
	}
	return nil
}

const asideName = ".aspectra-vor-wiederherstellung"

// RestoreStep runs in the helper container ("aspectra-agent restore-step"):
//
//	prepare  move the current content of every folder aside, write single files
//	finish   delete what was moved aside
//	undo     delete the new content and move the old back
func RestoreStep(root string) error {
	raw, err := os.ReadFile(filepath.Join(root, "step"))
	if err != nil {
		return err
	}
	ents, err := os.ReadDir(filepath.Join(root, "m"))
	if err != nil {
		return err
	}
	for _, e := range ents {
		p := filepath.Join(root, "m", e.Name())
		if !e.IsDir() {
			if err := stepFile(string(raw), root, p, e.Name()); err != nil {
				return err
			}
			continue
		}
		aside := filepath.Join(p, asideName)
		switch string(raw) {
		case "prepare":
			// left over from an interrupted restore: that is the last good state
			if _, err := os.Stat(aside); err == nil {
				if err := putBack(p, aside); err != nil {
					return err
				}
			}
			if err := os.Mkdir(aside, 0o700); err != nil {
				return err
			}
			if err := eachExcept(p, func(n string) error { return os.Rename(filepath.Join(p, n), filepath.Join(aside, n)) }); err != nil {
				return err
			}
		case "finish":
			if err := os.RemoveAll(aside); err != nil {
				return err
			}
		case "undo":
			if _, err := os.Stat(aside); err != nil {
				continue // was not reached
			}
			if err := putBack(p, aside); err != nil {
				return err
			}
		default:
			return errors.New("unknown step")
		}
	}
	return nil
}

func eachExcept(dir string, f func(string) error) error {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range ents {
		if e.Name() != asideName {
			if err := f(e.Name()); err != nil {
				return err
			}
		}
	}
	return nil
}

func putBack(p, aside string) error {
	old, err := os.ReadDir(aside)
	if err != nil {
		return err
	}
	// delete only once we know the old content is readable
	if err := eachExcept(p, func(n string) error { return os.RemoveAll(filepath.Join(p, n)) }); err != nil {
		return err
	}
	for _, e := range old {
		if err := os.Rename(filepath.Join(aside, e.Name()), filepath.Join(p, e.Name())); err != nil {
			return err
		}
	}
	return os.Remove(aside)
}

// stepFile overwrites a single mounted file in place (it cannot be replaced).
func stepFile(action, root, p, n string) error {
	old := filepath.Join(root, "old-"+n)
	write := func(src, dst string) error {
		b, err := os.ReadFile(src)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		return os.WriteFile(dst, b, 0o600)
	}
	switch action {
	case "prepare":
		if err := write(p, old); err != nil {
			return err
		}
		return write(filepath.Join(root, "stage", n), p)
	case "undo":
		return write(old, p)
	}
	return nil
}

// recreate builds a deleted container again from its saved configuration.
func (b *Backup) recreate(ctx context.Context, name string, saved savedContainer, lg *steps) (obj, error) {
	ref := str(m(saved.Container["Config"])["Image"])
	if ref == "" {
		return nil, errors.New("Die Sicherung nennt kein Image")
	}
	have := obj{}
	if b.DC.Raw(ctx, "GET", docker.V+"/images/"+ref+"/json", nil, nil, &have) != nil {
		lg.f("Image %s wird geladen", ref)
		if err := b.DC.Pull(ctx, ref, nil); err != nil {
			return nil, fmt.Errorf("Image %s: %w", ref, err)
		}
	}
	for n := range m(m(saved.Container["NetworkSettings"])["Networks"]) {
		if n == "bridge" || n == "host" || n == "none" {
			continue
		}
		if b.DC.Raw(ctx, "GET", docker.V+"/networks/"+url.PathEscape(n), nil, nil, nil) != nil {
			lg.f("Netzwerk %s wird angelegt", n)
			if err := b.DC.Raw(ctx, "POST", docker.V+"/networks/create", nil, obj{"Name": n, "Driver": "bridge"}, nil); err != nil {
				return nil, fmt.Errorf("Netzwerk %s: %w", n, err)
			}
		}
	}
	body := CreateBody(saved.Container, saved.Image, ref)
	if err := b.DC.Raw(ctx, "POST", docker.V+"/containers/create", url.Values{"name": {name}}, body, nil); err != nil {
		return nil, fmt.Errorf("Container nicht angelegt: %w", err)
	}
	return b.inspect(ctx, name)
}

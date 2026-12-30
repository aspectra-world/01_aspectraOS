package api

import (
	"aspectra.local/aspectrad/internal/updates"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"aspectra.local/aspectrad/internal/apps"
	"aspectra.local/aspectrad/internal/audit"
	"aspectra.local/aspectrad/internal/auth"
	"aspectra.local/aspectrad/internal/docker"
	"aspectra.local/aspectrad/internal/jobs"
	"aspectra.local/aspectrad/internal/system"
)

func (s *Server) dockerInfo(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	dc, remote, err := s.dockerFor(r)
	if err != nil {
		return err
	}
	v, err := dc.Version(r.Context())
	if err != nil {
		return err
	}
	compose := ""
	if remote {
		return ok(w, map[string]any{"engine": v, "compose": compose})
	}
	if out, err := system.Run(r.Context(), 15*time.Second, "docker", "compose", "version", "--short"); err == nil {
		compose = strings.TrimPrefix(strings.TrimSpace(out), "v")
	}
	return ok(w, map[string]any{"engine": v, "compose": compose})
}

type containerView struct {
	ID      string        `json:"id"`
	Name    string        `json:"name"`
	Image   string        `json:"image"`
	State   string        `json:"state"`
	Status  string        `json:"status"`
	Health  string        `json:"health"`
	Created int64         `json:"created"`
	Ports   []docker.Port `json:"ports"`
	Origin  string        `json:"origin"` // app | compose | manual
	AppID   string        `json:"appId,omitempty"`
	Project string        `json:"project,omitempty"`
	Service string        `json:"service,omitempty"`
}

func health(status string) string {
	switch {
	case strings.Contains(status, "(healthy)"):
		return "healthy"
	case strings.Contains(status, "(unhealthy)"):
		return "unhealthy"
	case strings.Contains(status, "health: starting"):
		return "starting"
	}
	return ""
}

func toView(c docker.ContainerSummary) containerView {
	v := containerView{ID: c.ID, Image: c.Image, State: c.State, Status: c.Status, Health: health(c.Status), Created: c.Created, Ports: c.Ports, Origin: "manual"}
	if len(c.Names) > 0 {
		v.Name = strings.TrimPrefix(c.Names[0], "/")
	}
	if v.Ports == nil {
		v.Ports = []docker.Port{}
	}
	if p := c.Labels["com.docker.compose.project"]; p != "" {
		v.Project, v.Service, v.Origin = p, c.Labels["com.docker.compose.service"], "compose"
		if id := apps.AppFromProject(p); id != "" {
			v.Origin, v.AppID = "app", id
		}
	}
	return v
}

func (s *Server) containers(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	dc, remote, err := s.dockerFor(r)
	if err != nil {
		return err
	}
	cs, err := dc.Containers(r.Context())
	if err != nil {
		return err
	}
	out := []containerView{}
	for _, c := range cs {
		v := toView(c)
		if remote && v.Origin == "app" { // apps only exist on this server
			v.Origin, v.AppID = "compose", ""
		}
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return ok(w, out)
}

func (s *Server) containerID(r *http.Request) (string, error) {
	id := r.PathValue("id")
	if !docker.ValidID(id) {
		return "", bad("ungültige Container-ID")
	}
	return id, nil
}

func (s *Server) container(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	dc, remote, err := s.dockerFor(r)
	if err != nil {
		return err
	}
	_ = remote // same handling for local and remote engines
	id, err := s.containerID(r)
	if err != nil {
		return err
	}
	c, err := dc.Inspect(r.Context(), id)
	if err != nil {
		return err
	}
	type envVar struct {
		Key    string `json:"key"`
		Value  string `json:"value"`
		Masked bool   `json:"masked"`
	}
	env := []envVar{}
	for _, e := range c.Config.Env {
		k, v, _ := strings.Cut(e, "=")
		if audit.IsSecretKey(k) {
			env = append(env, envVar{k, "••••••••", true})
		} else {
			env = append(env, envVar{k, audit.Scrub(v), false})
		}
	}
	health := ""
	if c.State.Health != nil {
		health = c.State.Health.Status
	}
	ports := []string{}
	for p, bs := range c.NetworkSettings.Ports {
		for _, b := range bs {
			ports = append(ports, fmt.Sprintf("%s:%s → %s", b.HostIP, b.HostPort, p))
		}
		if len(bs) == 0 {
			ports = append(ports, p+" (nicht veröffentlicht)")
		}
	}
	sort.Strings(ports)
	nets := map[string]string{}
	for n, v := range c.NetworkSettings.Networks {
		nets[n] = v.IPAddress
	}
	mounts := []map[string]any{}
	for _, m := range c.Mounts {
		mounts = append(mounts, map[string]any{"type": m.Type, "name": m.Name, "source": m.Source, "destination": m.Destination, "rw": m.RW})
	}
	sum := docker.ContainerSummary{ID: c.ID, Names: []string{c.Name}, Labels: c.Config.Labels}
	view := toView(sum)
	return ok(w, map[string]any{
		"id": c.ID, "name": strings.TrimPrefix(c.Name, "/"), "image": c.Config.Image, "imageId": c.Image, "created": c.Created,
		"state": c.State.Status, "running": c.State.Running, "startedAt": c.State.StartedAt, "finishedAt": c.State.FinishedAt,
		"exitCode": c.State.ExitCode, "health": health, "restartCount": c.RestartCount, "restartPolicy": c.HostConfig.RestartPolicy.Name,
		"env": env, "ports": ports, "networks": nets, "mounts": mounts, "cmd": c.Config.Cmd,
		"origin": view.Origin, "appId": view.AppID, "project": view.Project, "service": view.Service,
	})
}

func (s *Server) containerStats(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	dc, remote, err := s.dockerFor(r)
	if err != nil {
		return err
	}
	_ = remote // same handling for local and remote engines
	id, err := s.containerID(r)
	if err != nil {
		return err
	}
	st, err := dc.Stats(r.Context(), id)
	if err != nil {
		return err
	}
	return ok(w, st)
}

// containerLogs returns the tail of the log, or streams it as Server-Sent Events with ?follow=1.
func (s *Server) containerLogs(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	dc, remote, err := s.dockerFor(r)
	if err != nil {
		return err
	}
	_ = remote // same handling for local and remote engines
	id, err := s.containerID(r)
	if err != nil {
		return err
	}
	tail, _ := strconv.Atoi(r.URL.Query().Get("tail"))
	if tail <= 0 || tail > 5000 {
		tail = 300
	}
	if r.URL.Query().Get("follow") != "1" {
		lines := []map[string]string{}
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		err := dc.Logs(ctx, id, tail, false, func(stream, line string) error {
			lines = append(lines, map[string]string{"stream": stream, "line": line})
			return nil
		})
		if err != nil {
			return err
		}
		if r.URL.Query().Get("download") == "1" {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.Header().Set("Content-Disposition", `attachment; filename="container-`+id[:min(12, len(id))]+`.log"`)
			for _, l := range lines {
				fmt.Fprintln(w, l["line"])
			}
			return nil
		}
		return ok(w, lines)
	}
	fl, okf := w.(http.Flusher)
	if !okf {
		return fmt.Errorf("streaming nicht unterstützt")
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	fl.Flush()
	err = dc.Logs(r.Context(), id, tail, true, func(stream, line string) error {
		b, _ := json.Marshal(map[string]string{"stream": stream, "line": line})
		if _, err := fmt.Fprintf(w, "data: %s\n\n", b); err != nil {
			return err
		}
		fl.Flush()
		return nil
	})
	if err != nil && r.Context().Err() == nil {
		b, _ := json.Marshal(map[string]string{"stream": "error", "line": err.Error()})
		fmt.Fprintf(w, "data: %s\n\n", b)
		fl.Flush()
	}
	return nil
}

func (s *Server) containerAction(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	dc, remote, err := s.dockerFor(r)
	if err != nil {
		return err
	}
	id, err := s.containerID(r)
	if err != nil {
		return err
	}
	a := r.PathValue("action")
	if a != "start" && a != "stop" && a != "restart" {
		return bad("unbekannte Aktion")
	}
	if remote && a == "stop" {
		if c, err := dc.Inspect(r.Context(), id); err == nil && isAgent(docker.ContainerSummary{Image: c.Config.Image, Labels: c.Config.Labels}) {
			return bad(agentStop)
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	err = dc.ContainerAction(ctx, id, a)
	s.Audit.Record(user(sess), "container."+a, id, err, "host="+r.URL.Query().Get("host"))
	if err != nil {
		return err
	}
	return ok(w, map[string]bool{"ok": true})
}

func (s *Server) removeContainer(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	if err := localOnly(r); err != nil {
		return err
	}
	id, err := s.containerID(r)
	if err != nil {
		return err
	}
	var in struct {
		Confirm string `json:"confirm"`
		Force   bool   `json:"force"`
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	c, err := s.Docker.Inspect(r.Context(), id)
	if err != nil {
		return err
	}
	name := strings.TrimPrefix(c.Name, "/")
	if in.Confirm != name {
		return bad("Bitte zur Bestätigung den Containernamen eingeben")
	}
	if apps.AppFromProject(c.Config.Labels["com.docker.compose.project"]) != "" {
		return bad("Container gehört zu einer App – bitte die App im App Store deinstallieren")
	}
	err = s.Docker.RemoveContainer(r.Context(), id, in.Force)
	s.Audit.Record(user(sess), "container.remove", name, err, "force="+strconv.FormatBool(in.Force))
	if err != nil {
		return err
	}
	return ok(w, map[string]bool{"ok": true})
}

// ---- images ----

func (s *Server) images(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	dc, remote, err := s.dockerFor(r)
	if err != nil {
		return err
	}
	_ = remote // same handling for local and remote engines
	imgs, err := dc.Images(r.Context())
	if err != nil {
		return err
	}
	cs, _ := dc.Containers(r.Context())
	used := map[string]int{}
	for _, c := range cs {
		used[c.ImageID]++
	}
	type view struct {
		docker.Image
		InUse int `json:"inUse"`
	}
	out := []view{}
	for _, i := range imgs {
		if i.RepoTags == nil {
			i.RepoTags = []string{}
		}
		out = append(out, view{i, used[i.ID]})
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Created > out[b].Created })
	return ok(w, out)
}

func (s *Server) pullImage(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	if err := localOnly(r); err != nil {
		return err
	}
	var in struct{ Image string }
	if err := decode(r, &in); err != nil {
		return err
	}
	ref := strings.TrimSpace(in.Image)
	if !docker.ValidImage(ref) {
		return bad("Ungültiger Image-Name (z. B. nginx:1.27 oder ghcr.io/org/app:tag)")
	}
	u := user(sess)
	job, err := s.Jobs.Start("image-pull", "image:"+ref, "manual", u, func(j *jobs.Job) error {
		j.Step("Image herunterladen: "+ref, 10)
		return s.Docker.Pull(context.Background(), ref, func(l string) { j.Logf("%s", l) })
	})
	s.Audit.Record(u, "image.pull", ref, err, "")
	if err != nil {
		return err
	}
	return ok(w, job)
}

func (s *Server) removeImage(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	if err := localOnly(r); err != nil {
		return err
	}
	id := strings.TrimPrefix(r.PathValue("id"), "sha256:")
	if !regexp.MustCompile(`^[a-f0-9]{12,64}$`).MatchString(id) {
		return bad("ungültige Image-ID")
	}
	err := s.Docker.RemoveImage(r.Context(), id)
	s.Audit.Record(user(sess), "image.remove", id, err, "")
	if err != nil {
		return err
	}
	return ok(w, map[string]bool{"ok": true})
}

// ---- volumes & networks ----

var nameRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{1,63}$`)

func (s *Server) volumes(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	dc, remote, err := s.dockerFor(r)
	if err != nil {
		return err
	}
	_ = remote // same handling for local and remote engines
	vs, err := dc.Volumes(r.Context())
	if err != nil {
		return err
	}
	cs, _ := dc.Containers(r.Context())
	usedBy := map[string][]string{}
	for _, c := range cs {
		info, err := dc.Inspect(r.Context(), c.ID)
		if err != nil {
			continue
		}
		for _, m := range info.Mounts {
			if m.Type == "volume" {
				usedBy[m.Name] = append(usedBy[m.Name], strings.TrimPrefix(info.Name, "/"))
			}
		}
	}
	out := []map[string]any{}
	for _, v := range vs {
		u := usedBy[v.Name]
		if u == nil {
			u = []string{}
		}
		out = append(out, map[string]any{"name": v.Name, "driver": v.Driver, "createdAt": v.CreatedAt, "mountpoint": v.Mountpoint,
			"project": v.Labels["com.docker.compose.project"], "usedBy": u})
	}
	return ok(w, out)
}

func (s *Server) createVolume(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	if err := localOnly(r); err != nil {
		return err
	}
	var in struct{ Name string }
	if err := decode(r, &in); err != nil {
		return err
	}
	if !nameRe.MatchString(in.Name) {
		return bad("Ungültiger Name")
	}
	err := s.Docker.CreateVolume(r.Context(), in.Name)
	s.Audit.Record(user(sess), "volume.create", in.Name, err, "")
	if err != nil {
		return err
	}
	return ok(w, map[string]bool{"ok": true})
}

func (s *Server) removeVolume(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	if err := localOnly(r); err != nil {
		return err
	}
	name := r.PathValue("name")
	if !nameRe.MatchString(name) && !regexp.MustCompile(`^[a-f0-9]{64}$`).MatchString(name) {
		return bad("Ungültiger Name")
	}
	var in struct{ Confirm string }
	if err := decode(r, &in); err != nil {
		return err
	}
	if in.Confirm != name {
		return bad("Bitte zur Bestätigung den Volume-Namen eingeben")
	}
	err := s.Docker.RemoveVolume(r.Context(), name) // engine refuses volumes in use
	s.Audit.Record(user(sess), "volume.remove", name, err, "")
	if err != nil {
		return err
	}
	return ok(w, map[string]bool{"ok": true})
}

func (s *Server) networks(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	dc, remote, err := s.dockerFor(r)
	if err != nil {
		return err
	}
	_ = remote // same handling for local and remote engines
	ns, err := dc.Networks(r.Context())
	if err != nil {
		return err
	}
	out := []map[string]any{}
	for _, n := range ns {
		builtin := n.Name == "bridge" || n.Name == "host" || n.Name == "none"
		out = append(out, map[string]any{"id": n.ID, "name": n.Name, "driver": n.Driver, "scope": n.Scope, "internal": n.Internal,
			"containers": len(n.Containers), "builtin": builtin, "project": n.Labels["com.docker.compose.project"]})
	}
	return ok(w, out)
}

func (s *Server) createNetwork(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	if err := localOnly(r); err != nil {
		return err
	}
	var in struct{ Name string }
	if err := decode(r, &in); err != nil {
		return err
	}
	if !nameRe.MatchString(in.Name) {
		return bad("Ungültiger Name")
	}
	err := s.Docker.CreateNetwork(r.Context(), in.Name)
	s.Audit.Record(user(sess), "network.create", in.Name, err, "")
	if err != nil {
		return err
	}
	return ok(w, map[string]bool{"ok": true})
}

func (s *Server) removeNetwork(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	if err := localOnly(r); err != nil {
		return err
	}
	id := r.PathValue("id")
	if !docker.ValidID(id) {
		return bad("ungültige ID")
	}
	if id == "bridge" || id == "host" || id == "none" {
		return bad("Standardnetzwerke können nicht entfernt werden")
	}
	err := s.Docker.RemoveNetwork(r.Context(), id)
	s.Audit.Record(user(sess), "network.remove", id, err, "")
	if err != nil {
		return err
	}
	return ok(w, map[string]bool{"ok": true})
}

// ---- compose projects ----

type composeProject struct {
	Name        string   `json:"name"`
	WorkingDir  string   `json:"workingDir"`
	ConfigFiles []string `json:"configFiles"`
	Containers  int      `json:"containers"`
	Running     int      `json:"running"`
	Kind        string   `json:"kind"` // app | adopted | external
	AppID       string   `json:"appId,omitempty"`
	Manageable  bool     `json:"manageable"`
	Reason      string   `json:"reason,omitempty"`
}

func (s *Server) adopted() []string {
	var l []string
	json.Unmarshal([]byte(s.Store.Setting("compose.adopted", "[]")), &l)
	return l
}

func (s *Server) projects(ctx context.Context) (map[string]*composeProject, error) {
	cs, err := s.Docker.Containers(ctx)
	if err != nil {
		return nil, err
	}
	adopted := s.adopted()
	out := map[string]*composeProject{}
	for _, c := range cs {
		name := c.Labels["com.docker.compose.project"]
		if name == "" {
			continue
		}
		p := out[name]
		if p == nil {
			p = &composeProject{Name: name, WorkingDir: c.Labels["com.docker.compose.project.working_dir"], Kind: "external", ConfigFiles: []string{}}
			for _, f := range strings.Split(c.Labels["com.docker.compose.project.config_files"], ",") {
				if f = strings.TrimSpace(f); f != "" {
					p.ConfigFiles = append(p.ConfigFiles, f)
				}
			}
			out[name] = p
		}
		p.Containers++
		if c.State == "running" {
			p.Running++
		}
	}
	for _, p := range out {
		if id := apps.AppFromProject(p.Name); id != "" {
			p.Kind, p.AppID, p.Manageable = "app", id, true
			continue
		}
		readable := len(p.ConfigFiles) > 0
		for _, f := range p.ConfigFiles {
			if _, err := os.Stat(f); err != nil {
				readable = false
			}
		}
		switch {
		case !readable:
			p.Reason = "Compose-Dateien sind für aspectraOS nicht lesbar"
		case slices.Contains(adopted, p.Name):
			p.Kind, p.Manageable = "adopted", true
		default:
			p.Reason = "Nicht in die Verwaltung aufgenommen"
		}
	}
	return out, nil
}

func (s *Server) composeProjects(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	if err := localOnly(r); err != nil {
		return err
	}
	ps, err := s.projects(r.Context())
	if err != nil {
		return err
	}
	out := []*composeProject{}
	for _, p := range ps {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return ok(w, out)
}

func (s *Server) project(r *http.Request) (*composeProject, error) {
	name := r.PathValue("name")
	if !nameRe.MatchString(name) {
		return nil, bad("ungültiger Projektname")
	}
	ps, err := s.projects(r.Context())
	if err != nil {
		return nil, err
	}
	p, ok := ps[name]
	if !ok {
		return nil, notFound("Projekt nicht gefunden")
	}
	return p, nil
}

func (s *Server) adoptCompose(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	if err := localOnly(r); err != nil {
		return err
	}
	p, err := s.project(r)
	if err != nil {
		return err
	}
	if p.Kind != "external" || p.Reason != "Nicht in die Verwaltung aufgenommen" {
		return bad("Projekt kann nicht aufgenommen werden: " + p.Reason)
	}
	l := append(s.adopted(), p.Name)
	b, _ := json.Marshal(l)
	err = s.Store.SetSetting("compose.adopted", string(b))
	s.Audit.Record(user(sess), "compose.adopt", p.Name, err, strings.Join(p.ConfigFiles, ","))
	if err != nil {
		return err
	}
	return ok(w, map[string]bool{"ok": true})
}

func (s *Server) releaseCompose(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	if err := localOnly(r); err != nil {
		return err
	}
	name := r.PathValue("name")
	l := slices.DeleteFunc(s.adopted(), func(x string) bool { return x == name })
	b, _ := json.Marshal(l)
	err := s.Store.SetSetting("compose.adopted", string(b))
	s.Audit.Record(user(sess), "compose.release", name, err, "")
	return ok(w, map[string]bool{"ok": true})
}

func composeArgs(p *composeProject, args ...string) []string {
	a := []string{"compose", "--project-name", p.Name}
	if p.WorkingDir != "" {
		a = append(a, "--project-directory", p.WorkingDir)
	}
	for _, f := range p.ConfigFiles {
		a = append(a, "-f", f)
	}
	return append(a, args...)
}

func (s *Server) composeAction(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	if err := localOnly(r); err != nil {
		return err
	}
	p, err := s.project(r)
	if err != nil {
		return err
	}
	if p.Kind != "adopted" {
		return bad("Nur aufgenommene Projekte können hier gesteuert werden (Apps über den App Store)")
	}
	a := r.PathValue("action")
	if a != "start" && a != "stop" && a != "restart" {
		return bad("unbekannte Aktion")
	}
	job, err := s.Jobs.Start("compose-"+a, "compose:"+p.Name, "manual", user(sess), func(j *jobs.Job) error {
		j.Step(a, 30)
		out, err := system.Run(context.Background(), 5*time.Minute, "docker", composeArgs(p, a)...)
		j.Logf("%s", out)
		return err
	})
	s.Audit.Record(user(sess), "compose."+a, p.Name, err, "")
	if err != nil {
		return err
	}
	return ok(w, job)
}

// updateComposeProject pulls new images for an adopted project and recreates
// changed containers. Volumes are never removed.
func (s *Server) updateComposeProject(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	if err := localOnly(r); err != nil {
		return err
	}
	p, err := s.project(r)
	if err != nil {
		return err
	}
	if p.Kind != "adopted" {
		return bad("Projekt wird nicht von aspectraOS verwaltet")
	}
	job, err := s.Jobs.Start("compose-update", "compose:"+p.Name, "manual", user(sess), func(j *jobs.Job) error {
		ctx := context.Background()
		j.Step("Images herunterladen", 20)
		out, err := system.Run(ctx, 30*time.Minute, "docker", composeArgs(p, "pull")...)
		j.Logf("%s", out)
		if err != nil {
			return err
		}
		j.Step("Container neu erstellen", 60)
		out, err = system.Run(ctx, 15*time.Minute, "docker", composeArgs(p, "up", "-d")...)
		j.Logf("%s", out)
		if err != nil {
			return err
		}
		j.Step("Status prüfen", 85)
		time.Sleep(5 * time.Second)
		ps, err := s.projects(ctx)
		if err != nil {
			return err
		}
		if np := ps[p.Name]; np == nil || np.Running < np.Containers {
			return fmt.Errorf("Nicht alle Container laufen nach dem Update")
		}
		return nil
	})
	s.Audit.Record(user(sess), "compose.update", p.Name, err, "")
	if err != nil {
		return err
	}
	return ok(w, job)
}

// dockerFor returns the engine a request targets: the local one, or a remote
// host (?host=<id>) reached through its aspectra-agent.
func (s *Server) dockerFor(r *http.Request) (*docker.Client, bool, error) {
	id := r.URL.Query().Get("host")
	if id == "" || id == "local" {
		return s.Docker, false, nil
	}
	c, err := s.Remotes.Client(id)
	if err != nil {
		return nil, false, bad(err.Error())
	}
	return c, true, nil
}

// localOnly rejects write operations on remote hosts; the agent would refuse
// them anyway, this gives a clear message instead.
func localOnly(r *http.Request) error {
	if h := r.URL.Query().Get("host"); h != "" && h != "local" {
		return bad("Auf eingebundenen Docker-Hosts nur Ansehen, Logs sowie Start/Stopp/Neustart möglich")
	}
	return nil
}

// updateContainer: the "Update" button of a container (like Dockge) – pull its
// image and re-create it; on this server directly, on a Docker host through
// its aspectra-agent. Runs as a job with log and automatic restore.
func (s *Server) updateContainer(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	id, err := s.containerID(r)
	if err != nil {
		return err
	}
	host := r.URL.Query().Get("host")
	var job jobs.Info
	if host != "" {
		job, err = s.Updates.UpdateHostContainer(host, id, user(sess))
	} else {
		job, err = s.Updates.UpdateLocalContainer(id, user(sess))
	}
	s.Audit.Record(user(sess), "container.update", id, err, "host="+host)
	if errors.Is(err, updates.ErrManagedApp) {
		return conflict(err.Error())
	}
	if err != nil {
		return err
	}
	return ok(w, job)
}

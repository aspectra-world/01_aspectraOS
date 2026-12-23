package api

import (
	"context"
	"errors"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"aspectra.local/aspectrad/internal/apps"
	"aspectra.local/aspectrad/internal/auth"
	"aspectra.local/aspectrad/internal/jobs"
	"aspectra.local/aspectrad/internal/updates"
)

type appView struct {
	*apps.Manifest
	Installed    bool              `json:"installed"`
	InstalledVer string            `json:"installedVersion,omitempty"`
	AutoUpdate   bool              `json:"autoUpdate"`
	Status       *apps.Status      `json:"status,omitempty"`
	Availability apps.Availability `json:"availability"`
	Busy         bool              `json:"busy"`
	Config       map[string]string `json:"config,omitempty"`
}

func (s *Server) appView(ctx context.Context, m *apps.Manifest, inst map[string]apps.Installed, st map[string]apps.Status, withConfig bool) appView {
	v := appView{Manifest: m, Busy: s.Jobs.Busy(m.ID)}
	if i, ok := inst[m.ID]; ok {
		v.Installed, v.InstalledVer, v.AutoUpdate = true, i.Version, i.AutoUpdate
		ss, found := st[m.ID]
		if !found {
			ss = apps.Status{State: "stopped", Containers: []apps.ContainerState{}}
		}
		v.Status = &ss
		v.Availability = apps.Availability{Installable: false, Reasons: []string{}}
		if withConfig {
			v.Config = s.Apps.PublicEnv(m.ID)
		}
	} else {
		v.Availability = s.Apps.Check(m)
	}
	return v
}

func (s *Server) listApps(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	inst := s.Apps.InstalledApps()
	st := s.Apps.Statuses(r.Context())
	out := []appView{}
	rules := s.rules()
	for _, m := range s.Apps.Cat().Sorted() {
		if _, there := inst[m.ID]; there && !s.appAllowed(sess, rules, m.ID) {
			continue
		}
		out = append(out, s.appView(r.Context(), m, inst, st, false))
	}
	return ok(w, map[string]any{"apps": out, "catalogErrors": s.Apps.Cat().Errors})
}

func (s *Server) manifest(r *http.Request) (*apps.Manifest, error) {
	id := r.PathValue("id")
	if !apps.ValidAppID(id) {
		return nil, bad("ungültige App-ID")
	}
	m, ok := s.Apps.Cat().Apps[id]
	if !ok {
		return nil, notFound("App nicht gefunden")
	}
	return m, nil
}

func (s *Server) getApp(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	m, err := s.manifest(r)
	if err != nil {
		return err
	}
	if !s.appAllowed(sess, s.rules(), m.ID) {
		return &HTTPError{http.StatusForbidden, "Diese App ist für dich nicht freigegeben"}
	}
	return ok(w, s.appView(r.Context(), m, s.Apps.InstalledApps(), s.Apps.Statuses(r.Context()), sess.User.IsAdmin()))
}

func serveAppFile(w http.ResponseWriter, r *http.Request, m *apps.Manifest, name string) error {
	if name == "" || strings.ContainsAny(name, `/\`) || strings.HasPrefix(name, ".") {
		return notFound("Datei nicht gefunden")
	}
	ext := strings.ToLower(filepath.Ext(name))
	switch ext {
	case ".svg", ".png", ".jpg", ".jpeg", ".webp":
	default:
		return notFound("Datei nicht gefunden")
	}
	f, err := os.Open(filepath.Join(m.Dir(), name))
	if err != nil {
		return notFound("Datei nicht gefunden")
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		return notFound("Datei nicht gefunden")
	}
	w.Header().Set("Content-Type", mime.TypeByExtension(ext))
	// revalidate (304 via Last-Modified): icons of store sources change when a source is refreshed
	w.Header().Set("Cache-Control", "private, no-cache")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
	http.ServeContent(w, r, "", st.ModTime(), f)
	return nil
}

func (s *Server) appIcon(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	m, err := s.manifest(r)
	if err != nil {
		return err
	}
	return serveAppFile(w, r, m, m.Icon)
}

func (s *Server) appScreenshot(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	m, err := s.manifest(r)
	if err != nil {
		return err
	}
	n, err := strconv.Atoi(r.PathValue("n"))
	if err != nil || n < 0 || n >= len(m.Screenshots) {
		return notFound("Screenshot nicht gefunden")
	}
	return serveAppFile(w, r, m, m.Screenshots[n])
}

func (s *Server) installApp(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	m, err := s.manifest(r)
	if err != nil {
		return err
	}
	var in struct {
		Env map[string]string `json:"env"`
	}
	if r.ContentLength != 0 {
		if err := decode(r, &in); err != nil {
			return err
		}
	}
	job, err := s.Apps.Install(m.ID, in.Env, user(sess))
	s.Audit.Record(user(sess), "app.install", m.ID, err, "")
	if err != nil {
		var b jobs.ErrBusy
		if errors.As(err, &b) {
			return err
		}
		return bad(err.Error())
	}
	return ok(w, job)
}

func (s *Server) uninstallApp(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	m, err := s.manifest(r)
	if err != nil {
		return err
	}
	var in struct {
		DeleteData bool   `json:"deleteData"`
		Confirm    string `json:"confirm"`
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	if in.Confirm != m.ID {
		return bad("Deinstallation nicht bestätigt")
	}
	job, err := s.Apps.Uninstall(m.ID, in.DeleteData, user(sess))
	s.Audit.Record(user(sess), "app.uninstall", m.ID, err, "deleteData="+strconv.FormatBool(in.DeleteData))
	if err != nil {
		return err
	}
	return ok(w, job)
}

func (s *Server) appAction(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	m, err := s.manifest(r)
	if err != nil {
		return err
	}
	a := r.PathValue("action")
	job, err := s.Apps.Action(m.ID, a, user(sess))
	s.Audit.Record(user(sess), "app."+a, m.ID, err, "")
	if err != nil {
		return err
	}
	return ok(w, job)
}

func (s *Server) appAutoUpdate(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	m, err := s.manifest(r)
	if err != nil {
		return err
	}
	var in struct{ Enabled bool }
	if err := decode(r, &in); err != nil {
		return err
	}
	err = s.Apps.SetAutoUpdate(m.ID, in.Enabled)
	s.Audit.Record(user(sess), "app.autoupdate", m.ID, err, strconv.FormatBool(in.Enabled))
	if err != nil {
		return bad(err.Error())
	}
	return ok(w, map[string]bool{"ok": true})
}

// ---- jobs ----

func (s *Server) listJobs(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	kinds := []string{}
	if k := r.URL.Query().Get("kind"); k != "" {
		kinds = strings.Split(k, ",")
	}
	j, err := s.Jobs.List(200, kinds...)
	if err != nil {
		return err
	}
	return ok(w, j)
}

func (s *Server) getJob(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	info, log, err := s.Jobs.Get(id)
	if err != nil {
		return notFound("Auftrag nicht gefunden")
	}
	if !sess.User.IsAdmin() {
		log = ""
	}
	return ok(w, map[string]any{"job": info, "log": log})
}

func (s *Server) jobLog(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	info, log, err := s.Jobs.Get(id)
	if err != nil {
		return notFound("Auftrag nicht gefunden")
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="aspectra-job-`+strconv.FormatInt(id, 10)+`.log"`)
	w.Write([]byte("# " + info.Kind + " " + info.Target + " – " + info.Status + " – " + time.Unix(info.StartedAt, 0).Format(time.RFC3339) + "\n" + log))
	return nil
}

// ---- updates ----

func (s *Server) getUpdates(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	return ok(w, s.Updates.Cached())
}

func (s *Server) checkUpdates(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	res, err := s.Updates.Check(ctx)
	s.Audit.Record(user(sess), "updates.check", "", err, "")
	if err == updates.ErrChecking {
		return conflict(err.Error())
	}
	if err != nil {
		return err
	}
	return ok(w, res)
}

func (s *Server) getUpdateSettings(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	return ok(w, s.Updates.Settings())
}

func (s *Server) putUpdateSettings(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	var st updates.Settings
	if err := decode(r, &st); err != nil {
		return err
	}
	err := s.Updates.SaveSettings(st)
	s.Audit.Record(user(sess), "updates.settings", "", err, "")
	if err != nil {
		return bad(err.Error())
	}
	return ok(w, st)
}

func (s *Server) updateApp(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	m, err := s.manifest(r)
	if err != nil {
		return err
	}
	var in struct {
		Acknowledged bool `json:"acknowledged"`
		BackupData   bool `json:"backupData"`
	}
	if r.ContentLength != 0 {
		if err := decode(r, &in); err != nil {
			return err
		}
	}
	job, err := s.Apps.Update(m.ID, apps.UpdateOptions{Trigger: "manual", User: user(sess), Acknowledged: in.Acknowledged, BackupData: in.BackupData})
	s.Audit.Record(user(sess), "app.update", m.ID, err, "")
	if err != nil {
		return err
	}
	return ok(w, job)
}

// updateAllApps updates every app with an available update, one after another.
func (s *Server) updateAllApps(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	var in struct {
		Acknowledged bool `json:"acknowledged"`
	}
	if r.ContentLength != 0 {
		if err := decode(r, &in); err != nil {
			return err
		}
	}
	pending := []string{}
	for _, a := range s.Updates.Cached().Apps {
		if (a.CatalogUpdate || len(a.ImageUpdates) > 0) && (a.Notice == "" || in.Acknowledged) {
			pending = append(pending, a.ID)
		}
	}
	if len(pending) == 0 {
		return bad("Keine App-Updates verfügbar")
	}
	u := user(sess)
	s.Audit.Record(u, "app.update_all", strings.Join(pending, ","), nil, "")
	go func() {
		for _, id := range pending {
			if _, err := s.Apps.Update(id, apps.UpdateOptions{Trigger: "manual", User: u, Acknowledged: in.Acknowledged}); err != nil {
				continue
			}
			for s.Jobs.Busy(id) {
				time.Sleep(2 * time.Second)
			}
		}
		s.Updates.Check(context.Background())
	}()
	return ok(w, map[string]any{"queued": pending})
}

func (s *Server) updateDocker(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	var in struct{ Confirm bool }
	if err := decode(r, &in); err != nil {
		return err
	}
	if !in.Confirm {
		return bad("Docker-Update muss bestätigt werden")
	}
	job, err := s.Updates.UpdateDocker("manual", user(sess))
	s.Audit.Record(user(sess), "docker.update", "docker-engine", err, "")
	if err != nil {
		return err
	}
	return ok(w, job)
}

func (s *Server) updateSystem(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	var in struct{ Confirm bool }
	if err := decode(r, &in); err != nil {
		return err
	}
	if !in.Confirm {
		return bad("Systemupdate muss bestätigt werden")
	}
	job, err := s.Updates.UpdateSystem("manual", user(sess))
	s.Audit.Record(user(sess), "system.update", "system", err, "")
	if err != nil {
		return err
	}
	return ok(w, job)
}

func (s *Server) listBackups(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	return ok(w, map[string]any{"backups": s.Apps.Backups(), "freeBytes": s.Sampler.Last().DiskTotal - s.Sampler.Last().DiskUsed})
}

func (s *Server) deleteBackup(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	app, name := r.PathValue("app"), r.PathValue("name")
	var in struct{ Confirm string }
	if err := decode(r, &in); err != nil {
		return err
	}
	if in.Confirm != name {
		return bad("Löschen nicht bestätigt")
	}
	err := s.Apps.DeleteBackup(app, name)
	s.Audit.Record(user(sess), "backup.delete", app+"/"+name, err, "")
	if err != nil {
		return bad(err.Error())
	}
	return ok(w, map[string]bool{"ok": true})
}

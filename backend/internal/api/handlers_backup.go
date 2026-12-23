package api

import (
	"context"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"time"

	"aspectra.local/aspectrad/internal/auth"
	"aspectra.local/aspectrad/internal/backup"
	"aspectra.local/aspectrad/internal/jobs"
	"aspectra.local/aspectrad/internal/system"
)

func (s *Server) getBackup(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	return ok(w, map[string]any{"config": s.Backup.Public(), "state": s.Backup.State(), "installed": backup.Installed(), "managed": s.Host.Managed,
		"nasReady": backup.NASReady(), "points": s.Backup.Points(), "folders": s.backupFolders()})
}

func (s *Server) putBackup(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	var in backup.Config
	if err := decode(r, &in); err != nil {
		return err
	}
	c, err := s.Backup.Save(in)
	s.Audit.Record(user(sess), "backup.configure", in.Target.Type, err, "")
	if err != nil {
		return bad(err.Error())
	}
	return ok(w, c)
}

// backupKey reveals the repository key (needed to restore on a new system).
func (s *Server) backupKey(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	s.Audit.Record(user(sess), "backup.key.reveal", "", nil, "")
	return ok(w, map[string]string{"key": s.Backup.Key()})
}

func (s *Server) runBackup(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	job, err := s.Backup.Run("manual", user(sess))
	s.Audit.Record(user(sess), "backup.run", "", err, "")
	if err != nil {
		return bad(err.Error())
	}
	return ok(w, job)
}

func (s *Server) checkBackup(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	job, err := s.Backup.Check("manual", user(sess))
	s.Audit.Record(user(sess), "backup.check", "", err, "")
	if err != nil {
		return bad(err.Error())
	}
	return ok(w, job)
}

func (s *Server) backupSnapshots(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	list, err := s.Backup.Snapshots(ctx, r.URL.Query().Get("copy") == "1")
	if err != nil {
		return &HTTPError{http.StatusBadGateway, err.Error()}
	}
	return ok(w, map[string]any{"snapshots": list})
}

// restoreBackup restores one part of a snapshot, or everything.
func (s *Server) restoreBackup(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	var in struct {
		Snapshot, App, VM, Folder, Host, Container string
		System, All                                bool
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	var job any
	var err error
	what := ""
	switch {
	case in.Host != "":
		what = in.Host + "/" + in.Container
		job, err = s.Backup.RestoreContainer(in.Snapshot, in.Host, in.Container, user(sess))
	case in.VM != "":
		what = "vm:" + in.VM
		job, err = s.Backup.RestoreVM(in.Snapshot, in.VM, user(sess))
	case in.Folder != "":
		what = in.Folder
		job, err = s.Backup.RestoreFolder(in.Snapshot, in.Folder, user(sess))
	case in.System || in.All:
		what = map[bool]string{true: "all", false: "aspectraos"}[in.All]
		job, err = s.Backup.RestoreSystem(in.Snapshot, in.All, user(sess))
	default:
		what = in.App
		job, err = s.Backup.RestoreApp(in.Snapshot, in.App, user(sess))
	}
	s.Audit.Record(user(sess), "backup.restore", what, err, in.Snapshot)
	if err != nil {
		return bad(err.Error())
	}
	return ok(w, job)
}

// testBackup checks a target before it is saved.
func (s *Server) testBackup(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	var in backup.Target
	if err := decode(r, &in); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	res, err := s.Backup.Test(ctx, in)
	s.Audit.Record(user(sess), "backup.test", in.Type+" "+in.Host, err, "")
	if err != nil {
		return bad(err.Error())
	}
	return ok(w, res)
}

func (s *Server) backupShares(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	var in backup.Target
	if err := decode(r, &in); err != nil {
		return err
	}
	list, err := s.Backup.Shares(r.Context(), in)
	if err != nil {
		return bad(err.Error())
	}
	return ok(w, map[string]any{"shares": list})
}

func (s *Server) connectBackup(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	var in struct {
		Key string `json:"key"`
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	err := s.Backup.Connect(ctx, in.Key)
	s.Audit.Record(user(sess), "backup.connect", "", err, "")
	if err != nil {
		return bad(err.Error())
	}
	return ok(w, map[string]bool{"ok": true})
}

// backupHost: the containers of a Docker host and what of them can be backed up.
func (s *Server) backupHost(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	list, err := s.Backup.Containers(r.Context(), r.PathValue("id"))
	if err != nil {
		return &HTTPError{http.StatusBadGateway, err.Error()}
	}
	return ok(w, map[string]any{"containers": list})
}

func (s *Server) copyBackup(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	job, err := s.Backup.Copy(user(sess))
	s.Audit.Record(user(sess), "backup.copy", "", err, "")
	if err != nil {
		return bad(err.Error())
	}
	return ok(w, job)
}

// backupFiles looks into a snapshot.
func (s *Server) backupFiles(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Minute)
	defer cancel()
	q := r.URL.Query()
	roots, list, err := s.Backup.Browse(ctx, q.Get("snapshot"), q.Get("path"))
	if err != nil {
		return bad(err.Error())
	}
	return ok(w, map[string]any{"roots": roots, "entries": list})
}

func (s *Server) backupDownload(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	q := r.URL.Query()
	started := false
	err := s.Backup.Download(r.Context(), q.Get("snapshot"), q.Get("path"), q.Get("dir") == "1", w, func(name string) {
		started = true
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	})
	s.Audit.Record(user(sess), "backup.download", q.Get("path"), err, q.Get("snapshot"))
	if err != nil && started {
		panic(http.ErrAbortHandler) // the browser must not take half a file for a whole one
	}
	if err != nil {
		return bad(err.Error())
	}
	return nil
}

func (s *Server) savePoint(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	err := s.Backup.SavePoint("manual")
	s.Audit.Record(user(sess), "backup.point", "", err, "")
	if err != nil {
		return err
	}
	return ok(w, map[string]any{"points": s.Backup.Points()})
}

func (s *Server) rollbackPoint(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	job, err := s.Backup.Rollback(r.PathValue("id"), user(sess))
	s.Audit.Record(user(sess), "backup.rollback", r.PathValue("id"), err, "")
	if err != nil {
		return bad(err.Error())
	}
	return ok(w, job)
}

// backupFolders: shares and data disks that can be added to the backup.
func (s *Server) backupFolders() []string {
	out := []string{}
	add := func(p string) {
		if !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	if s.Shares != nil {
		for _, x := range s.Shares.List() {
			add(filepath.Clean(x.Path))
		}
	}
	ents, _ := os.ReadDir(system.MountRoot)
	for _, e := range ents {
		if e.IsDir() {
			add(filepath.Join(system.MountRoot, e.Name()))
		}
	}
	return out
}

// installRestic adds restic and rclone to systems installed before 0.10.0.
func (s *Server) installRestic(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	if !s.Host.Managed {
		return bad("Nur auf einem installierten aspectraOS möglich")
	}
	job, err := s.Jobs.Start("package-install", "restic", "manual", user(sess), func(j *jobs.Job) error {
		ctx := context.Background()
		j.Step("Paketquellen aktualisieren", 20)
		if out, err := system.RunHost(ctx, 5*time.Minute, "apt-get", "update", "-q"); err != nil {
			j.Logf("%s", out)
			return err
		}
		j.Step("restic und rclone installieren", 50)
		out, err := system.RunHost(ctx, 15*time.Minute, "apt-get", "install", "-y", "--no-install-recommends", "restic", "rclone")
		j.Logf("%s", out)
		return err
	})
	s.Audit.Record(user(sess), "package.install", "restic", err, "")
	if err != nil {
		return err
	}
	return ok(w, job)
}

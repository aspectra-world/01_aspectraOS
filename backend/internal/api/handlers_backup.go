package api

import (
	"context"
	"net/http"
	"time"

	"aspectra.local/aspectrad/internal/auth"
	"aspectra.local/aspectrad/internal/backup"
	"aspectra.local/aspectrad/internal/jobs"
	"aspectra.local/aspectrad/internal/system"
)

func (s *Server) getBackup(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	return ok(w, map[string]any{"config": s.Backup.Public(), "state": s.Backup.State(), "installed": backup.Installed(), "managed": s.Host.Managed})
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
	list, err := s.Backup.Snapshots(ctx)
	if err != nil {
		return &HTTPError{http.StatusBadGateway, err.Error()}
	}
	return ok(w, map[string]any{"snapshots": list})
}

func (s *Server) restoreBackup(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	var in struct{ Snapshot, App, VM string }
	if err := decode(r, &in); err != nil {
		return err
	}
	if in.VM != "" { // a virtual machine
		job, err := s.Backup.RestoreVM(in.Snapshot, in.VM, user(sess))
		s.Audit.Record(user(sess), "backup.restore-vm", in.VM, err, in.Snapshot)
		if err != nil {
			return bad(err.Error())
		}
		return ok(w, job)
	}
	job, err := s.Backup.RestoreApp(in.Snapshot, in.App, user(sess))
	s.Audit.Record(user(sess), "backup.restore", in.App, err, in.Snapshot)
	if err != nil {
		return bad(err.Error())
	}
	return ok(w, job)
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

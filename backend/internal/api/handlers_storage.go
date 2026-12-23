package api

// Disk health, network shares, UPS and optional system packages.

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"time"

	"aspectra.local/aspectrad/internal/auth"
	"aspectra.local/aspectrad/internal/jobs"
	"aspectra.local/aspectrad/internal/storage"
	"aspectra.local/aspectrad/internal/system"
)

// syncShareUser gives the user's Samba account the password they just used (in the background).
func (s *Server) syncShareUser(name, password string) {
	if s.Shares == nil || name == "" || password == "" {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		if err := s.Shares.SyncUser(ctx, name, password); err != nil {
			slog.Warn("samba account", "user", name, "err", err)
		}
	}()
}

func (s *Server) usernameOf(id int64) string {
	us, _ := s.Auth.ListUsers()
	for _, u := range us {
		if u.ID == id {
			return u.Username
		}
	}
	return ""
}

func (s *Server) usernames() []string {
	us, _ := s.Auth.ListUsers()
	out := []string{}
	for _, u := range us {
		out = append(out, u.Username)
	}
	return out
}

func (s *Server) smartStatus(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	res := s.SMART.Results()
	if r.URL.Query().Get("refresh") == "1" || len(res) == 0 {
		if storage.Installed() {
			ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
			defer cancel()
			res = s.SMART.Check(ctx)
		}
	}
	return ok(w, map[string]any{"disks": res, "installed": storage.Installed(), "managed": s.Host.Managed})
}

// shareFolders: candidate folders – the formatted disks and the share folder on the system disk.
func (s *Server) shareFolders() []string {
	out := []string{}
	ents, _ := os.ReadDir(system.MountRoot)
	for _, e := range ents {
		if e.IsDir() {
			out = append(out, filepath.Join(system.MountRoot, e.Name()))
		}
	}
	sort.Strings(out)
	return append(out, filepath.Join(s.DataDir, "shares"))
}

func (s *Server) getShares(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	return ok(w, map[string]any{"shares": s.Shares.List(), "status": s.Shares.Status(r.Context()), "folders": s.shareFolders(),
		"users": s.usernames(), "hostname": s.Host.Info().Hostname, "managed": s.Host.Managed})
}

func (s *Server) putShares(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	var in []storage.Share
	if err := decode(r, &in); err != nil {
		return err
	}
	out, err := s.Shares.Save(in, s.usernames())
	if err == nil && s.Host.Managed {
		err = s.Shares.Apply(r.Context())
	}
	s.Audit.Record(user(sess), "shares.configure", "", err, "")
	if err != nil {
		return bad(err.Error())
	}
	return ok(w, map[string]any{"shares": out, "status": s.Shares.Status(r.Context())})
}

func (s *Server) getUPS(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	return ok(w, map[string]any{"config": s.UPS.Config(), "status": s.UPS.Status(), "installed": storage.UPSInstalled(), "drivers": storage.UPSDrivers, "managed": s.Host.Managed})
}

func (s *Server) putUPS(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	var in storage.UPSConfig
	if err := decode(r, &in); err != nil {
		return err
	}
	c, err := s.UPS.Save(r.Context(), in)
	s.Audit.Record(user(sess), "ups.configure", in.Mode, err, "")
	if err != nil {
		return bad(err.Error())
	}
	go s.UPS.Poll(context.Background())
	return ok(w, map[string]any{"config": c})
}

// optional packages, for systems installed before they were part of the image
var packageSets = map[string][]string{
	"smart":  {"smartmontools"},
	"shares": {"samba", "nfs-kernel-server", "wsdd2"},
	"ups":    {"nut-server", "nut-client"},
	"vm":     {"qemu-system-x86", "qemu-utils", "ovmf", "xz-utils", "swtpm", "pci.ids"},
	"raid":   {"mdadm"},
	"nas":    {"cifs-utils", "nfs-common", "smbclient"},
}

func (s *Server) installPackages(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	if !s.Host.Managed {
		return bad("Nur auf einem installierten aspectraOS möglich")
	}
	set := r.PathValue("set")
	pkgs, found := packageSets[set]
	if !found {
		return notFound("unbekanntes Paket")
	}
	job, err := s.Jobs.Start("package-install", "packages:"+set, "manual", user(sess), func(j *jobs.Job) error {
		ctx := context.Background()
		j.Step("Paketquellen aktualisieren", 20)
		if out, err := system.RunHost(ctx, 5*time.Minute, "apt-get", "update", "-q"); err != nil {
			j.Logf("%s", out)
			return err
		}
		j.Step("Installieren", 50)
		out, err := system.RunHost(ctx, 15*time.Minute, "apt-get", append([]string{"install", "-y", "--no-install-recommends"}, pkgs...)...)
		j.Logf("%s", out)
		if err != nil {
			return err
		}
		// apt starts the new services: put them back to what is configured
		// (only this set's services – the other set may be in use)
		switch set {
		case "raid": // aspectrad watches the arrays itself; mdadm's own monitor wants a mail server
			system.RunHost(ctx, time.Minute, "systemctl", "mask", "--now", "mdmonitor.service")
		case "shares":
			return s.Shares.Apply(ctx)
		case "ups":
			system.Run(ctx, time.Minute, "systemctl", "disable", "--now", "nut-monitor") // aspectrad watches the UPS itself
			return s.UPS.Reapply(ctx)
		}
		return nil
	})
	s.Audit.Record(user(sess), "package.install", set, err, "")
	if err != nil {
		return err
	}
	return ok(w, job)
}

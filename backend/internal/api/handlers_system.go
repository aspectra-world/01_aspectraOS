package api

import (
	"context"
	"net/http"
	"regexp"
	"strconv"
	"time"

	"aspectra.local/aspectrad/internal/auth"
	"aspectra.local/aspectrad/internal/jobs"
	"aspectra.local/aspectrad/internal/system"
)

func (s *Server) systemInfo(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	return ok(w, s.Host.Info())
}

func (s *Server) systemStats(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	return ok(w, s.Sampler.Last())
}

func (s *Server) disks(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	d, err := s.Host.Disks(r.Context())
	if err != nil {
		return err
	}
	return ok(w, d)
}

var diskNameRe = regexp.MustCompile(`^[a-z][a-z0-9]{1,15}$`)

// formatDisk erases an additional disk and mounts it under /mnt/aspectra/<name>.
// The disk's name must be typed again as confirmation.
func (s *Server) formatDisk(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	if !s.Host.Managed {
		return bad("Nur auf einem installierten aspectraOS möglich")
	}
	var in struct{ Confirm, Name string }
	if err := decode(r, &in); err != nil {
		return err
	}
	dev := r.PathValue("disk")
	if !diskNameRe.MatchString(dev) || in.Confirm != dev {
		return bad("Zur Bestätigung den Namen des Laufwerks eintippen")
	}
	disks, err := s.Host.Disks(r.Context())
	if err != nil {
		return err
	}
	var d *system.Disk
	for i := range disks {
		if disks[i].Name == dev {
			d = &disks[i]
		}
	}
	if d == nil {
		return notFound("Laufwerk nicht gefunden")
	}
	if !d.Formattable {
		return bad(d.Reason)
	}
	disk := *d
	job, err := s.Jobs.Start("disk-format", "disk:"+dev, "manual", user(sess), func(j *jobs.Job) error {
		j.Step("Laufwerk "+dev+" formatieren", 10)
		f := &system.Formatter{Run: system.RunHost, Fstab: "/etc/fstab", Log: j.Logf}
		path, err := f.Format(context.Background(), disk, in.Name)
		if err != nil {
			return err
		}
		j.Step("Eingehängt unter "+path, 100)
		return nil
	})
	s.Audit.Record(user(sess), "disk.format", dev, err, in.Name)
	if err != nil {
		return err
	}
	return ok(w, job)
}

func (s *Server) getNetwork(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	return ok(w, map[string]any{"config": s.Host.NetConfig(), "interfaces": system.Interfaces(), "hostname": s.Host.Info().Hostname, "managed": s.Host.Managed})
}

func (s *Server) putNetwork(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	var in struct {
		system.NetConfig
		Confirm bool `json:"confirm"`
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	if !in.Confirm {
		return bad("Netzwerkänderung muss bestätigt werden")
	}
	err := s.Host.ApplyNetConfig(r.Context(), in.NetConfig)
	s.Audit.Record(user(sess), "system.network", in.Mode, err, in.Address)
	if err != nil {
		if err == system.ErrUnavailable {
			return err
		}
		return bad(err.Error())
	}
	return ok(w, map[string]bool{"ok": true})
}

func (s *Server) putHostname(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	var in struct{ Hostname string }
	if err := decode(r, &in); err != nil {
		return err
	}
	err := s.Host.SetHostname(r.Context(), in.Hostname)
	s.Audit.Record(user(sess), "system.hostname", in.Hostname, err, "")
	if err != nil {
		if err == system.ErrUnavailable {
			return err
		}
		return bad(err.Error())
	}
	return ok(w, map[string]bool{"ok": true})
}

func (s *Server) power(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	var in struct{ Action, Confirm string }
	if err := decode(r, &in); err != nil {
		return err
	}
	if in.Confirm != in.Action {
		return bad("Aktion nicht bestätigt")
	}
	if n := len(s.Jobs.Active()); n > 0 {
		return conflict("Es laufen noch Aufträge – bitte warten, bis sie abgeschlossen sind")
	}
	err := s.Host.Power(r.Context(), in.Action)
	s.Audit.Record(user(sess), "system.power", in.Action, err, "")
	if err != nil {
		return err
	}
	return ok(w, map[string]bool{"ok": true})
}

func (s *Server) journal(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	n, _ := strconv.Atoi(r.URL.Query().Get("lines"))
	out, err := s.Host.Journal(r.Context(), r.URL.Query().Get("unit"), n)
	if err != nil {
		return err
	}
	if r.URL.Query().Get("download") == "1" {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="aspectra-`+r.URL.Query().Get("unit")+`.log"`)
		w.Write([]byte(out))
		return nil
	}
	return ok(w, map[string]string{"log": out})
}

func (s *Server) auditLog(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	e, err := s.Audit.List(300)
	if err != nil {
		return err
	}
	return ok(w, e)
}

type notification struct {
	ID    int64  `json:"id"`
	TS    int64  `json:"ts"`
	Level string `json:"level"`
	Title string `json:"title"`
	Body  string `json:"body"`
	Read  bool   `json:"read"`
}

func (s *Server) notifications(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	rows, err := s.Store.DB.Query(`SELECT id,ts,level,title,body,read FROM notifications ORDER BY id DESC LIMIT 100`)
	if err != nil {
		return err
	}
	defer rows.Close()
	out := []notification{}
	for rows.Next() {
		var n notification
		rows.Scan(&n.ID, &n.TS, &n.Level, &n.Title, &n.Body, &n.Read)
		out = append(out, n)
	}
	return ok(w, out)
}

func (s *Server) readNotifications(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	_, err := s.Store.DB.Exec(`UPDATE notifications SET read=1 WHERE ts<=?`, time.Now().Unix())
	if err != nil {
		return err
	}
	return ok(w, map[string]bool{"ok": true})
}

// installFFmpeg installs ffmpeg through apt (camera of Bambu P2S/X1/H2): systems
// installed before 0.4.1 do not have it, and aspectraOS updates do not add packages.
func (s *Server) installFFmpeg(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	if !s.Host.Managed {
		return bad("Nur auf einem installierten aspectraOS möglich")
	}
	job, err := s.Jobs.Start("package-install", "ffmpeg", "manual", user(sess), func(j *jobs.Job) error {
		ctx := context.Background()
		j.Step("Paketquellen aktualisieren", 20)
		if out, err := system.RunHost(ctx, 5*time.Minute, "apt-get", "update", "-q"); err != nil {
			j.Logf("%s", out)
			return err
		}
		j.Step("ffmpeg installieren", 50)
		out, err := system.RunHost(ctx, 15*time.Minute, "apt-get", "install", "-y", "--no-install-recommends", "ffmpeg")
		j.Logf("%s", out)
		return err
	})
	s.Audit.Record(user(sess), "package.install", "ffmpeg", err, "")
	if err != nil {
		return err
	}
	return ok(w, job)
}

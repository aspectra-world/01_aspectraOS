package api

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"aspectra.local/aspectrad/internal/auth"
	"aspectra.local/aspectrad/internal/jobs"
	"aspectra.local/aspectrad/internal/system"
)

func (s *Server) arrays(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	list, _, err := s.RAID.List(r.Context())
	if err != nil {
		list = []system.Array{}
	}
	return ok(w, map[string]any{"arrays": list, "installed": system.RaidInstalled(), "managed": s.Host.Managed})
}

func (s *Server) formatter(j *jobs.Job) *system.Formatter {
	return &system.Formatter{Run: system.RunHost, Fstab: "/etc/fstab", Log: j.Logf}
}

// createArray: confirm = the disk names, as typed by the person.
func (s *Server) createArray(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	if !s.Host.Managed {
		return bad("Nur auf einem installierten aspectraOS möglich")
	}
	var in struct {
		Disks         []string
		Name, Confirm string
		Tolerate      int
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	if in.Confirm == "" || strings.Join(strings.Fields(in.Confirm), " ") != strings.Join(in.Disks, " ") {
		return bad("Zur Bestätigung die Namen der Laufwerke eintippen")
	}
	_, all, err := s.RAID.List(r.Context())
	if err != nil {
		return err
	}
	var disks []system.Disk
	for _, n := range in.Disks {
		i := slices.IndexFunc(all, func(d system.Disk) bool { return d.Name == n })
		if i < 0 {
			return notFound("Laufwerk nicht gefunden")
		}
		if !all[i].Formattable {
			return bad(n + ": " + all[i].Reason)
		}
		disks = append(disks, all[i])
	}
	job, err := s.Jobs.Start("disk-format", "disk:"+in.Name, "manual", user(sess), func(j *jobs.Job) error {
		j.Step("Verbund „"+in.Name+"“ anlegen", 10)
		path, err := s.formatter(j).CreateArray(context.Background(), disks, in.Name, in.Tolerate)
		if err != nil {
			return err
		}
		j.Step("Eingehängt unter "+path, 100)
		return nil
	})
	s.Audit.Record(user(sess), "raid.create", strings.Join(in.Disks, " "), err, in.Name)
	if err != nil {
		return err
	}
	return ok(w, job)
}

func (s *Server) array(r *http.Request) (system.Array, []system.Disk, error) {
	if !s.Host.Managed {
		return system.Array{}, nil, bad("Nur auf einem installierten aspectraOS möglich")
	}
	list, disks, err := s.RAID.List(r.Context())
	if err != nil {
		return system.Array{}, nil, err
	}
	for _, a := range list {
		if a.Dev == r.PathValue("dev") {
			return a, disks, nil
		}
	}
	return system.Array{}, nil, notFound("Verbund nicht gefunden")
}

func (s *Server) replaceArrayDisk(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	var in struct{ Disk, Old, Confirm string }
	if err := decode(r, &in); err != nil {
		return err
	}
	a, disks, err := s.array(r)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(disks, func(d system.Disk) bool { return d.Name == in.Disk })
	if i < 0 {
		return notFound("Laufwerk nicht gefunden")
	}
	if in.Confirm != in.Disk {
		return bad("Zur Bestätigung den Namen des Laufwerks eintippen")
	}
	job, err := s.Jobs.Start("disk-format", "disk:"+in.Disk, "manual", user(sess), func(j *jobs.Job) error {
		j.Step(in.Disk+" in den Verbund „"+a.Name+"“ aufnehmen", 20)
		if err := s.formatter(j).ReplaceDisk(context.Background(), a, disks[i], in.Old); err != nil {
			return err
		}
		j.Step("Aufgenommen, die Daten werden im Hintergrund kopiert", 100)
		return nil
	})
	s.Audit.Record(user(sess), "raid.replace", in.Disk, err, a.Name)
	if err != nil {
		return err
	}
	return ok(w, job)
}

func (s *Server) dissolveArray(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	var in struct{ Confirm string }
	if err := decode(r, &in); err != nil {
		return err
	}
	a, disks, err := s.array(r)
	if err != nil {
		return err
	}
	if in.Confirm != a.Name {
		return bad("Zur Bestätigung den Namen des Verbunds eintippen")
	}
	job, err := s.Jobs.Start("disk-format", "disk:"+a.Name, "manual", user(sess), func(j *jobs.Job) error {
		j.Step("Verbund „"+a.Name+"“ auflösen", 20)
		if err := s.formatter(j).DissolveArray(context.Background(), a, disks); err != nil {
			return err
		}
		j.Step("Aufgelöst, die Laufwerke sind wieder frei", 100)
		return nil
	})
	s.Audit.Record(user(sess), "raid.dissolve", a.Name, err, "")
	if err != nil {
		return err
	}
	return ok(w, job)
}

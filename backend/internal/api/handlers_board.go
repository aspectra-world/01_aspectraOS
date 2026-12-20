package api

// Wall tablet data: calendar and waste collection, shared lists, energy, uptime.

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"aspectra.local/aspectrad/internal/auth"
	"aspectra.local/aspectrad/internal/calendar"
	"aspectra.local/aspectrad/internal/lists"
	"aspectra.local/aspectrad/internal/uptime"
)

// ---------- calendar ----------

func (s *Server) getCalendarSources(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	return ok(w, map[string]any{"sources": s.Calendar.Public()})
}

func (s *Server) putCalendarSources(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	var in []calendar.Source
	if err := decode(r, &in); err != nil {
		return err
	}
	out, err := s.Calendar.Save(in)
	s.Audit.Record(user(sess), "calendar.configure", "", err, strconv.Itoa(len(in))+" Kalender")
	if err != nil {
		return bad(err.Error())
	}
	return ok(w, map[string]any{"sources": out})
}

func (s *Server) calendarEvents(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	days, _ := strconv.Atoi(r.URL.Query().Get("days"))
	if days < 1 || days > 62 {
		days = 14
	}
	kind := r.URL.Query().Get("kind")
	if kind != "" && kind != "calendar" && kind != "waste" {
		return bad("ungültige Art")
	}
	now := time.Now()
	y, m, d := now.Date()
	from := time.Date(y, m, d, 0, 0, 0, 0, now.Location())
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	evs, problems := s.Calendar.Events(ctx, kind, from, from.AddDate(0, 0, days))
	if evs == nil {
		evs = []calendar.Event{}
	}
	return ok(w, map[string]any{"events": evs, "problems": problems, "sources": len(s.Calendar.Sources()), "writable": s.Calendar.Writable(), "names": s.calendarNames()})
}

// ---------- lists ----------

func listErr(err error) error {
	if errors.Is(err, lists.ErrNotFound) {
		return notFound(err.Error())
	}
	if err != nil {
		return bad(err.Error())
	}
	return nil
}

func (s *Server) getLists(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	all := s.Lists.All()
	if sess != nil && sess.Guest != nil {
		// a guest sees only the lists on their wall
		b, _ := s.guestWall(sess.Guest)
		mine := guestLists(b)
		all = slices.DeleteFunc(all, func(l lists.List) bool { return !mine[l.ID] })
	}
	return ok(w, map[string]any{"lists": all})
}

func (s *Server) createList(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	var in struct{ Name, Kind string }
	if err := decode(r, &in); err != nil {
		return err
	}
	l, err := s.Lists.Create(in.Name, in.Kind)
	if err != nil {
		return listErr(err)
	}
	return ok(w, l)
}

func (s *Server) updateList(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	var in struct{ Name, Note *string }
	if err := decode(r, &in); err != nil {
		return err
	}
	l, err := s.Lists.Update(r.PathValue("id"), in.Name, in.Note)
	if err != nil {
		return listErr(err)
	}
	return ok(w, l)
}

func (s *Server) deleteList(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	if err := listErr(s.Lists.Delete(r.PathValue("id"))); err != nil {
		return err
	}
	return ok(w, map[string]bool{"ok": true})
}

func (s *Server) addListItem(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	var in struct{ Text string }
	if err := decode(r, &in); err != nil {
		return err
	}
	by := ""
	if sess != nil && sess.User != nil {
		by = strings.Split(sess.User.DisplayName, " ")[0]
	}
	l, err := s.Lists.AddItem(r.PathValue("id"), in.Text, by)
	if err != nil {
		return listErr(err)
	}
	return ok(w, l)
}

func (s *Server) setListItem(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	var in struct {
		Text *string
		Done *bool
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	l, err := s.Lists.SetItem(r.PathValue("id"), r.PathValue("item"), in.Text, in.Done)
	if err != nil {
		return listErr(err)
	}
	return ok(w, l)
}

func (s *Server) removeListItem(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	l, err := s.Lists.RemoveItem(r.PathValue("id"), r.PathValue("item"))
	if err != nil {
		return listErr(err)
	}
	return ok(w, l)
}

func (s *Server) clearList(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	l, err := s.Lists.ClearDone(r.PathValue("id"))
	if err != nil {
		return listErr(err)
	}
	return ok(w, l)
}

// ---------- energy ----------

func (s *Server) homeEnergy(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	days, _ := strconv.Atoi(r.URL.Query().Get("days"))
	if days == 0 {
		days = 31
	}
	ids := r.URL.Query()["entity"]
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	ser, err := s.Home.Energy(ctx, ids, days, time.Now())
	if err != nil {
		return homeErr(err)
	}
	return ok(w, map[string]any{"series": ser})
}

// ---------- uptime ----------

func (s *Server) getUptimeMonitors(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	return ok(w, map[string]any{"monitors": s.Uptime.Monitors()})
}

func (s *Server) putUptimeMonitors(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	var in []uptime.Monitor
	if err := decode(r, &in); err != nil {
		return err
	}
	out, err := s.Uptime.Save(in)
	s.Audit.Record(user(sess), "uptime.configure", "", err, strconv.Itoa(len(in))+" Dienste")
	if err != nil {
		return bad(err.Error())
	}
	go s.Uptime.Round(context.Background())
	return ok(w, map[string]any{"monitors": out})
}

func (s *Server) uptimeStatus(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	return ok(w, map[string]any{"monitors": s.Uptime.Status()})
}

func (s *Server) calendarNames() map[string]string {
	out := map[string]string{}
	for _, src := range s.Calendar.Sources() {
		out[src.ID] = src.Name
	}
	return out
}

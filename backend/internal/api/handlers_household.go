package api

// Wall tablet household features: doorbell, who is home, chores, meal plan,
// electricity price, departures, adding appointments.

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"aspectra.local/aspectrad/internal/auth"
	"aspectra.local/aspectrad/internal/calendar"
	"aspectra.local/aspectrad/internal/household"
)

func (s *Server) householdChanged(kind string) {
	if s.Hub != nil {
		s.Hub.Publish("household", map[string]string{"kind": kind})
	}
}

func (s *Server) homePeople(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	return ok(w, map[string]any{"people": s.Home.Persons()})
}

func (s *Server) homeEntities(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	ds := strings.Split(r.URL.Query().Get("domains"), ",")
	if len(ds) > 8 {
		return bad("zu viele Bereiche")
	}
	return ok(w, map[string]any{"entities": s.Home.EntitiesOf(ds...)})
}

func (s *Server) getDoorbell(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	return ok(w, s.Doorbell.Config())
}

func (s *Server) putDoorbell(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	var in household.DoorbellConfig
	if err := decode(r, &in); err != nil {
		return err
	}
	c, err := s.Doorbell.Save(in)
	s.Audit.Record(user(sess), "doorbell.configure", in.Entity, err, "")
	if err != nil {
		return bad(err.Error())
	}
	return ok(w, c)
}

// testDoorbell shows the pop-up on every screen without anyone ringing.
func (s *Server) testDoorbell(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	c := s.Doorbell.Config()
	s.Hub.Publish("doorbell", map[string]any{"camera": c.Camera, "name": "Test", "seconds": 20, "at": time.Now().Unix()})
	return ok(w, map[string]bool{"ok": true})
}

func (s *Server) getChores(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	l, scores := s.Chores.List()
	return ok(w, map[string]any{"chores": l, "scores": scores})
}

func (s *Server) putChores(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	var in []household.Chore
	if err := decode(r, &in); err != nil {
		return err
	}
	if err := s.Chores.Save(in); err != nil {
		return bad(err.Error())
	}
	s.householdChanged("chores")
	return s.getChores(w, r, nil)
}

func (s *Server) choreDone(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	var in struct {
		By   string
		Undo bool
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	if in.By == "" && sess != nil && sess.User != nil {
		in.By = strings.Split(sess.User.DisplayName, " ")[0]
	}
	if err := s.Chores.MarkDone(r.PathValue("id"), in.By, in.Undo); err != nil {
		return notFound(err.Error())
	}
	s.householdChanged("chores")
	return s.getChores(w, r, nil)
}

func (s *Server) getMeals(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	from, err := time.ParseInLocation("2006-01-02", r.URL.Query().Get("from"), time.Local)
	if err != nil {
		y, m, d := time.Now().Date()
		from = time.Date(y, m, d, 0, 0, 0, 0, time.Local)
	}
	days, _ := strconv.Atoi(r.URL.Query().Get("days"))
	if days < 1 || days > 31 {
		days = 7
	}
	return ok(w, map[string]any{"days": s.Meals.Days(from, days)})
}

func (s *Server) putMeal(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	var in household.Meal
	if err := decode(r, &in); err != nil {
		return err
	}
	if err := s.Meals.Set(in); err != nil {
		return bad(err.Error())
	}
	s.householdChanged("meals")
	return ok(w, in)
}

func (s *Server) powerPrice(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	s.Price.Refresh(ctx, false)
	return ok(w, s.Price.View())
}

func (s *Server) getPowerConfig(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	return ok(w, s.Price.Public())
}

func (s *Server) putPowerConfig(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	var in household.PriceConfig
	if err := decode(r, &in); err != nil {
		return err
	}
	c, err := s.Price.Save(in)
	s.Audit.Record(user(sess), "power.price.configure", in.Provider, err, "")
	if err != nil {
		return bad(err.Error())
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	s.Price.Refresh(ctx, true)
	return ok(w, map[string]any{"config": c, "view": s.Price.View()})
}

func (s *Server) transitStops(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	st, err := s.Transit.Search(r.Context(), r.URL.Query().Get("q"))
	if err != nil {
		return &HTTPError{http.StatusBadGateway, err.Error()}
	}
	return ok(w, map[string]any{"stops": st})
}

func (s *Server) transitDepartures(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	d, err := s.Transit.Departures(r.Context(), r.URL.Query().Get("stop"))
	if err != nil {
		return &HTTPError{http.StatusBadGateway, err.Error()}
	}
	return ok(w, map[string]any{"departures": d})
}

func (s *Server) addCalendarEvent(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	var in calendar.NewEvent
	if err := decode(r, &in); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	err := s.Calendar.Add(ctx, in)
	s.Audit.Record(user(sess), "calendar.add", in.Source, err, "")
	if err != nil {
		return bad(err.Error())
	}
	return ok(w, map[string]bool{"ok": true})
}

func (s *Server) getTransitConfig(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	return ok(w, map[string]any{"api": s.Transit.API(), "presets": household.Presets})
}

func (s *Server) putTransitConfig(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	var in struct{ API string }
	if err := decode(r, &in); err != nil {
		return err
	}
	err := s.Transit.SetAPI(in.API)
	s.Audit.Record(user(sess), "transit.configure", in.API, err, "")
	if err != nil {
		return bad(err.Error())
	}
	return s.getTransitConfig(w, r, sess)
}

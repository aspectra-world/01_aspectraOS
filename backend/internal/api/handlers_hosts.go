package api

import (
	"errors"
	"net/http"

	"aspectra.local/aspectrad/internal/auth"
	"aspectra.local/aspectrad/internal/docker"
	"aspectra.local/aspectrad/internal/remotes"
)

func (s *Server) dockerHosts(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	return ok(w, s.Remotes.List(r.Context()))
}

func (s *Server) addDockerHost(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	var in struct{ Name, URL, Key string }
	if err := decode(r, &in); err != nil {
		return err
	}
	st, err := s.Remotes.Add(r.Context(), in.Name, in.URL, in.Key)
	s.Audit.Record(user(sess), "dockerhost.add", in.Name, err, st.URL)
	if err != nil {
		return bad(err.Error())
	}
	return ok(w, st)
}

func (s *Server) removeDockerHost(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	var in struct{ Confirm string }
	if err := decode(r, &in); err != nil {
		return err
	}
	h, found := s.Remotes.Get(r.PathValue("id"))
	if !found {
		return bad("unbekannter Docker-Host")
	}
	if in.Confirm != h.Name {
		return bad("Bitte zur Bestätigung den Namen des Hosts eingeben")
	}
	_, err := s.Remotes.Remove(h.ID)
	s.Audit.Record(user(sess), "dockerhost.remove", h.Name, err, h.URL)
	if err != nil {
		return err
	}
	return ok(w, map[string]bool{"ok": true})
}

func (s *Server) updateHostContainer(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	host, id := r.PathValue("host"), r.PathValue("id")
	if !docker.ValidID(id) {
		return bad("ungültige Container-ID")
	}
	job, err := s.Updates.UpdateHostContainer(host, id, user(sess))
	s.Audit.Record(user(sess), "dockerhost.container.update", host+"/"+id, err, "")
	if err != nil {
		return err
	}
	return ok(w, job)
}

// serverStats: resources of a connected Docker host through its aspectra-agent
// (home screen). "local" is this server.
func (s *Server) serverStats(w http.ResponseWriter, r *http.Request, _ *auth.Session) error {
	id := r.PathValue("id")
	if id == "local" {
		return ok(w, map[string]any{"stats": s.Sampler.Last(), "network": true, "host": s.Host.Info().Hostname})
	}
	st, err := s.Remotes.Stats(r.Context(), id)
	if err != nil {
		if errors.Is(err, remotes.ErrAgentTooOld) {
			return &HTTPError{http.StatusNotImplemented, err.Error()}
		}
		if _, known := s.Remotes.Get(id); !known {
			return notFound("unbekannter Docker-Host")
		}
		return &HTTPError{http.StatusBadGateway, "nicht erreichbar"}
	}
	return ok(w, map[string]any{"stats": st.Stats, "network": st.Network, "cores": st.Cores, "host": st.Host})
}

// updateHostAgent: the agent pulls its newest image and replaces itself through a helper container.
func (s *Server) updateHostAgent(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	h, found := s.Remotes.Get(r.PathValue("host"))
	if !found {
		return bad("unbekannter Docker-Host")
	}
	res, err := s.Remotes.UpdateAgent(r.Context(), h.ID)
	if err == nil && res.Error != "" {
		err = errors.New(res.Error)
	}
	s.Audit.Record(user(sess), "dockerhost.agent.update", h.Name, err, res.Image)
	if err != nil {
		return &HTTPError{http.StatusBadGateway, err.Error()}
	}
	return ok(w, res)
}

// updateHostSystem: apt upgrade of a Docker host through its aspectra-agent.
func (s *Server) updateHostSystem(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	job, err := s.Updates.UpdateHostSystem(r.PathValue("host"), user(sess))
	s.Audit.Record(user(sess), "dockerhost.system.update", r.PathValue("host"), err, "")
	if err != nil {
		return err
	}
	return ok(w, job)
}

// rebootHost restarts a Docker host (after a kernel update).
func (s *Server) rebootHost(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	h, found := s.Remotes.Get(r.PathValue("host"))
	if !found {
		return bad("unbekannter Docker-Host")
	}
	err := s.Remotes.RebootHost(r.Context(), h.ID)
	s.Audit.Record(user(sess), "dockerhost.reboot", h.Name, err, "")
	if err != nil {
		return &HTTPError{http.StatusBadGateway, err.Error()}
	}
	return ok(w, map[string]bool{"ok": true})
}

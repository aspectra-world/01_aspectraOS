package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"aspectra.local/aspectrad/internal/auth"
	"aspectra.local/aspectrad/internal/docker"
)

// A container pinned to an administrator's home screen. Containers are pinned
// by name (stable across re-creation), on this server (Host "") or on a
// remote Docker host.
type pin struct {
	Host string `json:"host"`
	Name string `json:"name"`
}

var containerNameRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,127}$`)

const maxPins = 48

func pinsKey(sess *auth.Session) string { return fmt.Sprintf("desktop.pins.%d", sess.User.ID) }

func (s *Server) loadPins(sess *auth.Session) []pin {
	ps := []pin{}
	json.Unmarshal([]byte(s.Store.Setting(pinsKey(sess), "[]")), &ps)
	return ps
}

func (s *Server) getPins(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	return ok(w, s.loadPins(sess))
}

func (s *Server) putPins(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	var in []pin
	if err := decode(r, &in); err != nil {
		return err
	}
	if len(in) > maxPins {
		return bad(fmt.Sprintf("Höchstens %d Container auf dem Homescreen", maxPins))
	}
	seen := map[pin]bool{}
	out := []pin{}
	for _, p := range in {
		if !containerNameRe.MatchString(p.Name) {
			return bad("ungültiger Containername")
		}
		if p.Host != "" {
			if _, found := s.Remotes.Get(p.Host); !found {
				return bad("unbekannter Docker-Host")
			}
		}
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	b, _ := json.Marshal(out)
	if err := s.Store.SetSetting(pinsKey(sess), string(b)); err != nil {
		return err
	}
	return ok(w, out)
}

type pinView struct {
	pin
	HostName string        `json:"hostName"`
	HostAddr string        `json:"hostAddr"` // hostname for opening published ports; "" = this server
	Found    bool          `json:"found"`
	ID       string        `json:"id,omitempty"`
	Image    string        `json:"image,omitempty"`
	State    string        `json:"state,omitempty"`
	Status   string        `json:"status,omitempty"`
	Health   string        `json:"health,omitempty"`
	Ports    []docker.Port `json:"ports"`
	CPU      float64       `json:"cpu"`
	Mem      uint64        `json:"mem"`
	MemLimit uint64        `json:"memLimit"`
	Error    string        `json:"error,omitempty"`
}

// desktopContainers returns live state and resource usage of all pinned
// containers: one container list per host and one stats call per running
// container, all in parallel and bounded by a short timeout.
func (s *Server) desktopContainers(w http.ResponseWriter, r *http.Request, sess *auth.Session) error {
	pins := s.loadPins(sess)
	out := make([]pinView, len(pins))
	ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
	defer cancel()

	byHost := map[string][]int{}
	for i, p := range pins {
		out[i] = pinView{pin: p, Ports: []docker.Port{}, HostName: "Dieser Server"}
		byHost[p.Host] = append(byHost[p.Host], i)
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	for host, idx := range byHost {
		wg.Add(1)
		go func() {
			defer wg.Done()
			dc := s.Docker
			name, addr := "Dieser Server", ""
			if host != "" {
				h, found := s.Remotes.Get(host)
				if !found {
					for _, i := range idx {
						out[i].Error = "Docker-Host wurde entfernt"
					}
					return
				}
				name = h.Name
				if u, err := url.Parse(h.URL); err == nil {
					addr = u.Hostname()
				}
				dc = docker.NewRemote(h.URL, h.Token, h.Fingerprint)
			}
			cs, err := dc.Containers(ctx)
			byName := map[string]docker.ContainerSummary{}
			for _, c := range cs {
				if len(c.Names) > 0 {
					byName[strings.TrimPrefix(c.Names[0], "/")] = c
				}
			}
			for _, i := range idx {
				mu.Lock()
				out[i].HostName, out[i].HostAddr = name, addr
				mu.Unlock()
				if err != nil {
					out[i].Error = "Host nicht erreichbar"
					continue
				}
				c, found := byName[pins[i].Name]
				if !found {
					out[i].Error = "Container nicht gefunden"
					continue
				}
				v := toView(c)
				out[i].Found, out[i].ID, out[i].Image, out[i].State, out[i].Status, out[i].Health, out[i].Ports = true, c.ID, v.Image, v.State, v.Status, v.Health, v.Ports
				if c.State != "running" {
					continue
				}
				wg.Add(1)
				go func() {
					defer wg.Done()
					if st, err := dc.Stats(ctx, c.ID); err == nil {
						out[i].CPU, out[i].Mem, out[i].MemLimit = st.CPUPercent, st.MemUsage, st.MemLimit
					}
				}()
			}
		}()
	}
	wg.Wait()
	return ok(w, out)
}

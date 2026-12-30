package updates

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"aspectra.local/aspectrad/internal/jobs"
)

const hostExit = "@@exit "

// how long a host may stay silent (Docker restarts with its own update) and how
// often we knock; variables for the tests
var hostSilence, hostRetry = 10 * time.Minute, 4 * time.Second

// UpdateHostSystem installs the open package updates (apt) of a Docker host
// through its aspectra-agent. The host does the work in a service of its own;
// this job only watches, so a restart of Docker or of the agent in between
// does no harm.
func (s *Service) UpdateHostSystem(hostID, user string) (jobs.Info, error) {
	h, ok := s.Remotes.Get(hostID)
	if !ok {
		return jobs.Info{}, errors.New("unbekannter Docker-Host")
	}
	return s.Jobs.Start("host-system-update", h.Name, "manual", user, func(j *jobs.Job) error {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Hour)
		defer cancel()
		j.Step("Systemupdate auf "+h.Name+" starten", 2)
		if err := s.Remotes.StartSystemUpgrade(ctx, hostID); err != nil {
			return err
		}
		w := hostWatch{job: j}
		last := time.Now()
		for !w.done {
			err := s.Remotes.FollowSystemUpgrade(ctx, hostID, w.lines, func(l string) { last = time.Now(); w.line(l) })
			if w.done {
				break
			}
			if ctx.Err() != nil || time.Since(last) > hostSilence {
				if err == nil {
					err = errors.New("keine Antwort")
				}
				return fmt.Errorf("Verbindung zum Host verloren – das Update läuft dort weiter, Protokoll: /var/log/aspectra-host-upgrade.log (%w)", err)
			}
			w.lost()
			time.Sleep(hostRetry)
		}
		s.markHostSystem(ctx, hostID)
		if w.code != 0 {
			if w.reason != "" {
				return errors.New(w.reason)
			}
			return fmt.Errorf("apt-get endete mit Code %d – Einzelheiten im Protokoll", w.code)
		}
		return nil
	})
}

// hostWatch turns the host's log into the job's steps and log.
type hostWatch struct {
	job        jobLog
	lines      int
	installing bool
	away       bool
	done       bool
	code       int
	reason     string
}

type jobLog interface {
	Step(name string, pct int)
	Progress(pct int)
	Logf(format string, a ...any)
}

func (w *hostWatch) line(l string) {
	w.lines++
	if w.away {
		w.away = false
		w.job.Logf("Wieder verbunden")
	}
	switch {
	case l == "@@step update":
		w.job.Step("Paketquellen aktualisieren", 5)
		return
	case l == "@@step upgrade":
		w.job.Step("Pakete herunterladen", 15)
		return
	case strings.HasPrefix(l, hostExit):
		w.done = true
		w.code, _ = strconv.Atoi(strings.TrimSpace(l[len(hostExit):]))
		return
	}
	if kind, pct, ok := aptStatus(l); ok {
		if kind == "dlstatus" && !w.installing {
			w.job.Progress(15 + int(30*pct/100))
		}
		if kind == "pmstatus" {
			if !w.installing {
				w.installing = true
				w.job.Step("Pakete installieren", 45)
			}
			w.job.Progress(45 + int(50*pct/100))
			// apt keeps dpkg's own lines to itself in this mode
			if i := strings.LastIndex(l, ":Installed "); i > 0 {
				w.job.Logf("%s", l[i+1:])
			}
		}
		return
	}
	if strings.HasPrefix(l, "E: ") && w.reason == "" {
		w.reason = strings.TrimPrefix(l, "E: ")
	}
	if strings.TrimSpace(l) != "" && !strings.HasPrefix(l, "pmerror:") && !strings.HasPrefix(l, "pmconffile:") {
		w.job.Logf("%s", l)
	}
}

func (w *hostWatch) lost() {
	if !w.away {
		w.away = true
		w.job.Logf("Verbindung zum Host unterbrochen (Docker oder der Agent startet dort neu) – das Update läuft weiter, verbinde neu …")
	}
}

// markHostSystem reads what is still open on the host into the cached list.
func (s *Service) markHostSystem(ctx context.Context, hostID string) {
	s.checkMu.Lock()
	defer s.checkMu.Unlock()
	var r Result
	if json.Unmarshal([]byte(s.Store.Setting("updates.cache", "{}")), &r) != nil {
		return
	}
	for i := range r.Hosts {
		h := &r.Hosts[i]
		if h.ID != hostID {
			continue
		}
		before := h.SystemUpdates() > 0
		s.Remotes.ReadSystem(ctx, h)
		if after := h.SystemUpdates() > 0; before != after {
			if after {
				r.Count++
			} else {
				r.Count--
			}
		}
	}
	b, _ := json.Marshal(r)
	s.Store.SetSetting("updates.cache", string(b))
	s.Hub.Publish("updates", s.Cached())
}

// Package watch turns what happens on the server into events: containers
// that crash or become unhealthy, a disk that fills up, Docker hosts that go
// offline and come back.
package watch

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"aspectra.local/aspectrad/internal/docker"
	"aspectra.local/aspectrad/internal/events"
	"aspectra.local/aspectrad/internal/remotes"
	"aspectra.local/aspectrad/internal/system"
)

// Containers publishes crashes (non-zero exit without a stop/kill just before) and unhealthy states.
func Containers(ctx context.Context, dc *docker.Client, bus *events.Bus) {
	var mu sync.Mutex
	stopped := map[string]time.Time{} // container → when someone stopped it
	for ctx.Err() == nil {
		dc.Events(ctx, func(e docker.ContainerEvent) {
			name := e.Actor.Attributes["name"]
			id := e.Actor.ID
			mu.Lock()
			defer mu.Unlock()
			switch {
			case e.Action == "kill" || e.Action == "stop":
				stopped[id] = time.Now()
			case e.Action == "die":
				code := e.Actor.Attributes["exitCode"]
				if t, ok := stopped[id]; ok && time.Since(t) < time.Minute {
					delete(stopped, id)
					return // stopped on purpose (UI, update, compose down)
				}
				if code == "0" {
					return
				}
				bus.Publish(events.Event{Kind: events.ContainerDied, Level: "error", Key: name,
					Title: "Container abgestürzt: " + name, Body: fmt.Sprintf("%s hat sich mit Code %s beendet.", name, code),
					Data: map[string]string{"container": name, "exitCode": code}})
			case strings.HasPrefix(e.Action, "health_status") && strings.Contains(e.Action, "unhealthy"):
				bus.Publish(events.Event{Kind: events.ContainerUnhealthy, Level: "warning", Key: name,
					Title: "Container ungesund: " + name, Body: name + " meldet seinen Healthcheck als fehlgeschlagen.", Data: map[string]string{"container": name}})
			}
			for k, t := range stopped {
				if time.Since(t) > time.Hour {
					delete(stopped, k)
				}
			}
		})
		select { // stream ended (Docker restarted): follow again
		case <-ctx.Done():
		case <-time.After(5 * time.Second):
		}
	}
}

// Disk is called with every sample: over 90 % it reports once, below 85 % it re-arms.
type Disk struct {
	Bus  *events.Bus
	full bool
}

func (d *Disk) Sample(st system.Stats) {
	if st.DiskTotal == 0 {
		return
	}
	p := float64(st.DiskUsed) / float64(st.DiskTotal) * 100
	switch {
	case !d.full && p >= 90:
		d.full = true
		d.Bus.Publish(events.Event{Kind: events.DiskFull, Level: "error", Key: "disk", Title: "Speicher fast voll",
			Body: fmt.Sprintf("Der Datenspeicher ist zu %.0f %% belegt.", p), Data: map[string]string{"percent": fmt.Sprintf("%.0f", p)}})
	case d.full && p < 85:
		d.full = false
	}
}

// Hosts checks the Docker hosts every two minutes and reports changes.
func Hosts(ctx context.Context, reg *remotes.Registry, bus *events.Bus) {
	online := map[string]bool{}
	t := time.NewTicker(2 * time.Minute)
	defer t.Stop()
	for {
		for _, h := range reg.List(ctx) {
			was, seen := online[h.ID]
			online[h.ID] = h.Online
			if !seen || was == h.Online {
				continue
			}
			if h.Online {
				bus.Publish(events.Event{Kind: events.HostOnline, Level: "success", Key: h.Name, Title: "Docker-Host wieder erreichbar: " + h.Name, Body: h.Name + " ist wieder verbunden."})
			} else {
				bus.Publish(events.Event{Kind: events.HostOffline, Level: "error", Key: h.Name, Title: "Docker-Host nicht erreichbar: " + h.Name, Body: h.Name + " antwortet nicht mehr (" + h.Error + ")."})
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

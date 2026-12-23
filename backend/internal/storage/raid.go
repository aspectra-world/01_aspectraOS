package storage

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"aspectra.local/aspectrad/internal/events"
	"aspectra.local/aspectrad/internal/system"
)

// RAID watches the arrays: a dead disk must not go unnoticed until the second dies.
type RAID struct {
	Run   Runner
	Disks func(ctx context.Context) ([]system.Disk, error)
	Bus   *events.Bus
	Log   *slog.Logger
	Sys   string

	mu   sync.Mutex
	last map[string]string
}

func (r *RAID) List(ctx context.Context) ([]system.Array, []system.Disk, error) {
	disks, err := r.Disks(ctx)
	if err != nil {
		return nil, nil, err
	}
	return system.Arrays(r.Sys, disks), disks, nil
}

func (r *RAID) Check(ctx context.Context) {
	list, _, err := r.List(ctx)
	if err != nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	now := map[string]string{}
	for _, a := range list {
		was, seen := r.last[a.Dev]
		state := a.State
		if state == "syncing" && a.Missing > 0 && seen && was != "ok" {
			state = was // still without protection until the new disk is filled
		}
		now[a.Dev] = state
		pub := func(level, title, body string) {
			r.Bus.Publish(events.Event{Kind: events.DiskHealth, Level: level, Title: title, Body: body, Key: "raid:" + a.Dev})
		}
		switch {
		case state == "failed" && was != "failed":
			pub("error", "Speicherverbund „"+a.Name+"“ ausgefallen", "Zu viele Laufwerke fehlen. Den Server ausschalten und Kabel und Laufwerke prüfen.")
		case state == "degraded" && was != "degraded":
			pub("error", "Im Speicherverbund „"+a.Name+"“ fehlt ein Laufwerk", "Deine Daten sind noch da. Bitte bald ein neues Laufwerk einsetzen, unter Einstellungen → Speicher.")
		case state == "ok" && (was == "degraded" || was == "failed"):
			pub("success", "Speicherverbund „"+a.Name+"“ ist wieder vollständig", "Alle Laufwerke arbeiten.")
		}
		if a.State == "ok" { // a replaced disk is done and may be pulled out
			for _, m := range a.Members {
				if m.State == "faulty" {
					r.Run(ctx, time.Minute, "mdadm", "--manage", "/dev/"+a.Dev, "--remove", "/dev/"+m.Part)
					r.Run(ctx, time.Minute, "mdadm", "--zero-superblock", "/dev/"+m.Part)
				}
			}
		}
	}
	r.last = now
}

func (r *RAID) Start(ctx context.Context) {
	go func() {
		t := time.NewTicker(time.Minute)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				r.Check(ctx)
			}
		}
	}()
}

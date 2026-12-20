package updates

import (
	"strings"
	"testing"
	"time"

	"aspectra.local/aspectrad/internal/remotes"
)

func TestInWindow(t *testing.T) {
	at := func(h, m int) time.Time { return time.Date(2026, 1, 1, h, m, 0, 0, time.Local) }
	if !inWindow(at(3, 30), "03:00", "05:00") || inWindow(at(5, 0), "03:00", "05:00") {
		t.Error("simple window")
	}
	if !inWindow(at(23, 30), "23:00", "02:00") || !inWindow(at(1, 0), "23:00", "02:00") || inWindow(at(12, 0), "23:00", "02:00") {
		t.Error("window over midnight")
	}
}

func TestDefaultsConservative(t *testing.T) {
	d := DefaultSettings()
	if d.AutoApps != "off" || d.AutoDocker || d.AutoSystem {
		t.Errorf("defaults not conservative: %+v", d)
	}
	if upstreamVersion("5:28.1.1-1~debian.13~trixie") != "28.1.1" {
		t.Error("upstreamVersion")
	}
}

func TestAptStatus(t *testing.T) {
	for line, want := range map[string]float64{
		"dlstatus:3:42.5:Lade Paket":           42.5,
		"pmstatus:docker-ce:90:Installing x:y": 90,
	} {
		_, p, ok := aptStatus(line)
		if !ok || p != want {
			t.Errorf("%q → %v %v", line, p, ok)
		}
	}
	for _, line := range []string{"Setting up foo (1.0)", "pmstatus:x", "dlstatus:1:abc:x"} {
		if _, _, ok := aptStatus(line); ok {
			t.Errorf("accepted %q", line)
		}
	}
}

func TestPickContainers(t *testing.T) {
	r := Result{
		Local: []remotes.ContainerUpdate{{ID: "a1", Name: "web", Update: true}, {ID: "a2", Name: "db"}, {ID: "a3", Name: "cache", Update: true}},
		Hosts: []remotes.HostUpdates{
			{ID: "nas", CanUpdate: true, Containers: []remotes.ContainerUpdate{{ID: "b1", Name: "jellyfin", Update: true}, {ID: "b2", Name: "broken", Error: "Registry"}}},
			{ID: "old", CanUpdate: false, Containers: []remotes.ContainerUpdate{{ID: "c1", Name: "x", Update: true}}},
		},
	}
	names := func(cs []candidate) string {
		var s []string
		for _, c := range cs {
			s = append(s, c.host+"/"+c.name)
		}
		return strings.Join(s, ",")
	}
	if got := names(pick(r, true, nil)); got != "/web,/cache,nas/jellyfin" {
		t.Errorf("all: %s", got)
	}
	// db has no update, x is on a host whose agent cannot update
	if got := names(pick(r, false, []string{"local/web", "local/db", "nas/jellyfin", "old/x"})); got != "/web,nas/jellyfin" {
		t.Errorf("selected: %s", got)
	}
	if got := pick(r, false, nil); len(got) != 0 {
		t.Errorf("none selected: %v", got)
	}
}

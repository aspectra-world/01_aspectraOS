package updates

import (
	"testing"
	"time"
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

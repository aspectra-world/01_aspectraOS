package updates

import (
	"fmt"
	"strings"
	"testing"
)

type fakeJob struct{ out []string }

func (f *fakeJob) Step(n string, p int) { f.out = append(f.out, fmt.Sprintf("S%d %s", p, n)) }
func (f *fakeJob) Progress(p int)       { f.out = append(f.out, fmt.Sprintf("P%d", p)) }
func (f *fakeJob) Logf(format string, a ...any) {
	f.out = append(f.out, "L "+fmt.Sprintf(format, a...))
}

func TestHostWatch(t *testing.T) {
	f := &fakeJob{}
	w := hostWatch{job: f}
	for _, l := range []string{"@@step update", "Hit:1 http://deb.debian.org", "@@step upgrade", "dlstatus:1:50.0:Retrieving", "pmstatus:libc6:20.0:Unpacking"} {
		w.line(l)
	}
	w.lost()
	w.lost()
	for _, l := range []string{"Setting up libc6", "E: Sub-process /usr/bin/dpkg returned an error code (1)", "@@exit 100"} {
		w.line(l)
	}
	got := strings.Join(f.out, "|")
	want := "S5 Paketquellen aktualisieren|L Hit:1 http://deb.debian.org|S15 Pakete herunterladen|P30|S45 Pakete installieren|P55|" +
		"L Verbindung zum Host unterbrochen (Docker oder der Agent startet dort neu) – das Update läuft weiter, verbinde neu …|L Wieder verbunden|L Setting up libc6|" +
		"L E: Sub-process /usr/bin/dpkg returned an error code (1)"
	if got != want {
		t.Errorf("\n%s\n%s", got, want)
	}
	if !w.done || w.code != 100 || w.lines != 8 || !strings.HasPrefix(w.reason, "Sub-process") {
		t.Errorf("%+v", w)
	}
}

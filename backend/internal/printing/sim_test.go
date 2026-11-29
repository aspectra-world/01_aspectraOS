package printing

import (
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jlaffaye/ftp"
)

// TestAgainstSimulator runs the real MQTT, FTPS and camera code against
// tools/printersim (PRINTER_SIM=<host>, see tests/printing/run.sh).
func TestAgainstSimulator(t *testing.T) {
	host := os.Getenv("PRINTER_SIM")
	if host == "" {
		t.Skip("PRINTER_SIM not set")
	}
	const code, serial = "12345678", "03919A3B0000001"
	s, err := New(Options{DataDir: t.TempDir(), Log: slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	id, err := s.Printers.Save(PrinterInput{Name: "Sim", Host: host, Serial: serial, AccessCode: code}, 0)
	if err != nil {
		t.Fatal(err)
	}
	waitFor := func(what string, d time.Duration, ok func() bool) {
		t.Helper()
		end := time.Now().Add(d)
		for time.Now().Before(end) {
			if ok() {
				return
			}
			time.Sleep(200 * time.Millisecond)
		}
		t.Fatalf("timeout: %s (snapshot %+v)", what, s.Printers.Snapshot(id))
	}
	snap := func() *Snapshot { return s.Printers.Snapshot(id) }
	state := func() string {
		if sn := snap(); sn != nil && sn.Status != nil {
			return sn.Status.State
		}
		return ""
	}

	waitFor("MQTT online with full report", 20*time.Second, func() bool { sn := snap(); return sn != nil && sn.Connection == "online" && len(sn.Trays) == 5 })
	waitFor("firmware via get_version", 5*time.Second, func() bool { return snap().Firmware == "01.04.00.00" })
	tr := snap().Trays
	if tr[0].Material != "PLA" || tr[0].Color != "#e53935" || tr[0].TagUID == nil || tr[1].TagUID != nil {
		t.Fatalf("trays %+v", tr)
	}

	// wrong access code → refused
	bad, _ := s.Printers.Save(PrinterInput{Name: "Wrong", Host: host, Serial: "03919A3B0000002", AccessCode: "00000000"}, 0)
	waitFor("wrong code refused", 20*time.Second, func() bool { sn := s.Printers.Snapshot(bad); return sn != nil && sn.Connection == "error" })
	s.Printers.Remove(bad)

	// light command round trip
	s.Printers.Conn(id).Send(lightCommand(true))
	waitFor("light on", 5*time.Second, func() bool { st := snap().Status; return st != nil && st.Light != nil && *st.Light })

	// FTPS without session reuse must fail, like on the printer
	c, err := ftp.Dial(host+":990", ftp.DialWithTLS(&tls.Config{InsecureSkipVerify: true}), ftp.DialWithDisabledEPSV(true), ftp.DialWithTimeout(10*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	c.Login("bblp", code)
	if _, err := c.List("/"); err == nil {
		t.Fatal("simulator accepted a data connection without TLS session reuse")
	}
	c.Quit()

	// camera
	if jpeg := s.cameras.Snapshot(id, 10*time.Second); len(jpeg) < 1000 || jpeg[0] != 0xff || jpeg[1] != 0xd8 {
		t.Fatalf("camera picture: %d bytes", len(jpeg))
	}

	// start a print: FTPS upload with session reuse, MQTT project_file, AMS mapping
	price := int64(2500)
	slot := "0-0"
	s.spools.save(SpoolInput{Material: "PLA", Color: "#e53935", ColorName: "Rot", WeightG: 1000, RemainingG: 800, PriceCents: &price, AMSSlot: &slot}, 0)
	file := make3mf(t, 1, `<filament id="1" type="PLA" color="#E53935" used_g="12.5" used_m="4"/>`)
	mapping, err := s.startPrint(id, file, 1, "Sim Benchy.3mf")
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if fmt.Sprint(mapping) != "[0]" {
		t.Fatalf("mapping %v", mapping)
	}
	waitFor("print running", 15*time.Second, func() bool { return state() == "RUNNING" })
	s.Printers.Conn(id).Send(printCommand("pause", ""))
	waitFor("paused", 5*time.Second, func() bool { return state() == "PAUSE" })
	s.Printers.Conn(id).Send(printCommand("resume", ""))
	waitFor("resumed", 5*time.Second, func() bool { return state() == "RUNNING" })
	waitFor("print finished", 60*time.Second, func() bool { return state() == "FINISH" })
	s.Idle()

	_, list := s.listArchive(ArchiveFilter{}, 10, 0)
	if len(list) != 1 {
		t.Fatalf("archive %d", len(list))
	}
	p := list[0]
	if p.Job != "Sim Benchy" || p.Result == nil || *p.Result != "finished" || p.FileState != "stored" || !p.HasThumbnail {
		t.Fatalf("archived print %+v (file fetched back over FTPS?)", p)
	}
	if len(p.Filaments) != 1 || p.Filaments[0].CostCents == nil || *p.Filaments[0].CostCents != 31 {
		t.Fatalf("filament cost %+v", p.Filaments)
	}
	if p.Photos != 1 {
		t.Fatalf("camera photo at the end: %d", p.Photos)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	vids, err := s.ftp.Timelapses(ctx, *s.Printers.Access(id))
	if err != nil || len(vids) != 1 || !strings.HasSuffix(vids[0].Name, ".mp4") {
		t.Fatalf("timelapses %+v %v", vids, err)
	}
	var buf strings.Builder
	if err := s.ftp.Stream(ctx, *s.Printers.Access(id), vids[0].Name, &buf); err != nil || !strings.Contains(buf.String(), "Sim Benchy") {
		t.Fatalf("timelapse stream %v %q", err, buf.String())
	}
	_ = io.Discard
}

// TestP2SAgainstSimulator: printersim in P2S mode plus an RTSPS camera on 322
// (tests/printing/run-p2s.sh). Checks AMS HT, chamber temperature, the camera
// through ffmpeg, the strict P2S project_file check, and the hint when the
// printer rejects a command.
func TestP2SAgainstSimulator(t *testing.T) {
	host := os.Getenv("PRINTER_SIM_P2S")
	if host == "" {
		t.Skip("PRINTER_SIM_P2S not set")
	}
	const code, serial = "12345678", "22E0AB000000001"
	s, err := New(Options{DataDir: t.TempDir(), Log: slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	id, _ := s.Printers.Save(PrinterInput{Name: "P2S", Host: host, Serial: serial, AccessCode: code}, 0)
	waitFor := func(what string, d time.Duration, ok func() bool) {
		t.Helper()
		end := time.Now().Add(d)
		for time.Now().Before(end) {
			if ok() {
				return
			}
			time.Sleep(200 * time.Millisecond)
		}
		t.Fatalf("timeout: %s (%+v)", what, s.Printers.Snapshot(id))
	}
	snap := func() *Snapshot { return s.Printers.Snapshot(id) }
	waitFor("online", 20*time.Second, func() bool { sn := snap(); return sn != nil && sn.Connection == "online" && len(sn.Trays) == 6 })
	st := snap().Status
	if st.Chamber == nil || *st.Chamber != 29 || st.Camera != "rtsp" {
		t.Fatalf("P2S status: chamber %v camera %q", st.Chamber, st.Camera)
	}
	tr := snap().Trays
	if tr[4].Slot != "128-0" || tr[4].Material != "PETG" || tr[5].Slot != "ext" {
		t.Fatalf("AMS HT / external: %+v", tr)
	}

	// camera: RTSPS (H.264) → ffmpeg → JPEG
	jpeg := s.cameras.Snapshot(id, 30*time.Second)
	if len(jpeg) < 2000 || jpeg[0] != 0xff || jpeg[1] != 0xd8 {
		t.Fatalf("RTSP camera picture: %d bytes", len(jpeg))
	}

	// an A1-style command is refused like on a real P2S, with the hint for the user
	s.Printers.Conn(id).Send(projectCommand("/cache/x.3mf", 1, "x", []int{0}, defaultPrintOptions))
	waitFor("rejection reported", 10*time.Second, func() bool { st := snap().Status; return st != nil && len(st.Errors) > 0 })
	if d := describeError(snap().Status.Errors[0]); d.Text == nil {
		t.Fatalf("no readable text for %s", snap().Status.Errors[0])
	}
	if d := describeError("0500_0500_0001_0007"); d.Text == nil || !strings.Contains(*d.Text, "Entwicklermodus") {
		t.Fatal("hint for rejected command")
	}

	// the real start: 4-filament project, plate uses filament 2 → accepted, prints, archived
	file, _ := make3mfWithGcode(t)
	mapping, err := s.startPrint(id, file, 1, "P2S Halter")
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if fmt.Sprint(mapping) != "[-1 1 -1 -1]" {
		t.Fatalf("mapping %v", mapping)
	}
	waitFor("P2S accepted the print", 15*time.Second, func() bool { st := snap().Status; return st != nil && st.State == "RUNNING" })
	waitFor("finished", 60*time.Second, func() bool { st := snap().Status; return st != nil && st.State == "FINISH" })
	s.Idle()
	_, list := s.listArchive(ArchiveFilter{}, 10, 0)
	if len(list) != 1 || list[0].FileState != "stored" || list[0].Photos != 1 {
		t.Fatalf("archive %+v", list)
	}
}

// TestCloudHybridAgainstSimulator: the printer as aspectra.home binds it — status
// over the Bambu account (the simulator plays Bambu's broker), the address for
// camera and files from the printer's own announcement in the home network.
func TestCloudHybridAgainstSimulator(t *testing.T) {
	host := os.Getenv("PRINTER_SIM_P2S")
	if host == "" {
		t.Skip("PRINTER_SIM_P2S not set")
	}
	cloudBroker, cloudTLS = "tls://"+host+":8883", &tls.Config{InsecureSkipVerify: true} //nolint:gosec
	const code, serial = "12345678", "22E0AB000000001"
	s, err := New(Options{DataDir: t.TempDir(), Log: slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	setSetting(s.db, "cloud", CloudAccount{Token: "sim-token", UID: "4711", Account: "sim@example.invalid", ExpiresAt: time.Now().Add(time.Hour).UnixMilli()})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s.Start(ctx) // also listens for announcements on 2021
	id, _ := s.Printers.Save(PrinterInput{Name: "P2S", Serial: serial, AccessCode: code, Source: "cloud"}, 0)
	waitFor := func(what string, d time.Duration, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(d); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
			if ok() {
				return
			}
		}
		t.Fatalf("timeout: %s (%+v / %+v)", what, s.Printers.Get(id), s.Printers.Snapshot(id))
	}
	snap := func() *Snapshot { return s.Printers.Snapshot(id) }
	waitFor("online over the account", 20*time.Second, func() bool { sn := snap(); return sn != nil && sn.Connection == "online" && len(sn.Trays) == 6 })
	if st := snap().Status; st.Chamber == nil || st.Camera != "rtsp" {
		t.Fatalf("status over the account %+v", st)
	}
	waitFor("address from the announcement", 15*time.Second, func() bool { return s.Printers.Access(id) != nil })

	// camera and files in the home network
	if jpeg := s.cameras.Snapshot(id, 30*time.Second); len(jpeg) < 2000 || jpeg[0] != 0xff {
		t.Fatalf("camera over LAN: %d bytes", len(jpeg))
	}
	file, _ := make3mfWithGcode(t)
	if _, err := s.startPrint(id, file, 1, "Halter"); err == nil || err.(*StartError).Problem != "cloud-readonly" {
		t.Fatalf("start over the account must be refused: %v", err)
	}
	if err := s.sendToPrinter(id, file, "Halter.3mf"); err != nil {
		t.Fatalf("copy to the printer: %v", err)
	}
	c, cancel2 := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel2()
	if got, err := s.ftp.Fetch(c, *s.Printers.Access(id), "Halter", "/Halter.gcode.3mf"); err != nil || len(got) != len(file) {
		t.Fatalf("file on the printer: %d bytes, %v", len(got), err)
	}
}

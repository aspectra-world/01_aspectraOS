package printing

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// ---------- fakes ----------

type fakeConn struct {
	mu   sync.Mutex
	snap Snapshot
	sent []obj
	on   func(Snapshot)
}

func (f *fakeConn) Snapshot() Snapshot { f.mu.Lock(); defer f.mu.Unlock(); return f.snap }
func (f *fakeConn) Send(c any) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	b, _ := json.Marshal(c)
	var o obj
	json.Unmarshal(b, &o)
	f.sent = append(f.sent, o)
	return nil
}
func (f *fakeConn) Close() {}

// report sets a new status (merged like a real printer) and calls the listeners.
func (f *fakeConn) report(st Status, trays []Tray) {
	f.mu.Lock()
	f.snap = Snapshot{Connection: "online", Status: &st, Trays: trays, LastReport: time.Now().UnixMilli()}
	s := f.snap
	f.mu.Unlock()
	f.on(s)
}

type fakeFTP struct {
	mu       sync.Mutex
	files    map[string][]byte // name → 3MF
	uploaded map[string][]byte
}

func (f *fakeFTP) Fetch(_ context.Context, _ Access, job, gcode string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, n := range candidateNames(job, gcode) {
		if b, ok := f.files[n]; ok {
			return b, nil
		}
	}
	return nil, nil
}
func (f *fakeFTP) Upload(_ context.Context, _ Access, path string, data []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.uploaded[path] = data
	return nil
}
func (f *fakeFTP) Timelapses(context.Context, Access) ([]RemoteVideo, error) { return nil, nil }
func (f *fakeFTP) Stream(context.Context, Access, string, io.Writer) error   { return nil }

// make3mf builds a sliced Bambu 3MF with one plate and the given filaments.
func make3mf(t *testing.T, plate int, filaments string) []byte {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	w, _ := z.Create("Metadata/slice_info.config")
	fmt.Fprintf(w, `<?xml version="1.0"?><config><plate><metadata key="index" value="%d"/><metadata key="prediction" value="3600"/><metadata key="weight" value="25.5"/>%s</plate></config>`, plate, filaments)
	p, _ := z.Create(fmt.Sprintf("Metadata/plate_%d.png", plate))
	p.Write([]byte("\x89PNG fake"))
	z.Close()
	return b.Bytes()
}

func (w *world) plug() string { w.mu.Lock(); defer w.mu.Unlock(); return w.sw }

type world struct {
	s     *Service
	conn  *fakeConn
	ftp   *fakeFTP
	ha    *httptest.Server
	meter float64
	sw    string
	mu    sync.Mutex
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{ftp: &fakeFTP{files: map[string][]byte{}, uploaded: map[string][]byte{}}, sw: "on"}
	w.ha = httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer good-token" {
			rw.WriteHeader(401)
			return
		}
		w.mu.Lock()
		defer w.mu.Unlock()
		switch {
		case r.URL.Path == "/api/":
			fmt.Fprint(rw, `{"message":"API running."}`)
		case r.URL.Path == "/api/states/sensor.plug_energy":
			fmt.Fprintf(rw, `{"state":"%g","attributes":{"unit_of_measurement":"kWh"}}`, w.meter)
		case r.URL.Path == "/api/states/switch.plug":
			fmt.Fprintf(rw, `{"state":"%s"}`, w.sw)
		case r.URL.Path == "/api/services/switch/turn_off":
			w.sw = "off"
			fmt.Fprint(rw, `[]`)
		case r.URL.Path == "/api/services/switch/turn_on":
			w.sw = "on"
			fmt.Fprint(rw, `[]`)
		default:
			rw.WriteHeader(404)
		}
	}))
	t.Cleanup(w.ha.Close)
	s, err := New(Options{DataDir: t.TempDir(), Log: slog.New(slog.NewTextHandler(io.Discard, nil)), FTP: w.ftp,
		Connect: func(a Access, _ *slog.Logger, on func(Snapshot)) Conn {
			w.conn = &fakeConn{on: on, snap: Snapshot{Connection: "online", Trays: []Tray{}}}
			return w.conn
		}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Stop)
	s.cameras.dial = func(Access) (net.Conn, error) { return nil, fmt.Errorf("no camera in tests") }
	w.s = s
	if _, err := s.Printers.Save(PrinterInput{Name: "A1", Host: "192.0.2.10", Serial: "03919A3B1234567", AccessCode: "12345678"}, 0); err != nil {
		t.Fatal(err)
	}
	return w
}

func f64(v float64) *float64 { return &v }

var trays = []Tray{
	{Slot: "0-0", Material: "PLA", Color: "#ff0000"},
	{Slot: "0-1", Material: "PETG", Color: "#000000"},
	{Slot: "0-2", Material: "PLA", Color: "#00ff00"},
}

// ---------- tests ----------

func TestMergeReportAndStatus(t *testing.T) {
	var full, delta obj
	json.Unmarshal([]byte(`{"gcode_state":"RUNNING","mc_percent":10,"subtask_name":"Benchy","ams":{"ams":[{"id":"0","tray":[{"id":"0","tray_type":"PLA","tray_color":"FF0000FF","remain":80},{"id":"1","tray_type":"PETG","tray_color":"000000FF"}]}]},
		"hms":[{"attr":50364416,"code":65543}],"lights_report":[{"node":"chamber_light","mode":"on"}],"cooling_fan_speed":"15"}`), &full)
	json.Unmarshal([]byte(`{"mc_percent":42,"ams":{"ams":[{"id":"0","tray":[{"id":"1","tray_type":"ABS"}]}]},"hms":[]}`), &delta)
	st := mergeReport(mergeReport(obj{}, full), delta)
	s := parseStatus(st)
	if s.State != "RUNNING" || *s.Progress != 42 || s.Job != "Benchy" || !*s.Light || *s.Fan != 100 {
		t.Fatalf("status %+v", s)
	}
	if len(s.Errors) != 0 {
		t.Fatalf("empty hms list must clear errors: %v", s.Errors)
	}
	tr := parseTrays(st)
	if len(tr) != 2 || tr[0].Material != "PLA" || tr[0].Color != "#ff0000" || *tr[0].Remain != 80 || tr[1].Material != "ABS" {
		t.Fatalf("trays %+v", tr)
	}
	errs := parseErrors(full)
	if len(errs) != 1 || errs[0] != "0300_8000_0001_0007" {
		t.Fatalf("hms code %v", errs)
	}
	if d := describeError("0300_8000_0001_0007"); d.Help == nil {
		t.Fatal("HMS help link missing")
	}
	if len(hmsTexts) < 2000 {
		t.Fatalf("hms texts not embedded: %d", len(hmsTexts))
	}
}

func TestThreeMfAndMapping(t *testing.T) {
	file := make3mf(t, 2, `<filament id="1" type="PLA" color="#FF0101" used_g="10.5" used_m="3"/><filament id="3" type="PETG" color="#000000" used_g="4"/>`)
	plates, err := readThreeMf(file)
	if err != nil || len(plates) != 1 || plates[0].Index != 2 || *plates[0].PredictionSeconds != 3600 || len(plates[0].Filaments) != 2 || plates[0].Thumbnail == nil {
		t.Fatalf("plates %+v %v", plates, err)
	}
	m := amsMapping(plates[0].Filaments, trays)
	if fmt.Sprint(m) != "[0 -1 1]" {
		t.Fatalf("mapping %v", m)
	}
	if plateOf("/data/Metadata/plate_2.gcode") != 2 || plateOf("") != 1 {
		t.Fatal("plateOf")
	}
	if _, err := readThreeMf([]byte("no zip")); err == nil {
		t.Fatal("garbage accepted as 3MF")
	}
}

func TestArchiveFlowCostsEnergyAndSpools(t *testing.T) {
	w := newWorld(t)
	s := w.s
	setSetting(s.db, "ha", HAConfig{URL: w.ha.URL, Token: "good-token"})
	cents := 30.0
	setSetting(s.db, "energy", EnergySettings{Entity: "sensor.plug_energy", CentsPerKWh: &cents})
	price := int64(2000)
	slot := "0-0"
	spID, err := s.spools.save(SpoolInput{Material: "pla", Color: "#FF0000", ColorName: "Rot", WeightG: 1000, RemainingG: 500, PriceCents: &price, AMSSlot: &slot}, 0)
	if err != nil {
		t.Fatal(err)
	}
	w.ftp.files["Benchy.gcode.3mf"] = make3mf(t, 1, `<filament id="1" type="PLA" color="#FE0000" used_g="20" used_m="6"/>`)
	w.meter = 10.0
	w.conn.report(Status{State: "RUNNING", Job: "Benchy", File: "/data/Metadata/plate_1.gcode", Progress: f64(5)}, trays)
	s.Idle()
	w.mu.Lock()
	w.meter = 10.25
	w.mu.Unlock()
	w.conn.report(Status{State: "RUNNING", Job: "Benchy", Progress: f64(60)}, trays)
	w.conn.report(Status{State: "FINISH", Job: "Benchy", Progress: f64(100), Nozzle: f64(30)}, trays)
	s.Idle()

	_, list := s.listArchive(ArchiveFilter{}, 10, 0)
	if len(list) != 1 {
		t.Fatalf("prints %d", len(list))
	}
	p := list[0]
	if p.Result == nil || *p.Result != "finished" || p.FileState != "stored" || !p.HasThumbnail || *p.PredictedSeconds != 3600 {
		t.Fatalf("print %+v", p)
	}
	if len(p.Filaments) != 1 || *p.Filaments[0].Slot != "0-0" || *p.Filaments[0].CostCents != 40 || p.Filaments[0].SpoolName != "PLA Rot" {
		t.Fatalf("filament %+v", p.Filaments)
	}
	if p.EnergyKWh == nil || *p.EnergyKWh != 0.25 || *p.EnergyCents != 8 {
		t.Fatalf("energy %v %v", p.EnergyKWh, p.EnergyCents)
	}
	if sp := s.spools.get(spID); sp.RemainingG != 480 {
		t.Fatalf("spool not counted down: %v", sp.RemainingG)
	}
	st := s.stats("30")
	if st["finished"].(int) != 1 || st["costCents"].(int64) != 40 {
		t.Fatalf("stats %v", st)
	}
	if cal := s.calendar(); cal["total"].(int) != 1 {
		t.Fatalf("calendar %v", cal["total"])
	}
	csv := s.archiveCSV(ArchiveFilter{})
	if !strings.Contains(csv, "Benchy;finished;100") || !strings.Contains(csv, "0,4") {
		t.Fatalf("csv %q", csv)
	}
}

func TestStoppedPrintScalesGramsAndErrorsAreLogged(t *testing.T) {
	w := newWorld(t)
	s := w.s
	w.ftp.files["Cube.3mf"] = make3mf(t, 1, `<filament id="1" type="PLA" color="#00FF00" used_g="40"/>`)
	w.conn.report(Status{State: "RUNNING", Job: "Cube", Progress: f64(10), Errors: []string{"0300_8000_0001_0007"}}, trays)
	s.Idle()
	w.conn.report(Status{State: "FAILED", Job: "Cube", Progress: f64(25)}, trays)
	s.Idle()
	_, list := s.listArchive(ArchiveFilter{Result: "failed"}, 10, 0)
	if len(list) != 1 || list[0].Grams != 10 {
		t.Fatalf("failed print grams: %+v", list)
	}
	errs := s.listErrors(1)
	if len(errs) != 1 || errs[0].ClearedAt == nil || errs[0].Job == nil || *errs[0].Job != "Cube" {
		t.Fatalf("errors %+v", errs)
	}
}

func TestStartPrintUploadsAndMaps(t *testing.T) {
	w := newWorld(t)
	s := w.s
	w.conn.report(Status{State: "IDLE"}, trays)
	file := make3mf(t, 1, `<filament id="1" type="PETG" color="#010101" used_g="5"/>`)
	m, err := s.startPrint(1, file, 1, "Halter v2.gcode.3mf")
	if err != nil || fmt.Sprint(m) != "[1]" {
		t.Fatalf("start %v %v", m, err)
	}
	if _, ok := w.ftp.uploaded["/cache/Halter v2.3mf"]; !ok {
		t.Fatalf("uploaded %v", w.ftp.uploaded)
	}
	cmd := w.conn.sent[len(w.conn.sent)-1]["print"].(map[string]any)
	if cmd["command"] != "project_file" || cmd["url"] != "ftp:///cache/Halter v2.3mf" || cmd["use_ams"] != true || cmd["bed_levelling"] != true {
		t.Fatalf("command %v", cmd)
	}
	w.conn.report(Status{State: "RUNNING", Job: "x"}, trays)
	if _, err := s.startPrint(1, file, 1, "y"); err == nil || err.(*StartError).Problem != "busy" {
		t.Fatalf("busy printer accepted a start: %v", err)
	}
}

func TestQueueSupplyAndMaintenance(t *testing.T) {
	w := newWorld(t)
	s := w.s
	f, err := s.library.add("Vase.3mf", make3mf(t, 1, `<filament id="1" type="PLA" color="#FF0000" used_g="300"/>`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.library.add("model.stl", []byte("solid x")); err != ErrNot3MF {
		t.Fatal("bare model accepted")
	}
	addToQueue(s.db, "library", f.ID, 1, f.Name)
	addToQueue(s.db, "library", f.ID, 1, f.Name)
	s.spools.save(SpoolInput{Material: "PLA", Color: "#f00000", WeightG: 1000, RemainingG: 450}, 0)
	sup := s.supply()
	if len(sup) != 1 || sup[0].NeedG != 600 || sup[0].HaveG != 450 || sup[0].MissingG != 150 {
		t.Fatalf("supply %+v", sup)
	}
	q := listQueue(s.db)
	reorderQueue(s.db, []int64{q[1].ID, q[0].ID})
	if nextWaiting(s.db).ID != q[1].ID {
		t.Fatal("reorder")
	}
	days := int64(7)
	s.db.Exec("INSERT INTO maintenance (printer_id, name, every_days, done_at, hours_at_done, created_at) VALUES (1, 'Lüfter', ?, ?, 0, 0)", days, time.Now().AddDate(0, 0, -8).UnixMilli())
	tasks := listMaintenance(s.db)
	if len(tasks) != 1 || tasks[0].State != "due" {
		t.Fatalf("maintenance %+v", tasks)
	}
	markDone(s.db, tasks[0].ID)
	if listMaintenance(s.db)[0].State != "ok" {
		t.Fatal("markDone")
	}
}

func TestAutoOffAfterFinishedPrint(t *testing.T) {
	w := newWorld(t)
	s := w.s
	setSetting(s.db, "ha", HAConfig{URL: w.ha.URL, Token: "good-token"})
	sw := "switch.plug"
	setSetting(s.db, "energy", EnergySettings{Entity: "sensor.plug_energy", PowerSwitch: &sw})
	s.autoOff.setEnabled(true)
	w.conn.report(Status{State: "RUNNING", Job: "A", Nozzle: f64(220)}, nil)
	w.conn.report(Status{State: "FINISH", Job: "A", Nozzle: f64(120)}, nil) // still hot: waits
	time.Sleep(100 * time.Millisecond)
	if w.plug() != "on" || !s.autoOff.view().Waiting {
		t.Fatalf("switched off while hot (%s) or not waiting", w.plug())
	}
	w.conn.report(Status{State: "FINISH", Job: "A", Nozzle: f64(40)}, nil)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && w.plug() != "off" {
		time.Sleep(20 * time.Millisecond)
	}
	if w.plug() != "off" {
		t.Fatal("printer not switched off after cooling down")
	}
	if s.powerOffBlocked() != "" {
		t.Fatal("power off blocked although cool and idle")
	}
}

func TestCameraFramesAndLogin(t *testing.T) {
	p := loginPacket("abc123")
	if binary.LittleEndian.Uint32(p) != 0x40 || string(bytes.TrimRight(p[16:48], "\x00")) != "bblp" || string(bytes.TrimRight(p[48:], "\x00")) != "abc123" {
		t.Fatal("login packet")
	}
	var stream bytes.Buffer
	frame := func(b []byte) {
		h := make([]byte, 16)
		binary.LittleEndian.PutUint32(h, uint32(len(b)))
		stream.Write(h)
		stream.Write(b)
	}
	frame([]byte{0xff, 0xd8, 1, 2, 0xff, 0xd9})
	frame([]byte{1, 2, 3, 4, 5, 6}) // not a JPEG: skipped
	frame([]byte{0xff, 0xd8, 9, 0xff, 0xd9})
	var got int
	err := readFrames(&stream, func([]byte) { got++ })
	if got != 2 || err != io.EOF {
		t.Fatalf("frames %d err %v", got, err)
	}
	bad := bytes.NewReader(make([]byte, 16)) // size 0 → out of step
	if readFrames(bad, func([]byte) {}) != errOutOfStep {
		t.Fatal("broken stream not detected")
	}
}

func TestHTTPRolesAndValidation(t *testing.T) {
	w := newWorld(t)
	admin := false
	srv := httptest.NewServer(w.s.Handler(Auth{IsAdmin: func(*http.Request) bool { return admin }, User: func(*http.Request) string { return "t" }}))
	defer srv.Close()
	send := func(method, path, body string) int {
		req, _ := http.NewRequest(method, srv.URL+prefix+path, strings.NewReader(body))
		r, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		r.Body.Close()
		return r.StatusCode
	}
	post := func(path, body string) int { return send("POST", path, body) }
	if c := post("/printers/1/command", `{"action":"pause"}`); c != 403 {
		t.Fatalf("user may control the printer: %d", c)
	}
	admin = true
	if c := post("/printers/1/command", `{"action":"pause"}`); c != 202 {
		t.Fatalf("pause: %d", c)
	}
	if c := post("/printers/1/command", `{"action":"speed","level":9}`); c != 400 {
		t.Fatalf("bad speed: %d", c)
	}
	if c := post("/printers", `{"name":"X","host":"bad host!","serial":"03919A3B0000000","accessCode":"1"}`); c != 400 {
		t.Fatalf("bad host accepted: %d", c)
	}
	if c := post("/spools", `{"material":"PLA","color":"red","weightG":1000,"remainingG":10}`); c != 400 {
		t.Fatalf("bad color accepted: %d", c)
	}
	if c := send("PUT", "/settings/homeassistant", `{"url":"`+w.ha.URL+`","token":"wrong"}`); c != 400 {
		t.Fatalf("wrong HA token accepted: %d", c)
	}
	if c := send("PUT", "/settings/homeassistant", `{"url":"`+w.ha.URL+`","token":"good-token"}`); c != 200 {
		t.Fatalf("HA connect: %d", c)
	}
	r, _ := http.Get(srv.URL + prefix + "/settings/homeassistant")
	b, _ := io.ReadAll(r.Body)
	if strings.Contains(string(b), "good-token") {
		t.Fatal("token sent to the browser")
	}
	r, _ = http.Get(srv.URL + prefix + "/printers")
	b, _ = io.ReadAll(r.Body)
	if strings.Contains(string(b), "12345678") {
		t.Fatal("access code sent to the browser")
	}
}

func TestPlugThroughAspectraHomeConnection(t *testing.T) {
	w := newWorld(t)
	if w.s.ha.config() != nil || w.s.ha.source() != "" {
		t.Fatal("connected without any configuration")
	}
	w.s.SharedHA = func() (string, string) { return w.ha.URL, "good-token" }
	if w.s.ha.source() != "home" {
		t.Fatalf("source %q", w.s.ha.source())
	}
	w.meter = 12.5
	if v, err := w.s.ha.readMeter("sensor.plug_energy"); err != nil || v != 12.5 {
		t.Fatalf("meter via aspectra Home: %v %v", v, err)
	}
	if err := w.s.ha.setSwitch("switch.plug", false); err != nil || w.plug() != "off" {
		t.Fatalf("switch via aspectra Home: %v %s", err, w.plug())
	}
	// an own connection takes precedence
	setSetting(w.s.db, "ha", HAConfig{URL: w.ha.URL, Token: "good-token"})
	if w.s.ha.source() != "own" {
		t.Error("own connection ignored")
	}
	// aspectra Home disconnected: nothing left
	setSetting(w.s.db, "ha", nil)
	w.s.SharedHA = func() (string, string) { return "", "" }
	if w.s.ha.config() != nil {
		t.Error("still connected")
	}
}

// A real A1 reports ipcam.rtsp_url "disable" (it has no RTSP); its camera on
// port 6000 must still be used.
func TestA1CameraIgnoresRTSPDisable(t *testing.T) {
	w := newWorld(t)
	id := w.s.Printers.List()[0].ID
	var p map[string]any
	json.Unmarshal([]byte(`{"gcode_state":"IDLE","ipcam":{"ipcam_dev":"1","rtsp_url":"disable"}}`), &p)
	st := parseStatus(p)
	if st.Camera != "disabled" {
		t.Fatalf("report parsing changed: %q", st.Camera)
	}
	w.conn.mu.Lock()
	w.conn.snap.Status = &st
	w.conn.mu.Unlock()
	if sn := w.s.Printers.Snapshot(id); sn == nil || sn.Status == nil || sn.Status.Camera != "disabled" {
		t.Fatal("report with rtsp_url disable did not reach the service")
	}
	if m := w.s.cameraMode(id); m != "" {
		t.Errorf("A1 camera mode %q, want port 6000", m)
	}
	if m := w.s.CameraStatus(id)["mode"]; m != "" {
		t.Errorf("camera status for the UI: %v", m)
	}
}

func TestMaintenancePlans(t *testing.T) {
	w := newWorld(t)
	s := w.s
	id, err := s.Printers.Save(PrinterInput{Name: "P2S", Host: "192.0.2.11", Serial: "22E8AJ123456789", AccessCode: "12345678"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if planFor("01P00A000000000") != nil || planFor("03919A3B1234567").Model != "A1" {
		t.Fatal("plan of the wrong model")
	}
	// the A1 plan taken over by mistake: untouched tasks go, a done one stays
	p := s.Printers.Get(id)
	if err := s.adoptPlan(p, &Plan{Tasks: a1Plan}); err != nil {
		t.Fatal(err)
	}
	var fan int64
	s.db.QueryRow("SELECT id FROM maintenance WHERE printer_id = ? AND name = ?", id, a1Plan[0].Name).Scan(&fan)
	markDone(s.db, fan)
	for range 2 { // twice: nothing doubles
		if err := s.adoptPlan(p, planFor(p.Serial)); err != nil {
			t.Fatal(err)
		}
	}
	tasks := listMaintenance(s.db)
	if len(tasks) != len(p2sPlan)+1 {
		t.Fatalf("%d tasks: %+v", len(tasks), tasks)
	}
	// 160 hours of printing in the last ten days: the X/Y axes are due, Z is not
	now := time.Now()
	s.db.Exec("UPDATE maintenance SET done_at = ?", now.AddDate(0, 0, -10).UnixMilli())
	s.db.Exec("INSERT INTO prints (printer_id, job, started_at, ended_at) VALUES (?, 'x', ?, ?)", id, now.Add(-200*time.Hour).UnixMilli(), now.Add(-40*time.Hour).UnixMilli())
	if h := printHoursAt(s.db, id, now.Add(-100*time.Hour).UnixMilli()); h != 100 {
		t.Fatalf("hours in the middle of a print: %v", h)
	}
	state := map[string]string{}
	for _, x := range listMaintenance(s.db) {
		state[x.Name] = x.State
	}
	if state[p2sPlan[0].Name] != "due" || state[p2sPlan[1].Name] != "ok" {
		t.Fatalf("%v", state)
	}
	var got []string
	s.OnEvent = func(kind, _, title, body, _ string) { got = append(got, kind+"|"+title+"|"+body) }
	s.remindMaintenance()
	s.remindMaintenance()
	if len(got) != 1 || !strings.Contains(got[0], "print.maintenance|Wartung fällig: P2S|") || !strings.Contains(got[0], p2sPlan[0].Name) || strings.Contains(got[0], p2sPlan[1].Name) {
		t.Fatalf("reminders %q", got)
	}
}

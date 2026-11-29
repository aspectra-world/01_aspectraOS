package printing

import (
	"archive/zip"
	"bytes"
	"crypto/md5"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// make3mfWithGcode: a P2S-style 3MF whose project has 4 filaments, plate 1 uses filament 2.
func make3mfWithGcode(t *testing.T) ([]byte, string) {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	w, _ := z.Create("Metadata/slice_info.config")
	fmt.Fprint(w, `<config><plate><metadata key="index" value="1"/><filament id="2" type="PLA" color="#1E88E5" used_g="7"/></plate></config>`)
	gcode := "; HEADER_BLOCK_START\n; filament_colour = #E53935;#1E88E5;#FFFFFF;#000000\n; filament_ids = GFA00;GFA00;GFA00;GFA00\nG28\n"
	g, _ := z.Create("Metadata/plate_1.gcode")
	g.Write([]byte(gcode))
	z.Close()
	return b.Bytes(), fmt.Sprintf("%x", md5.Sum([]byte(gcode)))
}

func TestP2SModelAndTrays(t *testing.T) {
	if Model("22E0AB123456789") != "P2S" || !newGeneration("22E0AB123456789") || newGeneration("03919A3B0000001") {
		t.Fatal("model detection")
	}
	var p obj
	json.Unmarshal([]byte(`{"ams":{"ams":[{"id":"0","tray":[{"id":"0","tray_type":"PLA","tray_color":"FF0000FF"}]},{"id":"128","tray":[{"id":"0","tray_type":"PETG","tray_color":"000000FF"}]}]},
		"vir_slot":[{"id":"255","tray_type":"TPU","tray_color":"FFFFFFFF"}],"device":{"ctc":{"info":{"temp":31}},"bed":{"info":{"temp":3604535}}},
		"ipcam":{"rtsp_url":"rtsps://192.168.1.5/streaming/live/1"},"nozzle_temper":220,"bed_temper":55}`), &p)
	tr := parseTrays(p)
	if len(tr) != 3 || tr[1].Slot != "128-0" || tr[2].Slot != "ext" || tr[2].Material != "TPU" {
		t.Fatalf("trays %+v", tr)
	}
	if trayIndex("128-0") != 128 || trayIndex("1-2") != 6 || trayIndex("ext") != 254 {
		t.Fatal("tray index")
	}
	st := parseStatus(p)
	if st.Chamber == nil || *st.Chamber != 31 || st.Camera != "rtsp" || *st.Bed != 55 {
		t.Fatalf("status %+v", st)
	}
	json.Unmarshal([]byte(`{"ipcam":{"rtsp_url":"disable"}}`), &p)
	if parseStatus(p).Camera != "disabled" {
		t.Fatal("liveview off not detected")
	}
}

func TestP2SStartCommand(t *testing.T) {
	w := newWorld(t)
	s := w.s
	s.Printers.Save(PrinterInput{Name: "P2S", Host: "192.0.2.20", Serial: "22E0AB123456789", AccessCode: "12345678"}, 0)
	w.conn.report(Status{State: "IDLE"}, []Tray{{Slot: "0-0", Material: "PLA", Color: "#ff0000"}, {Slot: "0-1", Material: "PLA", Color: "#1e88e5"}})
	file, sum := make3mfWithGcode(t)
	if _, err := s.startPrint(2, file, 1, "Halter.gcode.3mf"); err != nil {
		t.Fatal(err)
	}
	if _, ok := w.ftp.uploaded["/cache/Halter.gcode.3mf"]; !ok {
		t.Fatalf("upload path %v", w.ftp.uploaded)
	}
	c := w.conn.sent[len(w.conn.sent)-1]["print"].(map[string]any)
	b, _ := json.Marshal(c)
	got := string(b)
	for _, want := range []string{`"url":"ftp:///cache/Halter.gcode.3mf"`, `"file":"Halter.gcode.3mf"`, `"md5":"` + sum + `"`, `"param":"Metadata/plate_1.gcode"`,
		`"ams_mapping":[-1,1,-1,-1]`, `"ams_mapping2":[{"ams_id":255,"slot_id":255},{"ams_id":0,"slot_id":1},{"ams_id":255,"slot_id":255},{"ams_id":255,"slot_id":255}]`,
		`"bed_leveling":1`, `"timelapse":0`, `"use_ams":true`, `"cfg":"0"`} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s in %s", want, got)
		}
	}
	if c["task_id"] == "0" || c["task_id"] != c["project_id"] {
		t.Errorf("task id %v", c["task_id"])
	}
	if d := describeError("0500_0500_0001_0007"); d.Text == nil || !strings.Contains(*d.Text, "Entwicklermodus") {
		t.Error("verification-failed hint missing")
	}
}

func TestReadMJPEG(t *testing.T) {
	stream := []byte{0xff, 0xd8, 1, 2, 0xff, 0xd9, 0xff, 0xd8, 3, 0xff, 0xd9, 0xff, 0xd8, 4}
	var n int
	readMJPEG(bytes.NewReader(stream), func(f []byte) {
		n++
		if f[0] != 0xff || f[len(f)-1] != 0xd9 {
			t.Fatalf("frame %x", f)
		}
	})
	if n != 2 {
		t.Fatalf("frames %d", n)
	}
}

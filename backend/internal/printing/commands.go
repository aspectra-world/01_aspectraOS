package printing

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// What aspectra Printing may tell the printer (LAN mode): pause, resume, stop,
// the light, the speed level, and starting a 3MF. Payloads as Bambu Studio sends them.

func printCommand(command, param string) obj {
	return obj{"print": obj{"sequence_id": "0", "command": command, "param": param}}
}

func lightCommand(on bool) obj {
	mode := "off"
	if on {
		mode = "on"
	}
	return obj{"system": obj{"sequence_id": "0", "command": "ledctrl", "led_node": "chamber_light", "led_mode": mode,
		"led_on_time": 500, "led_off_time": 500, "loop_times": 0, "interval_time": 0}}
}

// trayIndex: AMS slot "0-2" as the printer counts trays (4 per unit); external = 254.
// AMS HT units have ids from 128 and one slot: their tray index is the unit id.
func trayIndex(slot string) int {
	if slot == "ext" {
		return 254
	}
	a, b, _ := strings.Cut(slot, "-")
	u, _ := strconv.Atoi(a)
	t, _ := strconv.Atoi(b)
	if u >= 128 {
		return u
	}
	return u*4 + t
}

// Model guesses the printer model from its serial (Bambu's prefixes).
func Model(serial string) string {
	switch {
	case strings.HasPrefix(serial, "22E"):
		return "P2S"
	case strings.HasPrefix(serial, "093"), strings.HasPrefix(serial, "094"), strings.HasPrefix(serial, "31B"), strings.HasPrefix(serial, "239"):
		return "H2"
	case strings.HasPrefix(serial, "039"):
		return "A1"
	case strings.HasPrefix(serial, "030"):
		return "A1 mini"
	case strings.HasPrefix(serial, "01P"), strings.HasPrefix(serial, "01S"):
		return "P1"
	case strings.HasPrefix(serial, "00M"), strings.HasPrefix(serial, "03W"):
		return "X1"
	}
	return ""
}

// newGeneration printers (P2S, H2) take the newer project_file format and send video over RTSPS.
func newGeneration(serial string) bool { m := Model(serial); return m == "P2S" || m == "H2" }

func rgb(hex string) [3]int {
	h := strings.TrimPrefix(hex, "#")
	var c [3]int
	for i := 0; i < 3 && len(h) >= i*2+2; i++ {
		v, _ := strconv.ParseInt(h[i*2:i*2+2], 16, 32)
		c[i] = int(v)
	}
	return c
}

func colorDist2(a, b string) int {
	x, y := rgb(a), rgb(b)
	s := 0
	for i := range x {
		s += (x[i] - y[i]) * (x[i] - y[i])
	}
	return s
}

// slotFor: the AMS slot a sliced filament most likely comes from — same
// material, closest colour; any loaded slot when no material matches.
func slotFor(f SlicedFilament, trays []Tray) string {
	var loaded, same []Tray
	for _, t := range trays {
		if !t.Empty {
			loaded = append(loaded, t)
			if strings.EqualFold(t.Material, f.Type) {
				same = append(same, t)
			}
		}
	}
	pool := loaded
	if len(same) > 0 {
		pool = same
	}
	if len(pool) == 0 {
		return ""
	}
	sort.SliceStable(pool, func(i, j int) bool { return colorDist2(pool[i].Color, f.Color) < colorDist2(pool[j].Color, f.Color) })
	return pool[0].Slot
}

// amsMapping: for each filament of the project the tray index; -1 when nothing fits.
func amsMapping(fs []SlicedFilament, trays []Tray) []int {
	highest := 0
	for _, f := range fs {
		if f.ID > highest {
			highest = f.ID
		}
	}
	m := make([]int, highest)
	for i := range m {
		m[i] = -1
	}
	for _, f := range fs {
		if f.ID < 1 {
			continue
		}
		if s := slotFor(f, trays); s != "" {
			m[f.ID-1] = trayIndex(s)
		}
	}
	return m
}

// PrintOptions for prints started from here.
type PrintOptions struct {
	Timelapse       bool `json:"timelapse"`
	BedLevelling    bool `json:"bedLevelling"`
	FlowCalibration bool `json:"flowCalibration"`
}

var defaultPrintOptions = PrintOptions{BedLevelling: true}

func projectCommand(path string, plate int, name string, mapping []int, o PrintOptions) obj {
	useAMS := false
	for _, t := range mapping {
		if t >= 0 && t < 254 {
			useAMS = true
		}
	}
	return obj{"print": obj{
		"sequence_id": "0", "command": "project_file", "param": fmt.Sprintf("Metadata/plate_%d.gcode", plate),
		"project_id": "0", "profile_id": "0", "task_id": "0", "subtask_id": "0", "subtask_name": name,
		"url": "ftp://" + path, "md5": "", "timelapse": o.Timelapse, "bed_type": "auto", "bed_levelling": o.BedLevelling,
		"flow_cali": o.FlowCalibration, "vibration_cali": false, "layer_inspect": false, "use_ams": useAMS, "ams_mapping": mapping,
	}}
}

// projectCommandNew is the project_file format of P2S and H2 (verified on a P2S by
// bambu-printer-mcp): file in /cache, flags as 0/1, a non-zero task id, the
// MD5 of the plate's G-code, and ams_mapping plus ams_mapping2 as long as the
// project has filaments (a shorter mapping fails with print_error 0x07008012).
func projectCommandNew(path, file string, plate int, name string, mapping []int, md5 string, o PrintOptions) obj {
	b := func(v bool) int {
		if v {
			return 1
		}
		return 0
	}
	useAMS := false
	m2 := make([]obj, len(mapping))
	for i, v := range mapping {
		switch {
		case v < 0:
			m2[i] = obj{"ams_id": 255, "slot_id": 255}
		case v == 254 || v == 255:
			m2[i] = obj{"ams_id": v, "slot_id": v}
		case v >= 128:
			m2[i] = obj{"ams_id": v, "slot_id": 0}
			useAMS = true
		default:
			m2[i] = obj{"ams_id": v / 4, "slot_id": v % 4}
			useAMS = true
		}
	}
	id := strconv.FormatInt(time.Now().UnixMilli()&0x7fffffff, 10)
	return obj{"print": obj{
		"sequence_id": "0", "command": "project_file", "param": fmt.Sprintf("Metadata/plate_%d.gcode", plate),
		"url": "ftp://" + path, "file": file, "md5": md5, "bed_type": "auto",
		"timelapse": b(o.Timelapse), "bed_leveling": b(o.BedLevelling), "auto_bed_leveling": b(o.BedLevelling),
		"flow_cali": b(o.FlowCalibration), "vibration_cali": 0, "layer_inspect": 0, "use_ams": useAMS,
		"cfg": "0", "extrude_cali_flag": 0, "extrude_cali_manual_mode": 0, "nozzle_offset_cali": 2,
		"subtask_name": name, "profile_id": "0", "project_id": id, "subtask_id": id, "task_id": id,
		"ams_mapping": mapping, "ams_mapping2": m2,
	}}
}

// padMapping extends the mapping with -1 to the project's filament count.
func padMapping(m []int, n int) []int {
	for len(m) < n {
		m = append(m, -1)
	}
	return m
}

var active = map[string]bool{"PREPARE": true, "RUNNING": true, "PAUSE": true}

func isBusy(s *Snapshot) bool { return s != nil && s.Status != nil && active[s.Status.State] }

// StartError says why a print could not start.
type StartError struct{ Problem string } // printer-offline, busy, upload, cloud-readonly

func (e *StartError) Error() string { return e.Problem }

var unsafeName = regexp.MustCompile(`[^\w .-]`)
var ext3mf = regexp.MustCompile(`(?i)\.(gcode\.)?3mf$`)

type starter struct {
	mu       sync.Mutex
	starting map[int64]bool
}

// startPrint puts a 3MF into /cache over FTPS and starts it there, with the AMS
// mapped to what is loaded now. Only on a connected, free LAN printer.
func (s *Service) startPrint(printerID int64, file []byte, plate int, name string) ([]int, error) {
	s.start.mu.Lock()
	if s.start.starting[printerID] {
		s.start.mu.Unlock()
		return nil, &StartError{"busy"}
	}
	s.start.starting[printerID] = true
	s.start.mu.Unlock()
	defer func() { s.start.mu.Lock(); delete(s.start.starting, printerID); s.start.mu.Unlock() }()

	if p := s.Printers.Get(printerID); p != nil && p.Source == "cloud" {
		return nil, &StartError{"cloud-readonly"}
	}
	acc := s.Printers.Access(printerID)
	conn := s.Printers.Conn(printerID)
	live := s.Printers.Snapshot(printerID)
	if acc == nil || conn == nil || live == nil || live.Connection != "online" {
		return nil, &StartError{"printer-offline"}
	}
	if isBusy(live) {
		return nil, &StartError{"busy"}
	}
	var filaments []SlicedFilament
	var sliced *SlicedPlate
	if plates, err := readThreeMf(file); err == nil {
		for i := range plates {
			if plates[i].Index == plate {
				sliced = &plates[i]
				filaments = plates[i].Filaments
			}
		}
	}
	serial := ""
	if p := s.Printers.Get(printerID); p != nil {
		serial = p.Serial
	}
	newGen := newGeneration(serial)
	base := ext3mf.ReplaceAllString(name, "")
	fileName := unsafeName.ReplaceAllString(base, "_") + ".3mf"
	if newGen {
		fileName = unsafeName.ReplaceAllString(base, "_") + ".gcode.3mf"
	}
	path := "/cache/" + fileName
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	if err := s.ftp.Upload(ctx, *acc, path, file); err != nil {
		s.log.Warn("uploading the print file failed", "err", err)
		return nil, &StartError{"upload"}
	}
	// the upload takes up to a minute: the printer may have gone or started something since
	now := s.Printers.Snapshot(printerID)
	if now == nil || now.Connection != "online" {
		return nil, &StartError{"printer-offline"}
	}
	if isBusy(now) {
		return nil, &StartError{"busy"}
	}
	mapping := amsMapping(filaments, now.Trays)
	cmd := projectCommand(path, plate, base, mapping, s.printOptions())
	if newGen {
		md5, n := "", 0
		if sliced != nil {
			md5, n = sliced.GcodeMD5, sliced.ProjectFilaments
		}
		mapping = padMapping(mapping, max(n, 1))
		cmd = projectCommandNew(path, fileName, plate, base, mapping, md5, s.printOptions())
	}
	if err := conn.Send(cmd); err != nil {
		return nil, &StartError{"printer-offline"}
	}
	return mapping, nil
}

// sendToPrinter copies a sliced file onto the printer's storage over FTPS,
// without starting it: over the Bambu account the printer takes no print jobs
// from other programs, so it is started on the printer's display or in Bambu Handy.
func (s *Service) sendToPrinter(printerID int64, file []byte, name string) error {
	acc := s.Printers.Access(printerID)
	if acc == nil {
		return &StartError{"no-address"}
	}
	base := ext3mf.ReplaceAllString(name, "")
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	if err := s.ftp.Upload(ctx, *acc, "/"+unsafeName.ReplaceAllString(base, "_")+".gcode.3mf", file); err != nil {
		s.log.Warn("copying the file to the printer failed", "err", err)
		return &StartError{"upload"}
	}
	return nil
}

func (s *Service) printOptions() PrintOptions {
	o := defaultPrintOptions
	getSetting(s.db, "print.options", &o)
	return o
}

var errNotFound = errors.New("not-found")

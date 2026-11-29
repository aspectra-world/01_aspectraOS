package printing

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ---------- library: sliced 3MF files kept here to print from the page ----------

type LibraryPlate struct {
	Index             int        `json:"index"`
	PredictionSeconds *float64   `json:"predictionSeconds"`
	WeightGrams       *float64   `json:"weightGrams"`
	Filaments         []PlateFil `json:"filaments"`
}

type PlateFil struct {
	Type  string  `json:"type"`
	Color string  `json:"color"`
	Grams float64 `json:"grams"`
}

type LibraryFile struct {
	ID        int64          `json:"id"`
	Name      string         `json:"name"`
	Size      int64          `json:"size"`
	Plates    []LibraryPlate `json:"plates"`
	CreatedAt int64          `json:"createdAt"`
}

var ErrNot3MF = errors.New("not-3mf")

type library struct {
	db  *sql.DB
	dir string
}

func (l *library) filePath(id int64) string { return filepath.Join(l.dir, fmt.Sprintf("%d.3mf", id)) }
func (l *library) thumbPath(id int64, plate int) string {
	return filepath.Join(l.dir, fmt.Sprintf("%d-%d.png", id, plate))
}

func (l *library) scan(r interface{ Scan(...any) error }) (LibraryFile, error) {
	var f LibraryFile
	var plates string
	err := r.Scan(&f.ID, &f.Name, &f.Size, &plates, &f.CreatedAt)
	json.Unmarshal([]byte(plates), &f.Plates)
	if f.Plates == nil {
		f.Plates = []LibraryPlate{}
	}
	return f, err
}

func (l *library) list() []LibraryFile {
	out := []LibraryFile{}
	rows, err := l.db.Query("SELECT id, name, size, plates, created_at FROM library ORDER BY created_at DESC")
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		if f, err := l.scan(rows); err == nil {
			out = append(out, f)
		}
	}
	return out
}

func (l *library) get(id int64) *LibraryFile {
	f, err := l.scan(l.db.QueryRow("SELECT id, name, size, plates, created_at FROM library WHERE id = ?", id))
	if err != nil {
		return nil
	}
	return &f
}

// add: only a sliced 3MF (with plates) can be printed; a bare model file is refused.
func (l *library) add(name string, file []byte) (*LibraryFile, error) {
	sliced, err := readThreeMf(file)
	if err != nil || len(sliced) == 0 {
		return nil, ErrNot3MF
	}
	plates := []LibraryPlate{}
	for _, p := range sliced {
		lp := LibraryPlate{Index: p.Index, PredictionSeconds: p.PredictionSeconds, WeightGrams: p.WeightGrams, Filaments: []PlateFil{}}
		for _, f := range p.Filaments {
			lp.Filaments = append(lp.Filaments, PlateFil{f.Type, f.Color, f.Grams})
		}
		plates = append(plates, lp)
	}
	name = baseName(name)
	if len([]rune(name)) > 120 {
		name = string([]rune(name)[:120])
	}
	res, err := l.db.Exec("INSERT INTO library (name, size, plates, created_at) VALUES (?, ?, ?, ?)", name, len(file), string(mustJSON(plates)), time.Now().UnixMilli())
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	if err := os.WriteFile(l.filePath(id), file, 0o600); err != nil {
		return nil, err
	}
	for _, p := range sliced {
		if p.Thumbnail != nil {
			os.WriteFile(l.thumbPath(id, p.Index), p.Thumbnail, 0o600)
		}
	}
	return l.get(id), nil
}

func (l *library) remove(id int64) bool {
	f := l.get(id)
	if f == nil {
		return false
	}
	os.Remove(l.filePath(id))
	for _, p := range f.Plates {
		os.Remove(l.thumbPath(id, p.Index))
	}
	l.db.Exec("DELETE FROM library WHERE id = ?", id)
	l.db.Exec("DELETE FROM queue WHERE source = 'library' AND ref_id = ? AND state = 'waiting'", id)
	return true
}

// ---------- queue: what to print next; the next one starts only after "plate is free" ----------

type QueueItem struct {
	ID        int64   `json:"id"`
	Position  int     `json:"position"`
	Source    string  `json:"source"` // library | archive
	RefID     int64   `json:"refId"`
	Plate     int     `json:"plate"`
	Name      string  `json:"name"`
	State     string  `json:"state"` // waiting | started | failed
	Error     *string `json:"error"`
	CreatedAt int64   `json:"createdAt"`
	StartedAt *int64  `json:"startedAt"`
}

const keepStarted = 24 * time.Hour

func listQueue(db *sql.DB) []QueueItem {
	db.Exec("DELETE FROM queue WHERE state = 'started' AND started_at < ?", time.Now().Add(-keepStarted).UnixMilli())
	out := []QueueItem{}
	rows, err := db.Query("SELECT id, position, source, ref_id, plate, name, state, error, created_at, started_at FROM queue ORDER BY CASE state WHEN 'started' THEN 1 ELSE 0 END, position, id")
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var q QueueItem
		var e sql.NullString
		var st sql.NullInt64
		if rows.Scan(&q.ID, &q.Position, &q.Source, &q.RefID, &q.Plate, &q.Name, &q.State, &e, &q.CreatedAt, &st) == nil {
			if e.Valid {
				q.Error = &e.String
			}
			if st.Valid {
				q.StartedAt = &st.Int64
			}
			out = append(out, q)
		}
	}
	return out
}

func addToQueue(db *sql.DB, source string, ref int64, plate int, name string) {
	var pos int
	db.QueryRow("SELECT COALESCE(MAX(position), 0) + 1 FROM queue WHERE state != 'started'").Scan(&pos)
	db.Exec("INSERT INTO queue (position, source, ref_id, plate, name, created_at) VALUES (?, ?, ?, ?, ?, ?)", pos, source, ref, plate, name, time.Now().UnixMilli())
}

func reorderQueue(db *sql.DB, ids []int64) {
	for i, id := range ids {
		db.Exec("UPDATE queue SET position = ? WHERE id = ?", i+1, id)
	}
}

func nextWaiting(db *sql.DB) *QueueItem {
	for _, q := range listQueue(db) {
		if q.State == "waiting" {
			return &q
		}
	}
	return nil
}

func markQueue(db *sql.DB, id int64, state string, errMsg *string) {
	var started any
	if state == "started" {
		started = time.Now().UnixMilli()
	}
	db.Exec("UPDATE queue SET state = ?, error = ?, started_at = ? WHERE id = ?", state, errMsg, started, id)
}

func waitingCount(db *sql.DB) int {
	var n int
	db.QueryRow("SELECT COUNT(*) FROM queue WHERE state = 'waiting'").Scan(&n)
	return n
}

// ---------- supply: is the filament on the spools enough for what waits? ----------

const colorTolerance = 60 // RGB distance (0–441): slicer and spool colours are rarely identical

func colorDistance(a, b string) float64 {
	if !colorRe.MatchString(a) || !colorRe.MatchString(b) {
		return math.Inf(1)
	}
	x, y := rgb(a), rgb(b)
	return math.Sqrt(float64((x[0]-y[0])*(x[0]-y[0]) + (x[1]-y[1])*(x[1]-y[1]) + (x[2]-y[2])*(x[2]-y[2])))
}

type Supply struct {
	Material  string  `json:"material"`
	Color     string  `json:"color"`
	ColorName *string `json:"colorName"`
	NeedG     int     `json:"needG"`
	HaveG     int     `json:"haveG"`
	MissingG  int     `json:"missingG"`
}

type need struct {
	material, color string
	grams           float64
}

func (s *Service) waitingNeeds() []need {
	var needs []need
	for _, q := range listQueue(s.db) {
		if q.State != "waiting" {
			continue
		}
		if q.Source == "library" {
			if f := s.library.get(q.RefID); f != nil {
				for _, p := range f.Plates {
					if p.Index == q.Plate {
						for _, fl := range p.Filaments {
							needs = append(needs, need{fl.Type, fl.Color, fl.Grams})
						}
					}
				}
			}
			continue
		}
		b, err := os.ReadFile(s.archive.filePath(q.RefID))
		if err != nil {
			continue
		}
		plates, _ := readThreeMf(b)
		var plate *SlicedPlate
		for i := range plates {
			if plates[i].Index == q.Plate {
				plate = &plates[i]
			}
		}
		if plate == nil && len(plates) > 0 {
			plate = &plates[0]
		}
		if plate != nil {
			for _, fl := range plate.Filaments {
				needs = append(needs, need{fl.Type, fl.Color, fl.Grams})
			}
		}
	}
	var merged []need
	for _, n := range needs {
		found := false
		for i := range merged {
			if strings.EqualFold(merged[i].material, n.material) && colorDistance(merged[i].color, n.color) <= colorTolerance {
				merged[i].grams += n.grams
				found = true
				break
			}
		}
		if !found {
			merged = append(merged, n)
		}
	}
	return merged
}

func (s *Service) supply() []Supply {
	out := []Supply{}
	spools := s.spools.list()
	for _, n := range s.waitingNeeds() {
		if n.grams <= 0 {
			continue
		}
		have := 0.0
		var best *Spool
		bestD := math.Inf(1)
		for i, sp := range spools {
			if sp.Status != "active" || !strings.EqualFold(sp.Material, n.material) {
				continue
			}
			d := colorDistance(sp.Color, n.color)
			if d > colorTolerance {
				continue
			}
			have += math.Max(0, sp.RemainingG)
			if d < bestD {
				best, bestD = &spools[i], d
			}
		}
		su := Supply{Material: n.material, Color: n.color, NeedG: int(math.Round(n.grams)), HaveG: int(math.Round(have))}
		su.MissingG = max(0, int(math.Round(n.grams-have)))
		if best != nil && best.ColorName != "" {
			name := best.ColorName
			su.ColorName = &name
		}
		out = append(out, su)
	}
	return out
}

// ---------- maintenance: due after print hours, days, or whichever comes first ----------

type MaintenanceTask struct {
	ID          int64    `json:"id"`
	PrinterID   int64    `json:"printerId"`
	Name        string   `json:"name"`
	EveryHours  *float64 `json:"everyHours"`
	EveryDays   *int64   `json:"everyDays"`
	DoneAt      int64    `json:"doneAt"`
	HoursAtDone float64  `json:"hoursAtDone"`
	Notes       string   `json:"notes"`
	HoursSince  float64  `json:"hoursSince"`
	DaysSince   int64    `json:"daysSince"`
	Used        float64  `json:"used"`
	State       string   `json:"state"` // ok | soon | due
}

// printHours of a printer so far, from the archive (start to end of every print).
func printHours(db *sql.DB, printerID int64) float64 {
	var ms sql.NullFloat64
	db.QueryRow("SELECT SUM(COALESCE(ended_at, ?) - started_at) FROM prints WHERE printer_id = ? OR printer_id IS NULL", time.Now().UnixMilli(), printerID).Scan(&ms)
	return math.Round(ms.Float64/3_600_000*10) / 10
}

func listMaintenance(db *sql.DB) []MaintenanceTask {
	out := []MaintenanceTask{}
	rows, err := db.Query("SELECT id, printer_id, name, every_hours, every_days, done_at, hours_at_done, notes FROM maintenance ORDER BY printer_id, name")
	if err != nil {
		return out
	}
	var tasks []MaintenanceTask
	for rows.Next() {
		var t MaintenanceTask
		var eh sql.NullFloat64
		var ed sql.NullInt64
		if rows.Scan(&t.ID, &t.PrinterID, &t.Name, &eh, &ed, &t.DoneAt, &t.HoursAtDone, &t.Notes) == nil {
			if eh.Valid {
				t.EveryHours = &eh.Float64
			}
			if ed.Valid {
				t.EveryDays = &ed.Int64
			}
			tasks = append(tasks, t)
		}
	}
	rows.Close()
	hours := map[int64]float64{}
	now := time.Now().UnixMilli()
	for _, t := range tasks {
		total, ok := hours[t.PrinterID]
		if !ok {
			total = printHours(db, t.PrinterID)
			hours[t.PrinterID] = total
		}
		t.HoursSince = math.Max(0, math.Round((total-t.HoursAtDone)*10)/10)
		t.DaysSince = (now - t.DoneAt) / 86_400_000
		used := 0.0
		if t.EveryHours != nil && *t.EveryHours > 0 {
			used = math.Max(used, t.HoursSince / *t.EveryHours)
		}
		if t.EveryDays != nil && *t.EveryDays > 0 {
			used = math.Max(used, float64(t.DaysSince)/float64(*t.EveryDays))
		}
		t.Used = math.Round(used*100) / 100
		switch {
		case used >= 1:
			t.State = "due"
		case used >= 0.9:
			t.State = "soon"
		default:
			t.State = "ok"
		}
		out = append(out, t)
	}
	// most used first
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j].Used > out[j-1].Used; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

func markDone(db *sql.DB, id int64) bool {
	var pid int64
	if db.QueryRow("SELECT printer_id FROM maintenance WHERE id = ?", id).Scan(&pid) != nil {
		return false
	}
	h := printHours(db, pid)
	now := time.Now().UnixMilli()
	db.Exec("UPDATE maintenance SET done_at = ?, hours_at_done = ? WHERE id = ?", now, h, id)
	db.Exec("INSERT INTO maintenance_log (maintenance_id, done_at, hours) VALUES (?, ?, ?)", id, now, h)
	return true
}

// Bambu Lab's maintenance plan for the A1 with fixed intervals
// (wiki.bambulab.com/en/a1/maintenance/basic-maintenance, read 2026-10-25).
const bambuWiki = "https://wiki.bambulab.com/en/a1/maintenance/basic-maintenance"

type PlanTask struct {
	Name      string `json:"name"`
	EveryDays int    `json:"everyDays"`
	Notes     string `json:"notes"`
}

var a1Plan = []PlanTask{
	{"Bauteillüfter reinigen", 7, "Luftkanal auf Fremdkörper und Staub prüfen, mit Tuch und Pinzette säubern."},
	{"Hotend-Lüfter reinigen", 7, "Die vier Schrauben unten lösen, das untere Gehäuse öffnen, Luftkanäle auf Fremdkörper und Staub prüfen und säubern."},
	{"X-Schiene reinigen und ölen", 30, "Fäden und Klumpen mit der Pinzette entfernen, mit fusselfreiem Tuch abwischen, neu ölen und den Druckkopf hin und her schieben."},
	{"Y-Schienen reinigen und ölen", 30, "Beide Schienen säubern und abwischen, neu ölen und das Druckbett hin und her schieben."},
	{"Heizblock reinigen", 30, "Silikonsocke abnehmen, Reste am Hotend entfernen, Hotend ausbauen und den Heizblock mit einem in Alkohol getränkten Tuch abwischen. Hitzefeste Handschuhe."},
	{"Gewindespindeln fetten", 90, "Druckkopf zum Abstreifer fahren, Fett auf den Arbeitsbereich beider Spindeln geben, X-Achse von Hand hoch und runter bewegen. Fett, kein Öl."},
	{"Umlenkrolle X ölen", 90, "Abstreifer und linke Abdeckung abnehmen, einen Tropfen Öl zwischen Riemen und Rolle. Druckkopf dabei ganz rechts lassen, sonst kann er von der Schiene rutschen."},
	{"Umlenkrolle Y ölen", 90, "Obere Abdeckung der Y-Achse abnehmen, etwas Öl zwischen Riemen und Rolle geben."},
}

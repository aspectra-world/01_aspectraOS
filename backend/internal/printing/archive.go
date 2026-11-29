package printing

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// The archive: every print the printer reports goes in at its start; its 3MF is
// fetched from the printer and kept with the slicer's prediction, weight and
// filaments. At the end come the result, the photo of the plate, the energy and
// what each filament cost (from the spools), and the spools are counted down.

var ended = map[string]string{"FINISH": "finished", "FAILED": "failed", "IDLE": "stopped"}

type archive struct {
	s       *Service
	dir     string
	mu      sync.Mutex
	trays   map[int64][]Tray // trays at the start of each print
	pending sync.WaitGroup
}

func (a *archive) filePath(id int64) string { return filepath.Join(a.dir, fmt.Sprintf("%d.3mf", id)) }
func (a *archive) thumbnailPath(id int64) string {
	return filepath.Join(a.dir, fmt.Sprintf("%d.png", id))
}
func (a *archive) hasThumbnail(id int64) bool {
	_, err := os.Stat(a.thumbnailPath(id))
	return err == nil
}

func (a *archive) work(fn func()) {
	a.pending.Add(1)
	go func() {
		defer a.pending.Done()
		defer func() {
			if r := recover(); r != nil {
				a.s.log.Error("archive work failed", "panic", r)
			}
		}()
		fn()
	}()
}

type openPrint struct {
	id  int64
	job string
}

func (a *archive) open(printerID int64) *openPrint {
	var o openPrint
	if a.s.db.QueryRow("SELECT id, job FROM prints WHERE printer_id = ? AND ended_at IS NULL ORDER BY id DESC", printerID).Scan(&o.id, &o.job) != nil {
		return nil
	}
	return &o
}

// observe is called with every report of every printer.
func (a *archive) observe(printerID int64, snap Snapshot) {
	st := snap.Status
	if st == nil {
		return
	}
	db := a.s.db
	now := time.Now().UnixMilli()
	cur := a.open(printerID)
	if active[st.State] && st.Job != "" {
		if cur != nil && cur.job == st.Job {
			db.Exec("UPDATE prints SET progress = ?, layers = COALESCE(?, layers) WHERE id = ?", ptrInt(st.Progress), ptrInt(st.TotalLayers), cur.id)
			return
		}
		// another job while one is open: the old one ended without us seeing it
		if cur != nil {
			a.end(cur.id, "stopped", nil, now)
		}
		res, err := db.Exec(`INSERT INTO prints (printer_id, job, gcode_file, started_at, progress, layers, estimated_minutes) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			printerID, st.Job, st.File, now, ptrInt(st.Progress), ptrInt(st.TotalLayers), ptrInt(st.RemainingMinutes))
		if err != nil {
			return
		}
		id, _ := res.LastInsertId()
		a.mu.Lock()
		a.trays[id] = snap.Trays
		a.mu.Unlock()
		a.work(func() { a.meterAtStart(id) })
		a.work(func() { a.attachFile(id, printerID, st.Job, st.File) })
		return
	}
	if result, ok := ended[st.State]; ok && cur != nil {
		a.end(cur.id, result, st.Progress, now)
	}
}

func ptrInt(f *float64) any {
	if f == nil {
		return nil
	}
	return int64(*f)
}

func (a *archive) attachFile(id, printerID int64, job, gcode string) {
	db := a.s.db
	acc := a.s.Printers.Access(printerID)
	if acc == nil {
		db.Exec("UPDATE prints SET file_state = 'missing' WHERE id = ?", id)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	file, err := a.s.ftp.Fetch(ctx, *acc, job, gcode)
	if err != nil {
		a.s.log.Warn("fetching the print file failed", "job", job, "err", err)
	}
	if len(file) == 0 {
		db.Exec("UPDATE prints SET file_state = 'missing' WHERE id = ?", id)
		return
	}
	if err := os.WriteFile(a.filePath(id), file, 0o600); err != nil {
		return
	}
	var plate *SlicedPlate
	if plates, err := readThreeMf(file); err == nil {
		for i := range plates {
			if plates[i].Index == plateOf(gcode) {
				plate = &plates[i]
			}
		}
	}
	var pred, weight any
	var filaments []SlicedFilament
	if plate != nil {
		if plate.Thumbnail != nil {
			os.WriteFile(a.thumbnailPath(id), plate.Thumbnail, 0o600)
		}
		if plate.PredictionSeconds != nil {
			pred = int64(*plate.PredictionSeconds)
		}
		if plate.WeightGrams != nil {
			weight = *plate.WeightGrams
		}
		filaments = plate.Filaments
	}
	db.Exec("UPDATE prints SET file_state = 'stored', predicted_seconds = ?, weight_grams = ? WHERE id = ?", pred, weight, id)
	a.mu.Lock()
	trays := a.trays[id]
	a.mu.Unlock()
	db.Exec("DELETE FROM print_filaments WHERE print_id = ?", id)
	for pos, f := range filaments {
		if f.Grams > 0 {
			var slot any
			if sl := slotFor(f, trays); sl != "" {
				slot = sl
			}
			db.Exec("INSERT INTO print_filaments (print_id, position, material, color, grams, slot) VALUES (?, ?, ?, ?, ?, ?)", id, pos, f.Type, f.Color, f.Grams, slot)
		}
	}
}

func (a *archive) end(id int64, result string, progress *float64, now int64) {
	db := a.s.db
	var prog any = ptrInt(progress)
	if result == "finished" {
		prog = 100
	}
	db.Exec("UPDATE prints SET ended_at = ?, result = ?, progress = COALESCE(?, progress) WHERE id = ?", now, result, prog, id)
	var known sql.NullInt64
	db.QueryRow("SELECT progress FROM prints WHERE id = ?", id).Scan(&known)
	a.work(func() {
		a.waitFile(id) // the file may still be on its way; costs follow once it is in
		a.settle(id, result, known)
		a.meterAtEnd(id)
	})
	a.work(func() { a.pictureAtEnd(id) })
	a.mu.Lock()
	delete(a.trays, id)
	a.mu.Unlock()
}

// waitFile waits (up to 5 min) until the print file has been fetched or found missing.
func (a *archive) waitFile(id int64) {
	for i := 0; i < 300; i++ {
		var state string
		if a.s.db.QueryRow("SELECT file_state FROM prints WHERE id = ?", id).Scan(&state) != nil || state != "pending" {
			return
		}
		time.Sleep(time.Second)
	}
}

// settle: grams for what was really printed, the spools with their price, and
// the spools counted down by what this print used.
func (a *archive) settle(id int64, result string, progress sql.NullInt64) {
	db := a.s.db
	if result != "finished" && progress.Valid {
		db.Exec("UPDATE print_filaments SET grams = grams * ? / 100.0 WHERE print_id = ?", progress.Int64, id)
	}
	rows, err := db.Query("SELECT position, grams, slot FROM print_filaments WHERE print_id = ?", id)
	if err != nil {
		return
	}
	type row struct {
		pos   int
		grams float64
		slot  sql.NullString
	}
	var rs []row
	for rows.Next() {
		var r row
		if rows.Scan(&r.pos, &r.grams, &r.slot) == nil {
			rs = append(rs, r)
		}
	}
	rows.Close()
	for _, r := range rs {
		if !r.slot.Valid {
			continue
		}
		sp := a.s.spools.bySlot(r.slot.String)
		if sp == nil {
			continue
		}
		var cost any
		if sp.PriceCents != nil && sp.WeightG > 0 {
			cost = int64(float64(*sp.PriceCents)*r.grams/sp.WeightG + 0.5)
		}
		db.Exec("UPDATE print_filaments SET spool_id = ?, spool_name = ?, cost_cents = ? WHERE print_id = ? AND position = ?", sp.ID, sp.name(), cost, id, r.pos)
		a.s.spools.use(sp.ID, r.grams)
	}
}

func (a *archive) pictureAtEnd(id int64) {
	var pid sql.NullInt64
	if a.s.db.QueryRow("SELECT printer_id FROM prints WHERE id = ?", id).Scan(&pid) != nil || !pid.Valid || a.s.Printers.Access(pid.Int64) == nil {
		return
	}
	if jpeg := a.s.cameras.Snapshot(pid.Int64, 10*time.Second); jpeg != nil {
		a.s.photos.add(id, "image/jpeg", "camera", jpeg)
	}
}

func (a *archive) meterAtStart(id int64) {
	cfg := a.s.energyConfig()
	if cfg == nil {
		return
	}
	v, err := a.s.ha.readMeter(cfg.Entity)
	if err != nil {
		a.s.log.Warn("reading the energy meter failed", "err", err)
		return
	}
	a.s.db.Exec("UPDATE prints SET energy_start = ? WHERE id = ?", v, id)
}

func (a *archive) meterAtEnd(id int64) {
	cfg := a.s.energyConfig()
	var start sql.NullFloat64
	if cfg == nil || a.s.db.QueryRow("SELECT energy_start FROM prints WHERE id = ?", id).Scan(&start) != nil || !start.Valid {
		return
	}
	v, err := a.s.ha.readMeter(cfg.Entity)
	if err != nil {
		a.s.log.Warn("reading the energy meter failed", "err", err)
		return
	}
	kwh := v - start.Float64
	if v < start.Float64 { // a meter that was reset counts from zero
		kwh = v
	}
	var cents any
	if cfg.CentsPerKWh != nil {
		cents = int64(kwh**cfg.CentsPerKWh + 0.5)
	}
	a.s.db.Exec("UPDATE prints SET energy_kwh = ?, energy_cents = ? WHERE id = ?", kwh, cents, id)
}

func (a *archive) remove(id int64) bool {
	a.s.photos.removeAll(id)
	os.Remove(a.filePath(id))
	os.Remove(a.thumbnailPath(id))
	res, err := a.s.db.Exec("DELETE FROM prints WHERE id = ?", id)
	if err != nil {
		return false
	}
	n, _ := res.RowsAffected()
	return n > 0
}

// idle waits for background archive work (tests).
func (a *archive) idle() { a.pending.Wait() }

// ---------- photos ----------

var photoExt = map[string]string{"image/jpeg": "jpg", "image/png": "png", "image/webp": "webp"}

var FailureReasons = []string{"adhesion", "spaghetti", "clog", "layer-shift", "warping", "filament", "power", "cancelled", "other"}

type PrintPhoto struct {
	ID        int64  `json:"id"`
	Type      string `json:"type"`
	Source    string `json:"source"` // camera | upload
	CreatedAt int64  `json:"createdAt"`
}

type photos struct {
	db  *sql.DB
	dir string
}

func (p *photos) path(id int64, typ string) string {
	return filepath.Join(p.dir, fmt.Sprintf("%d.%s", id, photoExt[typ]))
}

func (p *photos) list(printID int64) []PrintPhoto {
	out := []PrintPhoto{}
	rows, err := p.db.Query("SELECT id, type, source, created_at FROM print_photos WHERE print_id = ? ORDER BY created_at", printID)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var ph PrintPhoto
		if rows.Scan(&ph.ID, &ph.Type, &ph.Source, &ph.CreatedAt) == nil {
			out = append(out, ph)
		}
	}
	return out
}

func (p *photos) get(id int64) (printID int64, typ string, ok bool) {
	ok = p.db.QueryRow("SELECT print_id, type FROM print_photos WHERE id = ?", id).Scan(&printID, &typ) == nil
	return
}

func (p *photos) add(printID int64, typ, source string, data []byte) (int64, error) {
	if _, ok := photoExt[typ]; !ok {
		return 0, fmt.Errorf("unsupported")
	}
	res, err := p.db.Exec("INSERT INTO print_photos (print_id, type, source, created_at) VALUES (?, ?, ?, ?)", printID, typ, source, time.Now().UnixMilli())
	if err != nil {
		return 0, err
	}
	id, _ := res.LastInsertId()
	return id, os.WriteFile(p.path(id, typ), data, 0o600)
}

func (p *photos) remove(id int64) bool {
	_, typ, ok := p.get(id)
	if !ok {
		return false
	}
	os.Remove(p.path(id, typ))
	p.db.Exec("DELETE FROM print_photos WHERE id = ?", id)
	return true
}

func (p *photos) removeAll(printID int64) {
	for _, ph := range p.list(printID) {
		os.Remove(p.path(ph.ID, ph.Type))
	}
}

func baseName(job string) string { return strings.TrimSpace(ext3mf.ReplaceAllString(job, "")) }

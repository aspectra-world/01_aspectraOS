package printing

import (
	"errors"
	"io"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
)

type route func(pattern string, admin bool, fn hf)
type okFn func(w http.ResponseWriter, v any) error

func safeFile(name string) string { return unsafeName.ReplaceAllString(baseName(name), "_") }

// ---------- archive, stats, photos ----------

func (s *Service) archiveRoutes(h route, ok okFn) {
	filter := func(r *http.Request) (ArchiveFilter, int, int, error) {
		q := r.URL.Query()
		f := ArchiveFilter{Q: q.Get("q"), Result: q.Get("result"), Outcome: q.Get("outcome"), Tag: q.Get("tag"), FailureReason: q.Get("failureReason")}
		if len(f.Q) > 100 || len(f.Tag) > 40 ||
			(f.Result != "" && !slices.Contains([]string{"finished", "failed", "stopped"}, f.Result)) ||
			(f.Outcome != "" && f.Outcome != "good" && f.Outcome != "reject") ||
			(f.FailureReason != "" && !slices.Contains(FailureReasons, f.FailureReason)) {
			return f, 0, 0, fail(400, "ungültiger Filter")
		}
		if d := q.Get("day"); d != "" {
			if !dayRe.MatchString(d) {
				return f, 0, 0, fail(400, "ungültiger Tag")
			}
			t, _ := time.ParseInLocation("2006-01-02", d, time.Local)
			f.From, f.To = t.UnixMilli(), t.AddDate(0, 0, 1).UnixMilli()
		}
		limit, offset := 50, 0
		if v, err := strconv.Atoi(q.Get("limit")); err == nil {
			limit = max(1, min(200, v))
		}
		if v, err := strconv.Atoi(q.Get("offset")); err == nil && v >= 0 {
			offset = v
		}
		return f, limit, offset, nil
	}
	h("GET /prints", false, func(w http.ResponseWriter, r *http.Request) error {
		f, limit, offset, err := filter(r)
		if err != nil {
			return err
		}
		total, list := s.listArchive(f, limit, offset)
		return ok(w, map[string]any{"total": total, "prints": list})
	})
	h("GET /prints.csv", false, func(w http.ResponseWriter, r *http.Request) error {
		f, _, _, err := filter(r)
		if err != nil {
			return err
		}
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="aspectra-printing-archiv.csv"`)
		io.WriteString(w, "\uFEFF"+s.archiveCSV(f)) // BOM: spreadsheets read umlauts as UTF-8
		return nil
	})
	h("GET /stats", false, func(w http.ResponseWriter, r *http.Request) error {
		rng := r.URL.Query().Get("range")
		if rng == "" {
			rng = "30"
		}
		if !slices.Contains([]string{"30", "90", "365", "all"}, rng) {
			return fail(400, "ungültiger Zeitraum")
		}
		return ok(w, s.stats(rng))
	})
	h("GET /stats/calendar", false, func(w http.ResponseWriter, r *http.Request) error { return ok(w, s.calendar()) })
	h("GET /tags", false, func(w http.ResponseWriter, r *http.Request) error { return ok(w, s.tags()) })

	print := func(r *http.Request) (*ArchivedPrint, error) {
		id, err := pathID(r)
		if err != nil {
			return nil, err
		}
		p := s.getPrint(id)
		if p == nil {
			return nil, fail(404, "Druck nicht gefunden")
		}
		return p, nil
	}
	h("GET /prints/{id}", false, func(w http.ResponseWriter, r *http.Request) error {
		p, err := print(r)
		if err != nil {
			return err
		}
		return ok(w, p)
	})
	h("PUT /prints/{id}", true, func(w http.ResponseWriter, r *http.Request) error {
		p, err := print(r)
		if err != nil {
			return err
		}
		var in struct {
			Outcome       *string   `json:"outcome"`
			SetOutcome    bool      `json:"-"`
			Notes         *string   `json:"notes"`
			Tags          *[]string `json:"tags"`
			FailureReason *string   `json:"failureReason"`
		}
		raw := map[string]any{}
		body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<16))
		if decodeJSON(body, &raw) != nil || decodeJSON(body, &in) != nil {
			return fail(400, "ungültige Anfrage")
		}
		if _, has := raw["outcome"]; has {
			if in.Outcome != nil && *in.Outcome != "good" && *in.Outcome != "reject" {
				return fail(400, "ungültige Bewertung")
			}
			s.db.Exec("UPDATE prints SET outcome = ? WHERE id = ?", in.Outcome, p.ID)
		}
		if _, has := raw["failureReason"]; has {
			if in.FailureReason != nil && !slices.Contains(FailureReasons, *in.FailureReason) {
				return fail(400, "ungültiger Fehlergrund")
			}
			s.db.Exec("UPDATE prints SET failure_reason = ? WHERE id = ?", in.FailureReason, p.ID)
		}
		if in.Notes != nil {
			if len(*in.Notes) > 2000 {
				return fail(400, "Notiz zu lang")
			}
			s.db.Exec("UPDATE prints SET notes = ? WHERE id = ?", *in.Notes, p.ID)
		}
		if in.Tags != nil {
			if len(*in.Tags) > 20 {
				return fail(400, "höchstens 20 Schlagwörter")
			}
			s.db.Exec("DELETE FROM print_tags WHERE print_id = ?", p.ID)
			for _, t := range *in.Tags {
				t = strings.ToLower(strings.TrimSpace(t))
				if t != "" && len(t) <= 40 {
					s.db.Exec("INSERT OR IGNORE INTO print_tags (print_id, tag) VALUES (?, ?)", p.ID, t)
				}
			}
		}
		return ok(w, s.getPrint(p.ID))
	})
	h("DELETE /prints/{id}", true, func(w http.ResponseWriter, r *http.Request) error {
		id, err := pathID(r)
		if err != nil {
			return err
		}
		if !s.archive.remove(id) {
			return fail(404, "Druck nicht gefunden")
		}
		return ok(w, map[string]bool{"ok": true})
	})
	h("GET /prints/{id}/thumbnail", false, func(w http.ResponseWriter, r *http.Request) error {
		id, err := pathID(r)
		if err != nil {
			return err
		}
		return serveFile(w, s.archive.thumbnailPath(id), "image/png", "")
	})
	h("GET /prints/{id}/file", false, func(w http.ResponseWriter, r *http.Request) error {
		p, err := print(r)
		if err != nil {
			return err
		}
		return serveFile(w, s.archive.filePath(p.ID), "model/3mf", `attachment; filename="`+safeFile(p.Job)+`.3mf"`)
	})
	h("GET /prints/{id}/photos", false, func(w http.ResponseWriter, r *http.Request) error {
		id, err := pathID(r)
		if err != nil {
			return err
		}
		return ok(w, s.photos.list(id))
	})
	h("POST /prints/{id}/photos", true, func(w http.ResponseWriter, r *http.Request) error {
		p, err := print(r)
		if err != nil {
			return err
		}
		typ := strings.TrimSpace(strings.Split(r.Header.Get("Content-Type"), ";")[0])
		if _, okt := photoExt[typ]; !okt {
			return fail(415, "Bitte JPEG, PNG oder WebP")
		}
		data, err := io.ReadAll(io.LimitReader(r.Body, 15<<20+1))
		if err != nil || len(data) > 15<<20 {
			return fail(413, "Bild zu groß (max. 15 MB)")
		}
		if _, err := s.photos.add(p.ID, typ, "upload", data); err != nil {
			return err
		}
		writeJSON(w, 201, s.photos.list(p.ID))
		return nil
	})
	h("GET /photos/{id}", false, func(w http.ResponseWriter, r *http.Request) error {
		id, err := pathID(r)
		if err != nil {
			return err
		}
		_, typ, found := s.photos.get(id)
		if !found {
			return fail(404, "nicht gefunden")
		}
		return serveFile(w, s.photos.path(id, typ), typ, "")
	})
	h("DELETE /photos/{id}", true, func(w http.ResponseWriter, r *http.Request) error {
		id, err := pathID(r)
		if err != nil {
			return err
		}
		if !s.photos.remove(id) {
			return fail(404, "nicht gefunden")
		}
		return ok(w, map[string]bool{"ok": true})
	})
	h("POST /prints/{id}/reprint", true, func(w http.ResponseWriter, r *http.Request) error {
		p, err := print(r)
		if err != nil {
			return err
		}
		file, err := os.ReadFile(s.archive.filePath(p.ID))
		if err != nil {
			return fail(404, "Die Druckdatei liegt nicht im Archiv")
		}
		target := p.PrinterID
		if target == nil {
			if f := s.Printers.First(); f != nil {
				target = &f.ID
			}
		}
		if target == nil {
			return fail(409, "printer-offline")
		}
		if pr := s.Printers.Get(*target); pr != nil && pr.Source == "cloud" {
			if err := s.sendToPrinter(*target, file, p.Job); err != nil {
				return startFail(err)
			}
			writeJSON(w, 202, map[string]any{"ok": true, "copied": true})
			return nil
		}
		mapping, err := s.startPrint(*target, file, plateOf(p.GcodeFile), p.Job)
		if err != nil {
			return startFail(err)
		}
		writeJSON(w, 202, map[string]any{"ok": true, "mapping": mapping})
		return nil
	})
}

func startFail(err error) error {
	var se *StartError
	if errors.As(err, &se) {
		if se.Problem == "upload" {
			return fail(502, "upload")
		}
		return fail(409, se.Problem)
	}
	return err
}

// ---------- library, queue, spools, maintenance ----------

func (s *Service) libraryRoutes(h route, ok okFn) {
	h("GET /library", false, func(w http.ResponseWriter, r *http.Request) error { return ok(w, s.library.list()) })
	h("POST /library", true, func(w http.ResponseWriter, r *http.Request) error {
		name := strings.TrimSpace(r.URL.Query().Get("name"))
		data, err := io.ReadAll(io.LimitReader(r.Body, maxPrintFile+1))
		if name == "" || err != nil || len(data) == 0 {
			return fail(400, "Datei fehlt")
		}
		if len(data) > maxPrintFile {
			return fail(413, "Datei zu groß (max. 200 MB)")
		}
		f, err := s.library.add(name, data)
		if errors.Is(err, ErrNot3MF) {
			return fail(400, "not-3mf")
		}
		if err != nil {
			return err
		}
		writeJSON(w, 201, f)
		return nil
	})
	h("PUT /library/{id}", true, func(w http.ResponseWriter, r *http.Request) error {
		id, err := pathID(r)
		if err != nil {
			return err
		}
		var in struct{ Name string }
		if err := decodeBody(r, &in); err != nil {
			return err
		}
		in.Name = strings.TrimSpace(in.Name)
		if in.Name == "" || len([]rune(in.Name)) > 120 {
			return fail(400, "Name: 1–120 Zeichen")
		}
		res, _ := s.db.Exec("UPDATE library SET name = ? WHERE id = ?", in.Name, id)
		if n, _ := res.RowsAffected(); n == 0 {
			return fail(404, "nicht gefunden")
		}
		return ok(w, s.library.get(id))
	})
	h("DELETE /library/{id}", true, func(w http.ResponseWriter, r *http.Request) error {
		id, err := pathID(r)
		if err != nil {
			return err
		}
		if !s.library.remove(id) {
			return fail(404, "nicht gefunden")
		}
		return ok(w, map[string]bool{"ok": true})
	})
	h("GET /library/{id}/thumbnail", false, func(w http.ResponseWriter, r *http.Request) error {
		id, err := pathID(r)
		if err != nil {
			return err
		}
		plate, _ := strconv.Atoi(r.URL.Query().Get("plate"))
		return serveFile(w, s.library.thumbPath(id, max(1, plate)), "image/png", "")
	})
	h("GET /library/{id}/file", false, func(w http.ResponseWriter, r *http.Request) error {
		id, err := pathID(r)
		if err != nil {
			return err
		}
		f := s.library.get(id)
		if f == nil {
			return fail(404, "nicht gefunden")
		}
		return serveFile(w, s.library.filePath(id), "model/3mf", `attachment; filename="`+safeFile(f.Name)+`.3mf"`)
	})
	h("POST /library/{id}/print", true, func(w http.ResponseWriter, r *http.Request) error {
		id, err := pathID(r)
		if err != nil {
			return err
		}
		var in struct{ Plate int }
		decodeBody(r, &in)
		f := s.library.get(id)
		if f == nil {
			return fail(404, "nicht gefunden")
		}
		p := s.Printers.First()
		if p == nil {
			return fail(409, "printer-offline")
		}
		data, err := os.ReadFile(s.library.filePath(id))
		if err != nil {
			return fail(404, "Datei fehlt")
		}
		if p.Source == "cloud" {
			if err := s.sendToPrinter(p.ID, data, f.Name); err != nil {
				return startFail(err)
			}
			writeJSON(w, 202, map[string]bool{"ok": true, "copied": true})
			return nil
		}
		if _, err := s.startPrint(p.ID, data, max(1, in.Plate), f.Name); err != nil {
			return startFail(err)
		}
		writeJSON(w, 202, map[string]bool{"ok": true})
		return nil
	})

	queueView := func() map[string]any {
		free := false
		if p := s.Printers.First(); p != nil {
			sn := s.Printers.Snapshot(p.ID)
			free = sn != nil && sn.Connection == "online" && !isBusy(sn)
		}
		return map[string]any{"items": listQueue(s.db), "printerFree": free}
	}
	h("GET /queue", false, func(w http.ResponseWriter, r *http.Request) error { return ok(w, queueView()) })
	h("GET /queue/supply", false, func(w http.ResponseWriter, r *http.Request) error {
		return ok(w, map[string]any{"state": "ok", "supplies": s.supply()})
	})
	h("POST /queue", true, func(w http.ResponseWriter, r *http.Request) error {
		var in struct {
			Source string `json:"source"`
			ID     int64  `json:"id"`
			Plate  int    `json:"plate"`
		}
		if err := decodeBody(r, &in); err != nil {
			return err
		}
		if in.Plate < 1 || in.Plate > 64 {
			in.Plate = 1
		}
		var name string
		switch in.Source {
		case "library":
			if f := s.library.get(in.ID); f != nil {
				name = f.Name
			}
		case "archive":
			if _, err := os.Stat(s.archive.filePath(in.ID)); err == nil {
				s.db.QueryRow("SELECT job FROM prints WHERE id = ?", in.ID).Scan(&name)
			}
		default:
			return fail(400, "ungültige Quelle")
		}
		if name == "" {
			return fail(404, "nicht gefunden")
		}
		addToQueue(s.db, in.Source, in.ID, in.Plate, baseName(name))
		writeJSON(w, 201, queueView())
		return nil
	})
	h("PUT /queue/order", true, func(w http.ResponseWriter, r *http.Request) error {
		var in struct{ IDs []int64 }
		if err := decodeBody(r, &in); err != nil || len(in.IDs) > 500 {
			return fail(400, "ungültige Reihenfolge")
		}
		reorderQueue(s.db, in.IDs)
		return ok(w, queueView())
	})
	h("DELETE /queue/{id}", true, func(w http.ResponseWriter, r *http.Request) error {
		id, err := pathID(r)
		if err != nil {
			return err
		}
		res, _ := s.db.Exec("DELETE FROM queue WHERE id = ?", id)
		if n, _ := res.RowsAffected(); n == 0 {
			return fail(404, "nicht gefunden")
		}
		return ok(w, queueView())
	})
	h("POST /queue/{id}/retry", true, func(w http.ResponseWriter, r *http.Request) error {
		id, err := pathID(r)
		if err != nil {
			return err
		}
		res, _ := s.db.Exec("UPDATE queue SET state = 'waiting', error = NULL WHERE id = ? AND state = 'failed'", id)
		if n, _ := res.RowsAffected(); n == 0 {
			return fail(404, "nicht gefunden")
		}
		return ok(w, queueView())
	})
	// "plate is free": the first waiting entry starts. Nothing starts without this click.
	h("POST /queue/next", true, func(w http.ResponseWriter, r *http.Request) error {
		var in struct {
			PlateCleared bool `json:"plateCleared"`
		}
		if err := decodeBody(r, &in); err != nil || !in.PlateCleared {
			return fail(400, "Bitte bestätigen, dass das Druckbett frei ist")
		}
		item := nextWaiting(s.db)
		p := s.Printers.First()
		if item == nil {
			return fail(409, "queue-empty")
		}
		if p == nil {
			return fail(409, "printer-offline")
		}
		var data []byte
		plate := item.Plate
		if item.Source == "library" {
			data, _ = os.ReadFile(s.library.filePath(item.RefID))
		} else {
			data, _ = os.ReadFile(s.archive.filePath(item.RefID))
			var g string
			s.db.QueryRow("SELECT gcode_file FROM prints WHERE id = ?", item.RefID).Scan(&g)
			plate = plateOf(g)
		}
		if data == nil {
			msg := "Die Datei gibt es nicht mehr."
			markQueue(s.db, item.ID, "failed", &msg)
			writeJSON(w, 410, map[string]any{"error": "gone", "items": listQueue(s.db)})
			return nil
		}
		if _, err := s.startPrint(p.ID, data, plate, item.Name); err != nil {
			var se *StartError
			if errors.As(err, &se) && se.Problem == "upload" {
				msg := "Die Datei kam nicht auf den Drucker."
				markQueue(s.db, item.ID, "failed", &msg)
			}
			return startFail(err) // busy or offline: the entry stays first and waits
		}
		markQueue(s.db, item.ID, "started", nil)
		writeJSON(w, 202, queueView())
		return nil
	})

	// spools
	h("GET /spools", false, func(w http.ResponseWriter, r *http.Request) error { return ok(w, s.spools.list()) })
	saveSpool := func(w http.ResponseWriter, r *http.Request, id int64) error {
		var in SpoolInput
		if err := decodeBody(r, &in); err != nil {
			return err
		}
		nid, err := s.spools.save(in, id)
		if errors.Is(err, errNotFound) {
			return fail(404, "Spule nicht gefunden")
		}
		if err != nil {
			return fail(400, err.Error())
		}
		writeJSON(w, map[bool]int{true: 201, false: 200}[id == 0], s.spools.get(nid))
		return nil
	}
	h("POST /spools", true, func(w http.ResponseWriter, r *http.Request) error { return saveSpool(w, r, 0) })
	h("PUT /spools/{id}", true, func(w http.ResponseWriter, r *http.Request) error {
		id, err := pathID(r)
		if err != nil {
			return err
		}
		return saveSpool(w, r, id)
	})
	h("DELETE /spools/{id}", true, func(w http.ResponseWriter, r *http.Request) error {
		id, err := pathID(r)
		if err != nil {
			return err
		}
		if !s.spools.remove(id) {
			return fail(404, "Spule nicht gefunden")
		}
		return ok(w, map[string]bool{"ok": true})
	})

	// maintenance
	h("GET /maintenance", false, func(w http.ResponseWriter, r *http.Request) error {
		ps := []map[string]any{}
		for _, p := range s.Printers.List() {
			ps = append(ps, map[string]any{"id": p.ID, "name": p.Name, "hours": printHours(s.db, p.ID), "plan": planFor(p.Serial)})
		}
		return ok(w, map[string]any{"printers": ps, "tasks": listMaintenance(s.db)})
	})
	type taskIn struct {
		PrinterID  int64    `json:"printerId"`
		Name       string   `json:"name"`
		EveryHours *float64 `json:"everyHours"`
		EveryDays  *int64   `json:"everyDays"`
		Notes      string   `json:"notes"`
		DoneAt     *int64   `json:"doneAt"` // when it was last done, if not known from here
	}
	readTask := func(r *http.Request) (taskIn, error) {
		var t taskIn
		if err := decodeBody(r, &t); err != nil {
			return t, err
		}
		t.Name = strings.TrimSpace(t.Name)
		switch {
		case t.Name == "" || len([]rune(t.Name)) > 80:
			return t, fail(400, "Name: 1–80 Zeichen")
		case t.EveryHours == nil && t.EveryDays == nil:
			return t, fail(400, "Intervall in Stunden oder Tagen angeben")
		case t.EveryHours != nil && (*t.EveryHours <= 0 || *t.EveryHours > 100000):
			return t, fail(400, "ungültige Stunden")
		case t.EveryDays != nil && (*t.EveryDays <= 0 || *t.EveryDays > 3650):
			return t, fail(400, "ungültige Tage")
		case len(t.Notes) > 2000:
			return t, fail(400, "Notiz zu lang")
		case t.DoneAt != nil && (*t.DoneAt <= 0 || *t.DoneAt > time.Now().UnixMilli()):
			return t, fail(400, "Das Datum liegt in der Zukunft")
		}
		if s.Printers.Get(t.PrinterID) == nil {
			return t, fail(404, "Drucker nicht gefunden")
		}
		return t, nil
	}
	h("POST /maintenance", true, func(w http.ResponseWriter, r *http.Request) error {
		t, err := readTask(r)
		if err != nil {
			return err
		}
		now := time.Now().UnixMilli()
		done := now
		if t.DoneAt != nil {
			done = *t.DoneAt
		}
		s.db.Exec("INSERT INTO maintenance (printer_id, name, every_hours, every_days, done_at, hours_at_done, notes, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)",
			t.PrinterID, t.Name, t.EveryHours, t.EveryDays, done, printHoursAt(s.db, t.PrinterID, done), t.Notes, now)
		writeJSON(w, 201, map[string]any{"tasks": listMaintenance(s.db)})
		return nil
	})
	h("PUT /maintenance/{id}", true, func(w http.ResponseWriter, r *http.Request) error {
		id, err := pathID(r)
		if err != nil {
			return err
		}
		t, err := readTask(r)
		if err != nil {
			return err
		}
		res, _ := s.db.Exec("UPDATE maintenance SET name = ?, every_hours = ?, every_days = ?, notes = ? WHERE id = ?", t.Name, t.EveryHours, t.EveryDays, t.Notes, id)
		if n, _ := res.RowsAffected(); n == 0 {
			return fail(404, "nicht gefunden")
		}
		if t.DoneAt != nil {
			var pid int64
			s.db.QueryRow("SELECT printer_id FROM maintenance WHERE id = ?", id).Scan(&pid)
			s.db.Exec("UPDATE maintenance SET done_at = ?, hours_at_done = ? WHERE id = ?", *t.DoneAt, printHoursAt(s.db, pid, *t.DoneAt), id)
		}
		return ok(w, map[string]any{"tasks": listMaintenance(s.db)})
	})
	h("POST /maintenance/{id}/done", true, func(w http.ResponseWriter, r *http.Request) error {
		id, err := pathID(r)
		if err != nil {
			return err
		}
		if !markDone(s.db, id) {
			return fail(404, "nicht gefunden")
		}
		return ok(w, map[string]any{"tasks": listMaintenance(s.db)})
	})
	h("DELETE /maintenance/{id}", true, func(w http.ResponseWriter, r *http.Request) error {
		id, err := pathID(r)
		if err != nil {
			return err
		}
		res, _ := s.db.Exec("DELETE FROM maintenance WHERE id = ?", id)
		if n, _ := res.RowsAffected(); n == 0 {
			return fail(404, "nicht gefunden")
		}
		return ok(w, map[string]bool{"ok": true})
	})
	h("GET /maintenance/{id}/log", false, func(w http.ResponseWriter, r *http.Request) error {
		id, err := pathID(r)
		if err != nil {
			return err
		}
		out := []map[string]any{}
		rows, err := s.db.Query("SELECT done_at, hours FROM maintenance_log WHERE maintenance_id = ? ORDER BY done_at DESC", id)
		if err == nil {
			defer rows.Close()
			for rows.Next() {
				var at int64
				var hrs float64
				rows.Scan(&at, &hrs)
				out = append(out, map[string]any{"doneAt": at, "hours": hrs})
			}
		}
		return ok(w, out)
	})
	// the ready-made plan for the printer's model
	h("POST /maintenance/plan", true, func(w http.ResponseWriter, r *http.Request) error {
		var in struct {
			PrinterID int64 `json:"printerId"`
		}
		if err := decodeBody(r, &in); err != nil {
			return err
		}
		p := s.Printers.Get(in.PrinterID)
		if p == nil {
			return fail(404, "Drucker nicht gefunden")
		}
		plan := planFor(p.Serial)
		if plan == nil {
			return fail(404, "Für dieses Modell gibt es noch keinen fertigen Plan")
		}
		if err := s.adoptPlan(p, plan); err != nil {
			return err
		}
		return ok(w, map[string]any{"tasks": listMaintenance(s.db)})
	})
}

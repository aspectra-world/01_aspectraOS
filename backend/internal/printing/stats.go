package printing

import (
	"database/sql"
	_ "embed"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
	"time"
)

// ---------- archive list ----------

type PrintFilament struct {
	Material  string  `json:"material"`
	Color     string  `json:"color"`
	Grams     float64 `json:"grams"`
	Slot      *string `json:"slot"`
	SpoolID   *int64  `json:"spoolId"`
	SpoolName string  `json:"spoolName"`
	CostCents *int64  `json:"costCents"`
}

type ArchivedPrint struct {
	ID               int64           `json:"id"`
	PrinterID        *int64          `json:"printerId"`
	Job              string          `json:"job"`
	StartedAt        int64           `json:"startedAt"`
	EndedAt          *int64          `json:"endedAt"`
	Result           *string         `json:"result"`
	Progress         *int64          `json:"progress"`
	Layers           *int64          `json:"layers"`
	EstimatedMinutes *int64          `json:"estimatedMinutes"`
	PredictedSeconds *int64          `json:"predictedSeconds"`
	WeightGrams      *float64        `json:"weightGrams"`
	Outcome          *string         `json:"outcome"` // good | reject
	Notes            string          `json:"notes"`
	FileState        string          `json:"fileState"`
	HasThumbnail     bool            `json:"hasThumbnail"`
	Grams            float64         `json:"grams"`
	CostCents        *int64          `json:"costCents"` // nil when one filament has no price
	EnergyKWh        *float64        `json:"energyKwh"`
	EnergyCents      *int64          `json:"energyCents"`
	Tags             []string        `json:"tags"`
	FailureReason    *string         `json:"failureReason"`
	Runs             int             `json:"runs"`
	Photos           int             `json:"photos"`
	Filaments        []PrintFilament `json:"filaments"`
	GcodeFile        string          `json:"-"`
}

type ArchiveFilter struct {
	Q, Result, Outcome, Tag, FailureReason string
	From, To                               int64
}

func (f ArchiveFilter) where() (string, []any) {
	var parts []string
	var vals []any
	words := strings.Fields(strings.ToLower(f.Q))
	if len(words) > 6 {
		words = words[:6]
	}
	esc := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	for _, w := range words {
		parts = append(parts, `lower(job) LIKE ? ESCAPE '\'`)
		vals = append(vals, "%"+esc.Replace(w)+"%")
	}
	add := func(cond string, v any) { parts = append(parts, cond); vals = append(vals, v) }
	if f.Result != "" {
		add("result = ?", f.Result)
	}
	if f.Outcome != "" {
		add("outcome = ?", f.Outcome)
	}
	if f.Tag != "" {
		add("id IN (SELECT print_id FROM print_tags WHERE tag = ?)", f.Tag)
	}
	if f.FailureReason != "" {
		add("failure_reason = ?", f.FailureReason)
	}
	if f.From > 0 {
		add("started_at >= ?", f.From)
	}
	if f.To > 0 {
		add("started_at < ?", f.To)
	}
	if len(parts) == 0 {
		return "", nil
	}
	return "WHERE " + strings.Join(parts, " AND "), vals
}

const printCols = "id, printer_id, job, gcode_file, started_at, ended_at, result, progress, layers, estimated_minutes, predicted_seconds, weight_grams, outcome, notes, file_state, energy_kwh, energy_cents, failure_reason"

func scanPrint(r interface{ Scan(...any) error }) (ArchivedPrint, error) {
	var p ArchivedPrint
	var pid, ended, prog, layers, est, pred, ecents sql.NullInt64
	var weight, kwh sql.NullFloat64
	var result, outcome, reason sql.NullString
	err := r.Scan(&p.ID, &pid, &p.Job, &p.GcodeFile, &p.StartedAt, &ended, &result, &prog, &layers, &est, &pred, &weight, &outcome, &p.Notes, &p.FileState, &kwh, &ecents, &reason)
	ip := func(n sql.NullInt64) *int64 {
		if !n.Valid {
			return nil
		}
		v := n.Int64
		return &v
	}
	sp := func(n sql.NullString) *string {
		if !n.Valid {
			return nil
		}
		v := n.String
		return &v
	}
	p.PrinterID, p.EndedAt, p.Progress, p.Layers, p.EstimatedMinutes, p.PredictedSeconds, p.EnergyCents = ip(pid), ip(ended), ip(prog), ip(layers), ip(est), ip(pred), ip(ecents)
	p.Result, p.Outcome, p.FailureReason = sp(result), sp(outcome), sp(reason)
	if weight.Valid {
		p.WeightGrams = &weight.Float64
	}
	if kwh.Valid {
		v := math.Round(kwh.Float64*1000) / 1000
		p.EnergyKWh = &v
	}
	return p, err
}

func (s *Service) fill(p *ArchivedPrint) {
	db := s.db
	p.HasThumbnail = s.archive.hasThumbnail(p.ID)
	p.Filaments = []PrintFilament{}
	rows, err := db.Query("SELECT material, color, grams, slot, spool_id, spool_name, cost_cents FROM print_filaments WHERE print_id = ? ORDER BY position", p.ID)
	if err == nil {
		allPriced := true
		var sum int64
		for rows.Next() {
			var f PrintFilament
			var slot sql.NullString
			var spool, cost sql.NullInt64
			if rows.Scan(&f.Material, &f.Color, &f.Grams, &slot, &spool, &f.SpoolName, &cost) != nil {
				continue
			}
			f.Grams = math.Round(f.Grams*10) / 10
			if slot.Valid {
				f.Slot = &slot.String
			}
			if spool.Valid {
				f.SpoolID = &spool.Int64
			}
			if cost.Valid {
				f.CostCents = &cost.Int64
				sum += cost.Int64
			} else {
				allPriced = false
			}
			p.Grams += f.Grams
			p.Filaments = append(p.Filaments, f)
		}
		rows.Close()
		p.Grams = math.Round(p.Grams*10) / 10
		if len(p.Filaments) > 0 && allPriced {
			p.CostCents = &sum
		}
	}
	p.Tags = []string{}
	if trs, err := db.Query("SELECT tag FROM print_tags WHERE print_id = ? ORDER BY tag", p.ID); err == nil {
		for trs.Next() {
			var t string
			trs.Scan(&t)
			p.Tags = append(p.Tags, t)
		}
		trs.Close()
	}
	db.QueryRow("SELECT COUNT(*) FROM prints WHERE lower(job) = lower(?)", p.Job).Scan(&p.Runs)
	db.QueryRow("SELECT COUNT(*) FROM print_photos WHERE print_id = ?", p.ID).Scan(&p.Photos)
}

func (s *Service) listArchive(f ArchiveFilter, limit, offset int) (int, []ArchivedPrint) {
	where, vals := f.where()
	var total int
	s.db.QueryRow("SELECT COUNT(*) FROM prints "+where, vals...).Scan(&total)
	out := []ArchivedPrint{}
	rows, err := s.db.Query("SELECT "+printCols+" FROM prints "+where+" ORDER BY started_at DESC, id DESC LIMIT ? OFFSET ?", append(vals, limit, offset)...)
	if err != nil {
		return total, out
	}
	var list []ArchivedPrint
	for rows.Next() {
		if p, err := scanPrint(rows); err == nil {
			list = append(list, p)
		}
	}
	rows.Close()
	for i := range list {
		s.fill(&list[i])
		out = append(out, list[i])
	}
	return total, out
}

func (s *Service) getPrint(id int64) *ArchivedPrint {
	p, err := scanPrint(s.db.QueryRow("SELECT "+printCols+" FROM prints WHERE id = ?", id))
	if err != nil {
		return nil
	}
	s.fill(&p)
	return &p
}

type TagCount struct {
	Tag   string `json:"tag"`
	Count int    `json:"count"`
}

func (s *Service) tags() []TagCount {
	out := []TagCount{}
	rows, err := s.db.Query("SELECT tag, COUNT(*) FROM print_tags GROUP BY tag ORDER BY COUNT(*) DESC, tag")
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var t TagCount
		rows.Scan(&t.Tag, &t.Count)
		out = append(out, t)
	}
	return out
}

func csvField(v string) string {
	// leading = + - @ would run as a formula in a spreadsheet
	if v != "" && strings.ContainsAny(v[:1], "=+-@") {
		v = "'" + v
	}
	if strings.ContainsAny(v, "\";\n") {
		return `"` + strings.ReplaceAll(v, `"`, `""`) + `"`
	}
	return v
}

// archiveCSV: semicolons and decimal commas, as German spreadsheets expect.
func (s *Service) archiveCSV(f ArchiveFilter) string {
	_, prints := s.listArchive(f, 100000, 0)
	date := func(ms *int64) string {
		if ms == nil {
			return ""
		}
		return time.UnixMilli(*ms).UTC().Format(time.RFC3339)
	}
	dec := func(v *float64) string {
		if v == nil {
			return ""
		}
		return strings.Replace(fmt.Sprint(*v), ".", ",", 1)
	}
	cents := func(c *int64) *float64 {
		if c == nil {
			return nil
		}
		v := float64(*c) / 100
		return &v
	}
	sv := func(p *string) string {
		if p == nil {
			return ""
		}
		return *p
	}
	var b strings.Builder
	rows := [][]string{{"Start", "Ende", "Druck", "Ergebnis", "Fortschritt %", "Bewertung", "Fehlergrund", "Filament g", "Filament €", "Strom kWh", "Strom €", "Material", "Schlagwörter", "Notiz"}}
	for _, p := range prints {
		mats := []string{}
		seen := map[string]bool{}
		for _, f := range p.Filaments {
			if !seen[f.Material] {
				seen[f.Material] = true
				mats = append(mats, f.Material)
			}
		}
		prog := ""
		if p.Progress != nil {
			prog = fmt.Sprint(*p.Progress)
		}
		g := p.Grams
		rows = append(rows, []string{date(&p.StartedAt), date(p.EndedAt), p.Job, sv(p.Result), prog, sv(p.Outcome), sv(p.FailureReason),
			dec(&g), dec(cents(p.CostCents)), dec(p.EnergyKWh), dec(cents(p.EnergyCents)), strings.Join(mats, ", "), strings.Join(p.Tags, ", "), p.Notes})
	}
	for _, r := range rows {
		for i, f := range r {
			if i > 0 {
				b.WriteString(";")
			}
			b.WriteString(csvField(f))
		}
		b.WriteString("\r\n")
	}
	return b.String()
}

// ---------- statistics ----------

func dayKey(ms int64) string { return time.UnixMilli(ms).Local().Format("2006-01-02") }

func bucketOf(ms int64, rng string) string {
	t := time.UnixMilli(ms).Local()
	switch rng {
	case "30":
		return t.Format("2006-01-02")
	case "90":
		wd := (int(t.Weekday()) + 6) % 7
		return t.AddDate(0, 0, -wd).Format("2006-01-02")
	}
	return t.Format("2006-01")
}

type Timeline struct {
	Bucket    string  `json:"bucket"`
	Finished  int     `json:"finished"`
	Failed    int     `json:"failed"`
	Stopped   int     `json:"stopped"`
	Grams     float64 `json:"grams"`
	CostCents int64   `json:"costCents"`
	EnergyKWh float64 `json:"energyKwh"`
}

func (s *Service) stats(rng string) map[string]any {
	now := time.Now().UnixMilli()
	since := int64(0)
	if rng != "all" {
		days := map[string]int64{"30": 30, "90": 90, "365": 365}[rng]
		since = now - days*86_400_000
	}
	type row struct {
		id, started             int64
		ended                   *int64
		job                     string
		result, outcome, reason *string
		predicted               *int64
		kwh                     *float64
		ecents                  *int64
	}
	var prints []row
	rows, err := s.db.Query("SELECT id, job, started_at, ended_at, result, predicted_seconds, outcome, energy_kwh, energy_cents, failure_reason FROM prints WHERE started_at >= ? ORDER BY started_at", since)
	if err == nil {
		for rows.Next() {
			var r row
			var ended, pred, ec sql.NullInt64
			var res, out, rea sql.NullString
			var kwh sql.NullFloat64
			if rows.Scan(&r.id, &r.job, &r.started, &ended, &res, &pred, &out, &kwh, &ec, &rea) != nil {
				continue
			}
			if ended.Valid {
				r.ended = &ended.Int64
			}
			if pred.Valid {
				r.predicted = &pred.Int64
			}
			if ec.Valid {
				r.ecents = &ec.Int64
			}
			if kwh.Valid {
				r.kwh = &kwh.Float64
			}
			if res.Valid {
				r.result = &res.String
			}
			if out.Valid {
				r.outcome = &out.String
			}
			if rea.Valid {
				r.reason = &rea.String
			}
			prints = append(prints, r)
		}
		rows.Close()
	}
	type fil struct {
		pid           int64
		material, col string
		grams         float64
		cost          *int64
	}
	var fils []fil
	if frs, err := s.db.Query("SELECT f.print_id, f.material, f.color, f.grams, f.cost_cents FROM print_filaments f JOIN prints p ON p.id = f.print_id WHERE p.started_at >= ?", since); err == nil {
		for frs.Next() {
			var f fil
			var c sql.NullInt64
			if frs.Scan(&f.pid, &f.material, &f.col, &f.grams, &c) == nil {
				if c.Valid {
					f.cost = &c.Int64
				}
				fils = append(fils, f)
			}
		}
		frs.Close()
	}
	byPrint := map[int64][]fil{}
	for _, f := range fils {
		byPrint[f.pid] = append(byPrint[f.pid], f)
	}
	costOf := func(id int64) *int64 {
		l := byPrint[id]
		if len(l) == 0 {
			return nil
		}
		var sum int64
		for _, f := range l {
			if f.cost == nil {
				return nil
			}
			sum += *f.cost
		}
		return &sum
	}
	gramsOf := func(id int64) float64 {
		g := 0.0
		for _, f := range byPrint[id] {
			g += f.grams
		}
		return g
	}
	is := func(p *string, v string) bool { return p != nil && *p == v }
	var endedN, finished, failed, stopped, good, reject, metered, unexplained int
	var seconds, totalGrams, kwh float64
	var ecents int64
	for _, p := range prints {
		if p.result != nil && p.ended != nil {
			endedN++
			seconds += float64(*p.ended-p.started) / 1000
		}
		switch {
		case is(p.result, "finished"):
			finished++
		case is(p.result, "failed"):
			failed++
		case is(p.result, "stopped"):
			stopped++
		}
		if is(p.outcome, "good") {
			good++
		}
		if is(p.outcome, "reject") {
			reject++
		}
		if p.kwh != nil {
			kwh += *p.kwh
			metered++
		}
		if p.ecents != nil {
			ecents += *p.ecents
		}
		if (is(p.result, "failed") || is(p.result, "stopped")) && p.reason == nil {
			unexplained++
		}
	}
	type matT struct {
		Material  string `json:"material"`
		Grams     int    `json:"grams"`
		CostCents int64  `json:"costCents"`
	}
	type colT struct {
		Material string `json:"material"`
		Color    string `json:"color"`
		Grams    int    `json:"grams"`
	}
	mats := map[string]*struct {
		g float64
		c int64
	}{}
	cols := map[string]*colT{}
	colG := map[string]float64{}
	for _, f := range fils {
		totalGrams += f.grams
		m := mats[f.material]
		if m == nil {
			m = &struct {
				g float64
				c int64
			}{}
			mats[f.material] = m
		}
		m.g += f.grams
		if f.cost != nil {
			m.c += *f.cost
		}
		k := f.material + " " + f.col
		if cols[k] == nil {
			cols[k] = &colT{Material: f.material, Color: f.col}
		}
		colG[k] += f.grams
	}
	matList := []matT{}
	for k, v := range mats {
		matList = append(matList, matT{k, int(math.Round(v.g)), v.c})
	}
	sort.Slice(matList, func(i, j int) bool { return matList[i].Grams > matList[j].Grams })
	colList := []colT{}
	for k, c := range cols {
		c.Grams = int(math.Round(colG[k]))
		colList = append(colList, *c)
	}
	sort.Slice(colList, func(i, j int) bool { return colList[i].Grams > colList[j].Grams })
	if len(colList) > 8 {
		colList = colList[:8]
	}
	// timeline with every bucket from the start of the range, so empty days show as empty
	first := since
	if rng == "all" {
		first = now
		if len(prints) > 0 {
			first = prints[0].started
		}
	}
	tl := []Timeline{}
	idx := map[string]int{}
	last := bucketOf(now, rng)
	for t := time.UnixMilli(first).Local(); ; t = t.AddDate(0, 0, 1) {
		k := bucketOf(t.UnixMilli(), rng)
		if k > last {
			break
		}
		if _, ok := idx[k]; !ok {
			idx[k] = len(tl)
			tl = append(tl, Timeline{Bucket: k})
		}
	}
	for _, p := range prints {
		i, ok := idx[bucketOf(p.started, rng)]
		if !ok {
			continue
		}
		e := &tl[i]
		switch {
		case is(p.result, "finished"):
			e.Finished++
		case is(p.result, "failed"):
			e.Failed++
		case is(p.result, "stopped"):
			e.Stopped++
		}
		e.Grams += gramsOf(p.id)
		if c := costOf(p.id); c != nil {
			e.CostCents += *c
		}
		if p.kwh != nil {
			e.EnergyKWh += *p.kwh
		}
	}
	for i := range tl {
		tl[i].Grams = math.Round(tl[i].Grams)
		tl[i].EnergyKWh = math.Round(tl[i].EnergyKWh*100) / 100
	}
	reasons := map[string]int{}
	type nameT struct {
		Job    string `json:"job"`
		Count  int    `json:"count"`
		Failed int    `json:"failed"`
	}
	names := map[string]*nameT{}
	for _, p := range prints {
		if p.reason != nil {
			reasons[*p.reason]++
		}
		key := strings.ToLower(baseName(p.job))
		if names[key] == nil {
			names[key] = &nameT{Job: baseName(p.job)}
		}
		names[key].Count++
		if is(p.result, "failed") {
			names[key].Failed++
		}
	}
	type reasonT struct {
		Reason string `json:"reason"`
		Count  int    `json:"count"`
	}
	reasonList := []reasonT{}
	for k, v := range reasons {
		reasonList = append(reasonList, reasonT{k, v})
	}
	sort.Slice(reasonList, func(i, j int) bool { return reasonList[i].Count > reasonList[j].Count })
	most := []nameT{}
	for _, n := range names {
		if n.Count > 1 {
			most = append(most, *n)
		}
	}
	sort.Slice(most, func(i, j int) bool { return most[i].Count > most[j].Count })
	if len(most) > 5 {
		most = most[:5]
	}
	var ratios []float64
	for _, p := range prints {
		if is(p.result, "finished") && p.ended != nil && p.predicted != nil && *p.predicted > 0 {
			ratios = append(ratios, float64(*p.ended-p.started)/1000/float64(*p.predicted))
		}
	}
	var estimate any
	if len(ratios) > 0 {
		sort.Float64s(ratios)
		estimate = map[string]any{"prints": len(ratios), "median": ratios[len(ratios)/2]}
	}
	type costT struct {
		ID        int64  `json:"id"`
		Job       string `json:"job"`
		StartedAt int64  `json:"startedAt"`
		CostCents int64  `json:"costCents"`
	}
	costs := []costT{}
	var costSum int64
	for _, p := range prints {
		if c := costOf(p.id); c != nil {
			costs = append(costs, costT{p.id, p.job, p.started, *c})
			costSum += *c
		}
	}
	priced := len(costs)
	sort.Slice(costs, func(i, j int) bool { return costs[i].CostCents > costs[j].CostCents })
	if len(costs) > 5 {
		costs = costs[:5]
	}
	var success any
	if endedN > 0 {
		success = float64(finished) / float64(endedN)
	}
	return map[string]any{
		"range": rng, "prints": len(prints), "finished": finished, "failed": failed, "stopped": stopped, "successRate": success,
		"hours": math.Round(seconds/3600*10) / 10, "grams": math.Round(totalGrams), "costCents": costSum, "pricedPrints": priced,
		"energyKwh": math.Round(kwh*100) / 100, "energyCents": ecents, "meteredPrints": metered, "good": good, "reject": reject,
		"materials": matList, "colors": colList, "timeline": tl, "failureReasons": reasonList, "unexplained": unexplained,
		"mostPrinted": most, "estimate": estimate, "expensive": costs,
	}
}

// calendar: prints per day over the last 53 weeks (weeks from Monday), with streaks.
func (s *Service) calendar() map[string]any {
	now := time.Now().Local()
	start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local)
	start = start.AddDate(0, 0, -((int(start.Weekday())+6)%7)-52*7)
	type day struct {
		Day      string  `json:"day"`
		Prints   int     `json:"prints"`
		Finished int     `json:"finished"`
		Failed   int     `json:"failed"`
		Hours    float64 `json:"hours"`
	}
	days := []day{}
	idx := map[string]int{}
	for t := start; !t.After(now); t = t.AddDate(0, 0, 1) {
		k := t.Format("2006-01-02")
		idx[k] = len(days)
		days = append(days, day{Day: k})
	}
	rows, err := s.db.Query("SELECT started_at, ended_at, result FROM prints WHERE started_at >= ?", start.UnixMilli())
	if err == nil {
		for rows.Next() {
			var st int64
			var en sql.NullInt64
			var res sql.NullString
			if rows.Scan(&st, &en, &res) != nil {
				continue
			}
			i, ok := idx[dayKey(st)]
			if !ok {
				continue
			}
			days[i].Prints++
			if res.String == "finished" {
				days[i].Finished++
			}
			if res.String == "failed" {
				days[i].Failed++
			}
			if en.Valid {
				days[i].Hours += float64(en.Int64-st) / 3_600_000
			}
		}
		rows.Close()
	}
	total, activeDays, longest, run, current := 0, 0, 0, 0, 0
	for i := range days {
		days[i].Hours = math.Round(days[i].Hours*10) / 10
		total += days[i].Prints
		if days[i].Prints > 0 {
			activeDays++
			run++
		} else {
			run = 0
		}
		longest = max(longest, run)
	}
	for i := len(days) - 1; i >= 0; i-- {
		if days[i].Prints > 0 {
			current++
		} else if i != len(days)-1 { // today without a print does not end yesterday's run
			break
		}
	}
	return map[string]any{"from": start.Format("2006-01-02"), "days": days, "total": total, "activeDays": activeDays, "longestStreak": longest, "currentStreak": current}
}

// ---------- printer errors (HMS) ----------

// extraTexts for codes Bambu's A1 list does not have.
var extraTexts = map[string]string{
	// newer firmware (P2S/H2, A1/P1 ≥ 01.08.05) refuses LAN commands without developer mode
	"0500050000010007": "Der Drucker hat den Befehl abgelehnt („MQTT command verification failed“). Am Drucker unter Einstellungen → WLAN den LAN-Modus und den Entwicklermodus einschalten.",
	"07008012":         "Die AMS-Zuordnung passt nicht zur Druckdatei.",
	"05004002":         "Dateipfad oder -name wird vom Drucker nicht unterstützt.",
}

//go:embed hms_de.json
var hmsJSON []byte
var hmsTexts map[string]string

func init() { json.Unmarshal(hmsJSON, &hmsTexts) }

type ErrorText struct {
	Code string  `json:"code"`
	Text *string `json:"text"` // Bambu Lab's German description; nil if unknown
	Help *string `json:"help"` // Bambu's help page (HMS codes only)
}

func describeError(code string) ErrorText {
	key := strings.ToUpper(strings.ReplaceAll(code, "_", ""))
	e := ErrorText{Code: code}
	if t, ok := extraTexts[key]; ok { // ours first: they say what to do on the printer
		e.Text = &t
	} else if t, ok := hmsTexts[key]; ok {
		e.Text = &t
	}
	if len(key) == 16 {
		h := "https://e.bambulab.com/index.php?e=" + key + "&s=device_hms&lang=de"
		e.Help = &h
	}
	return e
}

// recordErrors opens new codes, keeps open ones alive, closes those gone.
func (s *Service) recordErrors(printerID int64, snap Snapshot) {
	if snap.Status == nil {
		return
	}
	now := time.Now().UnixMilli()
	type openE struct {
		id   int64
		code string
	}
	var open []openE
	rows, err := s.db.Query("SELECT id, code FROM printer_errors WHERE printer_id = ? AND cleared_at IS NULL", printerID)
	if err != nil {
		return
	}
	for rows.Next() {
		var o openE
		rows.Scan(&o.id, &o.code)
		open = append(open, o)
	}
	rows.Close()
	var running sql.NullInt64
	s.db.QueryRow("SELECT id FROM prints WHERE printer_id = ? AND ended_at IS NULL ORDER BY id DESC", printerID).Scan(&running)
	current := map[string]bool{}
	for _, code := range snap.Status.Errors {
		current[code] = true
		found := false
		for _, o := range open {
			if o.code == code {
				s.db.Exec("UPDATE printer_errors SET last_seen = ? WHERE id = ?", now, o.id)
				found = true
			}
		}
		if !found {
			var pr any
			if running.Valid {
				pr = running.Int64
			}
			s.db.Exec("INSERT INTO printer_errors (printer_id, code, first_seen, last_seen, print_id) VALUES (?, ?, ?, ?, ?)", printerID, code, now, now, pr)
		}
	}
	for _, o := range open {
		if !current[o.code] {
			s.db.Exec("UPDATE printer_errors SET cleared_at = ? WHERE id = ?", now, o.id)
		}
	}
}

type PrinterError struct {
	ErrorText
	ID        int64   `json:"id"`
	FirstSeen int64   `json:"firstSeen"`
	LastSeen  int64   `json:"lastSeen"`
	ClearedAt *int64  `json:"clearedAt"`
	PrintID   *int64  `json:"printId"`
	Job       *string `json:"job"`
}

func (s *Service) listErrors(printerID int64) []PrinterError {
	out := []PrinterError{}
	rows, err := s.db.Query(`SELECT e.id, e.code, e.first_seen, e.last_seen, e.cleared_at, e.print_id, p.job FROM printer_errors e LEFT JOIN prints p ON p.id = e.print_id
		WHERE e.printer_id = ? ORDER BY e.first_seen DESC LIMIT 50`, printerID)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var e PrinterError
		var code string
		var cl, pid sql.NullInt64
		var job sql.NullString
		if rows.Scan(&e.ID, &code, &e.FirstSeen, &e.LastSeen, &cl, &pid, &job) != nil {
			continue
		}
		e.ErrorText = describeError(code)
		if cl.Valid {
			e.ClearedAt = &cl.Int64
		}
		if pid.Valid {
			e.PrintID = &pid.Int64
		}
		if job.Valid {
			e.Job = &job.String
		}
		out = append(out, e)
	}
	return out
}

// ---------- temperatures: once a minute while connected, seven days ----------

func (s *Service) sampleTemperatures() {
	now := time.Now().UnixMilli()
	for _, p := range s.Printers.List() {
		sn := s.Printers.Snapshot(p.ID)
		if sn == nil || sn.Connection != "online" || sn.Status == nil {
			continue
		}
		st := sn.Status
		s.db.Exec("INSERT INTO temperatures (printer_id, at, nozzle, nozzle_target, bed, bed_target) VALUES (?, ?, ?, ?, ?, ?)", p.ID, now, st.Nozzle, st.NozzleTarget, st.Bed, st.BedTarget)
	}
	s.db.Exec("DELETE FROM temperatures WHERE at < ?", now-7*86_400_000)
}

type TemperaturePoint struct {
	At           int64    `json:"at"`
	Nozzle       *float64 `json:"nozzle"`
	NozzleTarget *float64 `json:"nozzleTarget"`
	Bed          *float64 `json:"bed"`
	BedTarget    *float64 `json:"bedTarget"`
}

// temperatureHistory averages over equal slots (at most 360 points).
func (s *Service) temperatureHistory(printerID int64, hours int) []TemperaturePoint {
	now := time.Now().UnixMilli()
	since := now - int64(hours)*3_600_000
	slot := max(int64(60_000), int64(math.Ceil(float64(hours)*3_600_000/360)))
	out := []TemperaturePoint{}
	rows, err := s.db.Query(`SELECT CAST((at - ?) / ? AS INTEGER) AS slot, MAX(at), AVG(nozzle), AVG(nozzle_target), AVG(bed), AVG(bed_target)
		FROM temperatures WHERE printer_id = ? AND at >= ? GROUP BY slot ORDER BY slot`, since, slot, printerID, since)
	if err != nil {
		return out
	}
	defer rows.Close()
	r1 := func(n sql.NullFloat64, d float64) *float64 {
		if !n.Valid {
			return nil
		}
		v := math.Round(n.Float64*d) / d
		return &v
	}
	for rows.Next() {
		var sl int64
		var p TemperaturePoint
		var a, b, c, d sql.NullFloat64
		if rows.Scan(&sl, &p.At, &a, &b, &c, &d) == nil {
			p.Nozzle, p.NozzleTarget, p.Bed, p.BedTarget = r1(a, 10), r1(b, 1), r1(c, 10), r1(d, 1)
			out = append(out, p)
		}
	}
	return out
}

var dayRe = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

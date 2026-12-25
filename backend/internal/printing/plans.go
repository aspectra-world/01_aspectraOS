package printing

import (
	"slices"
	"strconv"
	"strings"
	"time"
)

// Ready-made maintenance plans per printer model.

type PlanTask struct {
	Name       string  `json:"name"`
	EveryHours float64 `json:"everyHours,omitempty"`
	EveryDays  int     `json:"everyDays"`
	Notes      string  `json:"notes"`
}

type Plan struct {
	Model string     `json:"model"`
	Wiki  string     `json:"wiki"`
	Tasks []PlanTask `json:"tasks"`
}

// Bambu Lab's maintenance plan for the A1 with fixed intervals
// (wiki.bambulab.com/en/a1/maintenance/basic-maintenance, read 2026-10-25).
var a1Plan = []PlanTask{
	{"Bauteillüfter reinigen", 0, 7, "Luftkanal auf Fremdkörper und Staub prüfen, mit Tuch und Pinzette säubern."},
	{"Hotend-Lüfter reinigen", 0, 7, "Die vier Schrauben unten lösen, das untere Gehäuse öffnen, Luftkanäle auf Fremdkörper und Staub prüfen und säubern."},
	{"X-Schiene reinigen und ölen", 0, 30, "Fäden und Klumpen mit der Pinzette entfernen, mit fusselfreiem Tuch abwischen, neu ölen und den Druckkopf hin und her schieben."},
	{"Y-Schienen reinigen und ölen", 0, 30, "Beide Schienen säubern und abwischen, neu ölen und das Druckbett hin und her schieben."},
	{"Heizblock reinigen", 0, 30, "Silikonsocke abnehmen, Reste am Hotend entfernen, Hotend ausbauen und den Heizblock mit einem in Alkohol getränkten Tuch abwischen. Hitzefeste Handschuhe."},
	{"Gewindespindeln fetten", 0, 90, "Druckkopf zum Abstreifer fahren, Fett auf den Arbeitsbereich beider Spindeln geben, X-Achse von Hand hoch und runter bewegen. Fett, kein Öl."},
	{"Umlenkrolle X ölen", 0, 90, "Abstreifer und linke Abdeckung abnehmen, einen Tropfen Öl zwischen Riemen und Rolle. Druckkopf dabei ganz rechts lassen, sonst kann er von der Schiene rutschen."},
	{"Umlenkrolle Y ölen", 0, 90, "Obere Abdeckung der Y-Achse abnehmen, etwas Öl zwischen Riemen und Rolle geben."},
}

// P2S. Bambu ties the axes to use: X/Y every 3, 2 or 1 months and Z every 5, 4 or 3
// months at under 1, 1–5 or over 5 hours a day (as quoted by third parties, read
// 2026-12-25). Hours or days, whichever comes first, gives the same: 150 h or 90 days,
// 360 h or 150 days. Bambu names no fixed interval for the rest; those are common practice.
var p2sPlan = []PlanTask{
	{"X- und Y-Achse reinigen und ölen", 150, 90, "Drucker ausschalten und abkühlen lassen. Stangen mit Alkohol und fusselfreiem Tuch abwischen, dünn Öl auftragen, Druckkopf einige Male hin und her schieben, Überschuss abwischen. Öl, kein Fett. Kein Öl auf die Riemen."},
	{"Z-Achse fetten und ölen", 360, 150, "Druckbett ganz nach unten fahren, dann ausschalten. Alle drei Gewindespindeln und die Führungsstangen sauber wischen. Fett auf die Spindeln, Öl auf die Stangen. Danach das Druckbett einmal hoch und runter fahren."},
	{"Riemen und Umlenkrollen prüfen", 0, 30, "Riemen auf Risse und Abrieb ansehen. Quietscht eine Rolle, einen Tropfen Öl an ihre Achse geben, nicht auf den Riemen."},
	{"Düse und Abstreifer prüfen", 0, 30, "Reste an Düse und Silikonsocke entfernen. Socke und Abstreifer ersetzen, wenn sie gerissen, hart oder lose sind."},
	{"Schneidmesser und AMS prüfen", 0, 30, "Messer ersetzen, wenn das Filament ausfranst oder das Entladen hakt. Im AMS Staub und Filamentreste entfernen, Trockenmittel prüfen."},
	{"Lüfter und Druckraum reinigen", 0, 30, "Staub und Filamentreste entfernen. Lüfterräder beim Ausblasen festhalten."},
	{"Aktivkohlefilter prüfen", 0, 90, "Ersetzen, wenn er stark verschmutzt ist oder es riecht. Mit ABS und ASA öfter nachsehen."},
	{"Kameralinse reinigen", 0, 180, "Mit einem Mikrofasertuch abwischen."},
}

// planFor the printer's model; nil when there is none (P1, X1 and H2 need other care).
func planFor(serial string) *Plan {
	switch m := Model(serial); m {
	case "A1", "A1 mini":
		return &Plan{m, "https://wiki.bambulab.com/en/a1/maintenance/basic-maintenance", a1Plan}
	case "P2S":
		return &Plan{m, "https://wiki.bambulab.com/en/p2s/maintenance/lubricate-x-y-z-axis", p2sPlan}
	}
	return nil
}

// adoptPlan adds the tasks the printer does not have yet (by name), counting from now.
// Every printer used to be offered the A1 plan: its tasks go when they belong to
// another model and were never done.
func (s *Service) adoptPlan(p *Printer, plan *Plan) error {
	hrs, now := printHours(s.db, p.ID), time.Now().UnixMilli()
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	inPlan := func(name string) bool {
		return slices.ContainsFunc(plan.Tasks, func(t PlanTask) bool { return t.Name == name })
	}
	for _, t := range a1Plan {
		if !inPlan(t.Name) {
			if _, err := tx.Exec("DELETE FROM maintenance WHERE printer_id = ? AND name = ? AND notes = ? AND id NOT IN (SELECT maintenance_id FROM maintenance_log)", p.ID, t.Name, t.Notes); err != nil {
				return err
			}
		}
	}
	for _, t := range plan.Tasks {
		var hours any
		if t.EveryHours > 0 {
			hours = t.EveryHours
		}
		if _, err := tx.Exec(`INSERT INTO maintenance (printer_id, name, every_hours, every_days, done_at, hours_at_done, notes, created_at)
			SELECT ?, ?, ?, ?, ?, ?, ?, ? WHERE NOT EXISTS (SELECT 1 FROM maintenance WHERE printer_id = ? AND name = ?)`,
			p.ID, t.Name, hours, t.EveryDays, now, hrs, t.Notes, now, p.ID, t.Name); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// remindMaintenance reports tasks that became due, once until they are done.
func (s *Service) remindMaintenance() {
	if s.OnEvent == nil {
		return
	}
	told, next := map[string]int64{}, map[string]int64{}
	getSetting(s.db, "maintenanceTold", &told)
	fresh := map[int64][]string{}
	for _, t := range listMaintenance(s.db) {
		if t.State != "due" {
			continue
		}
		key := strconv.FormatInt(t.ID, 10)
		next[key] = t.DoneAt
		if at, ok := told[key]; !ok || at != t.DoneAt {
			fresh[t.PrinterID] = append(fresh[t.PrinterID], t.Name)
		}
	}
	if len(next) != len(told) || len(fresh) > 0 {
		if setSetting(s.db, "maintenanceTold", next) != nil {
			return // without the note it would repeat every hour
		}
	}
	for id, names := range fresh {
		if p := s.Printers.Get(id); p != nil {
			s.OnEvent("print.maintenance", "warning", "Wartung fällig: "+p.Name, strings.Join(names, ", "), p.Name)
		}
	}
}

package printing

import (
	"database/sql"
	"errors"
	"math"
	"regexp"
	"strings"
	"time"
)

// Filament spools – what aspectra.inventory kept for the printing module: what
// is left, what a spool cost, and which AMS slot it sits in. The archive counts
// a spool down after each print; the queue checks whether there is enough.

type Spool struct {
	ID         int64   `json:"id"`
	Material   string  `json:"material"`
	Color      string  `json:"color"` // #rrggbb
	ColorName  string  `json:"colorName"`
	Brand      string  `json:"brand"`
	WeightG    float64 `json:"weightG"`
	RemainingG float64 `json:"remainingG"`
	PriceCents *int64  `json:"priceCents"`
	Status     string  `json:"status"` // active | empty | archived
	AMSSlot    *string `json:"amsSlot"`
	TagUID     *string `json:"tagUid"`
	Notes      string  `json:"notes"`
	CreatedAt  int64   `json:"createdAt"`
}

func (sp Spool) name() string {
	parts := []string{sp.Material}
	if sp.ColorName != "" {
		parts = append(parts, sp.ColorName)
	} else {
		parts = append(parts, sp.Color)
	}
	if sp.Brand != "" {
		parts = append(parts, "("+sp.Brand+")")
	}
	return strings.Join(parts, " ")
}

type spools struct{ db *sql.DB }

const spoolCols = "id, material, color, color_name, brand, weight_g, remaining_g, price_cents, status, ams_slot, tag_uid, notes, created_at"

func scanSpool(r interface{ Scan(...any) error }) (Spool, error) {
	var s Spool
	var price sql.NullInt64
	var slot, tag sql.NullString
	err := r.Scan(&s.ID, &s.Material, &s.Color, &s.ColorName, &s.Brand, &s.WeightG, &s.RemainingG, &price, &s.Status, &slot, &tag, &s.Notes, &s.CreatedAt)
	if price.Valid {
		s.PriceCents = &price.Int64
	}
	if slot.Valid {
		s.AMSSlot = &slot.String
	}
	if tag.Valid {
		s.TagUID = &tag.String
	}
	s.RemainingG = math.Round(s.RemainingG*10) / 10
	return s, err
}

func (s *spools) list() []Spool {
	out := []Spool{}
	rows, err := s.db.Query("SELECT " + spoolCols + " FROM spools ORDER BY CASE status WHEN 'active' THEN 0 WHEN 'empty' THEN 1 ELSE 2 END, material, color_name, id")
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		if sp, err := scanSpool(rows); err == nil {
			out = append(out, sp)
		}
	}
	return out
}

func (s *spools) get(id int64) *Spool {
	sp, err := scanSpool(s.db.QueryRow("SELECT "+spoolCols+" FROM spools WHERE id = ?", id))
	if err != nil {
		return nil
	}
	return &sp
}

// bySlot: the active spool in an AMS slot.
func (s *spools) bySlot(slot string) *Spool {
	sp, err := scanSpool(s.db.QueryRow("SELECT "+spoolCols+" FROM spools WHERE ams_slot = ? AND status = 'active' ORDER BY id DESC", slot))
	if err != nil {
		return nil
	}
	return &sp
}

// use counts a spool down; at zero it is marked empty and leaves its slot.
func (s *spools) use(id int64, grams float64) {
	s.db.Exec("UPDATE spools SET remaining_g = MAX(0, remaining_g - ?) WHERE id = ?", grams, id)
	s.db.Exec("UPDATE spools SET status = 'empty', ams_slot = NULL WHERE id = ? AND remaining_g <= 0.5", id)
}

type SpoolInput struct {
	Material   string  `json:"material"`
	Color      string  `json:"color"`
	ColorName  string  `json:"colorName"`
	Brand      string  `json:"brand"`
	WeightG    float64 `json:"weightG"`
	RemainingG float64 `json:"remainingG"`
	PriceCents *int64  `json:"priceCents"`
	Status     string  `json:"status"`
	AMSSlot    *string `json:"amsSlot"`
	TagUID     *string `json:"tagUid"`
	Notes      string  `json:"notes"`
}

var (
	colorRe = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
	slotRe  = regexp.MustCompile(`^(\d-[0-3]|ext)$`)
)

func (in *SpoolInput) validate() error {
	in.Material = strings.ToUpper(strings.TrimSpace(in.Material))
	in.ColorName, in.Brand, in.Notes = strings.TrimSpace(in.ColorName), strings.TrimSpace(in.Brand), strings.TrimSpace(in.Notes)
	switch {
	case in.Material == "" || len(in.Material) > 20:
		return errors.New("Material angeben, z. B. PLA")
	case !colorRe.MatchString(in.Color):
		return errors.New("Farbe als #rrggbb")
	case in.WeightG <= 0 || in.WeightG > 10000:
		return errors.New("Spulengewicht in Gramm angeben")
	case in.RemainingG < 0 || in.RemainingG > in.WeightG*1.05:
		return errors.New("Rest muss zwischen 0 und dem Spulengewicht liegen")
	case in.PriceCents != nil && (*in.PriceCents < 0 || *in.PriceCents > 100000):
		return errors.New("ungültiger Preis")
	case len(in.ColorName) > 40 || len(in.Brand) > 40 || len(in.Notes) > 1000:
		return errors.New("Text zu lang")
	}
	in.Color = strings.ToLower(in.Color)
	if in.Status == "" {
		in.Status = "active"
	}
	if in.Status != "active" && in.Status != "empty" && in.Status != "archived" {
		return errors.New("ungültiger Status")
	}
	if in.AMSSlot != nil && *in.AMSSlot == "" {
		in.AMSSlot = nil
	}
	if in.AMSSlot != nil && !slotRe.MatchString(*in.AMSSlot) {
		return errors.New("ungültiger AMS-Platz")
	}
	if in.Status != "active" {
		in.AMSSlot = nil
	}
	return nil
}

func (s *spools) save(in SpoolInput, id int64) (int64, error) {
	if err := in.validate(); err != nil {
		return 0, err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	// one spool per slot: whoever was in it leaves
	if in.AMSSlot != nil {
		tx.Exec("UPDATE spools SET ams_slot = NULL WHERE ams_slot = ? AND id != ?", *in.AMSSlot, id)
	}
	if id == 0 {
		res, err := tx.Exec(`INSERT INTO spools (material, color, color_name, brand, weight_g, remaining_g, price_cents, status, ams_slot, tag_uid, notes, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, in.Material, in.Color, in.ColorName, in.Brand, in.WeightG, in.RemainingG, in.PriceCents, in.Status, in.AMSSlot, in.TagUID, in.Notes, time.Now().UnixMilli())
		if err != nil {
			return 0, err
		}
		id, _ = res.LastInsertId()
	} else {
		res, err := tx.Exec(`UPDATE spools SET material = ?, color = ?, color_name = ?, brand = ?, weight_g = ?, remaining_g = ?, price_cents = ?, status = ?, ams_slot = ?, tag_uid = COALESCE(?, tag_uid), notes = ? WHERE id = ?`,
			in.Material, in.Color, in.ColorName, in.Brand, in.WeightG, in.RemainingG, in.PriceCents, in.Status, in.AMSSlot, in.TagUID, in.Notes, id)
		if err != nil {
			return 0, err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return 0, errNotFound
		}
	}
	return id, tx.Commit()
}

func (s *spools) remove(id int64) bool {
	res, err := s.db.Exec("DELETE FROM spools WHERE id = ?", id)
	if err != nil {
		return false
	}
	n, _ := res.RowsAffected()
	return n > 0
}

// followTrays keeps RFID spools (Bambu) in their slot: when a known tag shows
// up in another slot, the spool moves with it; its remaining percentage is
// taken over when the printer knows it.
func (s *spools) followTrays(trays []Tray) {
	for _, t := range trays {
		if t.TagUID == nil {
			continue
		}
		var id int64
		var weight float64
		var slot sql.NullString
		if s.db.QueryRow("SELECT id, weight_g, ams_slot FROM spools WHERE tag_uid = ? AND status = 'active'", *t.TagUID).Scan(&id, &weight, &slot) != nil {
			continue
		}
		if !slot.Valid || slot.String != t.Slot {
			s.db.Exec("UPDATE spools SET ams_slot = NULL WHERE ams_slot = ? AND id != ?", t.Slot, id)
			s.db.Exec("UPDATE spools SET ams_slot = ? WHERE id = ?", t.Slot, id)
		}
		if t.Remain != nil {
			s.db.Exec("UPDATE spools SET remaining_g = ? WHERE id = ?", weight**t.Remain/100, id)
		}
	}
}

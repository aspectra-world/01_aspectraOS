// Package printing is aspectra Printing: Bambu Lab printers over MQTT, FTPS and
// their camera, the print archive, a file library and queue, filament spools,
// statistics, maintenance and the printer's plug in Home Assistant.
// Ported from the printing module of aspectra.home.
package printing

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	_ "modernc.org/sqlite"
)

// migrations grow the schema; PRAGMA user_version counts how many ran.
var migrations = []string{
	`
	CREATE TABLE settings (key TEXT PRIMARY KEY, value TEXT NOT NULL);
	-- Bambu Lab printers; source 'lan' (MQTT at its address) or 'cloud' (Bambu account, read-only).
	CREATE TABLE printers (
	  id INTEGER PRIMARY KEY,
	  name TEXT NOT NULL,
	  host TEXT NOT NULL,
	  serial TEXT NOT NULL UNIQUE,
	  access_code TEXT NOT NULL,
	  source TEXT NOT NULL DEFAULT 'lan',
	  created_at INTEGER NOT NULL
	);
	-- Every print, from the printer's reports and its 3MF. file_state: pending, stored, missing, none.
	CREATE TABLE prints (
	  id INTEGER PRIMARY KEY,
	  printer_id INTEGER REFERENCES printers(id) ON DELETE SET NULL,
	  job TEXT NOT NULL,
	  gcode_file TEXT NOT NULL DEFAULT '',
	  started_at INTEGER NOT NULL,
	  ended_at INTEGER,
	  result TEXT,
	  progress INTEGER,
	  layers INTEGER,
	  estimated_minutes INTEGER,
	  predicted_seconds INTEGER,
	  weight_grams REAL,
	  outcome TEXT,
	  notes TEXT NOT NULL DEFAULT '',
	  file_state TEXT NOT NULL DEFAULT 'pending',
	  source TEXT NOT NULL DEFAULT 'printer',
	  energy_start REAL,
	  energy_kwh REAL,
	  energy_cents INTEGER,
	  failure_reason TEXT
	);
	CREATE INDEX prints_started ON prints(started_at);
	CREATE TABLE print_filaments (
	  print_id INTEGER NOT NULL REFERENCES prints(id) ON DELETE CASCADE,
	  position INTEGER NOT NULL,
	  material TEXT NOT NULL,
	  color TEXT NOT NULL,
	  grams REAL NOT NULL,
	  slot TEXT,
	  spool_id INTEGER,
	  spool_name TEXT NOT NULL DEFAULT '',
	  cost_cents INTEGER,
	  PRIMARY KEY (print_id, position)
	);
	CREATE TABLE maintenance (
	  id INTEGER PRIMARY KEY,
	  printer_id INTEGER NOT NULL REFERENCES printers(id) ON DELETE CASCADE,
	  name TEXT NOT NULL,
	  every_hours REAL,
	  every_days INTEGER,
	  done_at INTEGER NOT NULL,
	  hours_at_done REAL NOT NULL,
	  notes TEXT NOT NULL DEFAULT '',
	  created_at INTEGER NOT NULL
	);
	CREATE TABLE maintenance_log (
	  id INTEGER PRIMARY KEY,
	  maintenance_id INTEGER NOT NULL REFERENCES maintenance(id) ON DELETE CASCADE,
	  done_at INTEGER NOT NULL,
	  hours REAL NOT NULL
	);
	CREATE TABLE temperatures (
	  printer_id INTEGER NOT NULL REFERENCES printers(id) ON DELETE CASCADE,
	  at INTEGER NOT NULL,
	  nozzle REAL, nozzle_target REAL, bed REAL, bed_target REAL
	);
	CREATE INDEX temperatures_printer ON temperatures(printer_id, at);
	CREATE TABLE printer_errors (
	  id INTEGER PRIMARY KEY,
	  printer_id INTEGER NOT NULL REFERENCES printers(id) ON DELETE CASCADE,
	  code TEXT NOT NULL,
	  first_seen INTEGER NOT NULL,
	  last_seen INTEGER NOT NULL,
	  cleared_at INTEGER,
	  print_id INTEGER REFERENCES prints(id) ON DELETE SET NULL
	);
	CREATE INDEX printer_errors_printer ON printer_errors(printer_id, first_seen);
	CREATE TABLE print_tags (
	  print_id INTEGER NOT NULL REFERENCES prints(id) ON DELETE CASCADE,
	  tag TEXT NOT NULL,
	  PRIMARY KEY (print_id, tag)
	);
	CREATE TABLE print_photos (
	  id INTEGER PRIMARY KEY,
	  print_id INTEGER NOT NULL REFERENCES prints(id) ON DELETE CASCADE,
	  type TEXT NOT NULL,
	  source TEXT NOT NULL,
	  created_at INTEGER NOT NULL
	);
	CREATE TABLE library (
	  id INTEGER PRIMARY KEY,
	  name TEXT NOT NULL,
	  size INTEGER NOT NULL,
	  plates TEXT NOT NULL,
	  created_at INTEGER NOT NULL
	);
	-- source: library or archive; ref_id the id there. state: waiting, started, failed.
	CREATE TABLE queue (
	  id INTEGER PRIMARY KEY,
	  position INTEGER NOT NULL,
	  source TEXT NOT NULL,
	  ref_id INTEGER NOT NULL,
	  plate INTEGER NOT NULL,
	  name TEXT NOT NULL,
	  state TEXT NOT NULL DEFAULT 'waiting',
	  error TEXT,
	  created_at INTEGER NOT NULL,
	  started_at INTEGER
	);
	-- Filament spools (replaces aspectra.inventory): what is left, what it cost, where it sits.
	-- status: active, empty, archived. ams_slot: "0-2" (AMS 0, slot 2) or "ext".
	CREATE TABLE spools (
	  id INTEGER PRIMARY KEY,
	  material TEXT NOT NULL,
	  color TEXT NOT NULL,
	  color_name TEXT NOT NULL DEFAULT '',
	  brand TEXT NOT NULL DEFAULT '',
	  weight_g REAL NOT NULL,
	  remaining_g REAL NOT NULL,
	  price_cents INTEGER,
	  status TEXT NOT NULL DEFAULT 'active',
	  ams_slot TEXT,
	  tag_uid TEXT,
	  notes TEXT NOT NULL DEFAULT '',
	  created_at INTEGER NOT NULL
	);
	`,
}

// openDB opens (and migrates) DataDir/printing.db.
func openDB(dir string) (*sql.DB, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, "printing.db")
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // SQLite: one writer; keeps transactions and foreign keys simple
	var version int
	if err := db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return nil, err
	}
	for i := version; i < len(migrations); i++ {
		tx, err := db.Begin()
		if err != nil {
			return nil, err
		}
		if _, err := tx.Exec(migrations[i]); err != nil {
			tx.Rollback()
			return nil, fmt.Errorf("printing migration %d: %w", i+1, err)
		}
		if _, err := tx.Exec(fmt.Sprintf("PRAGMA user_version = %d", i+1)); err != nil {
			tx.Rollback()
			return nil, err
		}
		if err := tx.Commit(); err != nil {
			return nil, err
		}
	}
	os.Chmod(path, 0o600)
	return db, nil
}

func getSetting(db *sql.DB, key string, out any) bool {
	var v string
	if db.QueryRow("SELECT value FROM settings WHERE key = ?", key).Scan(&v) != nil {
		return false
	}
	return json.Unmarshal([]byte(v), out) == nil && v != "null"
}

func setSetting(db *sql.DB, key string, value any) error {
	if value == nil {
		_, err := db.Exec("DELETE FROM settings WHERE key = ?", key)
		return err
	}
	b, err := json.Marshal(value)
	if err != nil {
		return err
	}
	_, err = db.Exec("INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value", key, string(b))
	return err
}

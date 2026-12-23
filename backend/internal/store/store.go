// Package store owns the SQLite database: schema, migrations and small helpers.
package store

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"

	_ "modernc.org/sqlite"
)

type Store struct{ DB *sql.DB }

var migrations = []string{
	`CREATE TABLE users (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		username TEXT NOT NULL UNIQUE,
		display_name TEXT NOT NULL,
		password_hash TEXT NOT NULL,
		role TEXT NOT NULL CHECK (role IN ('admin','user')),
		created_at INTEGER NOT NULL
	);
	CREATE TABLE sessions (
		token_hash TEXT PRIMARY KEY,
		user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		csrf TEXT NOT NULL,
		created_at INTEGER NOT NULL,
		expires_at INTEGER NOT NULL,
		ip TEXT NOT NULL,
		user_agent TEXT NOT NULL
	);
	CREATE TABLE audit (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		ts INTEGER NOT NULL,
		user TEXT NOT NULL,
		action TEXT NOT NULL,
		target TEXT NOT NULL,
		result TEXT NOT NULL,
		detail TEXT NOT NULL
	);
	CREATE TABLE settings (key TEXT PRIMARY KEY, value TEXT NOT NULL);
	CREATE TABLE apps (
		id TEXT PRIMARY KEY,
		version TEXT NOT NULL,
		installed_at INTEGER NOT NULL,
		auto_update INTEGER NOT NULL DEFAULT 0
	);
	CREATE TABLE jobs (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		kind TEXT NOT NULL,
		target TEXT NOT NULL,
		trigger TEXT NOT NULL,
		status TEXT NOT NULL,
		step TEXT NOT NULL DEFAULT '',
		progress INTEGER NOT NULL DEFAULT 0,
		from_version TEXT NOT NULL DEFAULT '',
		to_version TEXT NOT NULL DEFAULT '',
		from_digests TEXT NOT NULL DEFAULT '',
		to_digests TEXT NOT NULL DEFAULT '',
		error TEXT NOT NULL DEFAULT '',
		recovery TEXT NOT NULL DEFAULT '',
		log TEXT NOT NULL DEFAULT '',
		user TEXT NOT NULL DEFAULT '',
		started_at INTEGER NOT NULL,
		finished_at INTEGER NOT NULL DEFAULT 0
	);
	CREATE INDEX jobs_target ON jobs(target, status);
	CREATE TABLE notifications (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		ts INTEGER NOT NULL,
		level TEXT NOT NULL,
		title TEXT NOT NULL,
		body TEXT NOT NULL,
		read INTEGER NOT NULL DEFAULT 0
	);`,
	// 0.5: profile picture version (unix nanos of the last upload, 0 = none)
	`ALTER TABLE users ADD COLUMN avatar INTEGER NOT NULL DEFAULT 0;`,
	// 0.10: two-factor (TOTP + recovery codes), passkeys, guest links
	`ALTER TABLE users ADD COLUMN totp_secret TEXT NOT NULL DEFAULT '';
	ALTER TABLE users ADD COLUMN totp_last INTEGER NOT NULL DEFAULT 0;
	CREATE TABLE recovery_codes (
		user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		code_hash TEXT NOT NULL,
		PRIMARY KEY (user_id, code_hash)
	);
	CREATE TABLE passkeys (
		id TEXT PRIMARY KEY,
		user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		name TEXT NOT NULL,
		data TEXT NOT NULL,
		created_at INTEGER NOT NULL,
		last_used INTEGER NOT NULL DEFAULT 0
	);
	CREATE TABLE guests (
		id TEXT PRIMARY KEY,
		name TEXT NOT NULL,
		token_hash TEXT NOT NULL UNIQUE,
		scope TEXT NOT NULL,
		expires_at INTEGER NOT NULL,
		created_by TEXT NOT NULL,
		created_at INTEGER NOT NULL,
		last_used INTEGER NOT NULL DEFAULT 0
	);
	CREATE TABLE guest_sessions (
		token_hash TEXT PRIMARY KEY,
		guest_id TEXT NOT NULL REFERENCES guests(id) ON DELETE CASCADE,
		csrf TEXT NOT NULL,
		expires_at INTEGER NOT NULL
	);`,
	// 0.11: resource history (one row per minute)
	`CREATE TABLE metrics (
		ts INTEGER PRIMARY KEY,
		cpu REAL NOT NULL, mem REAL NOT NULL, mem_total REAL NOT NULL, disk REAL NOT NULL,
		temp REAL NOT NULL, rx REAL NOT NULL, tx REAL NOT NULL
	);
	CREATE TABLE container_metrics (
		ts INTEGER NOT NULL, name TEXT NOT NULL, cpu REAL NOT NULL, mem REAL NOT NULL,
		PRIMARY KEY (ts, name)
	);`,
}

func Open(dataDir string) (*Store, error) {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", "file:"+filepath.Join(dataDir, "aspectra.db")+
		"?_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // SQLite: serialize writers, avoids SQLITE_BUSY
	s := &Store{DB: db}
	if err := s.migrate(); err != nil {
		return nil, fmt.Errorf("migrate: %w", err)
	}
	return s, nil
}

func (s *Store) migrate() error {
	var v int
	if err := s.DB.QueryRow(`PRAGMA user_version`).Scan(&v); err != nil {
		return err
	}
	for i := v; i < len(migrations); i++ {
		tx, err := s.DB.Begin()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(migrations[i]); err != nil {
			tx.Rollback()
			return err
		}
		if _, err := tx.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, i+1)); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) Setting(key, def string) string {
	var v string
	if err := s.DB.QueryRow(`SELECT value FROM settings WHERE key=?`, key).Scan(&v); err != nil {
		return def
	}
	return v
}

func (s *Store) SetSetting(key, value string) error {
	_, err := s.DB.Exec(`INSERT INTO settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, key, value)
	return err
}

func (s *Store) Notify(level, title, body string, ts int64) {
	s.DB.Exec(`INSERT INTO notifications(ts,level,title,body) VALUES(?,?,?,?)`, ts, level, title, body)
}

// Check opens a database file (a backup about to be restored) and makes sure it
// is intact, really aspectraOS' and not from a newer version than this one.
func Check(path string) error {
	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro")
	if err != nil {
		return err
	}
	defer db.Close()
	var res string
	if err := db.QueryRow(`PRAGMA integrity_check`).Scan(&res); err != nil || res != "ok" {
		return fmt.Errorf("Die Datenbank in dieser Sicherung ist beschädigt (%v %s)", err, res)
	}
	var v, users int
	if err := db.QueryRow(`PRAGMA user_version`).Scan(&v); err != nil {
		return err
	}
	if v > len(migrations) {
		return fmt.Errorf("Diese Sicherung stammt von einer neueren aspectraOS-Version – erst aspectraOS aktualisieren, dann wiederherstellen")
	}
	if err := db.QueryRow(`SELECT count(*) FROM users`).Scan(&users); err != nil {
		return fmt.Errorf("Das ist keine Datenbank von aspectraOS: %w", err)
	}
	return nil
}

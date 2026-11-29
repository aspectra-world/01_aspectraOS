// Package audit records every state-changing action and scrubs secrets from text.
package audit

import (
	"database/sql"
	"log/slog"
	"regexp"
	"time"
)

type Log struct{ db *sql.DB }

func New(db *sql.DB) *Log { return &Log{db: db} }

type Entry struct {
	ID     int64  `json:"id"`
	TS     int64  `json:"ts"`
	User   string `json:"user"`
	Action string `json:"action"`
	Target string `json:"target"`
	Result string `json:"result"`
	Detail string `json:"detail"`
}

func (l *Log) Record(user, action, target string, err error, detail string) {
	result := "ok"
	if err != nil {
		result = "error"
		if detail == "" {
			detail = err.Error()
		}
	}
	detail = Scrub(detail)
	if _, e := l.db.Exec(`INSERT INTO audit(ts,user,action,target,result,detail) VALUES(?,?,?,?,?,?)`,
		time.Now().Unix(), user, action, target, result, detail); e != nil {
		slog.Error("audit write failed", "err", e)
	}
	slog.Info("audit", "user", user, "action", action, "target", target, "result", result)
}

func (l *Log) List(limit int) ([]Entry, error) {
	rows, err := l.db.Query(`SELECT id,ts,user,action,target,result,detail FROM audit ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Entry{}
	for rows.Next() {
		var e Entry
		if err := rows.Scan(&e.ID, &e.TS, &e.User, &e.Action, &e.Target, &e.Result, &e.Detail); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

var secretPatterns = []*regexp.Regexp{
	// KEY=value / KEY: value where the key looks secret
	regexp.MustCompile(`(?i)\b([A-Z0-9_]*(PASS|PASSWORD|SECRET|TOKEN|API_?KEY|PRIVATE_?KEY|CREDENTIAL)[A-Z0-9_]*)\s*([=:])\s*("[^"]*"|'[^']*'|\S+)`),
	regexp.MustCompile(`(?i)(authorization:\s*(bearer|basic)\s+)\S+`),
	regexp.MustCompile(`(?i)(x-api-key:\s*)\S+`),
	regexp.MustCompile(`://([^:/\s]+):([^@/\s]+)@`),
}

// Scrub replaces anything that looks like a credential with "***".
func Scrub(s string) string {
	s = secretPatterns[0].ReplaceAllString(s, "$1$3***")
	s = secretPatterns[1].ReplaceAllString(s, "${1}***")
	s = secretPatterns[2].ReplaceAllString(s, "${1}***")
	s = secretPatterns[3].ReplaceAllString(s, "://$1:***@")
	return s
}

// IsSecretKey reports whether an env var name should be hidden in the UI.
func IsSecretKey(k string) bool {
	return regexp.MustCompile(`(?i)(PASS|SECRET|TOKEN|API_?KEY|PRIVATE|CREDENTIAL|SEED|SALT)`).MatchString(k)
}

// Package jobs runs long operations (install, update, uninstall) in the
// background, persists their state in SQLite and prevents concurrent jobs on
// the same target. Jobs left "running" by a crash are marked "interrupted" on
// startup so no status is ever lost or ambiguous.
package jobs

import (
	"database/sql"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"aspectra.local/aspectrad/internal/audit"
	"aspectra.local/aspectrad/internal/hub"
)

type Info struct {
	ID          int64  `json:"id"`
	Kind        string `json:"kind"`
	Target      string `json:"target"`
	Trigger     string `json:"trigger"`
	Status      string `json:"status"`
	Step        string `json:"step"`
	Progress    int    `json:"progress"`
	FromVersion string `json:"fromVersion"`
	ToVersion   string `json:"toVersion"`
	FromDigests string `json:"fromDigests"`
	ToDigests   string `json:"toDigests"`
	Error       string `json:"error"`
	Recovery    string `json:"recovery"`
	User        string `json:"user"`
	StartedAt   int64  `json:"startedAt"`
	FinishedAt  int64  `json:"finishedAt"`
}

type Manager struct {
	db       *sql.DB
	hub      *hub.Hub
	mu       sync.Mutex
	locks    map[string]int64 // target -> job id
	OnFinish func(Info)
	wg       sync.WaitGroup
}

func New(db *sql.DB, h *hub.Hub) *Manager {
	now := time.Now().Unix()
	res, err := db.Exec(`UPDATE jobs SET status='interrupted', finished_at=?,
		error=CASE WHEN error='' THEN 'aspectrad wurde während des Auftrags beendet (Neustart/Absturz). Bitte Status der App prüfen.' ELSE error END
		WHERE status IN ('queued','running')`, now)
	if err == nil {
		if n, _ := res.RowsAffected(); n > 0 {
			slog.Warn("marked interrupted jobs", "count", n)
		}
	}
	return &Manager{db: db, hub: h, locks: map[string]int64{}}
}

// Job is the handle a running operation uses to report progress.
type Job struct {
	m      *Manager
	id     int64
	mu     sync.Mutex
	info   Info
	log    strings.Builder
	rolled bool
}

func (j *Job) ID() int64 { return j.id }

func (j *Job) Step(step string, progress int) {
	j.mu.Lock()
	j.info.Step, j.info.Progress = step, progress
	j.mu.Unlock()
	j.Logf("» %s", step)
	j.persist()
}

// Progress moves the bar within the current step (no log line); it never goes back.
func (j *Job) Progress(progress int) {
	j.mu.Lock()
	if progress <= j.info.Progress || progress > 100 {
		j.mu.Unlock()
		return
	}
	j.info.Progress = progress
	j.mu.Unlock()
	j.persist()
}

// Span maps a fraction 0..1 of a step onto the bar between from and to.
func (j *Job) Span(from, to int) func(float64) {
	return func(f float64) { j.Progress(from + int(float64(to-from)*min(max(f, 0), 1))) }
}

func (j *Job) Logf(format string, a ...any) {
	line := audit.Scrub(fmt.Sprintf(format, a...))
	j.mu.Lock()
	if j.log.Len() < 256<<10 {
		j.log.WriteString(time.Now().Format("15:04:05 ") + line + "\n")
	}
	j.mu.Unlock()
}

func (j *Job) SetVersions(from, to string) {
	j.mu.Lock()
	j.info.FromVersion, j.info.ToVersion = from, to
	j.mu.Unlock()
}

func (j *Job) SetDigests(from, to string) {
	j.mu.Lock()
	if from != "" {
		j.info.FromDigests = from
	}
	if to != "" {
		j.info.ToDigests = to
	}
	j.mu.Unlock()
}

// Recovered records that a (best-effort) rollback was performed.
func (j *Job) Recovered(msg string) {
	j.mu.Lock()
	j.rolled = true
	if j.info.Recovery != "" {
		j.info.Recovery += "\n"
	}
	j.info.Recovery += msg
	j.mu.Unlock()
	j.Logf("↺ %s", msg)
}

func (j *Job) snapshot() (Info, string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.info, j.log.String()
}

func (j *Job) persist() {
	in, log := j.snapshot()
	j.m.db.Exec(`UPDATE jobs SET status=?,step=?,progress=?,from_version=?,to_version=?,from_digests=?,to_digests=?,
		error=?,recovery=?,log=?,finished_at=? WHERE id=?`,
		in.Status, in.Step, in.Progress, in.FromVersion, in.ToVersion, in.FromDigests, in.ToDigests,
		in.Error, in.Recovery, log, in.FinishedAt, j.id)
	j.m.hub.Publish("job", in)
}

type ErrBusy struct{ Target string }

func (e ErrBusy) Error() string {
	return fmt.Sprintf("Für „%s“ läuft bereits ein Auftrag", e.Target)
}

// Start launches fn in the background. Only one job per target may run.
func (m *Manager) Start(kind, target, trigger, user string, fn func(*Job) error) (Info, error) {
	m.mu.Lock()
	if _, busy := m.locks[target]; busy {
		m.mu.Unlock()
		return Info{}, ErrBusy{target}
	}
	now := time.Now().Unix()
	res, err := m.db.Exec(`INSERT INTO jobs(kind,target,trigger,status,user,started_at) VALUES(?,?,?,?,?,?)`,
		kind, target, trigger, "running", user, now)
	if err != nil {
		m.mu.Unlock()
		return Info{}, err
	}
	id, _ := res.LastInsertId()
	m.locks[target] = id
	m.mu.Unlock()

	j := &Job{m: m, id: id, info: Info{ID: id, Kind: kind, Target: target, Trigger: trigger, Status: "running", User: user, StartedAt: now}}
	j.persist()
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		var err error
		func() {
			defer func() {
				if r := recover(); r != nil {
					err = fmt.Errorf("interner Fehler: %v", r)
				}
			}()
			err = fn(j)
		}()
		j.mu.Lock()
		j.info.FinishedAt = time.Now().Unix()
		switch {
		case err == nil:
			j.info.Status, j.info.Progress = "succeeded", 100
		case j.rolled:
			j.info.Status, j.info.Error = "rolled_back", audit.Scrub(err.Error())
		default:
			j.info.Status, j.info.Error = "failed", audit.Scrub(err.Error())
		}
		j.mu.Unlock()
		if err != nil {
			j.Logf("✗ %v", err)
		} else {
			j.Logf("✓ abgeschlossen")
		}
		j.persist()
		m.mu.Lock()
		delete(m.locks, target)
		m.mu.Unlock()
		if m.OnFinish != nil {
			fin, _ := j.snapshot()
			m.OnFinish(fin)
		}
	}()
	in, _ := j.snapshot()
	return in, nil
}

func (m *Manager) Busy(target string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.locks[target]
	return ok
}

// Wait blocks until all running jobs finished (used in tests and shutdown).
func (m *Manager) Wait() { m.wg.Wait() }

const cols = `id,kind,target,trigger,status,step,progress,from_version,to_version,from_digests,to_digests,error,recovery,user,started_at,finished_at`

func scan(r interface{ Scan(...any) error }) (Info, error) {
	var i Info
	err := r.Scan(&i.ID, &i.Kind, &i.Target, &i.Trigger, &i.Status, &i.Step, &i.Progress, &i.FromVersion, &i.ToVersion,
		&i.FromDigests, &i.ToDigests, &i.Error, &i.Recovery, &i.User, &i.StartedAt, &i.FinishedAt)
	return i, err
}

func (m *Manager) List(limit int, kinds ...string) ([]Info, error) {
	q := `SELECT ` + cols + ` FROM jobs`
	args := []any{}
	if len(kinds) > 0 {
		q += ` WHERE kind IN (?` + strings.Repeat(",?", len(kinds)-1) + `)`
		for _, k := range kinds {
			args = append(args, k)
		}
	}
	q += ` ORDER BY id DESC LIMIT ?`
	args = append(args, limit)
	rows, err := m.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Info{}
	for rows.Next() {
		i, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, i)
	}
	return out, nil
}

func (m *Manager) Get(id int64) (Info, string, error) {
	var log string
	row := m.db.QueryRow(`SELECT `+cols+`,log FROM jobs WHERE id=?`, id)
	var i Info
	err := row.Scan(&i.ID, &i.Kind, &i.Target, &i.Trigger, &i.Status, &i.Step, &i.Progress, &i.FromVersion, &i.ToVersion,
		&i.FromDigests, &i.ToDigests, &i.Error, &i.Recovery, &i.User, &i.StartedAt, &i.FinishedAt, &log)
	return i, log, err
}

// Active returns jobs currently running (for the UI task tray).
func (m *Manager) Active() []Info {
	rows, err := m.db.Query(`SELECT ` + cols + ` FROM jobs WHERE status='running' ORDER BY id`)
	if err != nil {
		return []Info{}
	}
	defer rows.Close()
	out := []Info{}
	for rows.Next() {
		if i, err := scan(rows); err == nil {
			out = append(out, i)
		}
	}
	return out
}

// Resolve sets the final state of a job that outlived the process that started
// it (aspectraOS self-update: the daemon restarts mid-job). status "running"
// re-opens it; any other status finishes it and fires OnFinish.
func (m *Manager) Resolve(id int64, status, step, errMsg, recovery, logLine string) {
	in, log, err := m.Get(id)
	if err != nil {
		return
	}
	in.Status, in.Step = status, step
	in.Error, in.Recovery = audit.Scrub(errMsg), recovery
	in.FinishedAt = 0
	if status != "running" {
		in.FinishedAt = time.Now().Unix()
	}
	if status == "succeeded" {
		in.Progress = 100
	}
	if logLine != "" {
		log += time.Now().Format("15:04:05 ") + audit.Scrub(logLine) + "\n"
	}
	m.db.Exec(`UPDATE jobs SET status=?,step=?,progress=?,error=?,recovery=?,log=?,finished_at=? WHERE id=?`,
		in.Status, in.Step, in.Progress, in.Error, in.Recovery, log, in.FinishedAt, id)
	m.hub.Publish("job", in)
	if status != "running" && m.OnFinish != nil {
		m.OnFinish(in)
	}
}

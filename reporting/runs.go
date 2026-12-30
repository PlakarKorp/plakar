package reporting

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"regexp"
	"time"

	"github.com/google/uuid"
)

// Runs stay on this machine: unlike reports they tell about failures, whose
// message may hold paths.
var runsSchema = []string{
	`CREATE TABLE IF NOT EXISTS runs (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		store TEXT NOT NULL,
		type TEXT NOT NULL,
		timestamp INTEGER NOT NULL,
		took INTEGER NOT NULL,
		target TEXT NOT NULL,
		status TEXT NOT NULL,
		error TEXT NOT NULL,
		report INTEGER
	);`,

	`CREATE INDEX IF NOT EXISTS runs_bystore
		ON runs(store, timestamp);`,
}

type RunStatus string

const (
	RunOK      RunStatus = "ok"
	RunWarning RunStatus = "warning" // done, but with errors on some items
	RunFailed  RunStatus = "failed"
)

// Run is a command that was run on a store, whether it succeeded or not.
type Run struct {
	ID        int64
	Type      string // as in Report
	Timestamp time.Time
	Took      time.Duration
	Target    string // what the command was asked to work on, if it says
	Status    RunStatus
	Error     string

	// Nil when the run failed too early to have one.
	Report *Report
}

// RunFilter selects runs. The zero value selects them all.
type RunFilter struct {
	Type     string
	Problems bool // only the runs that did not go well
	Offset   int
	Limit    int // no limit when zero
}

var urlPassword = regexp.MustCompile(`(://[^\s/:@]*):[^\s/]*@`)

// hidePasswords removes the passwords of the URLs in s.
func hidePasswords(s string) string {
	return urlPassword.ReplaceAllString(s, "$1@")
}

func (r *Report) errors() uint64 {
	switch {
	case r.Backup != nil:
		return r.Backup.Errors
	case r.Check != nil:
		return r.Check.Errors
	case r.Restore != nil:
		return r.Restore.Errors
	case r.Sync != nil:
		return r.Sync.Errors
	case r.Rm != nil:
		return r.Rm.Errors
	case r.Prune != nil:
		return r.Prune.Errors
	}
	return 0
}

// StoreRun records a run on the store that has the given cache ID, along with
// its report if there is one. ID and Status are worked out.
func (s *Store) StoreRun(storeID uuid.UUID, run *Run) error {
	status := RunOK
	var report sql.NullInt64
	if run.Report != nil {
		id, err := s.storeReport(storeID, run.Report)
		if err != nil {
			return err
		}
		report = sql.NullInt64{Int64: id, Valid: true}
		if run.Report.errors() > 0 {
			status = RunWarning
		}
	}
	if run.Error != "" {
		status = RunFailed
	}

	query := `INSERT INTO runs(store, type, timestamp, took, target, status, error, report)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?);`
	_, err := s.db.Exec(query, storeID.String(), run.Type, run.Timestamp.UnixMilli(), int64(run.Took),
		hidePasswords(run.Target), string(status), hidePasswords(run.Error), report)
	if err != nil {
		return fmt.Errorf("failed to insert run: %w", err)
	}
	return nil
}

// Runs returns the selected runs on a store, newest first, and how many there
// are regardless of Offset and Limit.
func (s *Store) Runs(storeID uuid.UUID, filter RunFilter) ([]*Run, int, error) {
	where := "WHERE runs.store = ?"
	args := []any{storeID.String()}
	if filter.Type != "" {
		where += " AND runs.type = ?"
		args = append(args, filter.Type)
	}
	if filter.Problems {
		where += " AND runs.status != ?"
		args = append(args, string(RunOK))
	}

	var total int
	if err := s.db.QueryRow("SELECT COUNT(*) FROM runs "+where+";", args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("failed to query db: %w", err)
	}

	limit := filter.Limit
	if limit == 0 {
		limit = -1
	}
	query := `SELECT runs.id, runs.type, runs.timestamp, took, target, status, error, payload
		FROM runs LEFT JOIN reports ON reports.id = runs.report ` + where + `
		ORDER BY runs.timestamp DESC, runs.id DESC LIMIT ? OFFSET ?;`
	rows, err := s.db.Query(query, append(args, limit, filter.Offset)...)
	if err != nil {
		return nil, 0, fmt.Errorf("failed to query db: %w", err)
	}
	defer rows.Close()

	runs := make([]*Run, 0)
	for rows.Next() {
		var run Run
		var timestamp, took int64
		var raw []byte
		if err := rows.Scan(&run.ID, &run.Type, &timestamp, &took, &run.Target, &run.Status, &run.Error, &raw); err != nil {
			return nil, 0, fmt.Errorf("failed to iterate over query: %w", err)
		}
		run.Timestamp = time.UnixMilli(timestamp)
		run.Took = time.Duration(took)
		run.Report = s.decodeReport(raw)
		runs = append(runs, &run)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("failed to iterate fully over query: %w", err)
	}
	return runs, total, nil
}

// decodeReport returns nil for a damaged report: the run is still worth showing.
func (s *Store) decodeReport(raw []byte) *Report {
	payload, err := s.db.Decode(raw)
	if err != nil || len(payload) == 0 {
		return nil
	}
	var report Report
	if err := json.Unmarshal(payload, &report); err != nil {
		return nil
	}
	return &report
}

// deleteExpiredRuns removes the runs whose report is gone, and those without
// one that are as old.
func (s *Store) deleteExpiredRuns(now time.Time) error {
	query := `DELETE FROM runs
		WHERE (report IS NOT NULL AND report NOT IN (SELECT id FROM reports))
		OR (report IS NULL AND timestamp < ? AND NOT (type = 'backup' AND timestamp >= ?));`
	_, err := s.db.Exec(query, now.Add(-sendPeriod).UnixMilli(), now.Add(-backupPeriod).UnixMilli())
	if err != nil {
		return fmt.Errorf("failed to delete runs: %w", err)
	}
	return nil
}

package reporting

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"iter"
	"slices"
	"strings"
	"time"

	"github.com/PlakarKorp/kloset/caching/sqlite"
	"github.com/google/uuid"
)

const (
	// Reports that could not be sent for that long never will be.
	sendPeriod = 30 * 24 * time.Hour

	// Backup reports outlive the others: they are the history of the store.
	backupPeriod = 400 * 24 * time.Hour
)

var schema = []string{
	`CREATE TABLE IF NOT EXISTS reports (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		payload BLOB NOT NULL,
		timestamp INTEGER NOT NULL,
		type TEXT NOT NULL,
		sent INTEGER NOT NULL DEFAULT 0
	);`,

	`CREATE INDEX IF NOT EXISTS reports_unsent 
		ON reports(id) WHERE sent = 0;`,

	`CREATE INDEX IF NOT EXISTS reports_bytimestamp
		ON reports(timestamp);`,
}

const storeIndex = `CREATE INDEX IF NOT EXISTS reports_bystore
	ON reports(store, type, timestamp);`

type DBReport struct {
	id        uint64
	Payload   []byte
	Timestamp time.Time
	Type      string
}

// RecordedReport is a report read back, with the time it was recorded.
type RecordedReport struct {
	Report
	Timestamp time.Time
}

type Store struct {
	db *sqlite.SQLiteCache
}

func OpenReportDB(path string) (*Store, error) {
	db, err := sqlite.New(path, "reports.db", &sqlite.Options{
		DeleteOnClose: false,
		Compressed:    true,
		Schema:        slices.Concat(schema, runsSchema),
	})

	if err != nil {
		return nil, fmt.Errorf("failed to open report db: %w", err)
	}

	if err := addStoreColumn(db); err != nil {
		db.Close()
		return nil, fmt.Errorf("failed to upgrade report db: %w", err)
	}
	if _, err := db.Exec(storeIndex); err != nil {
		db.Close()
		return nil, fmt.Errorf("failed to upgrade report db: %w", err)
	}

	return &Store{db}, nil
}

// addStoreColumn upgrades the databases created before reports were tied to a
// store. The store stays out of the payload, which is sent to plakar.io.
func addStoreColumn(db *sqlite.SQLiteCache) error {
	exists, err := hasStoreColumn(db)
	if err != nil || exists {
		return err
	}

	if _, err := db.Exec("ALTER TABLE reports ADD COLUMN store TEXT NOT NULL DEFAULT '';"); err != nil {
		// Another process may have just added it.
		if exists, _ := hasStoreColumn(db); !exists {
			return err
		}
	}
	return nil
}

func hasStoreColumn(db *sqlite.SQLiteCache) (bool, error) {
	var n int
	err := db.QueryRow("SELECT COUNT(*) FROM pragma_table_info('reports') WHERE name = 'store';").Scan(&n)
	return n > 0, err
}

// storeReport records a report and returns its row.
func (s *Store) storeReport(storeID uuid.UUID, report *Report) (int64, error) {
	payload, err := json.Marshal(report)
	if err != nil {
		return 0, fmt.Errorf("failed to encode payload: %w", err)
	}

	query := "INSERT INTO reports(payload, timestamp, type, store) VALUES (?, ?, ?, ?);"
	res, err := s.db.Exec(query, s.db.Encode(payload), time.Now().UnixMilli(), report.Type, storeID.String())
	if err != nil {
		return 0, fmt.Errorf("failed to insert report: %w", err)
	}

	id, err := res.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("failed to insert report: %w", err)
	}
	return id, nil
}

func (s *Store) GetUnsentReports(batchSize int) ([]*DBReport, error) {
	// Get oldest first
	query := "SELECT id, payload, timestamp, type FROM reports WHERE sent = 0 AND timestamp >= ? ORDER BY id ASC LIMIT ?;"
	rows, err := s.db.Query(query, time.Now().Add(-sendPeriod).UnixMilli(), batchSize)
	if err != nil {
		return nil, fmt.Errorf("failed to query db: %w", err)
	}

	res := make([]*DBReport, 0)
	for rows.Next() {
		dbr := &DBReport{}
		var raw []byte
		var timestamp int64

		if err := rows.Scan(&dbr.id, &raw, &timestamp, &dbr.Type); err != nil {
			rows.Close()
			return nil, fmt.Errorf("failed to iterate over query: %w", err)
		}

		data, err := s.db.Decode(raw)
		if err != nil {
			// fails to decode, it will age out and get removed
			continue
		}

		dbr.Payload = data
		dbr.Timestamp = time.UnixMilli(timestamp)
		res = append(res, dbr)
	}
	rows.Close()

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to iterate fully over query: %w", err)
	}

	return res, nil
}

func (s *Store) markAsSent(reports []*DBReport) error {
	ids := make([]any, 0, len(reports))
	placeholders := make([]string, 0, len(reports))
	for i := range reports {
		ids = append(ids, reports[i].id)
		placeholders = append(placeholders, "?")
	}

	// lovely
	query := "UPDATE reports SET sent = 1 WHERE id IN (" + strings.Join(placeholders, ",") + ");"
	if _, err := s.db.Exec(query, ids...); err != nil {
		return fmt.Errorf("failed to update sent status %w", err)
	}

	return nil
}

// Reports iterates over the reports of the given type on a store, newest first.
// The database must not be used until the iteration is over.
func (s *Store) Reports(storeID uuid.UUID, reportType string) iter.Seq2[*RecordedReport, error] {
	return func(yield func(*RecordedReport, error) bool) {
		query := "SELECT payload, timestamp FROM reports WHERE store = ? AND type = ? ORDER BY timestamp DESC;"
		rows, err := s.db.Query(query, storeID.String(), reportType)
		if err != nil {
			yield(nil, fmt.Errorf("failed to query db: %w", err))
			return
		}
		defer rows.Close()

		for rows.Next() {
			var raw []byte
			var timestamp int64
			if err := rows.Scan(&raw, &timestamp); err != nil {
				yield(nil, fmt.Errorf("failed to iterate over query: %w", err))
				return
			}

			payload, err := s.db.Decode(raw)
			if err != nil {
				yield(nil, fmt.Errorf("failed to decode report: %w", err))
				return
			}

			report := &RecordedReport{Timestamp: time.UnixMilli(timestamp)}
			if err := json.Unmarshal(payload, &report.Report); err != nil {
				yield(nil, fmt.Errorf("failed to decode report: %w", err))
				return
			}
			if !yield(report, nil) {
				return
			}
		}

		if err := rows.Err(); err != nil {
			yield(nil, fmt.Errorf("failed to iterate fully over query: %w", err))
		}
	}
}

// FirstReport returns when the oldest report on a store was recorded, or the
// zero time if there is none.
func (s *Store) FirstReport(storeID uuid.UUID) (time.Time, error) {
	var timestamp sql.NullInt64
	query := "SELECT MIN(timestamp) FROM reports WHERE store = ?;"
	if err := s.db.QueryRow(query, storeID.String()).Scan(&timestamp); err != nil {
		return time.Time{}, fmt.Errorf("failed to query db: %w", err)
	}
	if !timestamp.Valid {
		return time.Time{}, nil
	}
	return time.UnixMilli(timestamp.Int64), nil
}

// DeleteExpired removes the reports and runs that are of no use anymore at now.
// The last check and the last restore of each store never expire.
func (s *Store) DeleteExpired(now time.Time) error {
	query := `DELETE FROM reports
		WHERE timestamp < ?
		AND NOT (type = 'backup' AND timestamp >= ?)
		AND id NOT IN (
			SELECT MAX(id) FROM reports
			WHERE type IN ('check', 'restore') AND store != ''
			GROUP BY store, type
		);`
	_, err := s.db.Exec(query, now.Add(-sendPeriod).UnixMilli(), now.Add(-backupPeriod).UnixMilli())
	if err != nil {
		return fmt.Errorf("failed to delete reports: %w", err)
	}

	return s.deleteExpiredRuns(now)
}

func (s *Store) Close() error {
	return s.db.Close()
}

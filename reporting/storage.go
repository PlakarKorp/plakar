package reporting

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/PlakarKorp/kloset/caching/sqlite"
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

type DBReport struct {
	id        uint64
	Payload   []byte
	Timestamp time.Time
	Type      string
}

type Store struct {
	db *sqlite.SQLiteCache
}

func OpenReportDB(path string) (*Store, error) {
	db, err := sqlite.New(path, "reports.db", &sqlite.Options{
		DeleteOnClose: false,
		Compressed:    true,
		Schema:        schema,
	})

	if err != nil {
		return nil, fmt.Errorf("failed to open report db: %w", err)
	}

	return &Store{db}, nil
}

func (s *Store) StoreReport(report *Report) error {
	payload, err := json.Marshal(report)
	if err != nil {
		return fmt.Errorf("failed to encode payload: %w", err)
	}

	query := "INSERT INTO reports(payload, timestamp, type) VALUES (?, ?, ?);"
	_, err = s.db.Exec(query, s.db.Encode(payload), time.Now().UnixMilli(), report.Type)
	if err != nil {
		return fmt.Errorf("failed to insert report: %w", err)
	}

	return nil
}

func (s *Store) GetUnsentReports(batchSize int) ([]*DBReport, error) {
	// Get oldest first
	query := "SELECT id, payload, timestamp, type FROM reports WHERE sent = 0 ORDER BY id ASC LIMIT ?;"
	rows, err := s.db.Query(query, batchSize)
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

func (s *Store) DeleteOlderThan(t time.Time) error {
	if _, err := s.db.Exec("DELETE FROM reports WHERE timestamp < ?", t.UnixMilli()); err != nil {
		return fmt.Errorf("failed to delete reports %w", err)
	}

	return nil
}

func (s *Store) Close() error {
	return s.db.Close()
}

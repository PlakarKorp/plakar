package reporting

import (
	"testing"
	"time"

	"github.com/PlakarKorp/kloset/caching/sqlite"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

const day = 24 * time.Hour

func openTestDB(t *testing.T, dir string) *Store {
	t.Helper()
	db, err := OpenReportDB(dir)
	require.NoError(t, err)
	t.Cleanup(func() { db.Close() })
	return db
}

// record stores a report as if it was age old. Its size tells it from others.
func record(t *testing.T, db *Store, storeID uuid.UUID, reportType string, age time.Duration, size int) {
	t.Helper()
	_, err := db.storeReport(storeID, &Report{Type: reportType, Backup: &BackupReport{Size: size}})
	require.NoError(t, err)
	_, err = db.db.Exec("UPDATE reports SET timestamp = ? WHERE id = (SELECT MAX(id) FROM reports)",
		time.Now().Add(-age).UnixMilli())
	require.NoError(t, err)
}

func sizes(t *testing.T, db *Store, storeID uuid.UUID, reportType string) []int {
	t.Helper()
	var res []int
	for report, err := range db.Reports(storeID, reportType) {
		require.NoError(t, err)
		res = append(res, report.Backup.Size)
	}
	return res
}

func TestReportsOfAStore(t *testing.T) {
	db := openTestDB(t, t.TempDir())
	store, other := uuid.New(), uuid.New()

	first, err := db.FirstReport(store)
	require.NoError(t, err)
	require.True(t, first.IsZero())

	record(t, db, store, "backup", 2*day, 1)
	record(t, db, store, "backup", day, 2)
	record(t, db, store, "check", 3*day, 3)
	record(t, db, other, "backup", 4*day, 4)

	require.Equal(t, []int{2, 1}, sizes(t, db, store, "backup"), "newest first")
	require.Equal(t, []int{4}, sizes(t, db, other, "backup"))
	require.Empty(t, sizes(t, db, store, "restore"))

	first, err = db.FirstReport(store)
	require.NoError(t, err)
	require.WithinDuration(t, time.Now().Add(-3*day), first, time.Minute)

	// The database is usable again after an iteration that stopped early.
	for range db.Reports(store, "backup") {
		break
	}
	require.Equal(t, []int{2, 1}, sizes(t, db, store, "backup"))
}

func TestReportsUndecodable(t *testing.T) {
	db := openTestDB(t, t.TempDir())
	store := uuid.New()
	record(t, db, store, "backup", 0, 1)

	for _, payload := range [][]byte{[]byte("not compressed"), db.db.Encode([]byte("not json"))} {
		_, err := db.db.Exec("UPDATE reports SET payload = ?", payload)
		require.NoError(t, err)
		for report, err := range db.Reports(store, "backup") {
			require.Error(t, err)
			require.Nil(t, report)
		}
	}
}

func TestDeleteExpired(t *testing.T) {
	db := openTestDB(t, t.TempDir())
	store, other := uuid.New(), uuid.New()

	record(t, db, store, "backup", 401*day, 1)
	record(t, db, store, "backup", 399*day, 2)
	record(t, db, store, "check", 500*day, 3)
	record(t, db, store, "check", 450*day, 4)
	record(t, db, other, "check", 600*day, 5)
	record(t, db, store, "restore", 40*day, 6)
	record(t, db, store, "sync", 31*day, 7)
	record(t, db, store, "sync", 29*day, 8)

	require.NoError(t, db.DeleteExpired(time.Now()))
	require.Equal(t, []int{2}, sizes(t, db, store, "backup"))
	require.Equal(t, []int{4}, sizes(t, db, store, "check"), "the last check stays")
	require.Equal(t, []int{5}, sizes(t, db, other, "check"))
	require.Equal(t, []int{6}, sizes(t, db, store, "restore"), "the last restore stays")
	require.Equal(t, []int{8}, sizes(t, db, store, "sync"))
}

// Keeping reports for longer must not send more of them.
func TestGetUnsentReports(t *testing.T) {
	db := openTestDB(t, t.TempDir())
	record(t, db, uuid.New(), "backup", 31*day, 1)
	record(t, db, uuid.New(), "backup", 29*day, 2)
	record(t, db, uuid.New(), "backup", 0, 3)

	reports, err := db.GetUnsentReports(10)
	require.NoError(t, err)
	require.Len(t, reports, 2)
	require.Contains(t, string(reports[0].Payload), `"size":2`)

	require.NoError(t, db.markAsSent(reports[:1]))
	reports, err = db.GetUnsentReports(10)
	require.NoError(t, err)
	require.Len(t, reports, 1)
	require.Contains(t, string(reports[0].Payload), `"size":3`)
}

// Databases from before reports had a store keep their unsent reports.
func TestOpenReportDBUpgrade(t *testing.T) {
	dir := t.TempDir()
	old, err := sqlite.New(dir, "reports.db", &sqlite.Options{Compressed: true, Schema: schema})
	require.NoError(t, err)
	_, err = old.Exec("INSERT INTO reports(payload, timestamp, type) VALUES (?, ?, 'backup')",
		old.Encode([]byte(`{"type":"backup"}`)), time.Now().UnixMilli())
	require.NoError(t, err)
	require.NoError(t, old.Close())

	for range 2 {
		db, err := OpenReportDB(dir)
		require.NoError(t, err)
		reports, err := db.GetUnsentReports(10)
		require.NoError(t, err)
		require.Len(t, reports, 1)
		require.NoError(t, db.Close())
	}

	db := openTestDB(t, dir)
	store := uuid.New()
	record(t, db, store, "backup", 0, 1)
	require.Equal(t, []int{1}, sizes(t, db, store, "backup"))
}

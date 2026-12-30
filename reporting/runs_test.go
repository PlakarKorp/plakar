package reporting

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func storeTestRun(t *testing.T, db *Store, storeID uuid.UUID, run Run, age time.Duration) {
	t.Helper()
	run.Timestamp = time.Now().Add(-age)
	require.NoError(t, db.StoreRun(storeID, &run))
	if run.Report != nil {
		_, err := db.db.Exec("UPDATE reports SET timestamp = ? WHERE id = (SELECT MAX(id) FROM reports)",
			run.Timestamp.UnixMilli())
		require.NoError(t, err)
	}
}

func targets(t *testing.T, db *Store, storeID uuid.UUID, filter RunFilter) ([]string, int) {
	t.Helper()
	runs, total, err := db.Runs(storeID, filter)
	require.NoError(t, err)
	res := make([]string, 0)
	for _, run := range runs {
		res = append(res, run.Target)
	}
	return res, total
}

func TestRuns(t *testing.T) {
	db := openTestDB(t, t.TempDir())
	store, other := uuid.New(), uuid.New()

	backup := func(errors uint64) *Report {
		return &Report{Type: "backup", Backup: &BackupReport{Root: "/home", Errors: errors}}
	}
	storeTestRun(t, db, store, Run{Type: "backup", Target: "ok", Took: time.Minute, Report: backup(0)}, 4*day)
	storeTestRun(t, db, store, Run{Type: "backup", Target: "partial", Report: backup(3)}, 3*day)
	storeTestRun(t, db, store, Run{Type: "backup", Target: "failed", Error: "disk full"}, 2*day)
	storeTestRun(t, db, store, Run{Type: "check", Target: "damaged", Error: "check failed for 1 snapshot",
		Report: &Report{Type: "check", Check: &ChecksReport{Errors: 1}}}, day)
	storeTestRun(t, db, other, Run{Type: "backup", Target: "other", Report: backup(0)}, 0)

	runs, total, err := db.Runs(store, RunFilter{})
	require.NoError(t, err)
	require.Equal(t, 4, total)
	require.Len(t, runs, 4)

	require.Equal(t, RunFailed, runs[0].Status)
	require.Equal(t, uint64(1), runs[0].Report.Check.Errors)
	require.Equal(t, RunFailed, runs[1].Status)
	require.Equal(t, "disk full", runs[1].Error)
	require.Nil(t, runs[1].Report)
	require.Equal(t, RunWarning, runs[2].Status)
	require.Equal(t, RunOK, runs[3].Status)
	require.Equal(t, time.Minute, runs[3].Took)
	require.Equal(t, "/home", runs[3].Report.Backup.Root)
	require.WithinDuration(t, time.Now().Add(-4*day), runs[3].Timestamp, time.Minute)

	for _, tt := range []struct {
		name    string
		filter  RunFilter
		targets []string
		total   int
	}{
		{"type", RunFilter{Type: "backup"}, []string{"failed", "partial", "ok"}, 3},
		{"problems", RunFilter{Problems: true}, []string{"damaged", "failed", "partial"}, 3},
		{"both", RunFilter{Type: "backup", Problems: true}, []string{"failed", "partial"}, 2},
		{"page", RunFilter{Offset: 1, Limit: 2}, []string{"failed", "partial"}, 4},
		{"past the end", RunFilter{Offset: 10, Limit: 2}, []string{}, 4},
		{"no match", RunFilter{Type: "prune"}, []string{}, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, total := targets(t, db, store, tt.filter)
			require.Equal(t, tt.targets, got)
			require.Equal(t, tt.total, total)
		})
	}
}

// A failure without a report has nothing to send, and its message must not be.
func TestFailuresAreNotSent(t *testing.T) {
	db := openTestDB(t, t.TempDir())
	store := uuid.New()
	storeTestRun(t, db, store, Run{Type: "backup", Error: "open /home/secret-project"}, 0)
	storeTestRun(t, db, store, Run{Type: "check", Target: "/home/secret-project", Error: "secret-project is damaged",
		Report: &Report{Type: "check", Check: &ChecksReport{Errors: 1}}}, 0)

	reports, err := db.GetUnsentReports(10)
	require.NoError(t, err)
	require.Len(t, reports, 1)
	require.Equal(t, "check", reports[0].Type)
	require.NotContains(t, string(reports[0].Payload), "secret-project")
}

func TestRunsHidePasswords(t *testing.T) {
	for in, want := range map[string]string{
		"sftp://me:hunter2@host/dir":                       "sftp://me@host/dir",
		"open s3://key:p@ss@host: denied, not s3://a:b@h2": "open s3://key@host: denied, not s3://a@h2",
		"sftp://me@host:22/dir":                            "sftp://me@host:22/dir",
		"http://host:8080/a@b":                             "http://host:8080/a@b",
		"/home/me":                                         "/home/me",
	} {
		db := openTestDB(t, t.TempDir())
		store := uuid.New()
		storeTestRun(t, db, store, Run{Type: "sync", Target: in, Error: in}, 0)
		runs, _, err := db.Runs(store, RunFilter{})
		require.NoError(t, err)
		require.Equal(t, want, runs[0].Target)
		require.Equal(t, want, runs[0].Error)
	}
}

func TestRunsDamagedReport(t *testing.T) {
	db := openTestDB(t, t.TempDir())
	store := uuid.New()
	storeTestRun(t, db, store, Run{Type: "backup", Report: &Report{Type: "backup", Backup: &BackupReport{}}}, 0)

	for _, payload := range [][]byte{[]byte("not compressed"), db.db.Encode([]byte("not json"))} {
		_, err := db.db.Exec("UPDATE reports SET payload = ?", payload)
		require.NoError(t, err)
		runs, _, err := db.Runs(store, RunFilter{})
		require.NoError(t, err)
		require.Len(t, runs, 1)
		require.Nil(t, runs[0].Report)
	}
}

// Runs expire along with reports of the same kind.
func TestDeleteExpiredRuns(t *testing.T) {
	db := openTestDB(t, t.TempDir())
	store := uuid.New()
	run := func(name, reportType string, age time.Duration) {
		storeTestRun(t, db, store, Run{Type: reportType, Target: name, Report: &Report{Type: reportType}}, age)
	}
	fail := func(name, reportType string, age time.Duration) {
		storeTestRun(t, db, store, Run{Type: reportType, Target: name, Error: "no"}, age)
	}
	run("old backup", "backup", 401*day)
	fail("old failed backup", "backup", 401*day)
	run("backup", "backup", 399*day)
	fail("failed backup", "backup", 398*day)
	run("old check", "check", 60*day)
	run("last check", "check", 50*day)
	fail("old failed check", "check", 31*day)
	fail("failed check", "check", 29*day)

	require.NoError(t, db.DeleteExpired(time.Now()))
	got, total := targets(t, db, store, RunFilter{})
	require.Equal(t, []string{"failed check", "last check", "failed backup", "backup"}, got)
	require.Equal(t, 4, total)
}

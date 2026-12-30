package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/PlakarKorp/kloset/snapshot/header"
	"github.com/PlakarKorp/kloset/snapshot/vfs"
	"github.com/PlakarKorp/plakar/reporting"
	ptesting "github.com/PlakarKorp/plakar/testing"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

const day = 24 * time.Hour

func getAnalytics(t *testing.T, mux *http.ServeMux, query string) AnalyticsResponse {
	t.Helper()
	w := get(t, mux, "/api/repository/analytics"+query)
	require.Equal(t, http.StatusOK, w.Code, "body=%s", w.Body.String())
	var res Item[AnalyticsResponse]
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res))
	return res.Item
}

func ptr[T any](v T) *T { return &v }

func TestRepositoryAnalytics(t *testing.T) {
	repo, ctx := ptesting.GenerateRepository(t, bytes.NewBuffer(nil), bytes.NewBuffer(nil), nil)
	now := time.Now()

	for _, s := range []struct {
		age   time.Duration
		files []ptesting.MockFile
	}{
		{60 * day, []ptesting.MockFile{ptesting.NewMockFile("a.txt", 0644, "12345")}},
		{10*day + time.Hour, []ptesting.MockFile{
			ptesting.NewMockFile("a.txt", 0644, "1234567"),
			ptesting.NewMockFile("denied.txt", 0000, "x"),
		}},
		{time.Hour, []ptesting.MockFile{ptesting.NewMockFile("a.txt", 0644, "1234567890")}},
	} {
		snap := ptesting.GenerateSnapshot(t, repo, s.files, ptesting.WithTimestamp(now.Add(-s.age)))
		snap.Close()
	}

	mux := http.NewServeMux()
	SetupRoutes(mux, repo, ctx, "", true)

	t.Run("a month by day", func(t *testing.T) {
		res := getAnalytics(t, mux, "?days=30")
		require.Equal(t, 1, res.IntervalDays)
		require.Len(t, res.Intervals, 30)
		require.Zero(t, res.Unreadable)
		require.Equal(t, 2, res.Snapshots)
		require.Equal(t, 1, res.WithErrors)
		require.Equal(t, uint64(10), res.Size)
		require.Equal(t, ptr(int64(5)), res.SizeChange)
		require.NotNil(t, res.MedianDuration)
		require.Equal(t, uint64(1), res.FileTypes.Text)

		require.Equal(t, 1, res.Intervals[29].Snapshots)
		require.Equal(t, 1, res.Intervals[19].Snapshots)
		require.Equal(t, 1, res.Intervals[19].WithErrors)
		require.Equal(t, []uint64{5}, res.Intervals[0].Sizes)
		require.Equal(t, []uint64{10}, res.Intervals[29].Sizes)

		require.Len(t, res.Sources, 1)
		require.Equal(t, "mock", res.Sources[0].Importer.Type)
		require.Equal(t, 2, res.Sources[0].Snapshots)
		require.WithinDuration(t, now.Add(-time.Hour), res.Sources[0].LastSnapshot, time.Second)
	})

	t.Run("three months by week, by default", func(t *testing.T) {
		res := getAnalytics(t, mux, "")
		require.Equal(t, 7, res.IntervalDays)
		require.Len(t, res.Intervals, 13)
		require.Equal(t, 3, res.Snapshots)
		require.Nil(t, res.SizeChange)
		require.Equal(t, []uint64{0}, res.Intervals[0].Sizes)
		require.Nil(t, res.Intervals[0].MedianDuration)
	})

	t.Run("bad days is a 400", func(t *testing.T) {
		for _, days := range []string{"0", "-1", "x", "3651"} {
			w := get(t, mux, "/api/repository/analytics?days="+days)
			require.Equal(t, http.StatusBadRequest, w.Code, "days=%s body=%s", days, w.Body.String())
		}
	})
}

// An empty store has empty, non-null lists.
func TestRepositoryAnalyticsEmpty(t *testing.T) {
	repo, ctx := ptesting.GenerateRepository(t, bytes.NewBuffer(nil), bytes.NewBuffer(nil), nil)
	mux := http.NewServeMux()
	SetupRoutes(mux, repo, ctx, "", true)

	res := getAnalytics(t, mux, "?days=7")
	require.NotNil(t, res.Sources)
	require.Empty(t, res.Sources)
	require.Len(t, res.Intervals, 7)
	require.NotNil(t, res.Intervals[0].Sizes)
	require.Zero(t, res.Snapshots)
	require.Nil(t, res.MedianDuration)
	require.Nil(t, res.SizeChange)
}

// The figures that come from the reports of the store.
func TestRepositoryAnalyticsActivity(t *testing.T) {
	repo, ctx := ptesting.GenerateRepository(t, bytes.NewBuffer(nil), bytes.NewBuffer(nil), nil)
	snap := ptesting.GenerateSnapshot(t, repo, []ptesting.MockFile{ptesting.NewMockFile("a.txt", 0644, "12345")})
	importer := snap.Header.GetSource(0).Importer
	snap.Close()

	mux := http.NewServeMux()
	SetupRoutes(mux, repo, ctx, "", true)

	record := func(storeID uuid.UUID, reports ...*reporting.Report) {
		t.Helper()
		db, err := reporting.OpenReportDB(ctx.CacheDir)
		require.NoError(t, err)
		defer db.Close()
		for _, report := range reports {
			require.NoError(t, db.StoreRun(storeID, &reporting.Run{Type: report.Type, Report: report}))
		}
	}
	backup := func(root string, written int64) *reporting.Report {
		return &reporting.Report{Type: "backup", Backup: &reporting.BackupReport{
			Origin: importer.Origin, Root: root, Store: reporting.StoreIO{BytesWritten: written},
		}}
	}
	check := func(snapshots int, errors uint64) *reporting.Report {
		return &reporting.Report{Type: "check", Check: &reporting.ChecksReport{
			Errors: errors, Checks: make([]reporting.CheckReport, snapshots),
		}}
	}
	restore := &reporting.Report{Type: "restore", Restore: &reporting.RestoreReport{}}

	record(uuid.New(), backup(importer.Directory, 1000), check(9, 9), restore)
	res := getAnalytics(t, mux, "?days=2")
	require.Equal(t, &AnalyticsActivity{}, res.Activity)
	require.Nil(t, res.Intervals[1].Written)
	require.Nil(t, res.Sources[0].Written)

	record(repo.CacheID(), backup(importer.Directory, 10), backup("/pruned", 5), check(3, 1), check(0, 0), restore)
	res = getAnalytics(t, mux, "?days=2")
	require.Equal(t, int64(15), res.Activity.Written)
	require.Equal(t, 3, res.Activity.LastCheck.Snapshots)
	require.Equal(t, uint64(1), res.Activity.LastCheck.Errors)
	require.WithinDuration(t, time.Now(), res.Activity.LastCheck.Timestamp, time.Minute)
	require.WithinDuration(t, time.Now(), *res.Activity.LastRestore, time.Minute)
	require.Nil(t, res.Intervals[0].Written, "nothing was recorded yet")
	require.Equal(t, ptr(int64(15)), res.Intervals[1].Written)
	require.Equal(t, ptr(int64(10)), res.Sources[0].Written)

	// Unreadable reports do not take the other figures away.
	require.NoError(t, os.RemoveAll(filepath.Join(ctx.CacheDir, "reports.db")))
	require.NoError(t, os.Mkdir(filepath.Join(ctx.CacheDir, "reports.db"), 0700))
	res = getAnalytics(t, mux, "?days=2")
	require.Nil(t, res.Activity)
	require.Equal(t, uint64(5), res.Size)
}

func TestComputeAnalytics(t *testing.T) {
	now := time.Date(2026, 6, 30, 12, 0, 0, 0, time.UTC)
	snap := func(age time.Duration, directory string, size uint64, duration time.Duration) *header.Header {
		return &header.Header{
			Timestamp: now.Add(-age),
			Duration:  duration,
			Sources: []header.Source{{
				Importer: header.Importer{Type: "fs", Origin: "host", Directory: directory},
				Summary: vfs.Summary{
					Directory: vfs.Directory{Size: 1},
					Below:     vfs.Below{Size: size - 1},
				},
			}},
		}
	}

	t.Run("adds up the latest snapshot of each source", func(t *testing.T) {
		res := computeAnalytics([]*header.Header{
			snap(time.Hour, "/a", 30, 0),
			snap(5*day, "/a", 10, 0),
			snap(40*day, "/b", 100, 0),
			snap(2*day, "/a", 20, 0),
		}, now, 3)

		require.Equal(t, uint64(130), res.Size)
		require.Equal(t, ptr(int64(20)), res.SizeChange)
		require.Equal(t, "/b", res.Sources[0].Importer.Directory)
		require.Equal(t, ptr(int64(0)), res.Sources[0].SizeChange)
		require.Zero(t, res.Sources[0].Snapshots)
		require.Equal(t, ptr(int64(20)), res.Sources[1].SizeChange)
		require.Equal(t, 2, res.Sources[1].Snapshots)
		require.Equal(t, []uint64{100, 20}, res.Intervals[0].Sizes)
		require.Equal(t, []uint64{100, 20}, res.Intervals[1].Sizes)
		require.Equal(t, []uint64{100, 30}, res.Intervals[2].Sizes)
	})

	t.Run("reports a shrinking source", func(t *testing.T) {
		res := computeAnalytics([]*header.Header{
			snap(10*day, "/a", 30, 0),
			snap(day, "/a", 10, 0),
		}, now, 7)
		require.Equal(t, ptr(int64(-20)), res.SizeChange)
	})

	t.Run("a source seen since the period started has no change", func(t *testing.T) {
		res := computeAnalytics([]*header.Header{
			snap(10*day, "/a", 30, 0),
			snap(day, "/new", 10, 0),
		}, now, 7)
		require.Equal(t, ptr(int64(10)), res.SizeChange)
		require.Equal(t, ptr(int64(0)), res.Sources[0].SizeChange)
		require.Nil(t, res.Sources[1].SizeChange)
	})

	t.Run("counts files", func(t *testing.T) {
		before, after := snap(10*day, "/a", 1, 0), snap(day, "/a", 1, 0)
		before.Sources[0].Summary.Below.Files = 5
		after.Sources[0].Summary.Directory.Files = 1
		after.Sources[0].Summary.Below.Files = 2
		res := computeAnalytics([]*header.Header{before, after}, now, 7)
		require.Equal(t, uint64(3), res.Sources[0].Files)
		require.Equal(t, ptr(int64(-2)), res.Sources[0].FilesChange)
	})

	t.Run("sudden size changes", func(t *testing.T) {
		const mb = 1 << 20
		for _, tt := range []struct {
			name  string
			sizes []uint64 // latest first
			from  *uint64
		}{
			{"first backup", []uint64{10 * mb}, nil},
			{"halved", []uint64{5 * mb, 10 * mb}, ptr(uint64(10 * mb))},
			{"doubled", []uint64{10 * mb, 5 * mb}, ptr(uint64(5 * mb))},
			{"grew a bit", []uint64{9 * mb, 5 * mb}, nil},
			{"small source", []uint64{10, 1000}, nil},
			{"changed before the last backup", []uint64{5 * mb, 5 * mb, 10 * mb}, nil},
		} {
			var headers []*header.Header
			for i, size := range tt.sizes {
				headers = append(headers, snap(time.Duration(i+1)*day, "/a", size, 0))
			}
			res := computeAnalytics(headers, now, 7)
			require.Equal(t, tt.from, res.Sources[0].SuddenFrom, tt.name)
		}
	})

	t.Run("overdue sources", func(t *testing.T) {
		for _, tt := range []struct {
			name    string
			ages    []int // days
			usual   *int
			overdue bool
		}{
			{"too few backups to tell", []int{50, 51, 52}, nil, false},
			{"on time", []int{1, 2, 3, 4}, ptr(1), false},
			{"one missed", []int{2, 3, 4, 5}, ptr(1), false},
			{"daily, stopped", []int{3, 4, 5, 6}, ptr(1), true},
			{"weekly, stopped", []int{50, 57, 64, 71}, ptr(7), true},
			{"weekly, on time", []int{6, 13, 20, 27}, ptr(7), false},
			{"on working days, over a weekend", []int{3, 4, 5, 6, 7, 10, 11}, ptr(1), false},
			{"thinned out by pruning", []int{4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 44, 74, 104}, ptr(1), true},
			{"several a day", []int{0, 0, 0, 0, 0}, nil, false},
		} {
			var headers []*header.Header
			for i, age := range tt.ages {
				headers = append(headers, snap(time.Duration(age)*day-time.Duration(i+1)*time.Minute, "/a", 1, 0))
			}
			res := computeAnalytics(headers, now, 7)
			require.Equal(t, tt.usual, res.Sources[0].UsualDays, tt.name)
			require.Equal(t, tt.overdue, res.Sources[0].Overdue, tt.name)
		}
	})

	t.Run("sources past the series limit are added up", func(t *testing.T) {
		headers := []*header.Header{}
		for i, directory := range []string{"/a", "/b", "/c", "/d", "/e", "/f", "/g"} {
			headers = append(headers, snap(time.Hour, directory, uint64(i+1), 0))
		}
		res := computeAnalytics(headers, now, 1)
		require.Len(t, res.Sources, 7)
		require.Equal(t, []uint64{7, 6, 5, 4, 3}, res.Intervals[0].Sizes)
		require.Equal(t, uint64(3), res.Intervals[0].OtherSize)
	})

	t.Run("median duration", func(t *testing.T) {
		res := computeAnalytics([]*header.Header{
			snap(time.Hour, "/a", 1, 9*time.Second),
			snap(2*time.Hour, "/a", 1, time.Second),
			snap(3*time.Hour, "/a", 1, 2*time.Second),
			snap(30*time.Hour, "/a", 1, 4*time.Second),
		}, now, 2)
		require.Equal(t, ptr(3*time.Second), res.MedianDuration)
		require.Equal(t, ptr(4*time.Second), res.Intervals[0].MedianDuration)
		require.Equal(t, ptr(2*time.Second), res.Intervals[1].MedianDuration)
	})

	t.Run("a snapshot from the future counts in the last interval", func(t *testing.T) {
		res := computeAnalytics([]*header.Header{snap(-2*day, "/a", 5, 0)}, now, 2)
		require.Equal(t, 1, res.Intervals[1].Snapshots)
		require.Equal(t, []uint64{0}, res.Intervals[0].Sizes)
		require.Equal(t, []uint64{5}, res.Intervals[1].Sizes)
	})

	t.Run("intervals keep their time of day when the clock changes", func(t *testing.T) {
		paris, err := time.LoadLocation("Europe/Paris")
		require.NoError(t, err)
		res := computeAnalytics(nil, time.Date(2026, 10, 26, 23, 30, 0, 0, paris), 3)
		for i, day := range []int{23, 24, 25} {
			require.Equal(t, time.Date(2026, 10, day, 23, 30, 0, 0, paris), res.Intervals[i].Start)
		}
	})

	t.Run("intervals cover the period and end now", func(t *testing.T) {
		res := computeAnalytics(nil, now, 32)
		require.Equal(t, 7, res.IntervalDays)
		require.Len(t, res.Intervals, 5)
		require.Equal(t, now.Add(-35*day), res.Intervals[0].Start)
		require.Equal(t, now, res.Intervals[4].End)
	})
}

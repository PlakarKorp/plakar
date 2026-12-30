package api

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/PlakarKorp/plakar/reporting"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func getRuns(t *testing.T, mux *http.ServeMux, query string) Items[Run] {
	t.Helper()
	w := get(t, mux, "/api/repository/runs"+query)
	require.Equal(t, http.StatusOK, w.Code, "body=%s", w.Body.String())
	var res Items[Run]
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res))
	return res
}

func TestRepositoryRuns(t *testing.T) {
	mux, repo, snap, ctx := server(t, "")
	defer snap.Close()
	snapshotID := snap.Header.Identifier[:]
	gone := make([]byte, len(snapshotID))

	res := getRuns(t, mux, "")
	require.Zero(t, res.Total)
	require.NotNil(t, res.Items)

	start := time.Now().Add(-time.Hour)
	db, err := reporting.OpenReportDB(ctx.CacheDir)
	require.NoError(t, err)
	record := func(storeID uuid.UUID, run reporting.Run, report *reporting.Report) {
		t.Helper()
		start = start.Add(time.Minute)
		run.Timestamp, run.Report = start, report
		require.NoError(t, db.StoreRun(storeID, &run))
	}
	record(repo.CacheID(), reporting.Run{Type: "backup", Target: "@home", Took: time.Second},
		&reporting.Report{Type: "backup", Backup: &reporting.BackupReport{
			SnapshotID: snapshotID, Origin: "host", Root: "/home", LogicalSize: 42, Errors: 2,
			Content: reporting.BackupContent{Files: 3, Directories: 1},
			Store:   reporting.StoreIO{BytesWritten: 7},
		}})
	record(repo.CacheID(), reporting.Run{Type: "check"}, &reporting.Report{Type: "check", Check: &reporting.ChecksReport{
		Checks: []reporting.CheckReport{{SnapshotID: snapshotID}, {SnapshotID: gone}},
	}})
	record(repo.CacheID(), reporting.Run{Type: "restore", Target: "/tmp/out"},
		&reporting.Report{Type: "restore", Restore: &reporting.RestoreReport{SnapshotID: snapshotID}})
	record(repo.CacheID(), reporting.Run{Type: "sync", Target: "to @offsite", Error: "failed"},
		&reporting.Report{Type: "sync", Sync: &reporting.SyncsReport{Errors: 1, Syncs: []reporting.SyncReport{{SnapshotID: snapshotID}}}})
	record(repo.CacheID(), reporting.Run{Type: "rm"},
		&reporting.Report{Type: "rm", Rm: &reporting.RmReport{SnapshotIDs: [][]byte{gone}}})
	many := make([][]byte, 60)
	for i := range many {
		many[i] = gone
	}
	record(repo.CacheID(), reporting.Run{Type: "prune"},
		&reporting.Report{Type: "prune", Prune: &reporting.PruneReport{SnapshotIDs: many}})
	record(repo.CacheID(), reporting.Run{Type: "backup", Target: "/data", Error: "disk full"}, nil)
	record(uuid.New(), reporting.Run{Type: "backup", Target: "another store"}, nil)
	require.NoError(t, db.Close())

	res = getRuns(t, mux, "")
	require.Equal(t, 7, res.Total)
	require.Len(t, res.Items, 7)

	failed, prune, rm, sync, restore, check, backup := res.Items[0], res.Items[1], res.Items[2], res.Items[3], res.Items[4], res.Items[5], res.Items[6]
	id := snapid(snap)

	require.Equal(t, reporting.RunFailed, failed.Status)
	require.Equal(t, "disk full", failed.Error)
	require.Equal(t, "/data", failed.Target)
	require.Nil(t, failed.Backup)
	require.NotNil(t, failed.Snapshots)

	require.Equal(t, 60, prune.SnapshotsTotal)
	require.Len(t, prune.Snapshots, 50)
	require.Equal(t, 1, rm.SnapshotsTotal)
	require.False(t, rm.Snapshots[0].Exists)
	require.Equal(t, uint64(1), sync.Errors)
	require.Equal(t, []RunSnapshot{{ID: id, Exists: true}}, sync.Snapshots)
	require.Equal(t, "/tmp/out", restore.Target)
	require.Equal(t, []RunSnapshot{{ID: id, Exists: true}}, restore.Snapshots)
	require.True(t, check.Snapshots[0].Exists)
	require.False(t, check.Snapshots[1].Exists)

	require.Equal(t, reporting.RunWarning, backup.Status)
	require.Equal(t, time.Second, backup.Took)
	require.Equal(t, uint64(2), backup.Errors)
	require.Equal(t, &RunBackup{Origin: "host", Root: "/home", Files: 3, Directories: 1, Size: 42, Written: 7}, backup.Backup)

	require.Equal(t, 2, getRuns(t, mux, "?type=backup").Total)
	require.Equal(t, 3, getRuns(t, mux, "?problems=true").Total)
	require.Equal(t, 7, getRuns(t, mux, "?problems=false").Total)
	page := getRuns(t, mux, "?limit=1&offset=1")
	require.Equal(t, 7, page.Total)
	require.Equal(t, []Run{prune}, page.Items)

	for _, query := range []string{"?type=nope", "?problems=maybe", "?limit=0", "?limit=101", "?offset=-1"} {
		require.Equal(t, http.StatusBadRequest, get(t, mux, "/api/repository/runs"+query).Code, query)
	}

	require.NoError(t, os.RemoveAll(filepath.Join(ctx.CacheDir, "reports.db")))
	require.NoError(t, os.Mkdir(filepath.Join(ctx.CacheDir, "reports.db"), 0700))
	require.Equal(t, http.StatusInternalServerError, get(t, mux, "/api/repository/runs").Code)
}

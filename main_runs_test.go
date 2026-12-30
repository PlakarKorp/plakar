package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/PlakarKorp/kloset/caching/sqlite"
	"github.com/PlakarKorp/plakar/reporting"
	"github.com/PlakarKorp/plakar/utils"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// recordedRuns returns every run in a cache directory, newest first.
func recordedRuns(t *testing.T, cacheDir string) []*reporting.Run {
	t.Helper()
	db, err := reporting.OpenReportDB(cacheDir)
	require.NoError(t, err)
	defer db.Close()

	raw, err := sqlite.New(cacheDir, "reports.db", &sqlite.Options{})
	require.NoError(t, err)
	defer raw.Close()
	var store uuid.UUID
	require.NoError(t, raw.QueryRow("SELECT DISTINCT store FROM runs").Scan(&store))

	runs, _, err := db.Runs(store, reporting.RunFilter{})
	require.NoError(t, err)
	return runs
}

func TestEntryPointRecordsRuns(t *testing.T) {
	t.Setenv(plaintextEnv, "1")
	cacheDir := shortCacheDir(t)
	startFakeCached(t, cacheDir, utils.GetVersion())
	repoDir := filepath.Join(t.TempDir(), "repo")
	dataDir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dataDir, "file.txt"), []byte("hello\n"), 0600))

	run := func(wantStatus int, args ...string) {
		t.Helper()
		status, _, stderr := runEntryPoint(t, append([]string{"-cachedir", cacheDir, "at", repoDir}, args...)...)
		require.Equalf(t, wantStatus, status, "%v: %s", args, stderr)
	}
	run(0, "create", "-plaintext")
	run(0, "backup", dataDir)
	run(1, "backup", "@nowhere")
	run(1, "rm", "-apply", "deadbeef")
	run(1, "sync", "to", "@nowhere")

	// Neither previews nor commands that change nothing are recorded.
	run(0, "backup", "-dry-run", dataDir)
	run(1, "backup", "-dry-run", "@nowhere")
	run(1, "rm", "deadbeef")
	run(0, "ls")

	runs := recordedRuns(t, cacheDir)
	require.Len(t, runs, 3)

	require.Equal(t, "rm", runs[0].Type)
	require.Equal(t, "deadbeef", runs[0].Target)
	require.Equal(t, reporting.RunFailed, runs[0].Status)
	require.Contains(t, runs[0].Error, "deadbeef")

	require.Equal(t, "backup", runs[1].Type)
	require.Equal(t, "@nowhere", runs[1].Target)
	require.Equal(t, reporting.RunFailed, runs[1].Status)
	require.Contains(t, runs[1].Error, "could not resolve importer")
	require.Nil(t, runs[1].Report)

	require.Equal(t, "backup", runs[2].Type)
	require.Equal(t, reporting.RunOK, runs[2].Status)
	require.Equal(t, dataDir, runs[2].Target)
	require.Positive(t, runs[2].Took)
	require.Equal(t, uint64(1), runs[2].Report.Backup.Content.Files)
}

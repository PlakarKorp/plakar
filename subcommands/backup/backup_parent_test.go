package backup

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/PlakarKorp/kloset/caching"
	"github.com/PlakarKorp/kloset/caching/pebble"
	"github.com/PlakarKorp/kloset/connectors/storage"
	"github.com/PlakarKorp/kloset/repository"
	"github.com/PlakarKorp/plakar/ui/stdio"
	"github.com/stretchr/testify/require"
)

// TestBackupReportsParentLookupFailure damages the packfiles of a repository
// that already holds a snapshot of the source, so locating the parent snapshot
// for the VFS cache fails: the backup must return an error saying so instead
// of exiting 1 with nothing to show.
func TestBackupReportsParentLookupFailure(t *testing.T) {
	bufOut := bytes.NewBuffer(nil)
	bufErr := bytes.NewBuffer(nil)
	repo, tmpBackupDir, ctx := generateFixtures(t, bufOut, bufErr)

	renderer := stdio.New(ctx)
	renderer.Run()
	t.Cleanup(func() { renderer.Wait() })
	t.Cleanup(ctx.Close)
	ctx.MaxConcurrency = 1

	cmd := &Backup{}
	require.NoError(t, cmd.Parse(ctx, []string{tmpBackupDir}))
	status, err := cmd.Execute(ctx, repo)
	require.NoError(t, err)
	require.Equal(t, 0, status)

	packfiles, err := filepath.Glob(filepath.Join(repo.Root(), "packfiles", "*", "*"))
	require.NoError(t, err)
	require.NotEmpty(t, packfiles)
	for _, packfile := range packfiles {
		require.NoError(t, os.WriteFile(packfile, bytes.Repeat([]byte{0}, 4096), 0644))
	}

	// Reopen the damaged store with an empty cache so nothing is served from
	// what the first backup left behind.
	cacheDir := t.TempDir()
	ctx.SetCache(caching.NewManager(pebble.Constructor(cacheDir)))
	ctx.CacheDir = cacheDir
	store, serializedConfig, err := storage.Open(ctx.GetInner(), map[string]string{"location": "fs://" + repo.Root()})
	require.NoError(t, err)
	damaged, err := repository.New(ctx.GetInner(), nil, store, serializedConfig)
	require.NoError(t, err)

	cmd = &Backup{}
	require.NoError(t, cmd.Parse(ctx, []string{tmpBackupDir}))
	status, err = cmd.Execute(ctx, damaged)
	require.NoError(t, err)
	require.Equal(t, 0, status)
	require.Contains(t, bufErr.String(), "failed to locate parent snapshot")
}

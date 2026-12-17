package restore

import (
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	"github.com/PlakarKorp/plakar/subcommands"
	"github.com/stretchr/testify/require"
)

func TestRestoreParseRejectsUnknownFlag(t *testing.T) {
	_, snap, ctx := generateSnapshot(t)
	defer snap.Close()
	err := (&Restore{}).Parse(ctx, []string{"--no-such-flag"})
	var usage subcommands.ErrUsage
	require.ErrorAs(t, err, &usage)
}

// Restoring into a location that cannot hold the files fails, and the
// post-restore hook is not run.
func TestRestoreExportFailure(t *testing.T) {
	repo, snap, ctx := generateSnapshot(t)
	defer snap.Close()

	tmp := t.TempDir()
	blocker := filepath.Join(tmp, "not-a-dir")
	require.NoError(t, os.WriteFile(blocker, []byte("x"), 0o600))
	postMark := filepath.Join(tmp, "post")

	id := snap.Header.GetIndexID()
	cmd := &Restore{}
	require.NoError(t, cmd.Parse(ctx, []string{"-to", blocker, "-post-hook", "touch " + postMark, hex.EncodeToString(id[:])}))
	status, err := cmd.Execute(ctx, repo)
	require.Error(t, err)
	require.Equal(t, 1, status)
	require.NoFileExists(t, postMark)
	data, rerr := os.ReadFile(blocker)
	require.NoError(t, rerr)
	require.Equal(t, "x", string(data), "the existing file must be left untouched")
}

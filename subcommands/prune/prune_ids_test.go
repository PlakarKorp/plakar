package prune

import (
	"bytes"
	"encoding/hex"
	"strings"
	"testing"

	"github.com/PlakarKorp/kloset/objects"
	"github.com/PlakarKorp/kloset/repository"
	ptesting "github.com/PlakarKorp/plakar/testing"
	"github.com/stretchr/testify/require"
)

func remainingSnapshots(t *testing.T, repo *repository.Repository) map[objects.MAC]struct{} {
	t.Helper()
	require.NoError(t, repo.RebuildState())
	out := map[objects.MAC]struct{}{}
	for id, err := range repo.ListSnapshots() {
		require.NoError(t, err)
		out[id] = struct{}{}
	}
	return out
}

func TestPruneParseRejectsUnknownFlag(t *testing.T) {
	_, ctx := ptesting.GenerateRepository(t, nil, nil, nil)
	require.Error(t, (&Prune{}).Parse(ctx, []string{"-no-such-flag"}))
}

// prune does not select by snapshot ID: ignoring one would apply the retention
// rules to the whole repository instead.
func TestPruneParseRejectsSnapshotIDs(t *testing.T) {
	for name, args := range map[string][]string{
		"ID alone":           {"abc123"},
		"ID with a filter":   {"-tag", "nightly", "abc123"},
		"ID with retention":  {"-apply", "-per-year=1", "abc123"},
		"several IDs":        {"abc123", "def456"},
		"empty ID":           {"-per-year=1", ""},
		"flag after the ID":  {"abc123", "-apply"},
		"ID after separator": {"-per-year=1", "--", "abc123"},
	} {
		t.Run(name, func(t *testing.T) {
			_, ctx := ptesting.GenerateRepository(t, nil, nil, nil)
			require.ErrorContains(t, (&Prune{}).Parse(ctx, args), "too many arguments")
		})
	}
}

// The dry-run plan shows each snapshot's tags.
func TestPrunePlanShowsTags(t *testing.T) {
	bufOut := bytes.NewBuffer(nil)
	repo, ctx := ptesting.GenerateRepository(t, bufOut, bytes.NewBuffer(nil), nil)
	snap := ptesting.GenerateSnapshot(t, repo, []ptesting.MockFile{
		ptesting.NewMockFile("a.txt", 0644, "a"),
	}, ptesting.WithTags([]string{"nightly"}))
	defer snap.Close()

	cmd := &Prune{}
	require.NoError(t, cmd.Parse(ctx, []string{"-tag", "nightly", "-per-minute=1"}))
	status, err := cmd.Execute(ctx, repo)
	require.NoError(t, err)
	require.Equal(t, 0, status)

	short := hex.EncodeToString(snap.Header.GetIndexShortID())
	var line string
	for _, l := range strings.Split(bufOut.String(), "\n") {
		if strings.Contains(l, short) {
			line = l
		}
	}
	require.Contains(t, line, "tags=nightly")
	require.Len(t, remainingSnapshots(t, repo), 1, "dry run deletes nothing")
}

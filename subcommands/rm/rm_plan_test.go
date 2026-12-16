package rm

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

func listSnapshots(t *testing.T, repo *repository.Repository) map[objects.MAC]struct{} {
	t.Helper()
	require.NoError(t, repo.RebuildState())
	out := map[objects.MAC]struct{}{}
	for id, err := range repo.ListSnapshots() {
		require.NoError(t, err)
		out[id] = struct{}{}
	}
	return out
}

func TestRmParseRejectsUnknownFlag(t *testing.T) {
	_, ctx := ptesting.GenerateRepository(t, nil, nil, nil)
	require.Error(t, (&Rm{}).Parse(ctx, []string{"-no-such-flag"}))
}

// Without -apply, rm only prints its plan, newest snapshot first, with the
// tags of each snapshot, and removes nothing.
func TestRmPlanShowsTagsNewestFirstAndKeepsSnapshots(t *testing.T) {
	bufOut := bytes.NewBuffer(nil)
	repo, ctx := ptesting.GenerateRepository(t, bufOut, bytes.NewBuffer(nil), nil)
	older := ptesting.GenerateSnapshot(t, repo, []ptesting.MockFile{
		ptesting.NewMockFile("a.txt", 0644, "a"),
	}, ptesting.WithTags([]string{"daily", "prod"}))
	defer older.Close()
	newer := ptesting.GenerateSnapshot(t, repo, []ptesting.MockFile{
		ptesting.NewMockFile("b.txt", 0644, "b"),
	})
	defer newer.Close()
	require.True(t, newer.Header.Timestamp.After(older.Header.Timestamp))

	oldID := older.Header.GetIndexID()
	newID := newer.Header.GetIndexID()
	cmd := &Rm{}
	require.NoError(t, cmd.Parse(ctx, []string{hex.EncodeToString(oldID[:]), hex.EncodeToString(newID[:])}))
	status, err := cmd.Execute(ctx, repo)
	require.NoError(t, err)
	require.Equal(t, 0, status)

	out := bufOut.String()
	oldShort := hex.EncodeToString(older.Header.GetIndexShortID())
	newShort := hex.EncodeToString(newer.Header.GetIndexShortID())
	require.Less(t, strings.Index(out, newShort), strings.Index(out, oldShort), "newest first")

	var oldLine string
	for _, l := range strings.Split(out, "\n") {
		if strings.Contains(l, oldShort) {
			oldLine = l
		}
	}
	require.Contains(t, oldLine, "tags=daily,prod")

	require.Len(t, listSnapshots(t, repo), 2, "a plan removes nothing")
}

// With -apply and a tag filter, only the matching snapshots are removed.
func TestRmApplyByTagRemovesOnlyMatching(t *testing.T) {
	repo, ctx := ptesting.GenerateRepository(t, nil, nil, nil)
	doomed := ptesting.GenerateSnapshot(t, repo, []ptesting.MockFile{
		ptesting.NewMockFile("a.txt", 0644, "a"),
	}, ptesting.WithTags([]string{"tmp"}))
	defer doomed.Close()
	kept := ptesting.GenerateSnapshot(t, repo, []ptesting.MockFile{
		ptesting.NewMockFile("b.txt", 0644, "b"),
	}, ptesting.WithTags([]string{"keep"}))
	defer kept.Close()

	cmd := &Rm{}
	require.NoError(t, cmd.Parse(ctx, []string{"-tag", "tmp", "-apply"}))
	status, err := cmd.Execute(ctx, repo)
	require.NoError(t, err)
	require.Equal(t, 0, status)

	remaining := listSnapshots(t, repo)
	require.Len(t, remaining, 1)
	require.Contains(t, remaining, kept.Header.Identifier)
	require.NotContains(t, remaining, doomed.Header.Identifier)
}

package dup

import (
	"bytes"
	"encoding/hex"
	"testing"

	"github.com/PlakarKorp/kloset/objects"
	"github.com/PlakarKorp/kloset/snapshot"
	"github.com/PlakarKorp/plakar/subcommands"
	ptesting "github.com/PlakarKorp/plakar/testing"
	"github.com/stretchr/testify/require"
)

func TestDupParseRejectsUnknownFlag(t *testing.T) {
	_, ctx := ptesting.GenerateRepository(t, bytes.NewBuffer(nil), bytes.NewBuffer(nil), nil)
	err := (&Dup{}).Parse(ctx, []string{"--no-such-flag", "abc"})
	var usage subcommands.ErrUsage
	require.ErrorAs(t, err, &usage)
}

// dup records a new snapshot with a new ID and the same content.
func TestDupCreatesCopyWithNewID(t *testing.T) {
	repo, ctx := ptesting.GenerateRepository(t, bytes.NewBuffer(nil), bytes.NewBuffer(nil), nil)
	snap := ptesting.GenerateSnapshot(t, repo, []ptesting.MockFile{
		ptesting.NewMockFile("a.txt", 0644, "hello"),
	})
	origID := snap.Header.GetIndexID()
	origRoot := snap.Header.GetSource(0).VFS.Root
	snap.Close()

	cmd := &Dup{}
	require.NoError(t, cmd.Parse(ctx, []string{hex.EncodeToString(origID[:])}))
	status, err := cmd.Execute(ctx, repo)
	require.NoError(t, err)
	require.Equal(t, 0, status)

	require.NoError(t, repo.RebuildState())
	var ids []objects.MAC
	for id, err := range repo.ListSnapshots() {
		require.NoError(t, err)
		ids = append(ids, id)
	}
	require.Len(t, ids, 2)
	require.Contains(t, ids, objects.MAC(origID))

	for _, id := range ids {
		if id == objects.MAC(origID) {
			continue
		}
		dup, err := snapshot.Load(repo, id)
		require.NoError(t, err)
		require.Equal(t, origRoot, dup.Header.GetSource(0).VFS.Root, "the copy must have the same content")
		dup.Close()
	}
}

package locate

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	ptesting "github.com/PlakarKorp/plakar/testing"
	"github.com/stretchr/testify/require"
)

func TestLocateParseRejectsUnknownFlag(t *testing.T) {
	_, snap, ctx := generateSnapshot(t, nil, nil)
	defer snap.Close()
	require.Error(t, (&Locate{}).Parse(ctx, []string{"-no-such-flag", "x"}))
}

// Locate searches every snapshot selected by the filters, and only those;
// each match is printed as <short snapshot id>:<path>.
func TestLocateHonoursSnapshotFilters(t *testing.T) {
	bufOut := bytes.NewBuffer(nil)
	repo, ctx := ptesting.GenerateRepository(t, bufOut, bytes.NewBuffer(nil), nil)
	tagged := ptesting.GenerateSnapshot(t, repo, []ptesting.MockFile{
		ptesting.NewMockFile("needle.txt", 0644, "a"),
	}, ptesting.WithTags([]string{"wanted"}))
	defer tagged.Close()
	other := ptesting.GenerateSnapshot(t, repo, []ptesting.MockFile{
		ptesting.NewMockFile("needle.txt", 0644, "b"),
	})
	defer other.Close()

	run := func(args ...string) []string {
		bufOut.Reset()
		cmd := &Locate{}
		require.NoError(t, cmd.Parse(ctx, args))
		status, err := cmd.Execute(ctx, repo)
		require.NoError(t, err)
		require.Equal(t, 0, status)
		return strings.Split(strings.TrimSpace(bufOut.String()), "\n")
	}

	all := run("needle.txt")
	require.Len(t, all, 2, "without filters both snapshots are searched")

	filtered := run("-tag", "wanted", "needle.txt")
	require.Equal(t, []string{fmt.Sprintf("%x:/needle.txt", tagged.Header.Identifier[:4])}, filtered)
}

func TestLocateNoMatchPrintsNothing(t *testing.T) {
	bufOut := bytes.NewBuffer(nil)
	repo, snap, ctx := generateSnapshot(t, bufOut, bytes.NewBuffer(nil))
	defer snap.Close()

	cmd := &Locate{}
	require.NoError(t, cmd.Parse(ctx, []string{"no-such-file"}))
	status, err := cmd.Execute(ctx, repo)
	require.NoError(t, err)
	require.Equal(t, 0, status)
	require.Empty(t, bufOut.String())
}

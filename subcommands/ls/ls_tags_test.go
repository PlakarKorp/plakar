package ls

import (
	"bytes"
	"encoding/hex"
	"strings"
	"testing"

	ptesting "github.com/PlakarKorp/plakar/testing"
	"github.com/stretchr/testify/require"
)

func TestLsParseRejectsUnknownFlag(t *testing.T) {
	_, snap, ctx := generateSnapshot(t)
	defer snap.Close()
	require.Error(t, (&Ls{}).Parse(ctx, []string{"-no-such-flag"}))
}

// -tags appends the snapshot's tags to its line; snapshots without tags
// get no tags= suffix, and without -tags no tags are shown at all.
func TestLsShowTags(t *testing.T) {
	repo, ctx := ptesting.GenerateRepository(t, nil, nil, nil)
	tagged := ptesting.GenerateSnapshot(t, repo, []ptesting.MockFile{
		ptesting.NewMockFile("a.txt", 0644, "a"),
	}, ptesting.WithTags([]string{"daily", "prod"}))
	defer tagged.Close()
	plain := ptesting.GenerateSnapshot(t, repo, []ptesting.MockFile{
		ptesting.NewMockFile("b.txt", 0644, "b"),
	})
	defer plain.Close()

	run := func(args ...string) map[string]string {
		out := bytes.NewBuffer(nil)
		ctx.Stdout = out
		cmd := &Ls{}
		require.NoError(t, cmd.Parse(ctx, args))
		status, err := cmd.Execute(ctx, repo)
		require.NoError(t, err)
		require.Equal(t, 0, status)

		lines := map[string]string{}
		for _, l := range strings.Split(strings.TrimSpace(out.String()), "\n") {
			for _, s := range []string{hex.EncodeToString(tagged.Header.GetIndexShortID()), hex.EncodeToString(plain.Header.GetIndexShortID())} {
				if strings.Contains(l, s) {
					lines[s] = l
				}
			}
		}
		require.Len(t, lines, 2)
		return lines
	}

	taggedID := hex.EncodeToString(tagged.Header.GetIndexShortID())
	plainID := hex.EncodeToString(plain.Header.GetIndexShortID())

	lines := run("-tags")
	require.True(t, strings.HasSuffix(lines[taggedID], " tags=daily,prod"), lines[taggedID])
	require.NotContains(t, lines[plainID], "tags=")

	lines = run()
	require.NotContains(t, lines[taggedID], "tags=")
}

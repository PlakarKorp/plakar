package check

import (
	"bytes"
	"encoding/hex"
	"testing"

	"github.com/PlakarKorp/plakar/exitcodes"
	ptesting "github.com/PlakarKorp/plakar/testing"
	"github.com/PlakarKorp/plakar/ui/stdio"
	"github.com/stretchr/testify/require"
)

func TestCheckParseFastFlag(t *testing.T) {
	_, snap, ctx := generateSnapshot(t, bytes.NewBuffer(nil), bytes.NewBuffer(nil))
	defer snap.Close()
	cmd := &Check{}
	require.NoError(t, cmd.Parse(ctx, []string{"-fast"}))
	require.True(t, cmd.FastCheck)
}

func TestCheckParseNoVerifyFlag(t *testing.T) {
	_, snap, ctx := generateSnapshot(t, bytes.NewBuffer(nil), bytes.NewBuffer(nil))
	defer snap.Close()
	cmd := &Check{}
	require.NoError(t, cmd.Parse(ctx, []string{"-no-verify"}))
	require.True(t, cmd.NoVerify)
}

func TestCheckParseSnapshotsPositional(t *testing.T) {
	_, snap, ctx := generateSnapshot(t, bytes.NewBuffer(nil), bytes.NewBuffer(nil))
	defer snap.Close()
	cmd := &Check{}
	require.NoError(t, cmd.Parse(ctx, []string{"abcd", "ef01"}))
	require.Equal(t, []string{"abcd", "ef01"}, cmd.Snapshots)
}

func TestCheckParseSnapshotWithFilterIsAccepted(t *testing.T) {
	// Combining filters with a positional snapshot is allowed (a warning is
	// emitted asynchronously by the event bus, but pin down Parse's contract
	// of accepting the combination here).
	_, snap, ctx := generateSnapshot(t, bytes.NewBuffer(nil), bytes.NewBuffer(nil))
	defer snap.Close()
	cmd := &Check{}
	require.NoError(t, cmd.Parse(ctx, []string{"-name", "x", "abcd"}))
	require.Equal(t, []string{"abcd"}, cmd.Snapshots)
	require.Equal(t, "x", cmd.LocateOptions.Filters.Name)
}

func TestCheckExecuteFastMode(t *testing.T) {
	bufOut := bytes.NewBuffer(nil)
	bufErr := bytes.NewBuffer(nil)
	repo, snap, ctx := generateSnapshot(t, bufOut, bufErr)
	defer snap.Close()

	renderer := stdio.New(ctx)
	renderer.Run()
	t.Cleanup(func() { renderer.Wait() })
	t.Cleanup(ctx.Close)

	cmd := &Check{}
	require.NoError(t, cmd.Parse(ctx, []string{"-fast"}))
	status, err := cmd.Execute(ctx, repo)
	require.NoError(t, err)
	require.Equal(t, 0, status)
}

func TestCheckExecuteNoVerifyMode(t *testing.T) {
	bufOut := bytes.NewBuffer(nil)
	bufErr := bytes.NewBuffer(nil)
	repo, snap, ctx := generateSnapshot(t, bufOut, bufErr)
	defer snap.Close()

	renderer := stdio.New(ctx)
	renderer.Run()
	t.Cleanup(func() { renderer.Wait() })
	t.Cleanup(ctx.Close)

	cmd := &Check{}
	require.NoError(t, cmd.Parse(ctx, []string{"-no-verify"}))
	status, err := cmd.Execute(ctx, repo)
	require.NoError(t, err)
	require.Equal(t, 0, status)
}

func TestCheckInvalidSnapshotPrefixIsRejected(t *testing.T) {
	bufOut := bytes.NewBuffer(nil)
	bufErr := bytes.NewBuffer(nil)
	repo, snap, ctx := generateSnapshot(t, bufOut, bufErr)
	defer snap.Close()
	t.Cleanup(ctx.Close)

	cmd := &Check{}
	// "zz" is not valid hex — Execute should refuse before scanning.
	require.NoError(t, cmd.Parse(ctx, []string{"zz"}))
	status, err := cmd.Execute(ctx, repo)
	require.Error(t, err)
	require.Equal(t, 1, status)
	require.Contains(t, err.Error(), "invalid snapshot prefix")
}

func TestCheckSubpathRestriction(t *testing.T) {
	bufOut := bytes.NewBuffer(nil)
	bufErr := bytes.NewBuffer(nil)
	repo, snap, ctx := generateSnapshot(t, bufOut, bufErr)
	defer snap.Close()

	renderer := stdio.New(ctx)
	renderer.Run()
	t.Cleanup(func() { renderer.Wait() })
	t.Cleanup(ctx.Close)

	indexId := snap.Header.GetIndexID()
	arg := hex.EncodeToString(indexId[:]) + ":/subdir"

	cmd := &Check{}
	require.NoError(t, cmd.Parse(ctx, []string{arg}))
	status, err := cmd.Execute(ctx, repo)
	require.NoError(t, err)
	require.Equal(t, 0, status)
}

func TestCheckExitCodeOnIntegrityFailureConstant(t *testing.T) {
	// Sanity: the package promises to surface exitcodes.IntegrityFailure when
	// at least one snapshot fails. Pin the constant down so a future refactor
	// can't quietly change the contract.
	require.Equal(t, 65, exitcodes.IntegrityFailure)
}

func TestCheckSnapshotWithNoMatchFails(t *testing.T) {
	for _, tc := range []struct {
		name string
		args func(id string) []string
	}{
		{"unknown ID", func(string) []string { return []string{"deadbeef"} }},
		{"unknown ID with a path", func(string) []string { return []string{"deadbeef:/subdir"} }},
		{"unknown ID after a known one", func(id string) []string { return []string{id, "deadbeef"} }},
		{"unknown ID before a known one", func(id string) []string { return []string{"deadbeef", id} }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo, snap, ctx := generateSnapshot(t, bytes.NewBuffer(nil), bytes.NewBuffer(nil))
			defer snap.Close()

			renderer := stdio.New(ctx)
			renderer.Run()
			t.Cleanup(func() { renderer.Wait() })
			t.Cleanup(ctx.Close)

			indexId := snap.Header.GetIndexID()
			cmd := &Check{}
			require.NoError(t, cmd.Parse(ctx, tc.args(hex.EncodeToString(indexId[:]))))
			status, err := cmd.Execute(ctx, repo)
			require.ErrorContains(t, err, "no snapshot matches \"deadbeef")
			require.Equal(t, exitcodes.Failure, status)
		})
	}
}

func TestCheckAllOnEmptyRepositorySucceeds(t *testing.T) {
	repo, ctx := ptesting.GenerateRepository(t, bytes.NewBuffer(nil), bytes.NewBuffer(nil), nil)
	t.Cleanup(ctx.Close)

	cmd := &Check{}
	require.NoError(t, cmd.Parse(ctx, nil))
	status, err := cmd.Execute(ctx, repo)
	require.NoError(t, err)
	require.Equal(t, exitcodes.Success, status)
}

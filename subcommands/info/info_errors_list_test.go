package info

import (
	"bytes"
	"encoding/hex"
	"errors"
	"testing"

	"github.com/PlakarKorp/kloset/connectors"
	"github.com/PlakarKorp/kloset/repository"
	"github.com/PlakarKorp/kloset/snapshot"
	"github.com/PlakarKorp/plakar/appcontext"
	ptesting "github.com/PlakarKorp/plakar/testing"
	"github.com/stretchr/testify/require"
)

func snapshotWithErrors(t *testing.T) (*repository.Repository, *snapshot.Snapshot, *appcontext.AppContext, *bytes.Buffer) {
	bufOut := bytes.NewBuffer(nil)
	repo, ctx := ptesting.GenerateRepository(t, bufOut, bytes.NewBuffer(nil), nil)
	snap := ptesting.GenerateSnapshot(t, repo, nil, ptesting.WithGenerator(func(ch chan<- *connectors.Record) {
		for _, d := range []string{"/", "/d", "/clean"} {
			f := ptesting.NewMockDir(d)
			ch <- f.ScanResult()
		}
		f := ptesting.NewMockFile("/clean/ok.txt", 0644, "ok")
		ch <- f.ScanResult()
		ch <- connectors.NewError("/d/locked", errors.New("permission denied"))
		ch <- connectors.NewError("/d/gone", errors.New("vanished"))
	}))
	t.Cleanup(func() { snap.Close() })
	return repo, snap, ctx, bufOut
}

func runInfo(t *testing.T, ctx *appcontext.AppContext, repo *repository.Repository, args ...string) (int, error) {
	t.Helper()
	cmd := &Info{}
	require.NoError(t, cmd.Parse(ctx, args))
	return cmd.Execute(ctx, repo)
}

func TestInfoErrorsListsRecordedErrors(t *testing.T) {
	repo, snap, ctx, out := snapshotWithErrors(t)
	id := snap.Header.GetIndexID()

	status, err := runInfo(t, ctx, repo, "-errors", hex.EncodeToString(id[:])+":/")
	require.NoError(t, err)
	require.Equal(t, 0, status)
	require.Contains(t, out.String(), "/d/locked: permission denied\n")
	require.Contains(t, out.String(), "/d/gone: vanished\n")
}

func TestInfoErrorsScopedToSubdirectory(t *testing.T) {
	repo, snap, ctx, out := snapshotWithErrors(t)
	id := snap.Header.GetIndexID()

	status, err := runInfo(t, ctx, repo, "-errors", hex.EncodeToString(id[:])+":/clean")
	require.NoError(t, err)
	require.Equal(t, 0, status)
	require.NotContains(t, out.String(), "/d/", "errors outside the directory are not listed")
}

func TestInfoErrorsUnknownPath(t *testing.T) {
	repo, snap, ctx, _ := snapshotWithErrors(t)
	id := snap.Header.GetIndexID()

	status, err := runInfo(t, ctx, repo, "-errors", hex.EncodeToString(id[:])+":/no/such/dir")
	require.Equal(t, 1, status)
	require.ErrorContains(t, err, "/no/such/dir")
}

func TestInfoParseRejectsUnknownFlag(t *testing.T) {
	_, ctx := ptesting.GenerateRepository(t, nil, nil, nil)
	require.Error(t, (&Info{}).Parse(ctx, []string{"-no-such-flag"}))
}

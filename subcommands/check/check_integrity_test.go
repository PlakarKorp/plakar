package check

import (
	"bytes"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	"github.com/PlakarKorp/kloset/repository"
	"github.com/PlakarKorp/plakar/appcontext"
	"github.com/PlakarKorp/plakar/exitcodes"
	ptesting "github.com/PlakarKorp/plakar/testing"
	"github.com/PlakarKorp/plakar/ui/stdio"
	"github.com/stretchr/testify/require"
)

// integrityMarker is stored verbatim in the packfiles (the test repository is
// neither encrypted nor compressing small chunks), which lets the tests below
// locate a file's data chunk on disk and corrupt it.
const integrityMarker = "INTEGRITYMARKER-0123456789-INTEGRITYMARKER"

func newIntegrityRepo(t *testing.T, nsnaps int) (*repository.Repository, *appcontext.AppContext, []string) {
	t.Helper()
	bufOut := bytes.NewBuffer(nil)
	bufErr := bytes.NewBuffer(nil)
	repo, ctx := ptesting.GenerateRepository(t, bufOut, bufErr, nil)

	var ids []string
	for i := 0; i < nsnaps; i++ {
		snap := ptesting.GenerateSnapshot(t, repo, []ptesting.MockFile{
			ptesting.NewMockDir("d"),
			ptesting.NewMockFile("d/data.txt", 0644, integrityMarker),
			ptesting.NewMockFile("d/other.txt", 0644, "untouched"),
		})
		id := snap.Header.GetIndexID()
		ids = append(ids, hex.EncodeToString(id[:]))
		snap.Close()
	}

	renderer := stdio.New(ctx)
	renderer.Run()
	t.Cleanup(func() { renderer.Wait() })
	t.Cleanup(ctx.Close)

	return repo, ctx, ids
}

// corruptMarker flips the stored content of integrityMarker in every packfile
// that holds it, keeping the size unchanged so the packfile stays parseable.
func corruptMarker(t *testing.T, repo *repository.Repository) {
	t.Helper()
	found := 0
	err := filepath.Walk(filepath.Join(repo.Root(), "packfiles"), func(p string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		idx := bytes.Index(data, []byte(integrityMarker))
		if idx < 0 {
			return nil
		}
		found++
		data[idx] ^= 0xff
		return os.WriteFile(p, data, info.Mode())
	})
	require.NoError(t, err)
	require.NotZero(t, found, "marker not found in any packfile; cannot corrupt")
}

func TestCheckDetectsCorruptedChunk(t *testing.T) {
	repo, ctx, ids := newIntegrityRepo(t, 1)
	corruptMarker(t, repo)

	cmd := &Check{}
	require.NoError(t, cmd.Parse(ctx, []string{ids[0]}))
	status, err := cmd.Execute(ctx, repo)
	require.Error(t, err)
	require.Equal(t, exitcodes.IntegrityFailure, status)
	require.EqualError(t, err, "check failed for 1 snapshot")
}

func TestCheckCorruptedChunkPluralMessage(t *testing.T) {
	// Both snapshots reference the same (deduplicated) chunk, so both fail
	// and the error must use the plural form.
	repo, ctx, _ := newIntegrityRepo(t, 2)
	corruptMarker(t, repo)

	cmd := &Check{}
	require.NoError(t, cmd.Parse(ctx, nil))
	status, err := cmd.Execute(ctx, repo)
	require.Error(t, err)
	require.Equal(t, exitcodes.IntegrityFailure, status)
	require.EqualError(t, err, "check failed for 2 snapshots")
}

func TestCheckCorruptionOutsideCheckedPathIsIgnored(t *testing.T) {
	// Restricting the check to a path that does not contain the corrupted
	// file must succeed.
	repo, ctx, ids := newIntegrityRepo(t, 1)
	corruptMarker(t, repo)

	cmd := &Check{}
	require.NoError(t, cmd.Parse(ctx, []string{ids[0] + ":/d/other.txt"}))
	status, err := cmd.Execute(ctx, repo)
	require.NoError(t, err)
	require.Equal(t, 0, status)
}

func TestCheckCorruptedChunkOnCheckedPath(t *testing.T) {
	repo, ctx, ids := newIntegrityRepo(t, 1)
	corruptMarker(t, repo)

	cmd := &Check{}
	require.NoError(t, cmd.Parse(ctx, []string{ids[0][:8] + ":/d/data.txt"}))
	status, err := cmd.Execute(ctx, repo)
	require.Error(t, err)
	require.Equal(t, exitcodes.IntegrityFailure, status)
}

func TestCheckParseUnknownFlag(t *testing.T) {
	bufOut := bytes.NewBuffer(nil)
	bufErr := bytes.NewBuffer(nil)
	_, ctx := ptesting.GenerateRepository(t, bufOut, bufErr, nil)

	cmd := &Check{}
	require.Error(t, cmd.Parse(ctx, []string{"--no-such-flag"}))
}

func TestCheckFastModeSkipsContentVerification(t *testing.T) {
	// plakar-check(1): -fast "skips mac verification" and "performs only
	// structural validation without confirming data integrity". Corrupted
	// chunk content whose blob still exists must therefore not fail a fast
	// check.
	repo, ctx, ids := newIntegrityRepo(t, 1)
	corruptMarker(t, repo)

	cmd := &Check{}
	require.NoError(t, cmd.Parse(ctx, []string{"-fast", ids[0]}))
	status, err := cmd.Execute(ctx, repo)
	require.NoError(t, err)
	require.Equal(t, 0, status)
}

func TestCheckMissingPathFails(t *testing.T) {
	// A snapshot that exists but a path that does not must make check fail.
	repo, ctx, ids := newIntegrityRepo(t, 1)

	cmd := &Check{}
	require.NoError(t, cmd.Parse(ctx, []string{ids[0] + ":/does/not/exist"}))
	status, err := cmd.Execute(ctx, repo)
	require.Error(t, err)
	require.NotEqual(t, 0, status)
}

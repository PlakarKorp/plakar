package cat

import (
	"bytes"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/PlakarKorp/kloset/repository"
	"github.com/PlakarKorp/plakar/appcontext"
	ptesting "github.com/PlakarKorp/plakar/testing"
	"github.com/stretchr/testify/require"
)

// failingWriter rejects every write, standing in for a closed pipe/stdout.
type failingWriter struct{}

var errWrite = errors.New("write refused")

func (failingWriter) Write(p []byte) (int, error) { return 0, errWrite }

func catRepo(t *testing.T) (*repository.Repository, *appcontext.AppContext, *bytes.Buffer, *bytes.Buffer, string) {
	t.Helper()
	bufOut := bytes.NewBuffer(nil)
	bufErr := bytes.NewBuffer(nil)
	repo, ctx := ptesting.GenerateRepository(t, bufOut, bufErr, nil)
	snap := ptesting.GenerateSnapshot(t, repo, []ptesting.MockFile{
		ptesting.NewMockDir("d"),
		ptesting.NewMockFile("d/hello.go", 0644, "package main\n\nfunc main() {}\n"),
		ptesting.NewMockFile("d/plain.txt", 0644, "plain text"),
	})
	id := snap.Header.GetIndexID()
	snap.Close()
	return repo, ctx, bufOut, bufErr, hex.EncodeToString(id[:])
}

func TestCatParseUnknownFlag(t *testing.T) {
	_, ctx, _, _, _ := catRepo(t)
	cmd := &Cat{}
	require.Error(t, cmd.Parse(ctx, []string{"--no-such-flag", ":d/plain.txt"}))
}

func TestCatParseFlags(t *testing.T) {
	_, ctx, _, _, _ := catRepo(t)
	cmd := &Cat{}
	require.NoError(t, cmd.Parse(ctx, []string{"--decompress", "--highlight", "a:/x", "b:/y"}))
	require.True(t, cmd.Decompress)
	require.True(t, cmd.Highlight)
	require.Equal(t, []string{"a:/x", "b:/y"}, cmd.Paths)
}

func TestCatSnapshotWithoutPath(t *testing.T) {
	// A bare snapshot ID resolves to the snapshot root, which is a
	// directory: cat must report it and fail without output.
	repo, ctx, bufOut, bufErr, id := catRepo(t)

	cmd := &Cat{}
	require.NoError(t, cmd.Parse(ctx, []string{id}))
	status, err := cmd.Execute(ctx, repo)
	require.EqualError(t, err, "errors occurred")
	require.Equal(t, 1, status)
	require.Empty(t, bufOut.String())
	require.Contains(t, bufErr.String(), "cat: /: not a regular file")
}

func TestCatUnknownSnapshot(t *testing.T) {
	repo, ctx, bufOut, bufErr, _ := catRepo(t)

	cmd := &Cat{}
	require.NoError(t, cmd.Parse(ctx, []string{"ffffffff:/d/plain.txt"}))
	status, err := cmd.Execute(ctx, repo)
	require.EqualError(t, err, "errors occurred")
	require.Equal(t, 1, status)
	require.Empty(t, bufOut.String())
	require.Contains(t, bufErr.String(), "cat: ffffffff:/d/plain.txt:")
}

func TestCatErrorDoesNotStopLaterPaths(t *testing.T) {
	// A failing path is reported but the remaining paths are still output,
	// and the overall status is a failure.
	repo, ctx, bufOut, bufErr, id := catRepo(t)

	cmd := &Cat{}
	require.NoError(t, cmd.Parse(ctx, []string{id + ":/d/missing", id + ":/d/plain.txt"}))
	status, err := cmd.Execute(ctx, repo)
	require.Error(t, err)
	require.Equal(t, 1, status)
	require.Equal(t, "plain text", bufOut.String())
	require.Contains(t, bufErr.String(), "cat: /d/missing: no such file")
}

func TestCatStdoutWriteError(t *testing.T) {
	repo, ctx, _, bufErr, id := catRepo(t)
	ctx.Stdout = failingWriter{}

	cmd := &Cat{}
	require.NoError(t, cmd.Parse(ctx, []string{id + ":/d/plain.txt"}))
	status, err := cmd.Execute(ctx, repo)
	require.EqualError(t, err, "errors occurred")
	require.Equal(t, 1, status)
	require.Contains(t, bufErr.String(), "cat: /d/plain.txt: "+errWrite.Error())
}

func TestCatHighlightStdoutWriteError(t *testing.T) {
	repo, ctx, _, bufErr, id := catRepo(t)
	ctx.Stdout = failingWriter{}

	cmd := &Cat{}
	require.NoError(t, cmd.Parse(ctx, []string{"--highlight", id + ":/d/hello.go"}))
	status, err := cmd.Execute(ctx, repo)
	require.EqualError(t, err, "errors occurred")
	require.Equal(t, 1, status)
	require.Contains(t, bufErr.String(), "cat: /d/hello.go: "+errWrite.Error())
}

func TestCatHighlightGoSource(t *testing.T) {
	// --highlight emits terminal escape sequences around the source tokens
	// while preserving the text itself.
	repo, ctx, bufOut, _, id := catRepo(t)

	cmd := &Cat{}
	require.NoError(t, cmd.Parse(ctx, []string{"--highlight", id + ":/d/hello.go"}))
	status, err := cmd.Execute(ctx, repo)
	require.NoError(t, err)
	require.Equal(t, 0, status)

	out := bufOut.String()
	require.Contains(t, out, "\x1b[")
	require.Contains(t, out, "package")
	require.Contains(t, out, "main")
	require.NotEqual(t, "package main\n\nfunc main() {}\n", out)
}

func TestCatDecompressIgnoresNonGzip(t *testing.T) {
	// --decompress only applies to application/gzip content; other files are
	// output verbatim.
	repo, ctx, bufOut, _, id := catRepo(t)

	cmd := &Cat{}
	require.NoError(t, cmd.Parse(ctx, []string{"--decompress", id + ":/d/plain.txt"}))
	status, err := cmd.Execute(ctx, repo)
	require.NoError(t, err)
	require.Equal(t, 0, status)
	require.Equal(t, "plain text", bufOut.String())
}

// corruptPackfiles flips the first byte of marker wherever it is stored in the
// repository's packfiles (the test repository stores small chunks verbatim).
func corruptPackfiles(t *testing.T, repo *repository.Repository, marker string) {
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
		if i := bytes.Index(data, []byte(marker)); i >= 0 {
			data[i] ^= 0xff
			found++
			return os.WriteFile(p, data, info.Mode())
		}
		return nil
	})
	require.NoError(t, err)
	require.NotZero(t, found, "marker not found in packfiles")
}

func TestCatCorruptedChunk(t *testing.T) {
	// Corrupted data must never reach stdout: cat reports the failure and
	// exits non-zero, with or without --highlight.
	for _, highlight := range []bool{false, true} {
		bufOut := bytes.NewBuffer(nil)
		bufErr := bytes.NewBuffer(nil)
		repo, ctx := ptesting.GenerateRepository(t, bufOut, bufErr, nil)
		const content = "CORRUPTME-0123456789-CORRUPTME-0123456789"
		snap := ptesting.GenerateSnapshot(t, repo, []ptesting.MockFile{
			ptesting.NewMockFile("victim.txt", 0644, content),
		})
		snap.Close()
		corruptPackfiles(t, repo, content)

		args := []string{":victim.txt"}
		if highlight {
			args = append([]string{"--highlight"}, args...)
		}
		cmd := &Cat{}
		require.NoError(t, cmd.Parse(ctx, args))
		status, err := cmd.Execute(ctx, repo)
		require.EqualError(t, err, "errors occurred", "highlight=%v", highlight)
		require.Equal(t, 1, status)
		require.NotContains(t, bufOut.String(), "0123456789")
		require.Contains(t, bufErr.String(), "cat: /victim.txt:")
	}
}

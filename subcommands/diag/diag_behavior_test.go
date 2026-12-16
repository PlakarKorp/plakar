package diag

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"

	"github.com/PlakarKorp/kloset/connectors"
	"github.com/PlakarKorp/kloset/objects"
	"github.com/PlakarKorp/kloset/repository"
	"github.com/PlakarKorp/plakar/appcontext"
	"github.com/PlakarKorp/plakar/subcommands"
	ptesting "github.com/PlakarKorp/plakar/testing"
	"github.com/stretchr/testify/require"
)

// --- Parse: unknown flags are rejected by every diag subcommand ------------

func TestDiagParseRejectsUnknownFlag(t *testing.T) {
	_, snap, ctx, _ := covGenSnapshot(t)
	defer snap.Close()

	for _, sub := range [][]string{
		{"diag"},
		{"diag", "snapshot"},
		{"diag", "blobsearch"},
		{"diag", "state"},
		{"diag", "packfile"},
		{"diag", "object"},
		{"diag", "vfs"},
		{"diag", "xattr"},
		{"diag", "contenttype"},
		{"diag", "locks"},
		{"diag", "search"},
		{"diag", "dirpack"},
		{"diag", "blob"},
		{"diag", "chunks"},
		{"diag", "chunkmap"},
	} {
		args := append(append([]string{}, sub...), "--no-such-flag")
		cmd, _, rest := subcommands.Lookup(args)
		require.NotNil(t, cmd, "%v", sub)
		require.Error(t, cmd.Parse(ctx, rest), "%v should reject an unknown flag", sub)
	}
}

// --- diag chunkmap ---------------------------------------------------------

const (
	chunkmapShared = "this content is stored by two different files"
	chunkmapUnique = "and this content belongs to a single file only"
)

func chunkmapSnapshot(t *testing.T) (*repository.Repository, *appcontext.AppContext, *bytes.Buffer, string, objects.MAC) {
	t.Helper()
	bufOut := bytes.NewBuffer(nil)
	bufErr := bytes.NewBuffer(nil)
	repo, ctx := ptesting.GenerateRepository(t, bufOut, bufErr, nil)
	snap := ptesting.GenerateSnapshot(t, repo, []ptesting.MockFile{
		ptesting.NewMockDir("d"),
		ptesting.NewMockFile("d/a.txt", 0644, chunkmapShared),
		ptesting.NewMockFile("d/b.txt", 0644, chunkmapShared),
		ptesting.NewMockFile("d/c.txt", 0644, chunkmapUnique),
	})
	defer snap.Close()

	fs, err := snap.Filesystem()
	require.NoError(t, err)
	entry, err := fs.GetEntry("/d/c.txt")
	require.NoError(t, err)
	require.NotNil(t, entry.ResolvedObject)
	require.Len(t, entry.ResolvedObject.Chunks, 1)

	id := snap.Header.GetIndexID()
	bufOut.Reset()
	return repo, ctx, bufOut, hex.EncodeToString(id[:]), entry.ResolvedObject.Chunks[0].ContentMAC
}

func TestDiagChunkmapParseUsage(t *testing.T) {
	_, snap, ctx, _ := covGenSnapshot(t)
	defer snap.Close()

	for _, args := range [][]string{
		{"diag", "chunkmap"},
		{"diag", "chunkmap", "abc:/one"},
	} {
		cmd, _, rest := subcommands.Lookup(args)
		require.NotNil(t, cmd)
		err := cmd.Parse(ctx, rest)
		require.Error(t, err, "%v needs at least two SNAPSHOT:PATH", args)
		require.Contains(t, err.Error(), "usage:")
	}

	cmd, _, rest := subcommands.Lookup([]string{"diag", "chunkmap", "--html", "out.html", "a:/x", "b:/y", "c:/z"})
	require.NoError(t, cmd.Parse(ctx, rest))
	cm, ok := cmd.(*DiagChunkmap)
	require.True(t, ok)
	require.Equal(t, "out.html", cm.HTMLOutput)
	require.Equal(t, []string{"a:/x", "b:/y", "c:/z"}, cm.SnapshotPaths)
}

func TestDiagChunkmapTextSharing(t *testing.T) {
	repo, ctx, bufOut, id, _ := chunkmapSnapshot(t)

	a, b, c := id+":/d/a.txt", id+":/d/b.txt", id+":/d/c.txt"
	status, err := runDiag(t, ctx, repo, []string{"diag", "chunkmap", a, b, c})
	require.NoError(t, err)
	require.Equal(t, 0, status)

	out := bufOut.String()
	// a and b share their only chunk with one other file out of three.
	require.Contains(t, out, a+": 1 chunks, 0 in all (1 partial, 0 unique)\n")
	require.Contains(t, out, b+": 1 chunks, 0 in all (1 partial, 0 unique)\n")
	// c's chunk is unique to c.
	require.Contains(t, out, c+": 1 chunks, 0 in all (0 partial, 1 unique)\n")

	// Unique chunks are drawn red, half-shared ones in between.
	require.Contains(t, out, ansiColorForRatio(0)+blockChar+ansiReset)
	require.Contains(t, out, ansiColorForRatio(0.5)+blockChar+ansiReset)
	require.NotContains(t, out, ansiColorForRatio(1)+blockChar)

	// Files are reported in argument order.
	require.Less(t, strings.Index(out, a+":"), strings.Index(out, b+":"))
	require.Less(t, strings.Index(out, b+":"), strings.Index(out, c+":"))
}

func TestDiagChunkmapTextFullyShared(t *testing.T) {
	repo, ctx, bufOut, id, _ := chunkmapSnapshot(t)

	a, b := id+":/d/a.txt", id+":/d/b.txt"
	status, err := runDiag(t, ctx, repo, []string{"diag", "chunkmap", a, b})
	require.NoError(t, err)
	require.Equal(t, 0, status)

	out := bufOut.String()
	require.Contains(t, out, a+": 1 chunks, 1 in all (0 partial, 0 unique)\n")
	require.Contains(t, out, b+": 1 chunks, 1 in all (0 partial, 0 unique)\n")
	require.Contains(t, out, ansiColorForRatio(1)+blockChar+ansiReset)
}

func TestDiagChunkmapHTML(t *testing.T) {
	repo, ctx, bufOut, id, uniqueMAC := chunkmapSnapshot(t)

	outFile := filepath.Join(t.TempDir(), "map.html")
	a, b, c := id+":/d/a.txt", id+":/d/b.txt", id+":/d/c.txt"
	status, err := runDiag(t, ctx, repo, []string{"diag", "chunkmap", "--html", outFile, a, b, c})
	require.NoError(t, err)
	require.Equal(t, 0, status)

	// With --html nothing is drawn on the terminal.
	require.Empty(t, bufOut.String())

	data, err := os.ReadFile(outFile)
	require.NoError(t, err)
	html := string(data)

	require.True(t, strings.HasPrefix(html, "<!DOCTYPE html>"))
	require.Contains(t, html, "<title>Plakar Chunk Map</title>")
	for _, label := range []string{a, b, c} {
		require.Contains(t, html, `<div class="file-label">`+label+`</div>`)
	}
	require.Equal(t, 2, strings.Count(html, "1 chunks &mdash; 0 in all files, 1 partial, 0 unique"))
	require.Equal(t, 1, strings.Count(html, "1 chunks &mdash; 0 in all files, 0 partial, 1 unique"))

	// The unique chunk is red and its tooltip carries the share count and MAC.
	require.Contains(t, html, fmt.Sprintf("chunk 0: 1/3 files, %x", uniqueMAC))
	require.Contains(t, html, "background:hsl(0.0,70%,45%)")
	require.Contains(t, html, "background:hsl(60.0,70%,45%)")
	require.Equal(t, 2, strings.Count(html, ": 2/3 files, "))
}

func TestDiagChunkmapHTMLCreateError(t *testing.T) {
	repo, ctx, _, id, _ := chunkmapSnapshot(t)

	outFile := filepath.Join(t.TempDir(), "missing-dir", "map.html")
	status, err := runDiag(t, ctx, repo, []string{"diag", "chunkmap", "--html", outFile,
		id + ":/d/a.txt", id + ":/d/b.txt"})
	require.Error(t, err)
	require.Equal(t, 1, status)
	require.Contains(t, err.Error(), "cannot create HTML file")
}

func TestDiagChunkmapErrors(t *testing.T) {
	repo, ctx, bufOut, id, _ := chunkmapSnapshot(t)
	good := id + ":/d/a.txt"

	cases := []struct {
		name string
		arg  string
		want string
	}{
		{"unknown snapshot", strings.Repeat("ff", 32) + ":/d/a.txt", "failed to open snapshot"},
		{"missing path", id + ":/d/nope.txt", "failed to get entry"},
		{"directory", id + ":/d", "no object found for entry"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			bufOut.Reset()
			status, err := runDiag(t, ctx, repo, []string{"diag", "chunkmap", good, tc.arg})
			require.Error(t, err)
			require.Equal(t, 1, status)
			require.Contains(t, err.Error(), tc.want)
			// Nothing is printed when one of the inputs cannot be resolved.
			require.Empty(t, bufOut.String())
		})
	}
}

func TestChunkmapShareRatio(t *testing.T) {
	require.Equal(t, 1.0, shareRatio(1, 1), "a single file shares everything with itself")
	require.Equal(t, 1.0, shareRatio(1, 0))
	require.Equal(t, 0.0, shareRatio(1, 3), "present only in itself")
	require.Equal(t, 0.5, shareRatio(2, 3))
	require.Equal(t, 1.0, shareRatio(3, 3), "present in all files")
}

func TestChunkmapColors(t *testing.T) {
	// ANSI 256-colour cube: pure red is 196, pure green is 46.
	require.Equal(t, "\033[38;5;196m", ansiColorForRatio(0))
	require.Equal(t, "\033[38;5;46m", ansiColorForRatio(1))
	// Out-of-range ratios are clamped.
	require.Equal(t, ansiColorForRatio(0), ansiColorForRatio(-3))
	require.Equal(t, ansiColorForRatio(1), ansiColorForRatio(7))

	require.Equal(t, "hsl(0.0,70%,45%)", string(htmlColorForRatio(0)))
	require.Equal(t, "hsl(60.0,70%,45%)", string(htmlColorForRatio(0.5)))
	require.Equal(t, "hsl(120.0,70%,45%)", string(htmlColorForRatio(1)))
}

// --- diag xattr ------------------------------------------------------------

func xattrSnapshot(t *testing.T) (*repository.Repository, *appcontext.AppContext, *bytes.Buffer, string) {
	t.Helper()
	bufOut := bytes.NewBuffer(nil)
	repo, ctx := ptesting.GenerateRepository(t, bufOut, bytes.NewBuffer(nil), nil)
	rd := func(s string) func() (io.ReadCloser, error) {
		return func() (io.ReadCloser, error) { return io.NopCloser(strings.NewReader(s)), nil }
	}
	snap := ptesting.GenerateSnapshot(t, repo, nil, ptesting.WithGenerator(func(ch chan<- *connectors.Record) {
		for _, p := range []string{"/", "/a", "/a/sub"} {
			ch <- connectors.NewRecord(p, "", objects.FileInfo{Lname: path.Base(p), Lmode: os.ModeDir | 0755}, nil, nil)
		}
		ch <- connectors.NewXattr("/a/sub", "user.dir", objects.AttributeExtended, rd("dirval"))
		ch <- connectors.NewRecord("/a/f.txt", "", objects.FileInfo{Lname: "f.txt", Lmode: 0644, Lsize: 3},
			[]string{"user.one"}, rd("abc"))
		ch <- connectors.NewXattr("/a/f.txt", "user.one", objects.AttributeExtended, rd("v1"))
		ch <- connectors.NewRecord("/a/sub/g.txt", "", objects.FileInfo{Lname: "g.txt", Lmode: 0644, Lsize: 3},
			[]string{"user.two"}, rd("xyz"))
		ch <- connectors.NewXattr("/a/sub/g.txt", "user.two", objects.AttributeExtended, rd("v2"))
	}))
	id := snap.Header.GetIndexID()
	snap.Close()
	bufOut.Reset()
	return repo, ctx, bufOut, hex.EncodeToString(id[:])
}

func TestDiagXattrListsSubtree(t *testing.T) {
	repo, ctx, bufOut, id := xattrSnapshot(t)

	all := "/a/f.txt user.one v1\n/a/sub user.dir dirval\n/a/sub/g.txt user.two v2\n"
	for _, arg := range []string{id, id + ":/", id + ":/a"} {
		bufOut.Reset()
		status, err := runDiag(t, ctx, repo, []string{"diag", "xattr", arg})
		require.NoError(t, err)
		require.Equal(t, 0, status)
		require.Equal(t, all, bufOut.String(), arg)
	}

	// Restricting to a subdirectory only lists entries below it.
	bufOut.Reset()
	status, err := runDiag(t, ctx, repo, []string{"diag", "xattr", id + ":/a/sub"})
	require.NoError(t, err)
	require.Equal(t, 0, status)
	require.Equal(t, "/a/sub/g.txt user.two v2\n", bufOut.String())

	// A path with no extended attributes below it prints nothing.
	bufOut.Reset()
	status, err = runDiag(t, ctx, repo, []string{"diag", "xattr", id + ":/nope"})
	require.NoError(t, err)
	require.Equal(t, 0, status)
	require.Empty(t, bufOut.String())
}

// --- diag blob -------------------------------------------------------------

// blobOfType returns the MAC of the first blob of the given type listed by
// `diag state`.
func blobOfType(t *testing.T, ctx *appcontext.AppContext, repo *repository.Repository, bufOut *bytes.Buffer, typ string) string {
	t.Helper()
	for _, line := range stateLines(t, ctx, repo, bufOut) {
		f := strings.Fields(line)
		if len(f) >= 2 && f[0] == typ && len(f[1]) == 64 {
			return f[1]
		}
	}
	t.Fatalf("no %s blob listed by diag state", typ)
	return ""
}

func TestDiagBlobErrorEntry(t *testing.T) {
	repo, ctx, bufOut, _ := cov80Snapshot(t)
	mac := blobOfType(t, ctx, repo, bufOut, "error-entry")

	bufOut.Reset()
	status, err := runDiag(t, ctx, repo, []string{"diag", "blob", "error-entry", mac})
	require.NoError(t, err)
	require.Equal(t, 0, status)
	out := bufOut.String()
	require.Contains(t, out, "Name:/d/denied.txt")
	require.Contains(t, out, "Error:permission denied")
}

func TestDiagBlobXattrEntry(t *testing.T) {
	repo, ctx, bufOut, _ := xattrSnapshot(t)
	mac := blobOfType(t, ctx, repo, bufOut, "xattr-entry")

	bufOut.Reset()
	status, err := runDiag(t, ctx, repo, []string{"diag", "blob", "xattr-entry", mac})
	require.NoError(t, err)
	require.Equal(t, 0, status)
	require.Contains(t, bufOut.String(), "Name:user.")
}

func TestDiagBlobUnsupportedType(t *testing.T) {
	repo, ctx, bufOut, _ := cov80Snapshot(t)
	mac := blobOfType(t, ctx, repo, bufOut, "vfs-btree")

	bufOut.Reset()
	status, err := runDiag(t, ctx, repo, []string{"diag", "blob", "vfs-btree", mac})
	require.EqualError(t, err, "don't know how to deserialize vfs-btree")
	require.Equal(t, 1, status)
	require.Empty(t, bufOut.String())
}

// --- diag snapshot ---------------------------------------------------------

func TestDiagSnapshotShowsTags(t *testing.T) {
	bufOut := bytes.NewBuffer(nil)
	repo, ctx := ptesting.GenerateRepository(t, bufOut, bytes.NewBuffer(nil), nil)
	snap := ptesting.GenerateSnapshot(t, repo, []ptesting.MockFile{
		ptesting.NewMockFile("f.txt", 0644, "x"),
	}, ptesting.WithTags([]string{"daily", "prod"}))
	id := snap.Header.GetIndexID()
	snap.Close()

	bufOut.Reset()
	status, err := runDiag(t, ctx, repo, []string{"diag", "snapshot", hex.EncodeToString(id[:])})
	require.NoError(t, err)
	require.Equal(t, 0, status)
	require.Contains(t, bufOut.String(), "Tags: daily, prod\n")
	// No signing identity was used, so none is displayed.
	require.NotContains(t, bufOut.String(), "Identity:")
}

func TestDiagSnapshotWithoutTags(t *testing.T) {
	repo, snap, ctx, bufOut := covGenSnapshot(t)
	id := snap.Header.GetIndexID()
	snap.Close()

	bufOut.Reset()
	status, err := runDiag(t, ctx, repo, []string{"diag", "snapshot", hex.EncodeToString(id[:])})
	require.NoError(t, err)
	require.Equal(t, 0, status)
	require.NotContains(t, bufOut.String(), "Tags:")
}

// --- diag dirpack ----------------------------------------------------------

func TestDiagDirPackWritesToContextStdout(t *testing.T) {
	repo, snap, ctx, bufOut := covGenSnapshot(t)
	id := snap.Header.GetIndexID()
	snap.Close()

	bufOut.Reset()
	status, err := runDiag(t, ctx, repo, []string{"diag", "dirpack", hex.EncodeToString(id[:])})
	require.NoError(t, err)
	require.Equal(t, 0, status)
	require.Contains(t, bufOut.String(), "=====")
}

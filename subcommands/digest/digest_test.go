package digest

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"strings"
	"testing"

	_ "github.com/PlakarKorp/integrations/fs/exporter"
	"github.com/PlakarKorp/kloset/connectors"
	"github.com/PlakarKorp/kloset/objects"
	"github.com/PlakarKorp/kloset/repository"
	"github.com/PlakarKorp/kloset/snapshot"
	"github.com/PlakarKorp/plakar/appcontext"
	ptesting "github.com/PlakarKorp/plakar/testing"
	"github.com/stretchr/testify/require"
)

func init() {
	os.Setenv("TZ", "UTC")
}

func generateSnapshot(t *testing.T, bufOut *bytes.Buffer, bufErr *bytes.Buffer) (*repository.Repository, *snapshot.Snapshot, *appcontext.AppContext) {
	repo, ctx := ptesting.GenerateRepository(t, bufOut, bufErr, nil)
	snap := ptesting.GenerateSnapshot(t, repo, []ptesting.MockFile{
		ptesting.NewMockDir("subdir"),
		ptesting.NewMockDir("another_subdir"),
		ptesting.NewMockFile("subdir/dummy.txt", 0644, "hello dummy"),
		ptesting.NewMockFile("subdir/foo.txt", 0644, "hello foo"),
		ptesting.NewMockFile("subdir/to_exclude", 0644, "*/subdir/to_exclude\n"),
		ptesting.NewMockFile("another_subdir/bar.txt", 0644, "hello bar"),
	})
	return repo, snap, ctx
}

func TestExecuteCmdDigestDefault(t *testing.T) {
	bufOut := bytes.NewBuffer(nil)
	bufErr := bytes.NewBuffer(nil)

	repo, snap, ctx := generateSnapshot(t, bufOut, bufErr)
	defer snap.Close()

	indexId := snap.Header.GetIndexID()
	args := []string{hex.EncodeToString(indexId[:])}

	subcommand := &Digest{}
	err := subcommand.Parse(ctx, args)
	require.NoError(t, err)
	require.NotNil(t, subcommand)

	status, err := subcommand.Execute(ctx, repo)
	require.NoError(t, err)
	require.Equal(t, 0, status)

	// output should look like this
	// SHA256 (/tmp/tmp_to_backup3363028982/another_subdir/bar) = b585d5afa0d0a97a7c217eeb9d9adf08fc63188d4204fc7d537a178224b477e6
	// SHA256 (/tmp/tmp_to_backup3363028982/subdir/dummy.txt) = f4da3ebff9dbd21cfb270054dee6948f96de93f68f525e0bf4067ce2f9e2d639
	// SHA256 (/tmp/tmp_to_backup3363028982/subdir/foo.txt) = 6c8aa524fae27a3607f9c4204567b65d48341b3bcc0e36e9e50856aaaf073d21
	// SHA256 (/tmp/tmp_to_backup3363028982/subdir/to_exclude) = dd7117865f65a87aba1e171b82e073914a2cdffb1b34407dea682f62c3dc72e0

	output := bufOut.String()
	require.Contains(t, output, "dummy.txt")
	lines := strings.Split(strings.Trim(output, "\n"), "\n")
	for _, line := range lines {
		require.Contains(t, line, "SHA256 (")
	}
}

func TestExecuteCmdDigestBadSnapshotPath(t *testing.T) {
	// The man page promises an exit status >0 when an error occurs.
	bufOut := bytes.NewBuffer(nil)
	bufErr := bytes.NewBuffer(nil)
	repo, snap, ctx := generateSnapshot(t, bufOut, bufErr)
	defer snap.Close()

	cmd := &Digest{}
	require.NoError(t, cmd.Parse(ctx, []string{"deadbeefdeadbeef:/nope"}))
	status, err := cmd.Execute(ctx, repo)
	require.Error(t, err)
	require.Equal(t, 1, status)
	require.Contains(t, bufErr.String(), "digest: deadbeefdeadbeef:/nope")
}

func TestExecuteCmdDigestMissingPath(t *testing.T) {
	bufErr := bytes.NewBuffer(nil)
	repo, snap, ctx := generateSnapshot(t, bytes.NewBuffer(nil), bufErr)
	defer snap.Close()
	id := snap.Header.GetIndexID()

	cmd := &Digest{}
	require.NoError(t, cmd.Parse(ctx, []string{hex.EncodeToString(id[:]) + ":/no/such/file"}))
	status, err := cmd.Execute(ctx, repo)
	require.Error(t, err)
	require.Equal(t, 1, status)
	require.Contains(t, bufErr.String(), "/no/such/file")
}

func TestExecuteCmdDigestSingleFile(t *testing.T) {
	// Targeting one regular file exercises the GetEntry + non-dir path that
	// produces a single digest line.
	bufOut := bytes.NewBuffer(nil)
	bufErr := bytes.NewBuffer(nil)
	repo, snap, ctx := generateSnapshot(t, bufOut, bufErr)
	defer snap.Close()

	indexId := snap.Header.GetIndexID()
	id := hex.EncodeToString(indexId[:])
	cmd := &Digest{}
	require.NoError(t, cmd.Parse(ctx, []string{id + ":/subdir/dummy.txt"}))
	status, err := cmd.Execute(ctx, repo)
	require.NoError(t, err)
	require.Equal(t, 0, status)
	require.Contains(t, bufOut.String(), "dummy.txt")
	require.Equal(t, 1, len(strings.Split(strings.Trim(bufOut.String(), "\n"), "\n")))
}

func TestExecuteCmdDigestCancelledContext(t *testing.T) {
	bufOut := bytes.NewBuffer(nil)
	bufErr := bytes.NewBuffer(nil)
	repo, snap, ctx := generateSnapshot(t, bufOut, bufErr)
	defer snap.Close()

	indexId := snap.Header.GetIndexID()
	id := hex.EncodeToString(indexId[:])
	cmd := &Digest{}
	require.NoError(t, cmd.Parse(ctx, []string{id}))

	ctx.GetInner().Cancel(nil)
	status, err := cmd.Execute(ctx, repo)
	require.Error(t, err)
	require.Equal(t, 1, status)
	require.Empty(t, strings.TrimSpace(bufOut.String()))
}

func TestExecuteCmdDigestNoParam(t *testing.T) {
	bufOut := bytes.NewBuffer(nil)
	bufErr := bytes.NewBuffer(nil)

	_, snap, ctx := generateSnapshot(t, bufOut, bufErr)
	defer snap.Close()

	args := []string{}

	subcommand := &Digest{}
	err := subcommand.Parse(ctx, args)
	require.Error(t, err, "at least one parameter is required")
}

func TestExecuteCmdDigestWrongHashing(t *testing.T) {
	bufOut := bytes.NewBuffer(nil)
	bufErr := bytes.NewBuffer(nil)

	_, snap, ctx := generateSnapshot(t, bufOut, bufErr)
	defer snap.Close()

	indexId := snap.Header.GetIndexID()
	args := []string{"-hashing", "md5", hex.EncodeToString(indexId[:])}

	subcommand := &Digest{}
	err := subcommand.Parse(ctx, args)
	require.Error(t, err, "at least one parameter is required")
}

const nSources = 3

// sourceFiles is the content of source i: a file only it has, and a file at a
// path every source has, with content that differs per source.
func sourceFiles(i int) map[string]string {
	return map[string]string{
		fmt.Sprintf("/src%d/file.txt", i): fmt.Sprintf("only in source %d", i),
		"/shared.txt":                     fmt.Sprintf("shared, source %d", i),
	}
}

// generateMultiSourceSnapshot builds one snapshot with nSources sources, source
// i holding sourceFiles(i), and returns its hex identifier.
func generateMultiSourceSnapshot(t *testing.T, bufOut, bufErr *bytes.Buffer) (*repository.Repository, *appcontext.AppContext, string) {
	repo, ctx := ptesting.GenerateRepository(t, bufOut, bufErr, nil)

	builder, err := snapshot.Create(repo, repository.DefaultType, "", objects.NilMac, &snapshot.BuilderOptions{Name: "multi_source"})
	require.NoError(t, err)

	for i := range nSources {
		imp, err := ptesting.NewMockImporter(repo.AppContext(), &connectors.Options{},
			"mock", map[string]string{"location": "mock://place"})
		require.NoError(t, err)

		var files []ptesting.MockFile
		for p, content := range sourceFiles(i) {
			files = append(files, ptesting.NewMockFile(p, 0644, content))
		}
		imp.(*ptesting.MockImporter).SetFiles(files)

		src, err := snapshot.NewSource(repo.AppContext(), imp)
		require.NoError(t, err)
		require.NoError(t, builder.Backup(src))
	}

	require.NoError(t, builder.Commit())
	require.NoError(t, builder.Close())
	require.NoError(t, builder.Repository().RebuildState())

	return repo, ctx, hex.EncodeToString(builder.Header.Identifier[:])
}

type digestLine struct {
	path   string
	digest string
}

func sha256Line(path, content string) digestLine {
	return digestLine{path: path, digest: fmt.Sprintf("%x", sha256.Sum256([]byte(content)))}
}

// sourceLines is what digesting all of source i must print.
func sourceLines(i int) []digestLine {
	var lines []digestLine
	for p, content := range sourceFiles(i) {
		lines = append(lines, sha256Line(p, content))
	}
	return lines
}

// requireDigestLines checks that output holds exactly one line per expected
// digest, each naming its path. How a line names its source is left open.
func requireDigestLines(t *testing.T, output string, want []digestLine) {
	t.Helper()
	got := strings.Split(strings.TrimRight(output, "\n"), "\n")
	if output == "" {
		got = nil
	}
	require.Len(t, got, len(want), "output:\n%s", output)
	for _, w := range want {
		found := false
		for _, line := range got {
			if strings.Contains(line, "("+w.path+")") && strings.HasSuffix(line, "= "+w.digest) {
				found = true
				break
			}
		}
		require.True(t, found, "no line for %s = %s in output:\n%s", w.path, w.digest, output)
	}
}

func TestExecuteCmdDigestMultiSource(t *testing.T) {
	var all []digestLine
	for i := range nSources {
		all = append(all, sourceLines(i)...)
	}

	tests := []struct {
		name   string
		target func(id string) []string
		want   []digestLine
	}{
		{
			name:   "no source index digests every source",
			target: func(id string) []string { return []string{id} },
			want:   all,
		},
		{
			name:   "first source only",
			target: func(id string) []string { return []string{id + "@0"} },
			want:   sourceLines(0),
		},
		{
			name:   "middle source only",
			target: func(id string) []string { return []string{id + "@1"} },
			want:   sourceLines(1),
		},
		{
			name:   "last source only",
			target: func(id string) []string { return []string{id + fmt.Sprintf("@%d", nSources-1)} },
			want:   sourceLines(nSources - 1),
		},
		{
			name:   "path shared by every source is read from the selected one",
			target: func(id string) []string { return []string{id + "@1:/shared.txt"} },
			want:   []digestLine{sha256Line("/shared.txt", "shared, source 1")},
		},
		{
			name:   "path only in the selected source",
			target: func(id string) []string { return []string{id + "@2:/src2/file.txt"} },
			want:   []digestLine{sha256Line("/src2/file.txt", "only in source 2")},
		},
		{
			name:   "directory in the selected source",
			target: func(id string) []string { return []string{id + "@0:/src0"} },
			want:   []digestLine{sha256Line("/src0/file.txt", "only in source 0")},
		},
		{
			name: "several targets on different sources",
			target: func(id string) []string {
				return []string{id + "@0:/shared.txt", id + "@2:/shared.txt"}
			},
			want: []digestLine{
				sha256Line("/shared.txt", "shared, source 0"),
				sha256Line("/shared.txt", "shared, source 2"),
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			bufOut := bytes.NewBuffer(nil)
			repo, ctx, id := generateMultiSourceSnapshot(t, bufOut, bytes.NewBuffer(nil))

			cmd := &Digest{}
			require.NoError(t, cmd.Parse(ctx, tt.target(id)))
			status, err := cmd.Execute(ctx, repo)
			require.NoError(t, err)
			require.Equal(t, 0, status)
			requireDigestLines(t, bufOut.String(), tt.want)
		})
	}
}

func TestExecuteCmdDigestMultiSourceErrors(t *testing.T) {
	tests := []struct {
		name   string
		target string
	}{
		{name: "source index out of range", target: fmt.Sprintf("@%d", nSources)},
		{name: "negative source index", target: "@-1"},
		{name: "non numeric source index", target: "@x"},
		{name: "path missing from the selected source", target: "@1:/src0/file.txt"},
		{name: "path without source index missing from some sources", target: ":/src0/file.txt"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			bufErr := bytes.NewBuffer(nil)
			repo, ctx, id := generateMultiSourceSnapshot(t, bytes.NewBuffer(nil), bufErr)

			cmd := &Digest{}
			require.NoError(t, cmd.Parse(ctx, []string{id + tt.target}))
			status, err := cmd.Execute(ctx, repo)
			require.Error(t, err)
			require.Equal(t, 1, status)
			require.Contains(t, bufErr.String(), "digest: ")
		})
	}
}

func TestExecuteCmdDigestMultiSourceBadTargetDoesNotStopOthers(t *testing.T) {
	bufOut := bytes.NewBuffer(nil)
	repo, ctx, id := generateMultiSourceSnapshot(t, bufOut, bytes.NewBuffer(nil))

	cmd := &Digest{}
	require.NoError(t, cmd.Parse(ctx, []string{
		id + fmt.Sprintf("@%d", nSources),
		id + "@2:/shared.txt",
	}))
	status, err := cmd.Execute(ctx, repo)
	require.Error(t, err)
	require.Equal(t, 1, status)
	requireDigestLines(t, bufOut.String(), []digestLine{sha256Line("/shared.txt", "shared, source 2")})
}

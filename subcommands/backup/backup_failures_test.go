package backup

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/PlakarKorp/integration-sdk/location"
	"github.com/PlakarKorp/kloset/connectors"
	"github.com/PlakarKorp/kloset/connectors/importer"
	"github.com/PlakarKorp/kloset/repository"
	"github.com/PlakarKorp/plakar/appcontext"
	"github.com/PlakarKorp/plakar/subcommands"
	"github.com/PlakarKorp/plakar/ui/stdio"
	"github.com/stretchr/testify/require"
)

var errImport = errors.New("injected import failure")

// recordsImporter emits a fixed list of records, then returns importErr.
type recordsImporter struct {
	records   func() []*connectors.Record
	importErr error
}

func (i *recordsImporter) Origin() string        { return "records-test" }
func (i *recordsImporter) Type() string          { return "records" }
func (i *recordsImporter) Root() string          { return "/" }
func (i *recordsImporter) Flags() location.Flags { return 0 }
func (i *recordsImporter) Ping(context.Context) error {
	return nil
}
func (i *recordsImporter) Close(context.Context) error { return nil }
func (i *recordsImporter) Import(ctx context.Context, records chan<- *connectors.Record, results <-chan *connectors.Result) (map[string]string, error) {
	defer close(records)
	for _, r := range i.records() {
		records <- r
	}
	return nil, i.importErr
}

func init() {
	// bkscanerr: a tree whose file, symlink and xattr could not be read.
	importer.Register("bkscanerr", 0, func(ctx context.Context, opts *connectors.Options, name string, config map[string]string) (importer.Importer, error) {
		return &recordsImporter{records: func() []*connectors.Record {
			return []*connectors.Record{
				{Pathname: "/file", Err: errors.New("file unreadable")},
				{Pathname: "/link", Target: "/file", Err: errors.New("link unreadable")},
				{Pathname: "/file", IsXattr: true, XattrName: "user.x", Err: errors.New("xattr unreadable")},
			}
		}}, nil
	})
	// bkimportfail: an importer that fails outright.
	importer.Register("bkimportfail", 0, func(ctx context.Context, opts *connectors.Options, name string, config map[string]string) (importer.Importer, error) {
		return &recordsImporter{records: func() []*connectors.Record { return nil }, importErr: errImport}, nil
	})
}

func backupEnv(t *testing.T) (*repository.Repository, string, *appcontext.AppContext, *bytes.Buffer) {
	t.Helper()
	bufOut, bufErr := bytes.NewBuffer(nil), bytes.NewBuffer(nil)
	repo, dir, ctx := generateFixtures(t, bufOut, bufErr)
	renderer := stdio.New(ctx)
	require.NoError(t, renderer.Run())
	t.Cleanup(func() { _ = renderer.Wait() })
	t.Cleanup(ctx.Close)
	ctx.MaxConcurrency = 1
	ctx.Stdout, ctx.Stderr = bufOut, bufErr
	return repo, dir, ctx, bufOut
}

func snapshotCount(t *testing.T, repo *repository.Repository) int {
	t.Helper()
	require.NoError(t, repo.RebuildState())
	n := 0
	for _, err := range repo.ListSnapshots() {
		require.NoError(t, err)
		n++
	}
	return n
}

func TestBackupParseRejectsUnknownFlag(t *testing.T) {
	_, dir, ctx, _ := backupEnv(t)
	err := (&Backup{}).Parse(ctx, []string{"--no-such-flag", dir})
	var usage subcommands.ErrUsage
	require.ErrorAs(t, err, &usage)
}

// A dry run over a source with unreadable file, symlink and xattr entries
// reports the scan as failed and creates nothing.
func TestBackupDryRunScanErrorKinds(t *testing.T) {
	repo, _, ctx, _ := backupEnv(t)

	cmd := &Backup{}
	require.NoError(t, cmd.Parse(ctx, []string{"-dry-run", "bkscanerr://tree"}))
	status, err := cmd.Execute(ctx, repo)
	require.Equal(t, 1, status)
	require.EqualError(t, err, "failed to scan some files")
	require.Zero(t, snapshotCount(t, repo))
}

// Sources of different kinds in one backup are refused until multi-source
// backups are supported.
func TestBackupMultiSourceRefused(t *testing.T) {
	repo, dir, ctx, _ := backupEnv(t)

	cmd := &Backup{}
	require.NoError(t, cmd.Parse(ctx, []string{dir, "mock://elsewhere"}))
	status, err := cmd.Execute(ctx, repo)
	require.Equal(t, 1, status)
	require.EqualError(t, err, "multi-source backup not supported yet")
	require.Zero(t, snapshotCount(t, repo))
}

// When the backup itself fails, the fail hook runs, the post hook does not,
// and no snapshot is recorded.
func TestBackupFailureRunsFailHook(t *testing.T) {
	repo, _, ctx, _ := backupEnv(t)
	marks := t.TempDir()
	failMark := filepath.Join(marks, "fail")
	postMark := filepath.Join(marks, "post")

	cmd := &Backup{}
	require.NoError(t, cmd.Parse(ctx, []string{"bkimportfail://tree"}))
	cmd.FailHook = "touch " + failMark
	cmd.PostHook = "touch " + postMark

	status, err := cmd.Execute(ctx, repo)
	require.Equal(t, 1, status)
	require.ErrorContains(t, err, "failed to backup source")
	require.ErrorIs(t, err, errImport)

	require.FileExists(t, failMark)
	require.NoFileExists(t, postMark)
	require.Zero(t, snapshotCount(t, repo))
}

// A failing fail hook is only a warning: the backup error is what gets
// reported.
func TestBackupFailureWithFailingFailHook(t *testing.T) {
	repo, _, ctx, bufOut := backupEnv(t)

	cmd := &Backup{}
	require.NoError(t, cmd.Parse(ctx, []string{"bkimportfail://tree"}))
	cmd.FailHook = "exit 3"

	status, err := cmd.Execute(ctx, repo)
	require.Equal(t, 1, status)
	require.ErrorIs(t, err, errImport)
	require.Contains(t, bufOut.String(), "executing hook: exit 3")
}

// A successful backup never runs the fail hook.
func TestBackupSuccessSkipsFailHook(t *testing.T) {
	repo, dir, ctx, _ := backupEnv(t)
	failMark := filepath.Join(t.TempDir(), "fail")

	cmd := &Backup{}
	require.NoError(t, cmd.Parse(ctx, []string{dir}))
	cmd.FailHook = "touch " + failMark

	status, err := cmd.Execute(ctx, repo)
	require.NoError(t, err)
	require.Equal(t, 0, status)
	_, statErr := os.Stat(failMark)
	require.True(t, os.IsNotExist(statErr))
	require.Equal(t, 1, snapshotCount(t, repo))
}

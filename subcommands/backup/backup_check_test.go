package backup

import (
	"bytes"
	"net"
	"os"
	"path/filepath"
	"testing"

	"github.com/PlakarKorp/kloset/objects"
	"github.com/PlakarKorp/kloset/repository"
	"github.com/PlakarKorp/kloset/snapshot"
	"github.com/PlakarKorp/plakar/appcontext"
	"github.com/PlakarKorp/plakar/cached"
	"github.com/PlakarKorp/plakar/reporting"
	"github.com/PlakarKorp/plakar/ui/stdio"
	"github.com/PlakarKorp/plakar/utils"
	"github.com/stretchr/testify/require"
	"github.com/vmihailenco/msgpack/v5"
)

// fakeCached serves ctx.CacheDir/cached.sock in place of the cached daemon:
// it completes the version handshake, reads one request, and answers with
// success or with replyErr. Like the real daemon, a successful request
// rebuilds the repository state (when repo is not nil).
// It returns a counter of requests served.
func fakeCached(t *testing.T, ctx *appcontext.AppContext, repo *repository.Repository, replyErr string) *int {
	t.Helper()

	// The cache dir also holds the state files written on commit, so the
	// socket has to live there rather than in a dedicated directory.
	sock := filepath.Join(ctx.CacheDir, "cached.sock")
	if len(sock) >= 100 { // unix socket paths are limited to ~104 bytes
		t.Skipf("cache dir path too long for a unix socket: %s", sock)
	}

	l, err := net.Listen("unix", sock)
	require.NoError(t, err)
	t.Cleanup(func() { l.Close() })

	served := new(int)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			func() {
				defer c.Close()
				dec := msgpack.NewDecoder(c)
				enc := msgpack.NewEncoder(c)
				var vers []byte
				if dec.Decode(&vers) != nil {
					return
				}
				if enc.Encode([]byte(utils.GetVersion())) != nil {
					return
				}
				var req cached.RequestPkt
				if dec.Decode(&req) != nil {
					return
				}
				*served++
				if replyErr != "" {
					enc.Encode(&cached.ResponsePkt{Err: replyErr, ExitCode: 1})
					return
				}
				if repo != nil {
					if err := repo.RebuildState(); err != nil {
						enc.Encode(&cached.ResponsePkt{Err: err.Error(), ExitCode: 1})
						return
					}
				}
				enc.Encode(&cached.ResponsePkt{})
			}()
		}
	}()
	return served
}

var lastRepo *repository.Repository

func setupBackup(t *testing.T) (*Backup, *appcontext.AppContext, func() (int, *reporting.Report, error), string) {
	t.Helper()
	bufOut := bytes.NewBuffer(nil)
	bufErr := bytes.NewBuffer(nil)
	repo, tmpBackupDir, ctx := generateFixtures(t, bufOut, bufErr)

	renderer := stdio.New(ctx)
	renderer.Run()
	t.Cleanup(func() { renderer.Wait() })
	t.Cleanup(ctx.Close)
	ctx.MaxConcurrency = 1
	ctx.Stdout = bufOut
	ctx.Stderr = bufErr

	cmd := &Backup{}
	run := func() (int, *reporting.Report, error) {
		return cmd.ExecuteReport(ctx, repo)
	}
	lastRepo = repo
	return cmd, ctx, run, tmpBackupDir
}

// backupReport checks that report is a backup report carrying a snapshot
// identifier, and returns it along with that identifier.
func backupReport(t *testing.T, report *reporting.Report) (*reporting.BackupReport, objects.MAC) {
	t.Helper()
	require.NotNil(t, report)
	require.NotNil(t, report.Backup)
	require.Len(t, report.Backup.SnapshotID, len(objects.MAC{}))
	return report.Backup, objects.MAC(report.Backup.SnapshotID)
}

func TestBackupCheckSucceedsOnFreshSnapshot(t *testing.T) {
	cmd, ctx, run, src := setupBackup(t)
	served := fakeCached(t, ctx, lastRepo, "")

	require.NoError(t, cmd.Parse(ctx, []string{"-check", src}))
	status, report, err := run()
	require.NoError(t, err)
	require.Equal(t, 0, status)
	br, id := backupReport(t, report)
	require.Zero(t, br.Errors)
	require.NotEqual(t, objects.NilMac, id, "a committed snapshot id is returned")
	require.Equal(t, 1, *served, "-check rebuilds the state through cached once")
}

func TestBackupCheckRebuildFailure(t *testing.T) {
	cmd, ctx, run, src := setupBackup(t)
	fakeCached(t, ctx, nil, "cached exploded")

	require.NoError(t, cmd.Parse(ctx, []string{"-check", src}))
	status, report, err := run()
	require.Equal(t, 1, status)
	require.Nil(t, report)
	require.ErrorContains(t, err, "failed to rebuild state")
	require.ErrorContains(t, err, "cached exploded")
}

func TestBackupReturnsSnapshotIdentifier(t *testing.T) {
	cmd, ctx, run, src := setupBackup(t)

	require.NoError(t, cmd.Parse(ctx, []string{"-tag", "a,b", src}))
	status, report, err := run()
	require.NoError(t, err)
	require.Equal(t, 0, status)

	br, id := backupReport(t, report)
	require.Zero(t, br.Errors)

	// the returned identifier designates the snapshot we just made
	snap, err := snapshot.Load(lastRepo, id)
	require.NoError(t, err)
	defer snap.Close()
	require.Equal(t, []string{"a", "b"}, snap.Header.Tags)
}

func unreadableDir(t *testing.T, root string) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("permission errors cannot be provoked as root")
	}
	d := filepath.Join(root, "locked")
	require.NoError(t, os.MkdirAll(d, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(d, "secret"), []byte("s"), 0o644))
	require.NoError(t, os.Chmod(d, 0))
	t.Cleanup(func() { os.Chmod(d, 0o755) })
}

func TestBackupWithScanErrorsReportsErrors(t *testing.T) {
	cmd, ctx, run, src := setupBackup(t)
	unreadableDir(t, src)

	require.NoError(t, cmd.Parse(ctx, []string{src}))
	status, report, err := run()
	// errors on individual entries do not fail the backup...
	require.NoError(t, err)
	require.Equal(t, 0, status)
	br, id := backupReport(t, report)
	require.NotEqual(t, objects.NilMac, id)
	// ...but are counted in the report
	require.NotZero(t, br.Errors)
}

func TestBackupDryRunWithScanErrorsFails(t *testing.T) {
	cmd, ctx, run, src := setupBackup(t)
	unreadableDir(t, src)

	require.NoError(t, cmd.Parse(ctx, []string{"-dry-run", src}))
	status, report, err := run()
	require.Equal(t, 1, status)
	require.Nil(t, report)
	require.ErrorContains(t, err, "failed to scan some files")
}

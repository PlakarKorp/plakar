package backup

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/PlakarKorp/kloset/connectors"
	"github.com/PlakarKorp/kloset/connectors/importer"
	"github.com/PlakarKorp/plakar/appcontext"
	ptesting "github.com/PlakarKorp/plakar/testing"
	"github.com/PlakarKorp/plakar/ui/stdio"
	"github.com/stretchr/testify/require"
)

// runBackup is a small wrapper around the standard Parse + Execute flow that
// most tests in this file want. It returns the exit status, the error, and the
// captured stdout buffer.
//
// The stdio renderer is started here too, mirroring the production wiring:
// without it nothing drains the event bus and Backup.Execute deadlocks.
//
//nolint:staticcheck // ST1008: test helper, error kept in fixed position alongside other outputs
func runBackup(t *testing.T, args []string, mutate func(*Backup)) (int, error, *bytes.Buffer, *appcontext.AppContext) {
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

	allArgs := append(args, tmpBackupDir)
	cmd := &Backup{}
	if err := cmd.Parse(ctx, allArgs); err != nil {
		return 0, err, bufOut, ctx
	}
	if mutate != nil {
		mutate(cmd)
	}
	status, err := cmd.Execute(ctx, repo)
	return status, err, bufOut, ctx
}

func TestBackupDryRunProducesNoSnapshot(t *testing.T) {
	bufOut := bytes.NewBuffer(nil)
	bufErr := bytes.NewBuffer(nil)
	repo, tmpBackupDir, ctx := generateFixtures(t, bufOut, bufErr)

	renderer := stdio.New(ctx)
	renderer.Run()
	t.Cleanup(func() { renderer.Wait() })
	t.Cleanup(ctx.Close)
	ctx.MaxConcurrency = 1

	cmd := &Backup{}
	require.NoError(t, cmd.Parse(ctx, []string{"-dry-run", tmpBackupDir}))
	require.True(t, cmd.DryRun, "DryRun flag should be parsed")

	status, _, _, _ := cmd.DoBackup(ctx, repo)
	require.Equal(t, 0, status)

	// Sanity: the snapshot listing should be empty after a dry run.
	count := 0
	for _, err := range repo.ListSnapshots() {
		require.NoError(t, err)
		count++
	}
	require.Equal(t, 0, count, "dry run should not produce snapshots")
}

func TestBackupNoXattrPropagates(t *testing.T) {
	status, err, _, _ := runBackup(t, []string{"-no-xattr"}, nil)
	require.NoError(t, err)
	require.Equal(t, 0, status)
}

var xattrProbeNoXattr atomic.Bool

func init() {
	importer.Register("xattrprobe", 0, func(ctx context.Context, opts *connectors.Options, name string, config map[string]string) (importer.Importer, error) {
		xattrProbeNoXattr.Store(opts.NoXattr)

		imp, err := ptesting.NewMockImporter(ctx, opts, name, config)
		if err != nil {
			return nil, err
		}
		imp.(*ptesting.MockImporter).SetFiles([]ptesting.MockFile{
			ptesting.NewMockFile("/hello.txt", 0644, "hello"),
		})
		return imp, nil
	})
}

func TestBackupNoXattrReachesImporter(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		want bool
	}{
		{name: "flag set", args: []string{"-no-xattr"}, want: true},
		{name: "flag unset", args: nil, want: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			xattrProbeNoXattr.Store(!tc.want)

			status, err, _, _ := runBackup(t, tc.args, func(cmd *Backup) {
				cmd.Sources = []string{"xattrprobe://probe"}
			})
			require.NoError(t, err)
			require.Equal(t, 0, status)
			require.Equal(t, tc.want, xattrProbeNoXattr.Load(),
				"-no-xattr must reach the importer so it does not read extended attributes")
		})
	}
}

func TestBackupNameAndMetadataParseFlags(t *testing.T) {
	bufOut := bytes.NewBuffer(nil)
	bufErr := bytes.NewBuffer(nil)
	_, tmpBackupDir, ctx := generateFixtures(t, bufOut, bufErr)
	t.Cleanup(ctx.Close)

	args := []string{
		"-name", "snap1",
		"-category", "weekly",
		"-environment", "prod",
		"-perimeter", "datacenter-a",
		"-job", "job-42",
		tmpBackupDir,
	}
	cmd := &Backup{}
	require.NoError(t, cmd.Parse(ctx, args))
	require.Equal(t, "snap1", cmd.Name)
	require.Equal(t, "weekly", cmd.Category)
	require.Equal(t, "prod", cmd.Environment)
	require.Equal(t, "datacenter-a", cmd.Perimeter)
	require.Equal(t, "job-42", cmd.Job)
}

func TestBackupForcedTimestampInPastIsAccepted(t *testing.T) {
	past := time.Now().Add(-24 * time.Hour).UTC().Format(time.RFC3339)
	status, err, _, _ := runBackup(t, []string{"-force-timestamp", past}, nil)
	require.NoError(t, err)
	require.Equal(t, 0, status)
}

func TestBackupForcedTimestampInFutureRejected(t *testing.T) {
	future := time.Now().Add(24 * time.Hour).UTC().Format(time.RFC3339)
	_, err, _, _ := runBackup(t, []string{"-force-timestamp", future}, nil)
	require.Error(t, err)
	require.Contains(t, err.Error(), "future")
}

func TestBackupForcedTimestampEmptyRejected(t *testing.T) {
	_, err, _, _ := runBackup(t, []string{"-force-timestamp", ""}, nil)
	require.ErrorContains(t, err, "empty timestamp")
}

func TestBackupTagViaFlag(t *testing.T) {
	bufOut := bytes.NewBuffer(nil)
	bufErr := bytes.NewBuffer(nil)
	_, tmpBackupDir, ctx := generateFixtures(t, bufOut, bufErr)

	t.Cleanup(ctx.Close)
	cmd := &Backup{}
	require.NoError(t, cmd.Parse(ctx, []string{"-tag", "alpha,beta", tmpBackupDir}))
	require.Equal(t, []string{"alpha", "beta"}, cmd.Tags)
}

func TestBackupIgnoreFileFlag(t *testing.T) {
	bufOut := bytes.NewBuffer(nil)
	bufErr := bytes.NewBuffer(nil)
	repo, tmpBackupDir, ctx := generateFixtures(t, bufOut, bufErr)

	renderer := stdio.New(ctx)
	renderer.Run()
	t.Cleanup(func() { renderer.Wait() })
	t.Cleanup(ctx.Close)
	ctx.MaxConcurrency = 1

	ignoreFile := filepath.Join(t.TempDir(), "ignores")
	// One real entry plus a comment and a blank line to exercise both filters.
	require.NoError(t, os.WriteFile(ignoreFile, []byte("# a comment\n\n**/subdir\n"), 0o600))

	cmd := &Backup{}
	require.NoError(t, cmd.Parse(ctx, []string{"-ignore-file", ignoreFile, tmpBackupDir}))
	require.Contains(t, cmd.Excludes, "**/subdir")
	// Comments and blanks must not leak into the rule set.
	require.NotContains(t, cmd.Excludes, "# a comment")
	require.NotContains(t, cmd.Excludes, "")

	status, err := cmd.Execute(ctx, repo)
	require.NoError(t, err)
	require.Equal(t, 0, status)
	require.NotContains(t, bufOut.String(), "/subdir/")
}

func TestBackupMultipleIgnoreFileFlags(t *testing.T) {
	bufOut := bytes.NewBuffer(nil)
	bufErr := bytes.NewBuffer(nil)
	repo, tmpBackupDir, ctx := generateFixtures(t, bufOut, bufErr)

	t.Cleanup(ctx.Close)
	ctx.MaxConcurrency = 1

	ignoreDir := t.TempDir()
	macOSIgnoreFile := filepath.Join(ignoreDir, "macos-ignore")
	sourceIgnoreFile := filepath.Join(ignoreDir, "source-ignore")
	require.NoError(t, os.WriteFile(macOSIgnoreFile, []byte(".DS_Store\n"), 0o600))
	require.NoError(t, os.WriteFile(sourceIgnoreFile, []byte("**/subdir\n"), 0o600))

	cmd := &Backup{}
	require.NoError(t, cmd.Parse(ctx, []string{
		"-ignore-file", macOSIgnoreFile,
		"-ignore-file", sourceIgnoreFile,
		"-ignore", "**/another_subdir",
		tmpBackupDir,
	}))
	require.Equal(t, []string{".DS_Store", "**/subdir", "**/another_subdir"}, cmd.Excludes)

	status, err := cmd.Execute(ctx, repo)
	require.NoError(t, err)
	require.Equal(t, 0, status)
	require.NotContains(t, bufOut.String(), "/subdir/")
	require.NotContains(t, bufOut.String(), "/another_subdir/")
}

func TestBackupIgnoreNegationReincludesYAMLFiles(t *testing.T) {
	const (
		includePattern = "!**/*.yml"
		ignorePattern  = "*"
		yamlFilename   = "settings.yml"
		textFilename   = "notes.txt"
		yamlContent    = "enabled: true\n"
		textContent    = "plain text\n"
		dirMode        = 0o755
		fileMode       = 0o600
		successStatus  = 0
	)

	bufOut := bytes.NewBuffer(nil)
	bufErr := bytes.NewBuffer(nil)
	repo, tmpBackupDir, ctx := generateFixtures(t, bufOut, bufErr)

	renderer := stdio.New(ctx)
	renderer.Run()
	t.Cleanup(func() { renderer.Wait() })
	t.Cleanup(ctx.Close)
	ctx.MaxConcurrency = 1

	configDir := filepath.Join(tmpBackupDir, "plakar")
	require.NoError(t, os.MkdirAll(configDir, dirMode))
	require.NoError(t, os.WriteFile(filepath.Join(configDir, yamlFilename), []byte(yamlContent), fileMode))
	require.NoError(t, os.WriteFile(filepath.Join(configDir, textFilename), []byte(textContent), fileMode))

	cmd := &Backup{}
	require.NoError(t, cmd.Parse(ctx, []string{
		"-ignore", ignorePattern,
		"-ignore", includePattern,
		tmpBackupDir,
	}))

	status, err := cmd.Execute(ctx, repo)
	require.NoError(t, err)
	require.Equal(t, successStatus, status)

	output := bufOut.String()
	require.Contains(t, output, yamlFilename)
	require.NotContains(t, output, textFilename)
}

func TestBackupIgnoreFileMissing(t *testing.T) {
	bufOut := bytes.NewBuffer(nil)
	bufErr := bytes.NewBuffer(nil)
	_, tmpBackupDir, ctx := generateFixtures(t, bufOut, bufErr)
	t.Cleanup(ctx.Close)
	cmd := &Backup{}
	err := cmd.Parse(ctx, []string{"-ignore-file", "/this/does/not/exist", tmpBackupDir})
	require.Error(t, err)
}

func TestBackupPreHookFailureAbortsBackup(t *testing.T) {
	bufOut := bytes.NewBuffer(nil)
	bufErr := bytes.NewBuffer(nil)
	repo, tmpBackupDir, ctx := generateFixtures(t, bufOut, bufErr)
	t.Cleanup(ctx.Close)
	ctx.MaxConcurrency = 1

	cmd := &Backup{}
	require.NoError(t, cmd.Parse(ctx, []string{tmpBackupDir}))
	cmd.PreHook = "exit 7"

	status, err := cmd.Execute(ctx, repo)
	require.Error(t, err)
	require.Equal(t, 1, status)
	require.Contains(t, err.Error(), "pre-backup hook failed")
}

func TestBackupPostHookFailureIsNotFatal(t *testing.T) {
	bufOut := bytes.NewBuffer(nil)
	bufErr := bytes.NewBuffer(nil)
	repo, tmpBackupDir, ctx := generateFixtures(t, bufOut, bufErr)

	renderer := stdio.New(ctx)
	renderer.Run()
	t.Cleanup(func() { renderer.Wait() })
	t.Cleanup(ctx.Close)
	ctx.MaxConcurrency = 1

	cmd := &Backup{}
	require.NoError(t, cmd.Parse(ctx, []string{tmpBackupDir}))
	cmd.PostHook = "exit 9"

	status, err := cmd.Execute(ctx, repo)
	// Post-hook failure must not flip the overall result.
	require.NoError(t, err)
	require.Equal(t, 0, status)
	// The hook was at least attempted.
	require.Contains(t, bufOut.String(), "executing hook: exit 9")
}

func TestBackupEmptySourcesUsesCWD(t *testing.T) {
	bufOut := bytes.NewBuffer(nil)
	bufErr := bytes.NewBuffer(nil)
	_, _, ctx := generateFixtures(t, bufOut, bufErr)
	t.Cleanup(ctx.Close)

	ctx.CWD = "/var/empty"
	cmd := &Backup{}
	require.NoError(t, cmd.Parse(ctx, []string{}))
	require.Equal(t, []string{"fs:/var/empty"}, cmd.Sources)
}

func TestBackupCheckFlagParses(t *testing.T) {
	// We cannot exercise the full -check end-to-end without a real cached
	// daemon: the fake cached server returns OK without actually rebuilding
	// state, and the subsequent integrity check fails with "blob not found".
	// So just pin down that the flag is parsed.
	bufOut := bytes.NewBuffer(nil)
	bufErr := bytes.NewBuffer(nil)
	_, tmpBackupDir, ctx := generateFixtures(t, bufOut, bufErr)
	t.Cleanup(ctx.Close)
	cmd := &Backup{}
	require.NoError(t, cmd.Parse(ctx, []string{"-check", tmpBackupDir}))
	require.True(t, cmd.OptCheck)
}

func TestBackupPackfilesMemory(t *testing.T) {
	status, err, _, _ := runBackup(t, []string{"-packfiles", "memory"}, nil)
	require.NoError(t, err)
	require.Equal(t, 0, status)
}

func TestBackupPropagatesContextCause(t *testing.T) {
	bufOut := bytes.NewBuffer(nil)
	bufErr := bytes.NewBuffer(nil)
	repo, tmpBackupDir, ctx := generateFixtures(t, bufOut, bufErr)

	t.Cleanup(ctx.Close)
	ctx.MaxConcurrency = 1

	cause := errors.New("packfile temp creation failed")
	ctx.Cancel(cause)

	cmd := &Backup{}
	require.NoError(t, cmd.Parse(ctx, []string{tmpBackupDir}))

	status, err := cmd.Execute(ctx, repo)
	require.Error(t, err)
	require.Equal(t, 1, status)
	require.NotErrorIs(t, err, context.Canceled)
	require.ErrorIs(t, err, cause)
}

func TestBackupParsesMultipleIgnoreFlags(t *testing.T) {
	bufOut := bytes.NewBuffer(nil)
	bufErr := bytes.NewBuffer(nil)
	_, tmpBackupDir, ctx := generateFixtures(t, bufOut, bufErr)
	t.Cleanup(ctx.Close)
	cmd := &Backup{}
	require.NoError(t, cmd.Parse(ctx, []string{"-ignore", "*.tmp", "-ignore", "*.log", tmpBackupDir}))
	require.Contains(t, cmd.Excludes, "*.tmp")
	require.Contains(t, cmd.Excludes, "*.log")
}

func TestBackupOutputMentionsCompletion(t *testing.T) {
	_, _, bufOut, _ := runBackup(t, nil, nil)
	out := bufOut.String()
	require.True(t, strings.Contains(out, "backup completed"), "missing 'backup completed' line in:\n%s", out)
}

// Ignore patterns are matched against the absolute pathname: a pattern with a
// slash anchors at the filesystem root, not at the backup root.
func TestBackupIgnoreAnchoring(t *testing.T) {
	tests := []struct {
		name     string
		pattern  func(root string) string
		excluded []string
		kept     []string
	}{
		{
			name:     "bare name matches at any depth",
			pattern:  func(string) string { return "subdir" },
			excluded: []string{"subdir/foo.txt", "another_subdir/subdir/nested.txt"},
		},
		{
			name:    "leading slash anchors at the filesystem root",
			pattern: func(string) string { return "/subdir" },
			kept:    []string{"subdir/foo.txt", "another_subdir/subdir/nested.txt"},
		},
		{
			name:    "inner slash anchors at the filesystem root",
			pattern: func(string) string { return "another_subdir/subdir" },
			kept:    []string{"another_subdir/subdir/nested.txt"},
		},
		{
			name:     "absolute path anchors at the backup root",
			pattern:  func(root string) string { return root + "/subdir" },
			excluded: []string{"subdir/foo.txt"},
			kept:     []string{"another_subdir/subdir/nested.txt"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			bufOut := bytes.NewBuffer(nil)
			bufErr := bytes.NewBuffer(nil)
			repo, tmpBackupDir, ctx := generateFixtures(t, bufOut, bufErr)

			renderer := stdio.New(ctx)
			renderer.Run()
			t.Cleanup(func() { renderer.Wait() })
			t.Cleanup(ctx.Close)
			ctx.MaxConcurrency = 1

			nested := filepath.Join(tmpBackupDir, "another_subdir", "subdir")
			require.NoError(t, os.MkdirAll(nested, 0o755))
			require.NoError(t, os.WriteFile(filepath.Join(nested, "nested.txt"), []byte("nested"), 0o644))

			cmd := &Backup{}
			require.NoError(t, cmd.Parse(ctx, []string{"-ignore", tt.pattern(tmpBackupDir), tmpBackupDir}))
			status, err := cmd.Execute(ctx, repo)
			require.NoError(t, err)
			require.Equal(t, 0, status)

			saved := func(p string) bool {
				return strings.Contains(bufOut.String(), " "+filepath.Join(tmpBackupDir, p)+"\n")
			}
			for _, p := range tt.excluded {
				require.False(t, saved(p), "%s should be excluded", p)
			}
			for _, p := range tt.kept {
				require.True(t, saved(p), "%s should be kept", p)
			}
		})
	}
}

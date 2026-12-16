package main

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/require"
)

// backedUpRepo creates a repository at a fresh location, backs up a small
// tree into it and returns the repository path, the backed up directory and
// the short ID of the snapshot.
//
//	src/
//	  alpha.txt
//	  beta.txt
//	  sub/
//	    gamma.txt
func backedUpRepo(t *testing.T, plaintext bool, globalArgs ...string) (repoDir, srcDir, shortID string) {
	t.Helper()

	repoDir = filepath.Join(t.TempDir(), "repo")
	srcDir = filepath.Join(t.TempDir(), "src")
	require.NoError(t, os.MkdirAll(filepath.Join(srcDir, "sub"), 0755))
	for _, f := range []string{"alpha.txt", "beta.txt", "sub/gamma.txt"} {
		require.NoError(t, os.WriteFile(filepath.Join(srcDir, f), []byte(f), 0644))
	}

	args := append(globalArgs[:len(globalArgs):len(globalArgs)], "at", repoDir, "create")
	if plaintext {
		args = append(args, "-plaintext")
	}
	status, _, stderr := runEntryPoint(t, args...)
	require.Equalf(t, 0, status, "create stderr: %s", stderr)

	args = append(globalArgs[:len(globalArgs):len(globalArgs)], "at", repoDir, "backup", srcDir)
	status, bout, stderr := runEntryPoint(t, args...)
	require.Equalf(t, 0, status, "backup stderr: %s", stderr)
	m := regexp.MustCompile(`(?m)^([0-9a-f]{8}): backup completed`).FindStringSubmatch(bout)
	require.NotNilf(t, m, "no snapshot id in backup output: %q", bout)
	return repoDir, srcDir, m[1]
}

// pointCompletionAt makes the completion machinery resolve repoDir the way
// it would when the shell calls back "plakar __complete ls ...".
func pointCompletionAt(t *testing.T, repoDir string) {
	t.Helper()
	saved := os.Args
	t.Cleanup(func() { os.Args = saved })
	os.Args = []string{"plakar", "__complete", "ls", ""}
	t.Setenv("PLAKAR_REPOSITORY", repoDir)
}

func TestCompleteSnapshotIDsAndEntries(t *testing.T) {
	t.Setenv(plaintextEnv, "1")
	repoDir, srcDir, short := backedUpRepo(t, true)
	pointCompletionAt(t, repoDir)

	// Snapshot IDs, filtered by prefix.
	require.Equal(t, []string{short}, completeSnapshotsSlow(""))
	require.Equal(t, []string{short}, completeSnapshotsSlow(short[:3]))
	other := "g" // not a hex digit, cannot prefix any ID
	require.Empty(t, completeSnapshotsSlow(other))

	// The ID alone wants its ":path", so the word stays open.
	out, dir := completeSnapshots(&cobra.Command{}, nil, short[:2])
	require.Equal(t, []string{short}, out)
	require.Equal(t, cobra.ShellCompDirectiveNoFileComp|cobra.ShellCompDirectiveNoSpace, dir)

	// Entries directly under the backed up directory: directories carry a
	// trailing slash, files do not.
	got := completeSnapshotsSlow(short + ":" + srcDir + "/")
	sort.Strings(got)
	require.Equal(t, []string{
		short + ":" + srcDir + "/alpha.txt",
		short + ":" + srcDir + "/beta.txt",
		short + ":" + srcDir + "/sub/",
	}, got)

	// A partial name filters the parent directory's entries.
	require.Equal(t, []string{short + ":" + srcDir + "/alpha.txt"},
		completeSnapshotsSlow(short+":"+srcDir+"/al"))

	// A single file is complete: the shell may close the word.
	out, dir = completeSnapshots(&cobra.Command{}, nil, short+":"+srcDir+"/sub/g")
	require.Equal(t, []string{short + ":" + srcDir + "/sub/gamma.txt"}, out)
	require.Equal(t, cobra.ShellCompDirectiveNoFileComp, dir)

	// The root of the snapshot is reachable from an empty path.
	root := completeSnapshotsSlow(short + ":")
	require.NotEmpty(t, root)
	for _, c := range root {
		require.Truef(t, strings.HasPrefix(c, short+":/"), "candidate %q", c)
	}

	// A file is not a directory to list, a missing path lists nothing, and
	// an unknown snapshot offers nothing.
	require.Empty(t, completeSnapshotsSlow(short+":"+srcDir+"/alpha.txt/"))
	require.Empty(t, completeSnapshotsSlow(short+":"+srcDir+"/nope/"))
	require.Empty(t, completeSnapshotsSlow("ffffffff:/"))
}

func TestCompletionEncryptedRepository(t *testing.T) {
	keyfile := filepath.Join(t.TempDir(), "key")
	const pass = "aZeRtY123456$#@!@"
	require.NoError(t, os.WriteFile(keyfile, []byte(pass+"\n"), 0600))

	repoDir, _, short := backedUpRepo(t, false, "-keyfile", keyfile)
	pointCompletionAt(t, repoDir)

	// Without a passphrase in the environment we must not prompt: nothing
	// is offered.
	t.Setenv("PLAKAR_PASSPHRASE", "")
	os.Unsetenv("PLAKAR_PASSPHRASE")
	require.Empty(t, completeSnapshotsSlow(""))

	// A wrong passphrase does not unlock it either.
	t.Setenv("PLAKAR_PASSPHRASE", "wrong")
	require.Empty(t, completeSnapshotsSlow(""))

	// With the right one, snapshots are offered.
	t.Setenv("PLAKAR_PASSPHRASE", pass)
	require.Equal(t, []string{short}, completeSnapshotsSlow(""))
}

func TestCompletionRepositoryUnknownAlias(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	pointCompletionAt(t, "@does-not-exist")

	_, _, closer, err := completionRepository()
	require.Error(t, err)
	require.NotNil(t, closer, "the closer must always be callable")
	closer()
}

func TestCompletionRepositoryPathFallbacks(t *testing.T) {
	saved := os.Args
	t.Cleanup(func() { os.Args = saved })
	os.Args = []string{"plakar", "ls"}

	ctx := newTestCtx(t)
	defer ctx.Close()
	ctx.ConfigDir = t.TempDir()
	require.NoError(t, ctx.ReloadConfig())

	// A trailing "at" with nothing after it does not name a repository.
	os.Args = []string{"plakar", "ls", "at"}
	t.Setenv("PLAKAR_REPOSITORY", "")
	home := t.TempDir()
	t.Setenv("HOME", home)
	require.Equal(t, "fs:"+filepath.Join(home, ".plakar"), completionRepositoryPath(ctx))

	// The configured default repository is referenced as an alias.
	ctx.Config.DefaultRepository = "mine"
	require.Equal(t, "@mine", completionRepositoryPath(ctx))

	// The environment beats the configured default.
	t.Setenv("PLAKAR_REPOSITORY", "/from/env")
	require.Equal(t, "/from/env", completionRepositoryPath(ctx))
}

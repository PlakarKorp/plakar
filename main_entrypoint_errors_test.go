package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/PlakarKorp/plakar/exitcodes"
	"github.com/PlakarKorp/plakar/utils"
	"github.com/stretchr/testify/require"
)

// ---------- entryPoint: argument handling ----------

// The shell's completion callback is answered by cobra, without opening a
// repository, and lists the commands on stdout.
func TestEntryPointCompletionRequest(t *testing.T) {
	status, stdout, stderr := runEntryPoint(t, "__complete", "back")
	require.Equalf(t, 0, status, "stderr: %s", stderr)
	require.Contains(t, stdout, "backup")
	require.NotContains(t, stdout, "version", "candidates must be filtered by prefix")

	// The "at REPOSITORY" prefix is not part of the command tree.
	status, stdout, stderr = runEntryPoint(t, "__complete", "at", "/nonexistent", "vers")
	require.Equalf(t, 0, status, "stderr: %s", stderr)
	require.Contains(t, stdout, "version")
}

func TestEntryPointCompletionScript(t *testing.T) {
	status, stdout, _ := runEntryPoint(t, "completion", "bash")
	require.Equal(t, 0, status)
	require.Contains(t, stdout, "bash completion")
}

// -h is a request: usage goes to stdout and the exit status is 0.
func TestEntryPointGlobalHelp(t *testing.T) {
	status, stdout, _ := runEntryPoint(t, "-h")
	require.Equal(t, 0, status)
	require.Contains(t, stdout, "Usage: ")
	require.Contains(t, stdout, "COMMANDS:")
	require.Contains(t, stdout, "-keyfile")
}

// An unknown global flag is a usage error: status 2, diagnostic and usage on
// stderr.
func TestEntryPointUnknownGlobalFlag(t *testing.T) {
	status, stdout, stderr := runEntryPoint(t, "-no-such-flag", "version")
	require.Equal(t, 2, status)
	require.Contains(t, stderr, "-no-such-flag")
	require.Contains(t, stderr, "Usage: ")
	require.NotContains(t, stdout, "Usage: ")
}

// "--" ends the global options: what follows is the subcommand line.
func TestEntryPointDoubleDash(t *testing.T) {
	status, stdout, stderr := runEntryPoint(t, "--", "version")
	require.Equalf(t, 0, status, "stderr: %s", stderr)
	require.Contains(t, stdout+stderr, utils.GetVersion())
}

func TestCompletionArgsEmpty(t *testing.T) {
	require.Empty(t, completionArgs(nil))
	require.Empty(t, completionArgs([]string{}))
}

// ---------- entryPoint: environment failures ----------

func TestEntryPointBadConfiguration(t *testing.T) {
	status, _, stderr := runEntryPointCov80(t, func(home, configDir string) {
		require.NoError(t, os.MkdirAll(configDir, 0700))
		for _, f := range []string{"sources.yml", "destinations.yml", "stores.yml"} {
			require.NoError(t, os.WriteFile(filepath.Join(configDir, f), []byte("::: not yaml :::\n\t- ["), 0600))
		}
	}, "version")
	require.Equal(t, 1, status)
	require.Contains(t, stderr, "could not load configuration")
}

// notADir returns a path below a regular file, which no MkdirAll can create.
func notADir(t *testing.T) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "file")
	require.NoError(t, os.WriteFile(file, nil, 0600))
	return filepath.Join(file, "sub")
}

func TestEntryPointUnusableCacheDir(t *testing.T) {
	status, _, stderr := runEntryPoint(t, "-cachedir", notADir(t), "version")
	require.Equal(t, 1, status)
	require.Contains(t, stderr, "could not get cookies directory")
}

func TestEntryPointUnusableDataDir(t *testing.T) {
	status, _, stderr := runEntryPoint(t, "-datadir", notADir(t), "version")
	require.Equal(t, 1, status)
	require.Contains(t, stderr, "could not get data directory")
}

// A store whose passphrase_cmd fails must stop before the command runs.
func TestEntryPointFailingPassphraseCmd(t *testing.T) {
	status, _, stderr := runEntryPointCov80(t, func(home, configDir string) {
		require.NoError(t, os.MkdirAll(configDir, 0700))
		require.NoError(t, os.WriteFile(filepath.Join(configDir, "sources.yml"),
			[]byte("version: v1.0.0\nsources: {}\n"), 0600))
		require.NoError(t, os.WriteFile(filepath.Join(configDir, "destinations.yml"),
			[]byte("version: v1.0.0\ndestinations: {}\n"), 0600))
		content := "version: v1.0.0\n" +
			"stores:\n" +
			"  broken:\n" +
			"    location: fs:" + filepath.Join(home, "repo") + "\n" +
			"    passphrase_cmd: exit 3\n"
		require.NoError(t, os.WriteFile(filepath.Join(configDir, "stores.yml"), []byte(content), 0600))
	}, "at", "@broken", "info")
	require.Equal(t, exitcodes.AuthFailure, status)
	require.Contains(t, stderr, "passphrase_cmd: exit status 3")
}

// ---------- entryPoint: repository failures ----------

// create opens the storage without a repository: an unknown backend is
// reported, not crashed on.
func TestEntryPointCreateUnknownBackend(t *testing.T) {
	status, _, stderr := runEntryPoint(t, "at", "nosuchproto://somewhere", "create", "-plaintext")
	require.Equal(t, 1, status)
	require.NotEmpty(t, stderr)
}

func TestEntryPointCorruptRepositoryConfig(t *testing.T) {
	t.Setenv(plaintextEnv, "1")
	repoDir := filepath.Join(t.TempDir(), "repo")
	status, _, stderr := runEntryPoint(t, "at", repoDir, "create", "-plaintext")
	require.Equalf(t, 0, status, "create stderr: %s", stderr)

	require.NoError(t, os.WriteFile(filepath.Join(repoDir, "CONFIG"), []byte("garbage"), 0600))

	status, _, stderr = runEntryPoint(t, "at", repoDir, "info")
	require.NotEqual(t, 0, status)
	require.NotEmpty(t, stderr)
}

func TestEntryPointEncryptedRepositoryWrongKey(t *testing.T) {
	repoDir := filepath.Join(t.TempDir(), "repo")
	keyfile := filepath.Join(t.TempDir(), "key")
	require.NoError(t, os.WriteFile(keyfile, []byte("aZeRtY123456$#@!@\n"), 0600))
	status, _, stderr := runEntryPoint(t, "-keyfile", keyfile, "at", repoDir, "create")
	require.Equalf(t, 0, status, "create stderr: %s", stderr)

	wrong := filepath.Join(t.TempDir(), "wrong")
	require.NoError(t, os.WriteFile(wrong, []byte("not the passphrase\n"), 0600))
	status, _, stderr = runEntryPoint(t, "-keyfile", wrong, "at", repoDir, "info")
	require.Equal(t, exitcodes.AuthFailure, status)
	require.Contains(t, stderr, ErrCantUnlock.Error())
}

// ---------- entryPoint: subcommand option parsing ----------

func TestEntryPointSubcommandOptions(t *testing.T) {
	t.Setenv(plaintextEnv, "1")
	repoDir := filepath.Join(t.TempDir(), "repo")
	status, _, stderr := runEntryPoint(t, "at", repoDir, "create", "-plaintext")
	require.Equalf(t, 0, status, "create stderr: %s", stderr)

	// -h on a subcommand is a request for its usage.
	status, stdout, stderr := runEntryPoint(t, "at", repoDir, "ls", "-h")
	require.Equalf(t, 0, status, "stderr: %s", stderr)
	require.Contains(t, stdout, "ls")

	// An unknown subcommand option is a usage error.
	status, _, stderr = runEntryPoint(t, "at", repoDir, "ls", "-no-such-option")
	require.Equal(t, 2, status)
	require.Contains(t, stderr, "no-such-option")
}

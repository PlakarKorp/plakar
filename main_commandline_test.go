package main

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// A snapshot header is shown to anyone who can read the snapshot and is sent
// with the backup reports: credentials passed as arguments must not reach it.
func TestEntryPointCommandLineNotRecorded(t *testing.T) {
	t.Setenv(plaintextEnv, "1")

	// No encryption and no compression, to search the packfiles as text.
	repoDir := filepath.Join(t.TempDir(), "repo")
	status, _, stderr := runEntryPoint(t, "at", repoDir, "create", "-plaintext", "-no-compression")
	require.Equalf(t, 0, status, "create stderr: %s", stderr)

	dataDir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dataDir, "file.txt"), []byte("hello\n"), 0600))

	status, _, stderr = runEntryPoint(t, "at", repoDir, "backup", "-o", "password=hunter2", dataDir)
	require.Equalf(t, 0, status, "backup stderr: %s", stderr)

	var headerFound bool
	err := filepath.WalkDir(repoDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		require.Falsef(t, bytes.Contains(data, []byte("hunter2")), "%s has the value of -o", path)

		// MachineID is recorded next to where the command line was.
		if bytes.Contains(data, []byte("MachineID")) {
			headerFound = true
		}
		return nil
	})
	require.NoError(t, err)
	require.True(t, headerFound, "no readable snapshot header: the search above proves nothing")
}

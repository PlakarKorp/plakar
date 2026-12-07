package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// Save writes each file through a temporary file renamed into place: when
// the rename cannot happen the error is reported and no temporary file is
// left behind, for each of the three files.
func TestSaveFailureLeavesNoTempFiles(t *testing.T) {
	for _, name := range []string{"sources.yml", "destinations.yml", "stores.yml"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			// a non-empty directory where the file should go makes the
			// rename fail
			require.NoError(t, os.MkdirAll(filepath.Join(dir, name, "child"), 0o700))

			cfg := NewConfig()
			cfg.Sources["s"] = map[string]string{"location": "fs:/tmp"}
			require.Error(t, Save(dir, cfg))

			leftovers, err := filepath.Glob(filepath.Join(dir, "config.*.yml"))
			require.NoError(t, err)
			require.Empty(t, leftovers)
		})
	}
}

func TestGetSourceReturnsACopy(t *testing.T) {
	c := NewConfig()
	c.Sources["s"] = map[string]string{"location": "fs:/data"}

	src, ok := c.GetSource("s")
	require.True(t, ok)
	src["location"] = "mutated"
	require.Equal(t, "fs:/data", c.Sources["s"]["location"])
}

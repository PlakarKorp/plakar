package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// A section without entries can still be added to.
func TestLoadEmptySections(t *testing.T) {
	tests := []struct {
		name  string
		files map[string]string
	}{
		{"empty files", map[string]string{
			"sources.yml":      "",
			"destinations.yml": "",
			"stores.yml":       "",
		}},
		{"only a version", map[string]string{
			"sources.yml":      "version: v1.0.0\n",
			"destinations.yml": "version: v1.0.0\n",
			"stores.yml":       "version: v1.0.0\n",
		}},
		{"keys without a value", map[string]string{
			"sources.yml":      "version: v1.0.0\nsources:\n",
			"destinations.yml": "version: v1.0.0\ndestinations:\n",
			"stores.yml":       "version: v1.0.0\nstores:\n",
		}},
		{"old file without sections", map[string]string{
			"plakar.yml": "default-repo: prod\n",
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			for name, body := range tt.files {
				require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600))
			}

			cfg, err := Load(dir)
			require.NoError(t, err)
			require.NotPanics(t, func() {
				cfg.Sources["home"] = SourceConfig{"location": "fs:/home"}
				cfg.Destinations["restore"] = DestinationConfig{"location": "fs:/restore"}
				cfg.Repositories["prod"] = RepositoryConfig{"location": "fs:/store"}
			})
			require.NoError(t, Save(dir, cfg))

			cfg, err = Load(dir)
			require.NoError(t, err)
			require.True(t, cfg.HasSource("home"))
			require.True(t, cfg.HasDestination("restore"))
			require.True(t, cfg.HasRepository("prod"))
		})
	}
}

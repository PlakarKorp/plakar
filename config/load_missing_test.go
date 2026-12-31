package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

var configFiles = []string{"sources.yml", "destinations.yml", "stores.yml"}

func savedConfig(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	cfg := NewConfig()
	cfg.DefaultRepository = "prod"
	cfg.Repositories["prod"] = RepositoryConfig{"location": "fs:/store", "passphrase": "secret"}
	cfg.Sources["home"] = SourceConfig{"location": "fs:/home"}
	cfg.Destinations["restore"] = DestinationConfig{"location": "fs:/restore"}
	require.NoError(t, Save(dir, cfg))
	return dir
}

func readFiles(t *testing.T, dir string) map[string]string {
	t.Helper()
	files := make(map[string]string)
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	for _, entry := range entries {
		data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		require.NoError(t, err)
		files[entry.Name()] = string(data)
	}
	return files
}

// A missing file counts as empty and leaves the other files alone.
func TestLoadMissingFile(t *testing.T) {
	for _, name := range configFiles {
		t.Run(name, func(t *testing.T) {
			dir := savedConfig(t)
			want, err := Load(dir)
			require.NoError(t, err)
			switch name {
			case "sources.yml":
				want.Sources = map[string]SourceConfig{}
			case "destinations.yml":
				want.Destinations = map[string]DestinationConfig{}
			case "stores.yml":
				want.Repositories = map[string]RepositoryConfig{}
				want.DefaultRepository = ""
			}

			require.NoError(t, os.Remove(filepath.Join(dir, name)))
			before := readFiles(t, dir)

			got, err := Load(dir)
			require.NoError(t, err)
			require.Equal(t, want, got)
			require.Equal(t, before, readFiles(t, dir))
		})
	}
}

func TestLoadOnlyOneFile(t *testing.T) {
	for _, name := range configFiles {
		t.Run(name, func(t *testing.T) {
			dir := savedConfig(t)
			for _, other := range configFiles {
				if other != name {
					require.NoError(t, os.Remove(filepath.Join(dir, other)))
				}
			}
			before := readFiles(t, dir)

			cfg, err := Load(dir)
			require.NoError(t, err)
			require.Equal(t, name == "sources.yml", cfg.HasSource("home"))
			require.Equal(t, name == "destinations.yml", cfg.HasDestination("restore"))
			require.Equal(t, name == "stores.yml", cfg.HasRepository("prod"))
			require.Equal(t, before, readFiles(t, dir))
		})
	}
}

// Only klosets.yml, the former name of stores.yml, is left.
func TestLoadOnlyKlosets(t *testing.T) {
	dir := savedConfig(t)
	require.NoError(t, os.Rename(filepath.Join(dir, "stores.yml"), filepath.Join(dir, "klosets.yml")))
	require.NoError(t, os.Remove(filepath.Join(dir, "sources.yml")))
	before := readFiles(t, dir)

	cfg, err := Load(dir)
	require.NoError(t, err)
	require.Equal(t, "prod", cfg.DefaultRepository)
	require.Equal(t, "fs:/store", cfg.Repositories["prod"]["location"])
	require.True(t, cfg.HasDestination("restore"))
	require.Equal(t, before, readFiles(t, dir))
}

// The old plakar.yml stays in place after the migration. It fills in what is
// missing, for a migration that stopped halfway, but replaces nothing.
func TestLoadMissingFileWithOldConfig(t *testing.T) {
	old := `
default-repo: legacy
repositories:
  legacy:
    location: fs:/legacy
remotes:
  oldhome:
    location: fs:/oldhome
`
	for _, name := range configFiles {
		t.Run(name, func(t *testing.T) {
			dir := savedConfig(t)
			require.NoError(t, os.WriteFile(filepath.Join(dir, "plakar.yml"), []byte(old), 0o600))
			require.NoError(t, os.Remove(filepath.Join(dir, name)))
			before := readFiles(t, dir)

			cfg, err := Load(dir)
			require.NoError(t, err)

			require.Equal(t, name != "sources.yml", cfg.HasSource("home"))
			require.Equal(t, name == "sources.yml", cfg.HasSource("oldhome"))
			require.Equal(t, name != "destinations.yml", cfg.HasDestination("restore"))
			require.Equal(t, name == "destinations.yml", cfg.HasDestination("oldhome"))
			require.Equal(t, name != "stores.yml", cfg.HasRepository("prod"))
			require.Equal(t, name == "stores.yml", cfg.HasRepository("legacy"))
			wantDefault := "prod"
			if name == "stores.yml" {
				wantDefault = "legacy"
			}
			require.Equal(t, wantDefault, cfg.DefaultRepository)
			require.Equal(t, before, readFiles(t, dir))
		})
	}
}

func TestLoadMissingFileBadOldConfig(t *testing.T) {
	dir := savedConfig(t)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "plakar.yml"), []byte("default-repo: [unterminated"), 0o600))

	_, err := Load(dir)
	require.NoError(t, err, "the old file is not read when nothing is missing")

	require.NoError(t, os.Remove(filepath.Join(dir, "sources.yml")))
	before := readFiles(t, dir)
	_, err = Load(dir)
	require.Error(t, err)
	require.Equal(t, before, readFiles(t, dir))
}

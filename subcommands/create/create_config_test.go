package create

import (
	"path/filepath"
	"testing"

	_ "github.com/PlakarKorp/integrations/fs/storage"
	"github.com/PlakarKorp/kloset/connectors/storage"
	"github.com/PlakarKorp/kloset/encryption"
	"github.com/PlakarKorp/kloset/repository"
	"github.com/PlakarKorp/plakar/appcontext"
	"github.com/stretchr/testify/require"
)

// createRepo runs `create args...` against a fresh location and returns the
// resulting storage configuration as read back from the store.
func createRepo(t *testing.T, keyFromFile string, args ...string) *storage.Configuration {
	t.Helper()
	location := filepath.Join(t.TempDir(), "repo")

	ctx := appcontext.NewAppContext()
	t.Cleanup(ctx.Close)
	ctx.KeyFromFile = keyFromFile

	store, err := storage.New(ctx.GetInner(), map[string]string{"location": location})
	require.NoError(t, err)
	repo := repository.Inexistent(ctx.GetInner(), store)

	cmd := &Create{}
	require.NoError(t, cmd.Parse(ctx, args))
	status, err := cmd.Execute(ctx, repo)
	require.NoError(t, err)
	require.Equal(t, 0, status)

	_, wrapped, err := storage.Open(ctx.GetInner(), map[string]string{"location": location})
	require.NoError(t, err)
	cfg, err := storage.NewConfigurationFromWrappedBytes(wrapped)
	require.NoError(t, err)
	return cfg
}

func TestCreatePlaintextDefaults(t *testing.T) {
	cfg := createRepo(t, "", "-plaintext")
	require.Nil(t, cfg.Encryption, "-plaintext disables encryption")
	require.NotNil(t, cfg.Compression, "compression is on by default")
	require.Equal(t, "BLAKE3", cfg.Hashing.Algorithm)
}

func TestCreateNoCompression(t *testing.T) {
	cfg := createRepo(t, "", "-plaintext", "-no-compression")
	require.Nil(t, cfg.Compression)
}

func TestCreateHashingIsCaseInsensitive(t *testing.T) {
	cfg := createRepo(t, "", "-plaintext", "-hashing", "sha256")
	require.Equal(t, "SHA256", cfg.Hashing.Algorithm)
}

func TestCreateEncryptedCanaryMatchesPassphrase(t *testing.T) {
	const pass = "aZeRtY123456$#@!@"
	cfg := createRepo(t, pass)
	require.NotNil(t, cfg.Encryption)

	key, err := encryption.DeriveKey(cfg.Encryption.KDFParams, []byte(pass))
	require.NoError(t, err)
	require.True(t, encryption.VerifyCanary(cfg.Encryption, key), "the passphrase unlocks the repository")

	other, err := encryption.DeriveKey(cfg.Encryption.KDFParams, []byte("something else"))
	require.NoError(t, err)
	require.False(t, encryption.VerifyCanary(cfg.Encryption, other))
}

func TestCreateParseRejectsUnknownFlag(t *testing.T) {
	ctx := appcontext.NewAppContext()
	defer ctx.Close()
	require.Error(t, (&Create{}).Parse(ctx, []string{"-no-such-flag"}))
}

func TestCreateRefusesExistingRepository(t *testing.T) {
	location := filepath.Join(t.TempDir(), "repo")
	ctx := appcontext.NewAppContext()
	defer ctx.Close()

	for i, wantStatus := range []int{0, 1} {
		store, err := storage.New(ctx.GetInner(), map[string]string{"location": location})
		require.NoError(t, err)
		cmd := &Create{}
		require.NoError(t, cmd.Parse(ctx, []string{"-plaintext"}))
		status, err := cmd.Execute(ctx, repository.Inexistent(ctx.GetInner(), store))
		require.Equal(t, wantStatus, status, "attempt %d", i)
		if wantStatus == 0 {
			require.NoError(t, err)
		} else {
			require.Error(t, err, "creating over an existing repository must fail")
		}
	}
}

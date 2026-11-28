package subcommands

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	_ "github.com/PlakarKorp/integrations/fs/storage"
	"github.com/PlakarKorp/kloset/caching"
	"github.com/PlakarKorp/kloset/caching/pebble"
	"github.com/PlakarKorp/kloset/connectors/storage"
	"github.com/PlakarKorp/kloset/encryption"
	"github.com/PlakarKorp/kloset/hashing"
	"github.com/PlakarKorp/kloset/logging"
	"github.com/PlakarKorp/kloset/resources"
	"github.com/PlakarKorp/kloset/versioning"
	"github.com/PlakarKorp/plakar/appcontext"
	"github.com/PlakarKorp/plakar/utils"
	"github.com/stretchr/testify/require"
)

const plaintextEnv = "PLAKAR_INSECURE_PLAINTEXT"

func TestResolvePassphrase(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses /bin/sh syntax")
	}

	tests := []struct {
		name    string
		config  map[string]string
		want    string
		wantErr bool
	}{
		{name: "none", config: map[string]string{}},
		{name: "passphrase", config: map[string]string{"passphrase": "p1"}, want: "p1"},
		{name: "command", config: map[string]string{"passphrase_cmd": "echo p2"}, want: "p2"},
		{name: "command without newline", config: map[string]string{"passphrase_cmd": "printf p2"}, want: "p2"},
		{name: "passphrase wins", config: map[string]string{"passphrase": "p1", "passphrase_cmd": "echo p2"}, want: "p1"},
		{name: "command with no output", config: map[string]string{"passphrase_cmd": "true"}, wantErr: true},
		{name: "command with two lines", config: map[string]string{"passphrase_cmd": "printf 'a\\nb\\n'"}, wantErr: true},
		{name: "command exits non-zero", config: map[string]string{"passphrase_cmd": "echo oops; exit 3"}, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.config["location"] = "fs:///somewhere"

			got, err := ResolvePassphrase(tt.config)
			if tt.wantErr {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
				require.Equal(t, tt.want, got)
			}
			// the backend must never see them
			require.Equal(t, map[string]string{"location": "fs:///somewhere"}, tt.config)
		})
	}
}

func TestOpenRepository(t *testing.T) {
	right := "aZeRtY123456$#@!"
	current := versioning.FromString(storage.VERSION)

	tests := []struct {
		name       string
		passphrase *string // nil creates a plaintext repository
		version    versioning.Version
		consent    bool
		missing    bool
		opts       OpenOptions
		wantErr    error
		wantKey    bool
	}{
		{name: "missing", missing: true, wantErr: ErrRepoNotFound},
		{name: "right passphrase", passphrase: &right, opts: OpenOptions{Passphrase: right}, wantKey: true},
		{name: "wrong passphrase", passphrase: &right, opts: OpenOptions{Passphrase: "wrong"}, wantErr: ErrCantUnlock},
		{name: "no passphrase never prompts", passphrase: &right, wantErr: ErrCantUnlock},
		{name: "incompatible", passphrase: &right, version: current + 1, opts: OpenOptions{Passphrase: right}, wantErr: ErrRepoIncompatible},
		{name: "plaintext refused", wantErr: utils.ErrPlaintext},
		{name: "plaintext with consent", consent: true},
		{name: "plaintext ignores passphrase", consent: true, opts: OpenOptions{Passphrase: "whatever"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.consent {
				t.Setenv(plaintextEnv, "1")
			} else {
				withoutPlaintextConsent(t)
			}

			ctx := newOpenTestContext(t)
			location := filepath.Join(t.TempDir(), "repo")
			if !tt.missing {
				version := tt.version
				if version == 0 {
					version = current
				}
				createTestRepository(t, ctx, location, tt.passphrase, version)
			}

			config := map[string]string{"location": location}
			repo, key, err := OpenRepository(ctx, config, tt.opts)
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				require.Nil(t, repo)
				return
			}
			require.NoError(t, err)
			t.Cleanup(func() {
				require.NoError(t, repo.Close())
				require.NoError(t, repo.Store().Close(ctx))
			})

			if tt.wantKey {
				require.NotNil(t, key)
			} else {
				require.Nil(t, key)
			}
			require.Equal(t, current, repo.Configuration().Version)
		})
	}
}

// consent is the variable being present, so it has to be removed rather than
// blanked
func withoutPlaintextConsent(t *testing.T) {
	t.Helper()
	if v, ok := os.LookupEnv(plaintextEnv); ok {
		t.Setenv(plaintextEnv, v) // restored on cleanup
		os.Unsetenv(plaintextEnv)
	}
}

func newOpenTestContext(t *testing.T) *appcontext.AppContext {
	t.Helper()
	ctx := appcontext.NewAppContext()
	ctx.CacheDir = t.TempDir()
	ctx.MaxConcurrency = 1
	ctx.SetLogger(logging.NewLogger(io.Discard, io.Discard))

	cache := caching.NewManager(pebble.Constructor(ctx.CacheDir))
	ctx.SetCache(cache)
	t.Cleanup(func() { cache.Close() })
	return ctx
}

func createTestRepository(t *testing.T, ctx *appcontext.AppContext, location string, passphrase *string, version versioning.Version) {
	t.Helper()
	config := storage.NewConfiguration()
	hasher := hashing.GetHasher(hashing.DEFAULT_HASHING_ALGORITHM)

	if passphrase != nil {
		key, err := encryption.DeriveKey(config.Encryption.KDFParams, []byte(*passphrase))
		require.NoError(t, err)
		config.Encryption.Canary, err = encryption.DeriveCanary(config.Encryption, key)
		require.NoError(t, err)
		hasher = hashing.GetMACHasher(storage.DEFAULT_HASHING_ALGORITHM, key)
	} else {
		config.Encryption = nil
	}

	serialized, err := config.ToBytes()
	require.NoError(t, err)
	rd, err := storage.Serialize(hasher, resources.RT_CONFIG, version, bytes.NewReader(serialized))
	require.NoError(t, err)
	wrapped, err := io.ReadAll(rd)
	require.NoError(t, err)

	store, err := storage.Create(ctx.GetInner(), map[string]string{"location": location}, wrapped)
	require.NoError(t, err)
	require.NoError(t, store.Close(ctx))
}

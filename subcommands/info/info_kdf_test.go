package info

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"io"
	"path/filepath"
	"testing"

	bfs "github.com/PlakarKorp/integrations/fs/storage"
	"github.com/PlakarKorp/kloset/caching"
	"github.com/PlakarKorp/kloset/caching/pebble"
	"github.com/PlakarKorp/kloset/connectors/storage"
	"github.com/PlakarKorp/kloset/encryption"
	"github.com/PlakarKorp/kloset/hashing"
	"github.com/PlakarKorp/kloset/logging"
	"github.com/PlakarKorp/kloset/repository"
	"github.com/PlakarKorp/kloset/resources"
	"github.com/PlakarKorp/kloset/versioning"
	"github.com/PlakarKorp/plakar/appcontext"
	ptesting "github.com/PlakarKorp/plakar/testing"
	"github.com/stretchr/testify/require"
)

// kdfRepo creates an encrypted fs repository whose key derivation uses kdf.
func kdfRepo(t *testing.T, kdf string) (*repository.Repository, *appcontext.AppContext, *bytes.Buffer) {
	t.Helper()
	repoDir := filepath.Join(t.TempDir(), "repo")
	cacheDir := t.TempDir()
	bufOut := bytes.NewBuffer(nil)

	ctx := appcontext.NewAppContext()
	t.Cleanup(ctx.Close)
	ctx.Stdout = bufOut
	ctx.Stderr = io.Discard
	ctx.MaxConcurrency = 1
	ctx.CacheDir = cacheDir

	params, err := encryption.NewDefaultKDFParams(kdf)
	require.NoError(t, err)

	config := storage.NewConfiguration()
	config.Encryption.KDFParams = *params
	key, err := encryption.DeriveKey(config.Encryption.KDFParams, []byte("passphrase"))
	require.NoError(t, err)
	config.Encryption.Canary, err = encryption.DeriveCanary(config.Encryption, key)
	require.NoError(t, err)

	serialized, err := config.ToBytes()
	require.NoError(t, err)
	hasher := hashing.GetMACHasher(storage.DEFAULT_HASHING_ALGORITHM, key)
	rd, err := storage.Serialize(hasher, resources.RT_CONFIG, versioning.GetCurrentVersion(resources.RT_CONFIG), bytes.NewReader(serialized))
	require.NoError(t, err)
	wrapped, err := io.ReadAll(rd)
	require.NoError(t, err)

	st, err := bfs.NewStore(ctx, "fs", map[string]string{"location": "fs://" + repoDir})
	require.NoError(t, err)
	require.NoError(t, st.Create(ctx, wrapped))

	cache := caching.NewManager(pebble.Constructor(cacheDir))
	t.Cleanup(func() { cache.Close() })
	ctx.SetCache(cache)
	ctx.SetLogger(logging.NewLogger(io.Discard, io.Discard))
	ctx.SetSecret(key)

	repo, err := repository.New(ctx.GetInner(), key, st, wrapped)
	require.NoError(t, err)
	return repo, ctx, bufOut
}

// info on a repository reports the parameters of whichever KDF it uses.
func TestInfoRepositoryKDFParameters(t *testing.T) {
	cases := map[string][]string{
		"SCRYPT": {"KDF: SCRYPT", "   - SaltSize: 16\n", "   - N: ", "   - R: ", "   - P: "},
		"PBKDF2": {"KDF: PBKDF2", "   - SaltSize: 16\n", "   - Iterations: ", "   - Hashing: "},
	}
	for kdf, want := range cases {
		t.Run(kdf, func(t *testing.T) {
			repo, ctx, bufOut := kdfRepo(t, kdf)
			params := repo.Configuration().Encryption.KDFParams

			cmd := &Info{}
			require.NoError(t, cmd.Parse(ctx, nil))
			status, err := cmd.Execute(ctx, repo)
			require.NoError(t, err)
			require.Equal(t, 0, status)

			out := bufOut.String()
			for _, w := range want {
				require.Contains(t, out, w)
			}
			require.NotContains(t, out, "Unsupported KDF")
			require.NotContains(t, out, "Memory:")
			switch kdf {
			case "SCRYPT":
				require.Contains(t, out, "   - KeyLen: "+fmt.Sprint(params.ScryptParams.KeyLen)+"\n")
			case "PBKDF2":
				require.Contains(t, out, "   - Iterations: "+fmt.Sprint(params.Pbkdf2Params.Iterations)+"\n")
			}
		})
	}
}

// info on a snapshot lists its tags.
func TestInfoSnapshotShowsTags(t *testing.T) {
	bufOut := bytes.NewBuffer(nil)
	repo, ctx := ptesting.GenerateRepository(t, bufOut, bytes.NewBuffer(nil), nil)
	snap := ptesting.GenerateSnapshot(t, repo, []ptesting.MockFile{
		ptesting.NewMockFile("f.txt", 0644, "x"),
	}, ptesting.WithTags([]string{"daily", "prod"}))
	defer snap.Close()
	bufOut.Reset()

	id := snap.Header.GetIndexID()
	cmd := &Info{}
	require.NoError(t, cmd.Parse(ctx, []string{hex.EncodeToString(id[:])}))
	status, err := cmd.Execute(ctx, repo)
	require.NoError(t, err)
	require.Equal(t, 0, status)
	require.Contains(t, bufOut.String(), "Tags: daily, prod\n")
}

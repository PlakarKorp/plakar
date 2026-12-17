package ptar

import (
	"context"
	"errors"
	"io"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	bfs "github.com/PlakarKorp/integrations/fs/storage"
	"github.com/PlakarKorp/kloset/connectors/storage"
	"github.com/PlakarKorp/kloset/objects"
	"github.com/PlakarKorp/plakar/config"
	ptesting "github.com/PlakarKorp/plakar/testing"
	"github.com/stretchr/testify/require"
)

var errPackfileRead = errors.New("injected packfile read failure")

// The "ptarbadpack" scheme is an fs store whose packfiles cannot be read, so
// a -k kloset over it opens fine but its snapshots cannot be loaded.
type badPackStore struct{ storage.Store }

func (s badPackStore) Get(ctx context.Context, res storage.StorageResource, flag storage.StorageFlag, mac objects.MAC, rg *storage.Range) (io.ReadCloser, error) {
	if res == storage.StorageResourcePackfile {
		return nil, errPackfileRead
	}
	return s.Store.Get(ctx, res, flag, mac, rg)
}

func init() {
	storage.Register("ptarbadpack", 0, func(ctx context.Context, proto string, storeConfig map[string]string) (storage.Store, error) {
		fsConfig := maps.Clone(storeConfig)
		fsConfig["location"] = "fs://" + strings.TrimPrefix(storeConfig["location"], "ptarbadpack://")
		st, err := bfs.NewStore(ctx, "fs", fsConfig)
		if err != nil {
			return nil, err
		}
		return badPackStore{st}, nil
	})
}

// A -k kloset whose snapshots cannot be read makes ptar fail instead of
// producing an archive that silently misses them.
func TestPtarExecuteSyncSnapshotUnreadable(t *testing.T) {
	srcRepo, _ := ptesting.GenerateRepository(t, nil, nil, nil)
	srcSnap := ptesting.GenerateSnapshot(t, srcRepo, []ptesting.MockFile{
		ptesting.NewMockFile("file.txt", 0644, "hello"),
	})
	srcSnap.Close()

	dstRepo, ctx := ptesting.GenerateRepositoryWithoutConfig(t, nil, nil, nil)
	out := filepath.Join(t.TempDir(), "a.ptar")

	cmd := &Ptar{}
	require.NoError(t, cmd.Parse(ctx, []string{"-plaintext", "-o", out, "-k", "ptarbadpack://" + srcRepo.Root()}))
	status, err := cmd.Execute(ctx, dstRepo)
	require.Equal(t, 1, status)
	require.ErrorIs(t, err, errPackfileRead)
}

// An archive path in a directory that does not exist cannot be created.
func TestPtarExecuteOutputDirMissing(t *testing.T) {
	repo, ctx := ptesting.GenerateRepositoryWithoutConfig(t, nil, nil, nil)
	src := ptesting.GenerateFiles(t, []ptesting.MockFile{ptesting.NewMockFile("f", 0644, "x")})
	out := filepath.Join(t.TempDir(), "no", "such", "dir", "a.ptar")

	cmd := &Ptar{}
	require.NoError(t, cmd.Parse(ctx, []string{"-plaintext", "-o", out, src}))
	status, err := cmd.Execute(ctx, repo)
	require.Equal(t, 1, status)
	require.Error(t, err)
	_, statErr := os.Stat(out)
	require.True(t, os.IsNotExist(statErr))
}

// If the -k kloset is removed from the configuration between Parse and
// Execute, Execute reports it.
func TestPtarExecutePeerRemovedFromConfig(t *testing.T) {
	srcRepo, _ := ptesting.GenerateRepository(t, nil, nil, nil)
	dstRepo, ctx := ptesting.GenerateRepositoryWithoutConfig(t, nil, nil, nil)
	ctx.Config = config.NewConfig()
	ctx.Config.Repositories["peer"] = map[string]string{"location": "fs://" + srcRepo.Root()}

	cmd := &Ptar{}
	require.NoError(t, cmd.Parse(ctx, []string{"-plaintext", "-o", filepath.Join(t.TempDir(), "a.ptar"), "-k", "@peer"}))

	delete(ctx.Config.Repositories, "peer")
	status, err := cmd.Execute(ctx, dstRepo)
	require.Equal(t, 1, status)
	require.ErrorContains(t, err, "source repository")
}

// A cancelled context stops the synchronization of -k klosets.
func TestPtarExecuteSyncCancelled(t *testing.T) {
	srcRepo, _ := ptesting.GenerateRepository(t, nil, nil, nil)
	srcSnap := ptesting.GenerateSnapshot(t, srcRepo, []ptesting.MockFile{
		ptesting.NewMockFile("file.txt", 0644, "hello"),
	})
	srcSnap.Close()

	dstRepo, ctx := ptesting.GenerateRepositoryWithoutConfig(t, nil, nil, nil)
	cmd := &Ptar{}
	require.NoError(t, cmd.Parse(ctx, []string{"-plaintext", "-o", filepath.Join(t.TempDir(), "a.ptar"), "-k", srcRepo.Root()}))

	ctx.Cancel(context.Canceled)
	status, err := cmd.Execute(ctx, dstRepo)
	require.Equal(t, 1, status)
	require.ErrorIs(t, err, context.Canceled)
}

// Archiving a directory that does not exist must fail rather than produce an
// archive with an empty snapshot.
func TestPtarExecuteMissingSourceDir(t *testing.T) {
	repo, ctx := ptesting.GenerateRepositoryWithoutConfig(t, nil, nil, nil)
	tmp := t.TempDir()
	out := filepath.Join(tmp, "a.ptar")

	cmd := &Ptar{}
	require.NoError(t, cmd.Parse(ctx, []string{"-plaintext", "-o", out, filepath.Join(tmp, "does-not-exist")}))
	status, err := cmd.Execute(ctx, repo)
	require.Equal(t, 1, status)
	require.Error(t, err)
}

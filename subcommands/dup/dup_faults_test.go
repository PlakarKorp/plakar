package dup

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"io"
	"testing"

	"github.com/PlakarKorp/kloset/connectors/storage"
	"github.com/PlakarKorp/kloset/objects"
	"github.com/PlakarKorp/kloset/repository"
	ptesting "github.com/PlakarKorp/plakar/testing"
	"github.com/stretchr/testify/require"
)

var errInjected = errors.New("injected storage fault")

// readOnlyStore refuses every write.
type readOnlyStore struct {
	storage.Store
}

func (readOnlyStore) Put(context.Context, storage.StorageResource, storage.StorageFlag, objects.MAC, io.Reader) (int64, error) {
	return 0, errInjected
}

func TestDupExecuteWriteFailure(t *testing.T) {
	bufErr := bytes.NewBuffer(nil)
	repo, ctx := ptesting.GenerateRepository(t, bytes.NewBuffer(nil), bufErr, nil)
	snap := ptesting.GenerateSnapshot(t, repo, []ptesting.MockFile{
		ptesting.NewMockFile("a.txt", 0644, "x"),
	})
	id := hex.EncodeToString(snap.Header.GetIndexShortID())
	snap.Close()

	st, config, err := storage.Open(ctx.GetInner(), map[string]string{"location": repo.Root()})
	require.NoError(t, err)
	rorepo, err := repository.New(ctx.GetInner(), nil, readOnlyStore{st}, config)
	require.NoError(t, err)

	cmd := &Dup{}
	require.NoError(t, cmd.Parse(ctx, []string{id}))
	status, err := cmd.Execute(ctx, rorepo)
	require.Error(t, err)
	require.Equal(t, 1, status)
	require.Contains(t, bufErr.String(), "dup: "+id+": ")
}

package digest

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"io"
	"sync"
	"testing"

	"github.com/PlakarKorp/kloset/connectors/storage"
	"github.com/PlakarKorp/kloset/objects"
	"github.com/PlakarKorp/kloset/repository"
	"github.com/stretchr/testify/require"
)

var errInjected = errors.New("injected storage fault")

// faultStore fails the failAt-th Get and every later one.
type faultStore struct {
	storage.Store
	mu     sync.Mutex
	gets   int
	failAt int
}

func (s *faultStore) Get(ctx context.Context, res storage.StorageResource, flag storage.StorageFlag, mac objects.MAC, rg *storage.Range) (io.ReadCloser, error) {
	s.mu.Lock()
	s.gets++
	fail := s.gets >= s.failAt
	s.mu.Unlock()
	if fail {
		return nil, errInjected
	}
	return s.Store.Get(ctx, res, flag, mac, rg)
}

// Whichever store read fails, digest reports it and exits 1.
func TestExecuteCmdDigestStoreFaults(t *testing.T) {
	for failAt := 1; ; failAt++ {
		repo, snap, ctx := generateSnapshot(t, bytes.NewBuffer(nil), bytes.NewBuffer(nil))
		id := snap.Header.GetIndexID()
		snap.Close()

		st, config, err := storage.Open(ctx.GetInner(), map[string]string{"location": repo.Root()})
		require.NoError(t, err)
		fs := &faultStore{Store: st, failAt: failAt}
		frepo, err := repository.New(ctx.GetInner(), nil, fs, config)
		require.NoError(t, err)

		cmd := &Digest{}
		require.NoError(t, cmd.Parse(ctx, []string{hex.EncodeToString(id[:])}))
		status, err := cmd.Execute(ctx, frepo)
		fs.mu.Lock()
		gets := fs.gets
		fs.mu.Unlock()
		if gets < failAt {
			break // every read succeeded: all fault points are covered
		}
		require.Error(t, err, "failAt=%d", failAt)
		require.Equal(t, 1, status, "failAt=%d", failAt)
	}
}

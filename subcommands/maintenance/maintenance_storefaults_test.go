package maintenance

import (
	"bytes"
	"context"
	"errors"
	"io"
	"iter"
	"sync"
	"testing"
	"time"

	"github.com/PlakarKorp/integration-sdk"
	"github.com/PlakarKorp/kloset/connectors/storage"
	"github.com/PlakarKorp/kloset/objects"
	"github.com/PlakarKorp/kloset/repository"
	"github.com/PlakarKorp/plakar/appcontext"
	ptesting "github.com/PlakarKorp/plakar/testing"
	"github.com/stretchr/testify/require"
)

var errInjected = errors.New("injected storage fault")

// faultStore wraps a real store and fails the operations its hook selects.
type faultStore struct {
	storage.Store

	mu   sync.Mutex
	hook func(op string, res storage.StorageResource, mac objects.MAC) error
}

func (s *faultStore) setHook(h func(op string, res storage.StorageResource, mac objects.MAC) error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.hook = h
}

func (s *faultStore) fault(op string, res storage.StorageResource, mac objects.MAC) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.hook == nil {
		return nil
	}
	return s.hook(op, res, mac)
}

func (s *faultStore) List(ctx context.Context, res storage.StorageResource, flag storage.StorageFlag) iter.Seq2[*integration.StorageResourceEntry, error] {
	if err := s.fault("list", res, objects.MAC{}); err != nil {
		return func(yield func(*integration.StorageResourceEntry, error) bool) { yield(nil, err) }
	}
	return s.Store.List(ctx, res, flag)
}

func (s *faultStore) Put(ctx context.Context, res storage.StorageResource, flag storage.StorageFlag, mac objects.MAC, rd io.Reader) (int64, error) {
	if err := s.fault("put", res, mac); err != nil {
		return 0, err
	}
	return s.Store.Put(ctx, res, flag, mac, rd)
}

func (s *faultStore) Get(ctx context.Context, res storage.StorageResource, flag storage.StorageFlag, mac objects.MAC, rg *storage.Range) (io.ReadCloser, error) {
	if err := s.fault("get", res, mac); err != nil {
		return nil, err
	}
	return s.Store.Get(ctx, res, flag, mac, rg)
}

func (s *faultStore) Delete(ctx context.Context, res storage.StorageResource, flag storage.StorageFlag, mac objects.MAC) error {
	if err := s.fault("delete", res, mac); err != nil {
		return err
	}
	return s.Store.Delete(ctx, res, flag, mac)
}

// withFaults opens a second repository over the same fs store as repo, through
// a faultStore. repo itself stays fault-free and is used to observe the store.
func withFaults(t *testing.T, ctx *appcontext.AppContext, repo *repository.Repository) (*repository.Repository, *faultStore) {
	t.Helper()
	st, config, err := storage.Open(ctx.GetInner(), map[string]string{"location": repo.Root()})
	require.NoError(t, err)
	fs := &faultStore{Store: st}
	frepo, err := repository.New(ctx.GetInner(), nil, fs, config)
	require.NoError(t, err)
	return frepo, fs
}

func failOn(op string, res storage.StorageResource) func(string, storage.StorageResource, objects.MAC) error {
	return func(o string, r storage.StorageResource, _ objects.MAC) error {
		if o == op && r == res {
			return errInjected
		}
		return nil
	}
}

func runOn(t *testing.T, ctx *appcontext.AppContext, repo *repository.Repository) (int, error) {
	t.Helper()
	cmd := &Maintenance{}
	require.NoError(t, cmd.Parse(ctx, nil))
	return cmd.Execute(ctx, repo)
}

func lockIDs(t *testing.T, repo *repository.Repository) []objects.MAC {
	t.Helper()
	locks, err := repo.GetLocks(repo.AppContext())
	require.NoError(t, err)
	return locks
}

// If the maintenance lock cannot be written, maintenance must not run.
func TestLockPutFailureAborts(t *testing.T) {
	repo, ctx, _, _ := freshRepo(t)
	ptesting.GenerateSnapshot(t, repo, simpleFiles())
	frepo, fs := withFaults(t, ctx, repo)
	fs.setHook(failOn("put", storage.StorageResourceLock))

	before := storePackfiles(t, repo)
	status, err := runOn(t, ctx, frepo)
	require.ErrorIs(t, err, errInjected)
	require.Equal(t, 1, status)
	require.Empty(t, lockIDs(t, repo))
	require.Equal(t, before, storePackfiles(t, repo))
}

// If the existing locks cannot be listed, maintenance cannot tell whether the
// repository is in use: it must give up and remove the lock it installed.
func TestLockListFailureAbortsAndCleansUp(t *testing.T) {
	repo, ctx, _, _ := freshRepo(t)
	ptesting.GenerateSnapshot(t, repo, simpleFiles())
	frepo, fs := withFaults(t, ctx, repo)
	fs.setHook(failOn("list", storage.StorageResourceLock))

	status, err := runOn(t, ctx, frepo)
	require.ErrorIs(t, err, errInjected)
	require.Equal(t, 1, status)
	require.Empty(t, lockIDs(t, repo), "maintenance must remove its own lock")
}

// If a foreign lock cannot be read, maintenance must give up, leave the
// foreign lock alone and remove its own.
func TestLockGetFailureAbortsAndCleansUp(t *testing.T) {
	repo, ctx, _, _ := freshRepo(t)
	foreign := preInstallExclusiveLock(t, repo, "other-host", time.Now())
	frepo, fs := withFaults(t, ctx, repo)
	fs.setHook(failOn("get", storage.StorageResourceLock))

	status, err := runOn(t, ctx, frepo)
	require.ErrorIs(t, err, errInjected)
	require.Equal(t, 1, status)
	require.Equal(t, []objects.MAC{foreign}, lockIDs(t, repo))
}

// If a stale lock cannot be kicked out, maintenance must give up and remove
// its own lock.
func TestLockStaleDeleteFailureAborts(t *testing.T) {
	repo, ctx, _, _ := freshRepo(t)
	stale := preInstallExclusiveLock(t, repo, "other-host", time.Now().Add(-24*time.Hour))
	frepo, fs := withFaults(t, ctx, repo)
	fs.setHook(func(op string, res storage.StorageResource, mac objects.MAC) error {
		if op == "delete" && res == storage.StorageResourceLock && mac == stale {
			return errInjected
		}
		return nil
	})

	status, err := runOn(t, ctx, frepo)
	require.ErrorIs(t, err, errInjected)
	require.Equal(t, 1, status)
	require.Equal(t, []objects.MAC{stale}, lockIDs(t, repo))
}

// When the repository is locked by someone else and maintenance also fails to
// withdraw its own lock, it still refuses to run and reports the failure.
func TestLockConflictOwnDeleteFailure(t *testing.T) {
	repo, ctx, _, _ := freshRepo(t)
	ptesting.GenerateSnapshot(t, repo, simpleFiles())
	foreign := preInstallExclusiveLock(t, repo, "other-host", time.Now())
	frepo, fs := withFaults(t, ctx, repo)
	fs.setHook(func(op string, res storage.StorageResource, mac objects.MAC) error {
		if op == "delete" && res == storage.StorageResourceLock && mac != foreign {
			return errInjected
		}
		return nil
	})

	before := storePackfiles(t, repo)
	status, err := runOn(t, ctx, frepo)
	require.ErrorIs(t, err, errInjected)
	require.Equal(t, 1, status)
	require.Contains(t, lockIDs(t, repo), foreign)
	require.Equal(t, before, storePackfiles(t, repo))
}

// A snapshot that cannot be loaded makes the cache update fail: maintenance
// must stop before colouring anything.
func TestUpdateCacheSnapshotLoadFailure(t *testing.T) {
	repo, ctx, _, bufErr := freshRepo(t)
	t.Setenv("PLAKAR_LOCKLESS", "true")
	ptesting.GenerateSnapshot(t, repo, simpleFiles())
	frepo, fs := withFaults(t, ctx, repo)
	fs.setHook(failOn("get", storage.StorageResourcePackfile))

	before := storePackfiles(t, repo)
	status, err := runOn(t, ctx, frepo)
	require.Error(t, err)
	require.Equal(t, 1, status)
	require.Contains(t, bufErr.String(), "maintenance: Failed to update local cache")
	require.Empty(t, colouredPackfiles(t, frepo))
	require.Equal(t, before, storePackfiles(t, repo))
}

// colourReady leaves repo with a deleted snapshot whose packfiles the next
// maintenance run will colour.
func colourReady(t *testing.T) (*repository.Repository, *appcontext.AppContext) {
	t.Helper()
	repo, ctx, bufOut, bufErr := freshRepo(t)
	t.Setenv("PLAKAR_LOCKLESS", "true")
	snap1 := ptesting.GenerateSnapshot(t, repo, simpleFiles(), ptesting.WithName("snap1"))
	ptesting.GenerateSnapshot(t, repo, extraFiles("keep"), ptesting.WithName("snap2"))
	primeAndDelete(t, ctx, repo, bufOut, bufErr, snap1.Header.GetIndexID())
	return repo, ctx
}

// If the colouring cannot be committed, maintenance reports the failure.
func TestColourCommitFailure(t *testing.T) {
	repo, ctx := colourReady(t)
	frepo, fs := withFaults(t, ctx, repo)
	fs.setHook(failOn("put", storage.StorageResourceState))

	status, err := runOn(t, ctx, frepo)
	require.ErrorIs(t, err, errInjected)
	require.Equal(t, 1, status)
	require.NoError(t, repo.RebuildState())
	require.Empty(t, colouredPackfiles(t, repo))
}

// sweepReady leaves repo with coloured packfiles that a run with a 1ns grace
// period will sweep, and returns them.
func sweepReady(t *testing.T) (*repository.Repository, *appcontext.AppContext, map[objects.MAC]time.Time) {
	t.Helper()
	repo, ctx := colourReady(t)
	status, err := runOn(t, ctx, repo)
	require.NoError(t, err)
	require.Equal(t, 0, status)
	require.NoError(t, repo.RebuildState())
	coloured := colouredPackfiles(t, repo)
	require.NotEmpty(t, coloured)
	t.Setenv("PLAKAR_GRACEPERIOD", "1ns")
	return repo, ctx, coloured
}

// A packfile that cannot be deleted from the store is skipped with a
// warning; the sweep itself still succeeds.
func TestSweepDeleteFailureSkips(t *testing.T) {
	repo, ctx, coloured := sweepReady(t)
	bufOut, bufErr := &bytes.Buffer{}, &bytes.Buffer{}
	ctx.Stdout, ctx.Stderr = bufOut, bufErr
	frepo, fs := withFaults(t, ctx, repo)
	fs.setHook(failOn("delete", storage.StorageResourcePackfile))

	status, err := runOn(t, ctx, frepo)
	require.NoError(t, err)
	require.Equal(t, 0, status)
	require.Contains(t, bufErr.String(), "Sweep pass failed to delete packfile")

	store := storePackfiles(t, repo)
	for mac := range coloured {
		require.Contains(t, store, mac, "undeletable packfile must still be in the store")
	}
}

// If the sweep cannot commit its state change, no packfile may be deleted:
// the state would otherwise still reference them.
func TestSweepCommitFailureKeepsPackfiles(t *testing.T) {
	repo, ctx, coloured := sweepReady(t)
	frepo, fs := withFaults(t, ctx, repo)
	fs.setHook(failOn("put", storage.StorageResourceState))

	status, err := runOn(t, ctx, frepo)
	require.ErrorIs(t, err, errInjected)
	require.Equal(t, 1, status)

	store := storePackfiles(t, repo)
	for mac := range coloured {
		require.Contains(t, store, mac)
	}
}

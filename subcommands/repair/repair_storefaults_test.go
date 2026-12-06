package repair

import (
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

func lockIDs(t *testing.T, repo *repository.Repository) []objects.MAC {
	t.Helper()
	locks, err := repo.GetLocks(repo.AppContext())
	require.NoError(t, err)
	return locks
}

func statesOf(t *testing.T, repo *repository.Repository) []objects.MAC {
	t.Helper()
	states, err := repo.GetStates()
	require.NoError(t, err)
	return states
}

// Each failure while taking the -apply lock aborts the repair before any
// state is written, and leaves no lock of repair's own behind.
func TestRepairApplyLockFailures(t *testing.T) {
	cases := []struct {
		name     string
		foreign  time.Duration // age of a pre-installed foreign lock, 0 for none
		hook     func(foreign objects.MAC) func(string, storage.StorageResource, objects.MAC) error
		leftover func(foreign objects.MAC) []objects.MAC
	}{
		{
			name: "put",
			hook: func(objects.MAC) func(string, storage.StorageResource, objects.MAC) error {
				return failOn("put", storage.StorageResourceLock)
			},
		},
		{
			name: "list",
			hook: func(objects.MAC) func(string, storage.StorageResource, objects.MAC) error {
				return failOn("list", storage.StorageResourceLock)
			},
		},
		{
			name:    "get-foreign",
			foreign: time.Nanosecond,
			hook: func(objects.MAC) func(string, storage.StorageResource, objects.MAC) error {
				return failOn("get", storage.StorageResourceLock)
			},
			leftover: func(f objects.MAC) []objects.MAC { return []objects.MAC{f} },
		},
		{
			name:    "delete-stale",
			foreign: 24 * time.Hour,
			hook: func(f objects.MAC) func(string, storage.StorageResource, objects.MAC) error {
				return func(op string, res storage.StorageResource, mac objects.MAC) error {
					if op == "delete" && res == storage.StorageResourceLock && mac == f {
						return errInjected
					}
					return nil
				}
			},
			leftover: func(f objects.MAC) []objects.MAC { return []objects.MAC{f} },
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo, ctx, _, _ := repairRepo(t)
			missing := statesOf(t, repo)
			orphanPackfiles(t, repo)

			var foreign objects.MAC
			if tc.foreign != 0 {
				foreign = installExclusiveLock(t, repo, "other-host", time.Now().Add(-tc.foreign))
			}
			frepo, fs := withFaults(t, ctx, repo)
			fs.setHook(tc.hook(foreign))

			status, err := runRepair(t, ctx, frepo, "-apply")
			require.ErrorIs(t, err, errInjected)
			require.Equal(t, 1, status)
			require.Empty(t, statesOf(t, repo), "no state may be written without the lock")
			require.NotEmpty(t, missing)

			var want []objects.MAC
			if tc.leftover != nil {
				want = tc.leftover(foreign)
			}
			require.ElementsMatch(t, want, lockIDs(t, repo))
		})
	}
}

// When the repository is locked by someone else and repair fails to withdraw
// its own lock, it still refuses to run and reports the failure.
func TestRepairApplyConflictOwnDeleteFailure(t *testing.T) {
	repo, ctx, _, _ := repairRepo(t)
	orphanPackfiles(t, repo)
	foreign := installExclusiveLock(t, repo, "other-host", time.Now())
	frepo, fs := withFaults(t, ctx, repo)
	fs.setHook(func(op string, res storage.StorageResource, mac objects.MAC) error {
		if op == "delete" && res == storage.StorageResourceLock && mac != foreign {
			return errInjected
		}
		return nil
	})

	status, err := runRepair(t, ctx, frepo, "-apply")
	require.ErrorIs(t, err, errInjected)
	require.Equal(t, 1, status)
	require.Contains(t, lockIDs(t, repo), foreign)
	require.Empty(t, statesOf(t, repo))
}

// A packfile that cannot be read makes -apply fail without writing a
// partial state.
func TestRepairApplyPackfileUnreadable(t *testing.T) {
	repo, ctx, _, _ := repairRepo(t)
	orphanPackfiles(t, repo)
	frepo, fs := withFaults(t, ctx, repo)
	fs.setHook(failOn("get", storage.StorageResourcePackfile))

	status, err := runRepair(t, ctx, frepo, "-apply")
	require.ErrorIs(t, err, errInjected)
	require.Equal(t, 1, status)
	require.Empty(t, statesOf(t, repo))
	require.Empty(t, lockIDs(t, repo))
}

// If the rebuilt state cannot be stored, -apply reports the failure.
func TestRepairApplyPutStateFailure(t *testing.T) {
	repo, ctx, _, _ := repairRepo(t)
	orphanPackfiles(t, repo)
	frepo, fs := withFaults(t, ctx, repo)
	fs.setHook(failOn("put", storage.StorageResourceState))

	status, err := runRepair(t, ctx, frepo, "-apply")
	require.ErrorIs(t, err, errInjected)
	require.Equal(t, 1, status)
	require.Empty(t, statesOf(t, repo))
}

// If the remote states cannot be listed, repair cannot tell which are
// missing and must fail rather than report "no repairs needed".
func TestRepairStateListFailure(t *testing.T) {
	repo, ctx, bufOut, _ := repairRepo(t)
	frepo, fs := withFaults(t, ctx, repo)
	fs.setHook(failOn("list", storage.StorageResourceState))

	status, err := runRepair(t, ctx, frepo)
	require.ErrorIs(t, err, errInjected)
	require.Equal(t, 1, status)
	require.NotContains(t, bufOut.String(), "no repairs needed")
}

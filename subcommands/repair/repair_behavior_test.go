package repair

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/PlakarKorp/kloset/objects"
	"github.com/PlakarKorp/kloset/repository"
	"github.com/PlakarKorp/plakar/appcontext"
	ptesting "github.com/PlakarKorp/plakar/testing"
	"github.com/stretchr/testify/require"
)

func repairRepo(t *testing.T) (*repository.Repository, *appcontext.AppContext, *bytes.Buffer, *bytes.Buffer) {
	t.Helper()
	bufOut := bytes.NewBuffer(nil)
	bufErr := bytes.NewBuffer(nil)
	repo, ctx := ptesting.GenerateRepository(t, bufOut, bufErr, nil)
	snap := ptesting.GenerateSnapshot(t, repo, []ptesting.MockFile{
		ptesting.NewMockDir("d"),
		ptesting.NewMockFile("d/f.txt", 0644, "payload payload payload"),
	})
	snap.Close()
	bufOut.Reset()
	bufErr.Reset()
	return repo, ctx, bufOut, bufErr
}

func runRepair(t *testing.T, ctx *appcontext.AppContext, repo *repository.Repository, args ...string) (int, error) {
	t.Helper()
	cmd := &Repair{}
	require.NoError(t, cmd.Parse(ctx, args))
	return cmd.Execute(ctx, repo)
}

func TestRepairParseUnknownFlag(t *testing.T) {
	_, ctx, _, _ := repairRepo(t)
	cmd := &Repair{}
	require.Error(t, cmd.Parse(ctx, []string{"--no-such-flag"}))
}

func TestRepairDryRunHealthyReportsNothingToDo(t *testing.T) {
	repo, ctx, bufOut, _ := repairRepo(t)

	status, err := runRepair(t, ctx, repo)
	require.NoError(t, err)
	require.Equal(t, 0, status)

	out := bufOut.String()
	require.Contains(t, out, "no repairs needed")
	require.NotContains(t, out, "found missing state")
	require.NotContains(t, out, "plakar repair -apply")
}

func TestRepairDryRunReportsMissingStateWithoutMutating(t *testing.T) {
	repo, ctx, bufOut, _ := repairRepo(t)

	before, err := repo.GetStates()
	require.NoError(t, err)
	require.Len(t, before, 1)
	missing := before[0]

	orphanPackfiles(t, repo)
	bufOut.Reset()

	status, err := runRepair(t, ctx, repo)
	require.NoError(t, err)
	require.Equal(t, 0, status)

	out := bufOut.String()
	require.Contains(t, out, fmt.Sprintf("found missing state %x", missing))
	require.Contains(t, out, "to apply these repairs, run `plakar repair -apply`")
	require.NotContains(t, out, "repairing missing state")
	require.NotContains(t, out, "no repairs needed")

	// A dry run must not write anything.
	after, err := repo.GetStates()
	require.NoError(t, err)
	require.Empty(t, after)
}

func TestRepairApplyRestoresMissingStateAndIsIdempotent(t *testing.T) {
	repo, ctx, bufOut, _ := repairRepo(t)

	before, err := repo.GetStates()
	require.NoError(t, err)
	require.Len(t, before, 1)
	missing := before[0]

	orphanPackfiles(t, repo)
	bufOut.Reset()

	status, err := runRepair(t, ctx, repo, "-apply")
	require.NoError(t, err)
	require.Equal(t, 0, status)
	out := bufOut.String()
	require.Contains(t, out, fmt.Sprintf("repairing missing state %x", missing))
	// The dry-run hints are not printed when applying.
	require.NotContains(t, out, "plakar repair -apply")

	// The state is restored under its original ID.
	after, err := repo.GetStates()
	require.NoError(t, err)
	require.Equal(t, []objects.MAC{missing}, after)

	// -apply must not leave its exclusive lock behind.
	locks, err := repo.GetLocks(repo.AppContext())
	require.NoError(t, err)
	require.Empty(t, locks)

	// A second dry run finds nothing left to repair.
	bufOut.Reset()
	status, err = runRepair(t, ctx, repo)
	require.NoError(t, err)
	require.Equal(t, 0, status)
	require.Contains(t, bufOut.String(), "no repairs needed")
}

func TestRepairApplyCorruptLockAborts(t *testing.T) {
	// An unreadable lock from someone else cannot be proven stale: -apply
	// must refuse to proceed and must remove the lock it installed itself.
	repo, ctx, _, _ := repairRepo(t)

	garbage := objects.RandomMAC()
	_, err := repo.PutLock(repo.AppContext(), garbage, strings.NewReader("this is not a lock"))
	require.NoError(t, err)

	status, err := runRepair(t, ctx, repo, "-apply")
	require.Error(t, err)
	require.Equal(t, 1, status)

	locks, err := repo.GetLocks(repo.AppContext())
	require.NoError(t, err)
	require.Equal(t, []objects.MAC{garbage}, locks, "only the foreign lock may remain")
}

func TestRepairDryRunIgnoresLocks(t *testing.T) {
	// Without -apply, repair is read-only and does not take the lock, so a
	// held exclusive lock does not prevent the report.
	repo, ctx, bufOut, _ := repairRepo(t)

	lock := repository.NewExclusiveLock("another-host")
	buf := &bytes.Buffer{}
	require.NoError(t, lock.SerializeToStream(buf))
	_, err := repo.PutLock(repo.AppContext(), objects.RandomMAC(), buf)
	require.NoError(t, err)

	status, err := runRepair(t, ctx, repo)
	require.NoError(t, err)
	require.Equal(t, 0, status)
	require.Contains(t, bufOut.String(), "no repairs needed")
}

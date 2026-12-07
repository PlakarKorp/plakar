package maintenance

import (
	"bytes"
	"testing"

	"github.com/PlakarKorp/kloset/objects"
	ptesting "github.com/PlakarKorp/plakar/testing"
	"github.com/stretchr/testify/require"
)

func TestParseRejectsUnknownFlag(t *testing.T) {
	resetEnv(t)
	_, ctx := ptesting.GenerateRepository(t, bytes.NewBuffer(nil), bytes.NewBuffer(nil), nil)
	cmd := &Maintenance{}
	require.Error(t, cmd.Parse(ctx, []string{"-no-such-flag"}))
}

// A lock in the store that cannot be decoded must make maintenance give up
// (it cannot tell whether someone else holds the repository), and it must
// clean up the lock it installed itself.
func TestExecuteUnreadableLockAborts(t *testing.T) {
	repo, ctx, bufOut, bufErr := freshRepo(t)
	ptesting.GenerateSnapshot(t, repo, simpleFiles())
	storeBefore := storePackfiles(t, repo)

	garbage := objects.RandomMAC()
	_, err := repo.PutLock(repo.AppContext(), garbage, bytes.NewBufferString("this is not a lock"))
	require.NoError(t, err)

	status, err, _, _ := runMaintenance(t, ctx, repo, bufOut, bufErr)
	require.Error(t, err)
	require.Equal(t, 1, status)

	locks, err := repo.GetLocks(repo.AppContext())
	require.NoError(t, err)
	require.Equal(t, []objects.MAC{garbage}, locks,
		"only the foreign lock remains; maintenance removed its own")
	require.Equal(t, storeBefore, storePackfiles(t, repo),
		"maintenance must not touch the store without the lock")
}

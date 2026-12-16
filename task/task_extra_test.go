package task

import (
	"errors"
	"testing"
	"time"

	"github.com/PlakarKorp/kloset/repository"
	"github.com/PlakarKorp/plakar/appcontext"
	"github.com/PlakarKorp/plakar/config"
	"github.com/PlakarKorp/plakar/exitcodes"
	"github.com/PlakarKorp/plakar/subcommands"
	"github.com/PlakarKorp/plakar/subcommands/sync"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/require"
)

// fakeCmd is a subcommand that is not one of the recognised task kinds and
// returns a canned (status, error) pair from Execute.
type fakeCmd struct {
	subcommands.SubcommandBase
	status int
	err    error
	ran    bool
}

func (f *fakeCmd) CobraCommand() *cobra.Command                 { return &cobra.Command{Use: "fake"} }
func (f *fakeCmd) Parse(*appcontext.AppContext, []string) error { return nil }
func (f *fakeCmd) Execute(*appcontext.AppContext, *repository.Repository) (int, error) {
	f.ran = true
	return f.status, f.err
}

// runWithTimeout runs RunCommand and fails the test instead of hanging forever
// if it never returns.
func runWithTimeout(t *testing.T, ctx *appcontext.AppContext, cmd subcommands.Subcommand, repo *repository.Repository) (int, error) {
	t.Helper()
	type result struct {
		status int
		err    error
	}
	ch := make(chan result, 1)
	go func() {
		s, e := RunCommand(ctx, cmd, repo, "task-fake")
		ch <- result{s, e}
	}()
	select {
	case r := <-ch:
		return r.status, r.err
	case <-time.After(10 * time.Second):
		t.Fatal("RunCommand did not return")
		return 0, nil
	}
}

func TestRunCommandErrorWithZeroStatusIsFailure(t *testing.T) {
	// A command that reports an error but forgets to set a non-zero status
	// must still be treated as a failure.
	ctx, repo := newRepoWithSnapshot(t)
	boom := errors.New("boom")
	cmd := &fakeCmd{status: 0, err: boom}

	status, err := runWithTimeout(t, ctx, cmd, repo)
	require.True(t, cmd.ran)
	require.ErrorIs(t, err, boom)
	require.Equal(t, exitcodes.Failure, status)
}

func TestRunCommandPassesThroughSuccess(t *testing.T) {
	ctx, repo := newRepoWithSnapshot(t)
	cmd := &fakeCmd{status: 0}

	status, err := runWithTimeout(t, ctx, cmd, repo)
	require.True(t, cmd.ran)
	require.NoError(t, err)
	require.Equal(t, 0, status)
}

func TestRunCommandWithoutRepository(t *testing.T) {
	// repo is optional: commands that do not need one still run and report.
	ctx, _ := newRepoWithSnapshot(t)
	cmd := &fakeCmd{status: 0}

	status, err := runWithTimeout(t, ctx, cmd, nil)
	require.True(t, cmd.ran)
	require.NoError(t, err)
	require.Equal(t, 0, status)
}

func TestRunCommandNonZeroStatusWithoutError(t *testing.T) {
	ctx, repo := newRepoWithSnapshot(t)
	cmd := &fakeCmd{status: 2}

	status, err := runWithTimeout(t, ctx, cmd, repo)
	require.True(t, cmd.ran)
	require.NoError(t, err)
	require.Equal(t, 2, status, "the command's own exit status must be returned")
}

func TestRunCommandSyncUnknownPeerFails(t *testing.T) {
	ctx, repo := newRepoWithSnapshot(t)
	if ctx.Config == nil {
		ctx.Config = config.NewConfig()
	}

	cmd := &sync.Sync{PeerRepositoryLocation: "@no-such-peer", Direction: "to"}
	status, err := runWithTimeout(t, ctx, cmd, repo)
	require.Error(t, err)
	require.NotEqual(t, 0, status)
}

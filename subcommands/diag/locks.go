package diag

import (
	"fmt"
	"time"

	"github.com/PlakarKorp/kloset/repository"
	"github.com/PlakarKorp/plakar/appcontext"
	"github.com/PlakarKorp/plakar/subcommands"
	"github.com/spf13/cobra"
)

type DiagLocks struct {
	subcommands.SubcommandBase
}

func (cmd *DiagLocks) CobraCommand() *cobra.Command {
	return &cobra.Command{
		Use: "diag locks",
	}
}

func (cmd *DiagLocks) Parse(ctx *appcontext.AppContext, args []string) error {
	if _, err := subcommands.ParseCobra(cmd, args); err != nil {
		return err
	}

	cmd.RepositorySecret = ctx.GetSecret()

	return nil
}

func (cmd *DiagLocks) Execute(ctx *appcontext.AppContext, repo *repository.Repository) (int, error) {
	locksID, err := repo.GetLocks(repo.AppContext())
	if err != nil {
		return 1, err
	}

	unreadable := 0
	for _, lockID := range locksID {
		rd, err := repo.GetLock(repo.AppContext(), lockID)
		if err != nil {
			fmt.Fprintf(ctx.Stderr, "lock %x: %s\n", lockID, err)
			unreadable++
			continue
		}

		lock, err := repository.NewLockFromStream(rd)
		rd.Close()
		if err != nil {
			fmt.Fprintf(ctx.Stderr, "lock %x: %s\n", lockID, err)
			unreadable++
			continue
		}

		var lockType string
		if lock.Exclusive {
			lockType = "exclusive"
		} else {
			lockType = "shared"
		}

		fmt.Fprintf(ctx.Stdout, "[%x] Got %s access on %s owner %s\n", lockID, lockType, lock.Timestamp.UTC().Format(time.RFC3339), lock.Hostname)
	}

	if unreadable > 0 {
		return 1, fmt.Errorf("%d lock(s) could not be read", unreadable)
	}

	return 0, nil
}

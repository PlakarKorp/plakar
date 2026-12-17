/*
 * Copyright (c) 2025 Gilles Chehade <gilles@poolp.org>
 *
 * Permission to use, copy, modify, and distribute this software for any
 * purpose with or without fee is hereby granted, provided that the above
 * copyright notice and this permission notice appear in all copies.
 *
 * THE SOFTWARE IS PROVIDED "AS IS" AND THE AUTHOR DISCLAIMS ALL WARRANTIES
 * WITH REGARD TO THIS SOFTWARE INCLUDING ALL IMPLIED WARRANTIES OF
 * MERCHANTABILITY AND FITNESS. IN NO EVENT SHALL THE AUTHOR BE LIABLE FOR
 * ANY SPECIAL, DIRECT, INDIRECT, OR CONSEQUENTIAL DAMAGES OR ANY DAMAGES
 * WHATSOEVER RESULTING FROM LOSS OF USE, DATA OR PROFITS, WHETHER IN AN
 * ACTION OF CONTRACT, NEGLIGENCE OR OTHER TORTIOUS ACTION, ARISING OUT OF
 * OR IN CONNECTION WITH THE USE OR PERFORMANCE OF THIS SOFTWARE.
 */

package repair

import (
	"io"
	"os"
	"strconv"
	"time"

	"github.com/PlakarKorp/kloset/objects"
	"github.com/PlakarKorp/kloset/repository"
	"github.com/PlakarKorp/kloset/repository/state"
	"github.com/PlakarKorp/plakar/appcontext"
	"github.com/PlakarKorp/plakar/subcommands"
	"github.com/spf13/cobra"
)

type Repair struct {
	subcommands.SubcommandBase

	Apply bool

	repository *repository.Repository
	repairID   objects.MAC
}

func init() {
	subcommands.Register(func() subcommands.Subcommand { return &Repair{} }, 0, "repair")
}

func (cmd *Repair) CobraCommand() *cobra.Command {
	c := &cobra.Command{
		Use: "repair",
	}
	c.Flags().BoolVar(&cmd.Apply, "apply", false, "do the actual repair")
	return c
}

func (cmd *Repair) Parse(ctx *appcontext.AppContext, args []string) error {
	if _, err := subcommands.ParseCobra(cmd, args); err != nil {
		return err
	}

	cmd.RepositorySecret = ctx.GetSecret()

	return nil
}

func (cmd *Repair) Execute(ctx *appcontext.AppContext, repo *repository.Repository) (int, error) {
	cmd.repository = repo
	cmd.repairID = objects.RandomMAC()
	repo.NoStateToLocalDisk = true
	lockless, _ := strconv.ParseBool(os.Getenv("PLAKAR_LOCKLESS"))

	if cmd.Apply && !lockless {
		lock, err := repo.LockExclusive(cmd.repairID)
		if err != nil {
			return 1, err
		}

		defer func() {
			if err := lock.Unlock(); err != nil {
				ctx.GetLogger().Warn("failed to release lock %x (%s), you might need to remove it manually", cmd.repairID, err)
			}
		}()
	}

	oldCache, err := repo.AppContext().GetCache().Repository(repo.Configuration().RepositoryID)
	if err != nil {
		return 1, err
	}

	legacyState, err := state.NewLegacyState(oldCache)
	if err != nil {
		return 1, err
	}

	if err := repo.RebuildLegacyState(legacyState); err != nil {
		return 1, err
	}

	remoteStates, err := repo.GetStates()
	if err != nil {
		return 1, err
	}

	remoteStatesMap := make(map[objects.MAC]struct{}, 0)
	for _, stateID := range remoteStates {
		remoteStatesMap[stateID] = struct{}{}
	}

	packfilesPerState := make(map[objects.MAC][]objects.MAC, 0)
	for pe, err := range legacyState.ListPackfileEntries() {
		if err != nil {
			return 1, err
		}
		if _, ok := remoteStatesMap[pe.StateID]; ok {
			continue
		}
		packfilesPerState[pe.StateID] = append(packfilesPerState[pe.StateID], pe.Packfile)
	}

	for stateID, packfiles := range packfilesPerState {
		if !cmd.Apply {
			ctx.GetLogger().Info("found missing state %x\n", stateID)
			continue
		} else {
			ctx.GetLogger().Info("repairing missing state %x\n", stateID)
		}

		scanCache, err := repo.AppContext().GetCache().Scan(stateID)
		if err != nil {
			return 1, err
		}

		deltaState, err := state.NewLegacyState(scanCache)
		if err != nil {
			return 1, err
		}

		for _, pf := range packfiles {
			p, err := repo.GetPackfile(pf)
			if err != nil {
				return 1, err
			}

			if deltaState.Metadata.Timestamp.UnixNano() > p.Footer.Timestamp {
				deltaState.Metadata.Timestamp = time.Unix(0, p.Footer.Timestamp)
			}

			for _, entry := range p.Index {
				delta := &state.DeltaEntry{
					Type:    entry.Type,
					Version: entry.Version,
					Blob:    entry.MAC,
					Location: state.Location{
						Packfile: pf,
						Offset:   entry.Offset,
						Length:   entry.Length,
					},
				}
				if err := deltaState.PutDelta(delta); err != nil {
					return 1, err
				}
			}

			if err := deltaState.PutPackfile(stateID, pf); err != nil {
				return 1, err
			}
		}

		pr, pw := io.Pipe()
		go func() {
			defer pw.Close()

			if err := deltaState.SerializeToStream(pw); err != nil {
				pw.CloseWithError(err)
			}
		}()
		err = repo.PutState(stateID, pr)
		if err != nil {
			return 1, err
		}

		scanCache.Close()
	}

	if !cmd.Apply {
		if len(packfilesPerState) == 0 {
			ctx.GetLogger().Info("no repairs needed\n")
		} else {
			ctx.GetLogger().Info("to apply these repairs, run `plakar repair -apply`\n")
		}
	}

	return 0, nil
}

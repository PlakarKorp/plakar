/*
 * Copyright (c) 2021 Gilles Chehade <gilles@poolp.org>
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

package rm

import (
	"encoding/hex"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/PlakarKorp/kloset/locate"
	"github.com/PlakarKorp/kloset/objects"
	"github.com/PlakarKorp/kloset/repository"
	"github.com/PlakarKorp/kloset/snapshot"
	"github.com/PlakarKorp/plakar/appcontext"
	"github.com/PlakarKorp/plakar/reporting"
	"github.com/PlakarKorp/plakar/subcommands"
	"github.com/PlakarKorp/plakar/utils"
	"github.com/dustin/go-humanize"
	"github.com/spf13/cobra"
)

type Rm struct {
	subcommands.SubcommandBase

	LocateOptions *locate.LocateOptions

	Apply bool
}

func init() {
	subcommands.Register(func() subcommands.Subcommand { return &Rm{} }, 0, "rm")
}

func (cmd *Rm) CobraCommand() *cobra.Command {
	cmd.LocateOptions = locate.NewDefaultLocateOptions()

	c := &cobra.Command{
		Use: "rm [OPTIONS] SNAPSHOT...",
	}
	c.Flags().BoolVar(&cmd.Apply, "apply", false, "do the actual removal")
	subcommands.InstallGoFlags(c.Flags(), cmd.LocateOptions.InstallDeletionFlags)
	return c
}

func (cmd *Rm) Parse(ctx *appcontext.AppContext, args []string) error {
	rest, err := subcommands.ParseCobra(cmd, args)
	if err != nil {
		return err
	}

	if len(rest) == 0 && cmd.LocateOptions.Empty() {
		return fmt.Errorf("no filter specified, not going to remove everything")
	}

	if slices.Contains(rest, "") {
		return fmt.Errorf("empty snapshot ID")
	}

	cmd.LocateOptions.Filters.IDs = rest

	cmd.RepositorySecret = ctx.GetSecret()

	return nil
}

func (cmd *Rm) Execute(ctx *appcontext.AppContext, repo *repository.Repository) (int, error) {
	status, _, err := cmd.ExecuteReport(ctx, repo)
	return status, err
}

func (cmd *Rm) DescribeRun() (reporting.Run, bool) {
	return reporting.Run{Type: "rm", Target: strings.Join(cmd.LocateOptions.Filters.IDs, " ")}, cmd.Apply
}

func (cmd *Rm) ExecuteReport(ctx *appcontext.AppContext, repo *repository.Repository) (int, *reporting.Report, error) {
	opts := *cmd.LocateOptions
	if len(opts.Filters.IDs) > 0 {
		ids := make([]string, 0, len(opts.Filters.IDs))
		for _, prefix := range opts.Filters.IDs {
			id, err := locate.LocateSnapshotByPrefix(repo, prefix)
			if err != nil {
				return 1, nil, fmt.Errorf("rm: %w", err)
			}
			ids = append(ids, hex.EncodeToString(id[:]))
		}
		opts.Filters.IDs = ids
	}

	matches, err := locate.LocateSnapshotIDs(repo, &opts)
	if err != nil {
		return 1, nil, err
	}

	if len(matches) == 0 {
		ctx.GetLogger().Info("rm: no snapshots matched the selection")
		return 0, nil, nil
	}

	// plan
	if !cmd.Apply {
		type planEntry struct {
			prefix string
			id     objects.MAC
			key    string
			ts     time.Time
		}

		entries := make([]planEntry, 0, len(matches))
		for _, id := range matches {
			key := fmt.Sprintf("%x", id[:])
			snap, err := snapshot.Load(repo, id)
			if err != nil {
				ctx.GetLogger().Warn("rm: skipping %x for timestamp lookup: %v", id[:4], err)
				continue
			}

			tags := ""
			tagList := strings.Join(snap.Header.Tags, ",")
			if tagList != "" {
				tags = " tags=" + utils.SanitizeText(tagList)
			}
			prefix := fmt.Sprintf("%s %10s%10s%10s %s%s",
				snap.Header.Timestamp.UTC().Format(time.RFC3339),
				hex.EncodeToString(snap.Header.GetIndexShortID()),
				humanize.IBytes(snap.Header.GetSource(0).Summary.Directory.Size+snap.Header.GetSource(0).Summary.Below.Size),
				snap.Header.Duration.Round(time.Second),
				utils.SanitizeText(snap.Header.GetSource(0).Importer.Directory),
				tags)
			snap.Close()
			entries = append(entries, planEntry{prefix: prefix, id: id, key: key, ts: snap.Header.Timestamp})
		}

		// Sort newest-first; unknown timestamps (IsZero) go last
		sort.SliceStable(entries, func(i, j int) bool {
			ti, tj := entries[i].ts, entries[j].ts
			if ti.IsZero() && tj.IsZero() {
				return entries[i].key < entries[j].key // stable tiebreak
			}
			if ti.IsZero() {
				return false
			}
			if tj.IsZero() {
				return true
			}
			return ti.After(tj)
		})
		fmt.Fprintf(ctx.Stdout, "rm: would remove these %d snapshot(s), run with -apply to proceed\n", len(matches))
		l := 0
		for _, e := range entries {
			l = max(l, len(e.prefix))
		}
		for _, e := range entries {
			fmt.Fprintf(ctx.Stdout, "%s\n", e.prefix)
		}
		return 0, nil, nil
	}

	repo.NoStateToLocalDisk = true

	var rp reporting.RmReport

	report := &reporting.Report{
		Type: "rm",
		Rm:   &rp,
	}

	if err := repo.DeleteSnapshots(matches); err != nil {
		rp.Errors = 1
		return 1, report, fmt.Errorf("failed to remove %d snapshots: %w", len(matches), err)
	}
	for _, snapshotID := range matches {
		ctx.GetLogger().Info("rm: removal of %x completed successfully", snapshotID[:4])
		rp.SnapshotIDs = append(rp.SnapshotIDs, snapshotID[:])
	}

	return 0, report, nil
}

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

package sync

import (
	"fmt"
	"os"
	"strconv"
	"time"

	"github.com/PlakarKorp/kloset/connectors/storage"
	"github.com/PlakarKorp/kloset/encryption"
	"github.com/PlakarKorp/kloset/locate"
	"github.com/PlakarKorp/kloset/objects"
	"github.com/PlakarKorp/kloset/repository"
	"github.com/PlakarKorp/kloset/snapshot"
	"github.com/PlakarKorp/kloset/snapshot/vfs"
	"github.com/PlakarKorp/plakar/appcontext"
	"github.com/PlakarKorp/plakar/cached"
	"github.com/PlakarKorp/plakar/reporting/v2"
	"github.com/PlakarKorp/plakar/subcommands"
	"github.com/PlakarKorp/plakar/utils"
	"github.com/spf13/cobra"
)

type Sync struct {
	subcommands.SubcommandBase

	PeerRepositoryLocation string
	PeerRepositorySecret   []byte

	Direction           string
	PackfileTempStorage string
	Cache               string

	SrcLocateOptions *locate.LocateOptions
}

func init() {
	subcommands.Register(func() subcommands.Subcommand { return &Sync{} }, 0, "sync")
}

func (cmd *Sync) CobraCommand() *cobra.Command {
	cmd.SrcLocateOptions = locate.NewDefaultLocateOptions()

	c := &cobra.Command{
		Use: "sync",
	}
	c.Flags().StringVar(&cmd.PackfileTempStorage, "packfiles", "", "memory or a path to a directory to store temporary packfiles")
	c.Flags().StringVar(&cmd.Cache, "cache", "vfs", "path to store vfs cache, 'no' for uncached and 'vfs' for the default in memory cache")
	subcommands.InstallGoFlags(c.Flags(), cmd.SrcLocateOptions.InstallLocateFlags)
	return c
}

func (cmd *Sync) Parse(ctx *appcontext.AppContext, args []string) error {
	rest, err := subcommands.ParseCobra(cmd, args)
	if err != nil {
		return err
	}

	if len(rest) > 3 {
		return fmt.Errorf("too many arguments")
	}

	direction := ""
	peerRepositoryPath := ""

	args = rest
	switch len(args) {
	case 2:
		direction = args[0]
		peerRepositoryPath = args[1]
	case 3:
		if !cmd.SrcLocateOptions.Empty() {
			ctx.GetLogger().Warn("snapshot specified, filters will be ignored")
		}
		cmd.SrcLocateOptions.Filters.IDs = []string{args[0]}
		direction = args[1]
		peerRepositoryPath = args[2]

	default:
		return fmt.Errorf("usage: sync [SNAPSHOT] to|from|with REPOSITORY")
	}

	if direction != "to" && direction != "from" && direction != "with" {
		return fmt.Errorf("invalid direction, must be to, from or with")
	}

	storeConfig, err := ctx.Config.GetRepository(peerRepositoryPath)
	if err != nil {
		return fmt.Errorf("peer store: %w", err)
	}

	pass, hasPass := storeConfig["passphrase"]
	delete(storeConfig, "passphrase")
	passCmd, hasPassCmd := storeConfig["passphrase_cmd"]
	delete(storeConfig, "passphrase_cmd")

	peerStore, peerStoreSerializedConfig, err := storage.Open(ctx.GetInner(), storeConfig)
	if err != nil {
		return err
	}
	defer peerStore.Close(ctx)

	peerStoreConfig, err := storage.NewConfigurationFromWrappedBytes(peerStoreSerializedConfig)
	if err != nil {
		return err
	}

	if err := utils.CheckPlaintext(storeConfig["location"], peerStoreConfig.Encryption != nil); err != nil {
		return err
	}

	var peerSecret []byte
	if peerStoreConfig.Encryption != nil {
		if hasPass {
			key, err := encryption.DeriveKey(peerStoreConfig.Encryption.KDFParams, []byte(pass))
			if err != nil {
				return err
			}
			if !encryption.VerifyCanary(peerStoreConfig.Encryption, key) {
				return fmt.Errorf("invalid passphrase")
			}
			peerSecret = key
		} else if hasPassCmd {
			passphrase, err := utils.GetPassphraseFromCommand(passCmd)
			if err != nil {
				return fmt.Errorf("failed to read passphrase from command: %w", err)
			}
			key, err := encryption.DeriveKey(peerStoreConfig.Encryption.KDFParams, []byte(passphrase))
			if err != nil {
				return err
			}
			if !encryption.VerifyCanary(peerStoreConfig.Encryption, key) {
				return fmt.Errorf("invalid passphrase")
			}
			peerSecret = key
		} else {
			for {
				passphrase, err := utils.GetPassphrase("destination store")
				if err != nil {
					return fmt.Errorf("failed to read passphrase for destination store: %w", err)
				}

				key, err := encryption.DeriveKey(peerStoreConfig.Encryption.KDFParams, passphrase)
				if err != nil {
					return err
				}
				if !encryption.VerifyCanary(peerStoreConfig.Encryption, key) {
					return fmt.Errorf("invalid passphrase")
				}
				peerSecret = key
				break
			}
		}
	}

	peerCtx := appcontext.NewAppContextFrom(ctx)
	peerCtx.SetSecret(peerSecret)
	_, err = repository.NewNoRebuild(peerCtx.GetInner(), peerCtx.GetSecret(), peerStore, peerStoreSerializedConfig, true)
	if err != nil {
		return err
	}

	cmd.RepositorySecret = ctx.GetSecret()
	cmd.PeerRepositoryLocation = peerRepositoryPath
	cmd.PeerRepositorySecret = peerSecret
	cmd.Direction = direction

	return nil
}

func (cmd *Sync) Execute(ctx *appcontext.AppContext, repo *repository.Repository) (int, error) {
	status, _, err := cmd.ExecuteReport(ctx, repo)
	return status, err
}

func (cmd *Sync) ExecuteReport(ctx *appcontext.AppContext, repo *repository.Repository) (int, *reporting.Report, error) {
	storeConfig, err := ctx.Config.GetRepository(cmd.PeerRepositoryLocation)
	if err != nil {
		return 1, nil, fmt.Errorf("peer store: %w", err)
	}

	delete(storeConfig, "passphrase")
	delete(storeConfig, "passphrase_cmd")

	peerStore, peerStoreSerializedConfig, err := storage.Open(ctx.GetInner(), storeConfig)
	if err != nil {
		return 1, nil, fmt.Errorf("could not open peer store %s: %w", cmd.PeerRepositoryLocation, err)
	}
	defer peerStore.Close(ctx)

	peerCtx := appcontext.NewAppContextFrom(ctx)
	peerCtx.SetSecret(cmd.PeerRepositorySecret)
	peerCtx.StoreConfig = storeConfig

	// The peer context has its own events bus, forward its events to the bus
	// the renderer listens on. Listen before starting the goroutine so no
	// early event is lost, and keep ctx's bus now because ctx is replaced
	// below for the "from" direction. Closing the peer context stops the
	// goroutine.
	defer peerCtx.Close()
	peerEvents := peerCtx.Events().Listen()
	primaryEvents := ctx.Events()
	go func() {
		for e := range peerEvents {
			primaryEvents.Publish(e)
		}
	}()

	peerRepository, err := repository.NewNoRebuild(peerCtx.GetInner(), peerCtx.GetSecret(), peerStore, peerStoreSerializedConfig, true)
	if err != nil {
		return 1, nil, fmt.Errorf("could not open peer repository %s: %w", cmd.PeerRepositoryLocation, err)
	}

	if _, err = cached.RebuildStateFromStore(peerCtx, peerRepository.Configuration().RepositoryID, storeConfig, false); err != nil {
		return 1, nil, fmt.Errorf("failed to rebuild peer repository's state %s: %w", cmd.PeerRepositoryLocation, err)
	}

	if repo.Configuration().RepositoryID == peerRepository.Configuration().RepositoryID {
		if repo.Origin() == peerRepository.Origin() && repo.Root() == peerRepository.Root() {
			return 1, nil, fmt.Errorf("cannot synchronize snapshots to the same store")
		}

		ctx.GetLogger().Error("ATTENTION")
		ctx.GetLogger().Error("")
		ctx.GetLogger().Error("both stores have the same identifier but different origins or roots.")
		ctx.GetLogger().Error("")
		ctx.GetLogger().Error("this means one store was created using `plakar clone` instead of `plakar create`,")
		ctx.GetLogger().Error("but `plakar clone` is now deprecated as it was unsafe to use.")
		ctx.GetLogger().Error("")
		ctx.GetLogger().Error("DON'T WORRY, here's a plan!")
		ctx.GetLogger().Error("")
		ctx.GetLogger().Error("STEP 1: run `plakar check` on both ends")
		ctx.GetLogger().Error("STEP 2: if no error, recreate your target store using `plakar create` and sync again")
		ctx.GetLogger().Error("STEP 3: if errors were found, contact support@plakar.io and we will take care of you")
		ctx.GetLogger().Error("")
		return 1, nil, fmt.Errorf("cannot synchronize snapshots from cloned stores")
	}

	if cmd.PackfileTempStorage != "memory" {
		tmpDir, err := os.MkdirTemp(cmd.PackfileTempStorage, "plakar-sync-"+repo.Configuration().RepositoryID.String()+"-*")
		if err != nil {
			return 1, nil, err
		}
		cmd.PackfileTempStorage = tmpDir
		defer os.RemoveAll(cmd.PackfileTempStorage)
	} else {
		cmd.PackfileTempStorage = ""
	}

	var srcRepository *repository.Repository
	var dstRepository *repository.Repository

	srcStoreConfig := ctx.StoreConfig
	switch cmd.Direction {
	case "to":
		srcRepository = repo
		dstRepository = peerRepository
	case "from":
		srcRepository = peerRepository
		dstRepository = repo
		srcStoreConfig = storeConfig
		tmp := ctx
		ctx = peerCtx
		peerCtx = tmp
	case "with":
		srcRepository = repo
		dstRepository = peerRepository
	default:
		return 1, nil, fmt.Errorf("could not synchronize %s: invalid direction, must be to, from or with", cmd.PeerRepositoryLocation)
	}

	srcLocation := srcRepository.Origin()
	dstLocation := dstRepository.Origin()

	srcSnapshotsMap := make(map[objects.MAC]struct{})
	dstSnapshotsMap := make(map[objects.MAC]struct{})

	for objMAC, err := range srcRepository.ListSnapshots() {
		if err != nil {
			return 1, nil, err
		}
		srcSnapshotsMap[objMAC] = struct{}{}
	}

	for objMAC, err := range dstRepository.ListSnapshots() {
		if err != nil {
			return 1, nil, err
		}
		dstSnapshotsMap[objMAC] = struct{}{}
	}

	srcSyncList := make([]objects.MAC, 0)

	srcSnapshotIDs, err := locate.LocateSnapshotIDs(srcRepository, cmd.SrcLocateOptions)
	if err != nil {
		return 1, nil, fmt.Errorf("could not locate snapshots in store %s: %s", dstLocation, err)
	}
	if cmd.Direction != "with" {
		if len(srcSnapshotIDs) == 0 {
			ctx.GetLogger().Info("No matching snapshot found in store %s", srcLocation)
			return 0, nil, nil
		}
	}

	for _, snapshotID := range srcSnapshotIDs {
		if _, exists := dstSnapshotsMap[snapshotID]; !exists {
			srcSyncList = append(srcSyncList, snapshotID)
		}
	}

	start := time.Now()
	var ssr reporting.SyncsReport

	failed := 0
	for _, snapshotID := range srcSyncList {
		if err := ctx.Err(); err != nil {
			return 1, nil, err
		}

		if sr, err := cmd.synchronize(ctx, peerCtx, srcRepository, dstRepository, srcStoreConfig, snapshotID); err != nil {
			ctx.GetLogger().Error("failed to synchronize snapshot %x from store %s: %s",
				snapshotID[:4], srcLocation, err)
			failed++
			ssr.Errors++
		} else {
			ssr.LogicalSize += sr.LogicalSize
			ssr.Syncs = append(ssr.Syncs, *sr)
		}
	}

	// "with" is bidirectional: also pull the snapshots the destination has but
	// the source is missing.
	if cmd.Direction == "with" {
		dstSnapshotIDs, err := locate.LocateSnapshotIDs(dstRepository, cmd.SrcLocateOptions)
		if err != nil {
			return 1, nil, fmt.Errorf("could not locate snapshots in store %s: %s", dstLocation, err)
		}

		srcRepository = peerRepository
		dstRepository = repo
		srcStoreConfig = storeConfig
		tmp := ctx
		ctx = peerCtx
		peerCtx = tmp

		dstSyncList := make([]objects.MAC, 0)
		for _, snapshotID := range dstSnapshotIDs {
			if _, exists := srcSnapshotsMap[snapshotID]; !exists {
				dstSyncList = append(dstSyncList, snapshotID)
			}
		}

		for _, snapshotID := range dstSyncList {
			if err := ctx.Err(); err != nil {
				return 1, nil, err
			}

			if sr, err := cmd.synchronize(ctx, peerCtx, srcRepository, dstRepository, srcStoreConfig, snapshotID); err != nil {
				ctx.GetLogger().Error("failed to synchronize snapshot %x from peer store %s: %s",
					snapshotID[:4], dstLocation, err)
				failed++
				ssr.Errors++
			} else {
				ssr.LogicalSize += sr.LogicalSize
				ssr.Syncs = append(ssr.Syncs, *sr)
			}
		}
	}

	ssr.Took = time.Since(start)
	report := &reporting.Report{
		Type: "sync",
		Sync: &ssr,
	}

	if failed > 0 {
		return 1, report, fmt.Errorf("failed to synchronize %d snapshot(s)", failed)
	}

	return 0, report, nil
}

func (cmd *Sync) synchronize(ctx, peerCtx *appcontext.AppContext, srcRepository, dstRepository *repository.Repository, srcStoreConfig map[string]string, snapshotID objects.MAC) (*reporting.SyncReport, error) {
	srcLocation := srcRepository.Origin()
	dstLocation := dstRepository.Origin()

	// Trace-level so these don't punch through the TUI as stray lines.
	ctx.GetLogger().Trace("sync", "synchronizing snapshot %x from %s to %s", snapshotID, srcLocation, dstLocation)
	srcSnapshot, err := snapshot.Load(srcRepository, snapshotID)
	if err != nil {
		return nil, err
	}
	defer srcSnapshot.Close()

	lockless, _ := strconv.ParseBool(os.Getenv("PLAKAR_LOCKLESS"))
	dstSnapshot, err := snapshot.Create(dstRepository, repository.DefaultType, cmd.PackfileTempStorage, srcSnapshot.Header.Identifier, &snapshot.BuilderOptions{
		NoCommit:       false,
		NoCheckpoint:   false,
		NoLock:         lockless,
		StateRefresher: stateRefresher(peerCtx, dstRepository),
	})
	if err != nil {
		return nil, err
	}
	defer dstSnapshot.Close()

	// overwrite the header, we want to keep the original snapshot info
	dstSnapshot.Header = srcSnapshot.Header

	var parentVFS *vfs.Filesystem
	if cmd.Cache == "vfs" {
		parentID, _, err := locate.Match(dstRepository, &locate.LocateOptions{
			Filters: locate.LocateFilters{
				Latest: true,
				Roots: []string{
					srcSnapshot.Header.GetSource(0).Importer.Directory,
				},
				Types: []string{
					srcSnapshot.Header.GetSource(0).Importer.Type,
				},
				Origins: []string{
					srcSnapshot.Header.GetSource(0).Importer.Origin,
				},
			},
		})
		if err != nil {
			return nil, err
		}

		if len(parentID) != 0 {
			parent, err := snapshot.Load(dstRepository, parentID[0])
			if err != nil {
				return nil, err
			}
			defer parent.Close()

			parentVFS, err = parent.FilesystemWithCache()
			if err != nil {
				return nil, err
			}
		}
	}

	dstSnapshot.WithVFSCache(parentVFS)

	start := time.Now()
	if err := srcSnapshot.Synchronize(dstSnapshot); err != nil {
		return nil, err
	}
	if err != nil {
		return nil, err
	}

	ctx.GetLogger().Trace("sync", "synchronization of %x finished", snapshotID)

	src := dstSnapshot.Header.GetSource(0)
	logical := src.Summary.Directory.Size + src.Summary.Below.Size

	return &reporting.SyncReport{
		SnapshotID:           dstSnapshot.Header.Identifier[:],
		SnapshotCreationTime: dstSnapshot.Header.Timestamp,
		Took:                 time.Since(start),
		Name:                 fmt.Sprintf("%s sync of %s", src.Importer.Type, src.Importer.Origin),
		SourceOrigin:         src.Importer.Origin,
		Root:                 src.Importer.Directory,
		Size:                 int(logical),
		Items:                int(src.Summary.Directory.Files + src.Summary.Below.Files),
		Tags:                 dstSnapshot.Header.Tags,
		Environment:          dstSnapshot.Header.Environment,
		Category:             dstSnapshot.Header.Category,
		Dataset:              dstSnapshot.Header.Dataset,
		DataClasses:          dstSnapshot.Header.DataClasses,
		LogicalSize:          logical,
		Content: reporting.BackupContent{
			Files:       src.Summary.Directory.Files + src.Summary.Below.Files,
			Directories: src.Summary.Directory.Directories + src.Summary.Below.Directories,
			Symlinks:    src.Summary.Directory.Symlinks + src.Summary.Below.Symlinks,
			Devices:     src.Summary.Directory.Devices + src.Summary.Below.Devices,
			Pipes:       src.Summary.Directory.Pipes + src.Summary.Below.Pipes,
			Sockets:     src.Summary.Directory.Sockets + src.Summary.Below.Sockets,
		},
		Origin: reporting.StoreIO{BytesRead: srcRepository.RBytes(), BytesWritten: srcRepository.WBytes()},
		Target: reporting.StoreIO{BytesRead: dstRepository.RBytes(), BytesWritten: dstRepository.WBytes()},
	}, nil
}

// We don't want to go through cached, if we need to refresh the state call
// Repository.RebuildState
var stateRefresher = func(ctx *appcontext.AppContext, repo *repository.Repository) func(mac objects.MAC, finalRefresh bool) error {
	return func(mac objects.MAC, finalRefresh bool) error {
		// If we are in the final refresh, turn this request into a fire and
		// forget one, to improve the UX.
		_, err := cached.RebuildStateFromStateFile(ctx, mac, repo.Configuration().RepositoryID, ctx.StoreConfig, false)
		return err
	}
}

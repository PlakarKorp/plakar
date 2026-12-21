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

package digest

import (
	"fmt"
	"io"
	"path"
	"strings"

	"github.com/PlakarKorp/kloset/hashing"
	"github.com/PlakarKorp/kloset/locate"
	"github.com/PlakarKorp/kloset/repository"
	"github.com/PlakarKorp/kloset/snapshot/vfs"
	"github.com/PlakarKorp/plakar/appcontext"
	"github.com/PlakarKorp/plakar/subcommands"
	"github.com/PlakarKorp/plakar/utils"
	"github.com/spf13/cobra"
)

func init() {
	subcommands.Register(func() subcommands.Subcommand { return &Digest{} }, 0, "digest")
}

func (cmd *Digest) CobraCommand() *cobra.Command {
	c := &cobra.Command{
		Use: "digest [OPTIONS] [SNAPSHOT[:PATH]]...",
	}
	c.Flags().StringVar(&cmd.HashingFunction, "hashing", "SHA256", "hashing algorithm to use")
	return c
}

func (cmd *Digest) Parse(ctx *appcontext.AppContext, args []string) error {
	rest, err := subcommands.ParseCobra(cmd, args)
	if err != nil {
		return err
	}

	if len(rest) == 0 {
		return fmt.Errorf("at least one parameter is required")
	}

	hashingFunction := strings.ToUpper(cmd.HashingFunction)
	if hashing.GetHasher(hashingFunction) == nil {
		return fmt.Errorf("unsupported hashing algorithm: %s", hashingFunction)
	}

	cmd.RepositorySecret = ctx.GetSecret()
	cmd.HashingFunction = hashingFunction
	cmd.Targets = rest

	return nil
}

type Digest struct {
	subcommands.SubcommandBase

	HashingFunction string
	Targets         []string
}

func (cmd *Digest) Execute(ctx *appcontext.AppContext, repo *repository.Repository) (int, error) {
	errors := 0
	for _, snapshotPath := range cmd.Targets {
		ss, err := locate.OpenSourceByPath(repo, snapshotPath)
		if err != nil {
			ctx.GetLogger().Error("digest: %s: %s", snapshotPath, err)
			errors++
			continue
		}

		snapshotId := fmt.Sprintf("%x", ss.Snapshot.Header.GetIndexShortID())
		for _, sv := range ss.SourceViews {
			snapshotIdAndSource := snapshotId
			if len(ss.SourceViews) > 1 {
				snapshotIdAndSource = snapshotIdAndSource + fmt.Sprintf("@%d", sv.Index())
			}
			fsc, err := sv.Filesystem()
			if err != nil {
				ctx.GetLogger().Error("digest: %s:%s: %s", snapshotIdAndSource, ss.Subpath, err)
				errors++
				ss.Snapshot.Close()
				continue
			}
			sourcePath := ss.Subpath
			if sourcePath == "" {
				sourcePath = sv.Header().Importer.Directory
			}
			if err = cmd.displayDigests(ctx, fsc, repo, sourcePath); err != nil {
				ctx.GetLogger().Error("digest: %s:%s: %s", snapshotIdAndSource, ss.Subpath, err)
				errors++
			}
			ss.Snapshot.Close()
		}
	}

	if errors != 0 {
		return 1, fmt.Errorf("errors occurred")
	}
	return 0, nil
}

func (cmd *Digest) displayDigests(ctx *appcontext.AppContext, fs *vfs.Filesystem, repo *repository.Repository, pathname string) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	fsinfo, err := fs.GetEntry(pathname)
	if err != nil {
		return err
	}

	if fsinfo.Stat().Mode().IsDir() {
		iter, err := fsinfo.Getdents(fs)
		if err != nil {
			return err
		}
		for child, err := range iter {
			if err != nil {
				return err
			}
			if err := cmd.displayDigests(ctx, fs, repo, path.Join(pathname, child.Stat().Name())); err != nil {
				return err
			}
		}
		return nil
	}
	if !fsinfo.Stat().Mode().IsRegular() {
		return nil
	}

	rd, err := fs.Open(pathname)
	if err != nil {
		return err
	}

	defer rd.Close()

	algorithm := cmd.HashingFunction
	hasher := hashing.GetHasher(algorithm)
	if _, err := io.Copy(hasher, rd); err != nil {
		return err
	}
	digest := hasher.Sum(nil)
	fmt.Fprintf(ctx.Stdout, "%s (%s) = %x\n", algorithm, utils.SanitizeText(pathname), digest)
	return nil
}

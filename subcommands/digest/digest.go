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
		snap, pathname, err := locate.OpenSnapshotByPath(repo, snapshotPath)
		if err != nil {
			ctx.GetLogger().Error("digest: %s: %s", snapshotPath, err)
			errors++
			continue
		}

		fs, err := snap.Filesystem()
		if err != nil {
			ctx.GetLogger().Error("digest: %s: %s", pathname, err)
			errors++
			snap.Close()
			continue
		}

		if err = cmd.displayDigests(ctx, fs, pathname); err != nil {
			ctx.GetLogger().Error("digest: %s: %s", pathname, err)
			errors++
		}
		snap.Close()
	}

	if errors != 0 {
		return 1, fmt.Errorf("errors occurred")
	}
	return 0, nil
}

func (cmd *Digest) displayDigests(ctx *appcontext.AppContext, fs *vfs.Filesystem, pathname string) error {
	root := ""
	return fs.WalkDir(pathname, func(p string, e *vfs.Entry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if root == "" {
			root = p
		}
		if !e.Stat().Mode().IsRegular() {
			return nil
		}
		return cmd.digest(ctx, fs, e, path.Join(pathname, strings.TrimPrefix(p, root)))
	})
}

func (cmd *Digest) digest(ctx *appcontext.AppContext, fs *vfs.Filesystem, e *vfs.Entry, name string) error {
	rd, err := e.Open(fs)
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
	fmt.Fprintf(ctx.Stdout, "%s (%s) = %x\n", algorithm, utils.SanitizeText(name), digest)
	return nil
}

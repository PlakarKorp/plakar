package diag

import (
	"fmt"
	"io"
	"strings"

	"github.com/PlakarKorp/kloset/btree"
	"github.com/PlakarKorp/kloset/locate"
	"github.com/PlakarKorp/kloset/objects"
	"github.com/PlakarKorp/kloset/repository"
	"github.com/PlakarKorp/kloset/resources"
	"github.com/PlakarKorp/kloset/snapshot"
	"github.com/PlakarKorp/kloset/snapshot/vfs"
	"github.com/PlakarKorp/plakar/appcontext"
	"github.com/PlakarKorp/plakar/subcommands"
	"github.com/spf13/cobra"
)

type DiagXattr struct {
	subcommands.SubcommandBase

	SnapshotPath string
}

func (cmd *DiagXattr) CobraCommand() *cobra.Command {
	return &cobra.Command{
		Use: "diag xattr",
	}
}

func (cmd *DiagXattr) Parse(ctx *appcontext.AppContext, args []string) error {
	rest, err := subcommands.ParseCobra(cmd, args)
	if err != nil {
		return err
	}

	if len(rest) < 1 {
		return fmt.Errorf("usage: %s xattr SNAPSHOT[:PATH]", "diag xattr")
	}

	cmd.RepositorySecret = ctx.GetSecret()
	cmd.SnapshotPath = rest[0]
	return nil
}

func (cmd *DiagXattr) Execute(ctx *appcontext.AppContext, repo *repository.Repository) (int, error) {
	ss, err := locate.OpenSourceByPath(repo, cmd.SnapshotPath)
	if err != nil {
		return 1, err
	}

	defer ss.Snapshot.Close()
	for _, sv := range ss.SourceViews {
		err := svXattr(ctx, repo, sv, ss.Subpath)
		if err != nil {
			return 1, err
		}
	}

	return 0, nil
}

func svXattr(ctx *appcontext.AppContext, repo *repository.Repository, sv *snapshot.SourceView, pathname string) error {
	if pathname == "" {
		pathname = "/"
	}
	if !strings.HasSuffix(pathname, "/") {
		pathname += "/"
	}

	rd, err := repo.GetBlob(resources.RT_XATTR_BTREE, sv.Header().VFS.Xattrs)
	if err != nil {
		return err
	}

	store := repository.NewRepositoryStore[string, objects.MAC](repo, resources.RT_XATTR_NODE)
	tree, err := btree.Deserialize(rd, store, vfs.PathCmp)
	if err != nil {
		return err
	}

	fs, err := sv.Filesystem()
	if err != nil {
		return err
	}

	it, err := tree.ScanFrom(pathname)
	if err != nil {
		return err
	}

	for it.Next() {
		path, xattrmac := it.Current()
		if !strings.HasPrefix(path, pathname) {
			break
		}

		xattr, err := fs.ResolveXattr(xattrmac)
		if err != nil {
			return err
		}

		rd := vfs.NewObjectReader(repo, xattr.ResolvedObject, xattr.Size, -1)
		value, err := io.ReadAll(rd)
		if err != nil {
			return err
		}

		fmt.Fprintln(ctx.Stdout, xattr.Path, xattr.Name, string(value))
	}
	if err := it.Err(); err != nil {
		return err
	}

	return nil
}

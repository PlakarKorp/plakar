//go:build linux || darwin

package plakarfs

import (
	"context"
	"encoding/hex"
	"io/fs"
	"os"
	"sort"
	"syscall"
	"testing"
	"time"

	"github.com/PlakarKorp/kloset/locate"
	"github.com/PlakarKorp/kloset/repository"
	"github.com/PlakarKorp/kloset/snapshot"
	"github.com/PlakarKorp/plakar/appcontext"
	ptesting "github.com/PlakarKorp/plakar/testing"
	"github.com/anacrolix/fuse"
	fusefs "github.com/anacrolix/fuse/fs"
	"github.com/stretchr/testify/require"
)

const helloContent = "hello world, this is the content of hello.txt"

type fixture struct {
	repo *repository.Repository
	ctx  *appcontext.AppContext
	snap *snapshot.Snapshot
}

func newFixture(t *testing.T, withCached bool) *fixture {
	t.Helper()
	repo, ctx := ptesting.GenerateRepository(t, nil, nil, nil)
	snap := ptesting.GenerateSnapshot(t, repo, []ptesting.MockFile{
		ptesting.NewMockDir("subdir"),
		ptesting.NewMockDir("emptydir"),
		ptesting.NewMockFile("subdir/hello.txt", 0644, helloContent),
		ptesting.NewMockFile("top.txt", 0600, "top"),
	})
	t.Cleanup(func() { snap.Close() })

	if withCached {
		// The snapshot lister refreshes the repository state through cached.
		ptesting.StartCached(t, ctx)
		ctx.StoreConfig = map[string]string{"location": repo.Root()}
	}
	return &fixture{repo: repo, ctx: ctx, snap: snap}
}

func (f *fixture) snapName() string {
	id := f.snap.Header.Identifier
	return hex.EncodeToString(id[:4])
}

// chrootFS mimics what `plakar mount <snap>:/` hands to the FUSE layer.
func (f *fixture) chrootFS(t *testing.T, sub string) fs.FS {
	t.Helper()
	pvfs, err := f.snap.Filesystem()
	require.NoError(t, err)
	cfs, err := fs.Sub(pvfs, sub)
	require.NoError(t, err)
	return cfs
}

func direntNames(ents []fuse.Dirent) map[string]fuse.DirentType {
	out := make(map[string]fuse.DirentType, len(ents))
	for _, e := range ents {
		out[e.Name] = e.Type
	}
	return out
}

func lookupDir(t *testing.T, d fusefs.Node, name string) *Dir {
	t.Helper()
	n, err := d.(fusefs.NodeStringLookuper).Lookup(context.Background(), name)
	require.NoError(t, err)
	dir, ok := n.(*Dir)
	require.True(t, ok, "%q should be a directory node, got %T", name, n)
	return dir
}

func lookupFile(t *testing.T, d fusefs.Node, name string) *File {
	t.Helper()
	n, err := d.(fusefs.NodeStringLookuper).Lookup(context.Background(), name)
	require.NoError(t, err)
	f, ok := n.(*File)
	require.True(t, ok, "%q should be a file node, got %T", name, n)
	return f
}

func readAt(t *testing.T, h fusefs.Handle, off int64, size int) []byte {
	t.Helper()
	resp := &fuse.ReadResponse{}
	err := h.(fusefs.HandleReader).Read(context.Background(), &fuse.ReadRequest{Offset: off, Size: size}, resp)
	require.NoError(t, err)
	return resp.Data
}

// The importer root of the mock importer is "/", so the snapshot tree is
// {subdir/hello.txt, emptydir/, top.txt}.
func TestSnapshotListerBrowse(t *testing.T) {
	f := newFixture(t, true)
	pfs := NewFS(f.ctx, f.repo, locate.NewDefaultLocateOptions(), nil)

	rootNode, err := pfs.Root()
	require.NoError(t, err)
	root := rootNode.(*Dir)
	require.True(t, root.IsRoot())
	require.True(t, root.IsSnapshotLister())

	var a fuse.Attr
	require.NoError(t, root.Attr(context.Background(), &a))
	require.True(t, a.Mode.IsDir())
	require.Equal(t, os.FileMode(0o700), a.Mode.Perm())
	require.Equal(t, uint32(os.Geteuid()), a.Uid)
	require.Equal(t, uint32(os.Getgid()), a.Gid)
	require.False(t, a.Mtime.IsZero(), "root mtime must not be the zero time")
	require.WithinDuration(t, time.Now(), a.Mtime, time.Minute)

	// Root() is stable: the root node is cached.
	again, err := pfs.Root()
	require.NoError(t, err)
	require.Same(t, root, again)

	// One directory per snapshot, named after the short identifier.
	ents, err := root.ReadDirAll(context.Background())
	require.NoError(t, err)
	require.Equal(t, map[string]fuse.DirentType{f.snapName(): fuse.DT_Dir}, direntNames(ents))

	// A second listing within rootRefresh is served from memory.
	ents2, err := root.ReadDirAll(context.Background())
	require.NoError(t, err)
	require.Equal(t, ents, ents2)

	// Snapshot directory carries the snapshot timestamp.
	sdir := lookupDir(t, root, f.snapName())
	require.False(t, sdir.IsRoot())
	require.False(t, sdir.IsSnapshotLister())
	require.NoError(t, sdir.Attr(context.Background(), &a))
	require.True(t, a.Mode.IsDir())
	require.Equal(t, os.FileMode(0o700), a.Mode.Perm())
	require.True(t, f.snap.Header.Timestamp.Equal(a.Mtime))
	require.True(t, f.snap.Header.Timestamp.Equal(a.Ctime))

	// Looking it up again returns the same cached inode.
	require.Same(t, sdir, lookupDir(t, root, f.snapName()))

	ents, err = sdir.ReadDirAll(context.Background())
	require.NoError(t, err)
	require.Equal(t, map[string]fuse.DirentType{
		"subdir":   fuse.DT_Dir,
		"emptydir": fuse.DT_Dir,
		"top.txt":  fuse.DT_File,
	}, direntNames(ents))

	sub := lookupDir(t, sdir, "subdir")
	require.NoError(t, sub.Attr(context.Background(), &a))
	require.True(t, a.Mode.IsDir())
	require.Equal(t, os.FileMode(0o755), a.Mode.Perm())

	ents, err = sub.ReadDirAll(context.Background())
	require.NoError(t, err)
	require.Equal(t, map[string]fuse.DirentType{"hello.txt": fuse.DT_File}, direntNames(ents))

	empty := lookupDir(t, sdir, "emptydir")
	ents, err = empty.ReadDirAll(context.Background())
	require.NoError(t, err)
	require.Empty(t, ents)

	// Missing names yield ENOENT at every level.
	_, err = sub.Lookup(context.Background(), "nope.txt")
	require.ErrorIs(t, err, syscall.ENOENT)
	_, err = sdir.Lookup(context.Background(), "nope")
	require.ErrorIs(t, err, syscall.ENOENT)
	_, err = empty.Lookup(context.Background(), "nope")
	require.ErrorIs(t, err, syscall.ENOENT)
	_, err = root.Lookup(context.Background(), "deadbeef")
	require.ErrorIs(t, err, syscall.ENOENT)

	// File attributes match the backed-up file.
	hello := lookupFile(t, sub, "hello.txt")
	require.NoError(t, hello.Attr(context.Background(), &a))
	require.True(t, a.Mode.IsRegular())
	require.Equal(t, os.FileMode(0o644), a.Mode.Perm())
	require.Equal(t, uint64(len(helloContent)), a.Size)
	require.Equal(t, uint32(os.Geteuid()), a.Uid)

	pvfs, err := f.snap.Filesystem()
	require.NoError(t, err)
	st, err := fs.Stat(pvfs, "subdir/hello.txt")
	require.NoError(t, err)
	require.True(t, st.ModTime().Equal(a.Mtime))

	top := lookupFile(t, sdir, "top.txt")
	require.NoError(t, top.Attr(context.Background(), &a))
	require.Equal(t, os.FileMode(0o600), a.Mode.Perm())
	require.Equal(t, uint64(3), a.Size)

	// Same file looked up twice gives the same inode; after Forget, a new one.
	require.Same(t, hello, lookupFile(t, sub, "hello.txt"))
	hello.Forget()
	hello2 := lookupFile(t, sub, "hello.txt")
	require.NotSame(t, hello, hello2)

	sub.Forget()
	require.NotSame(t, sub, lookupDir(t, sdir, "subdir"))
}

func TestFileOpenRead(t *testing.T) {
	f := newFixture(t, false)
	pfs := NewFS(f.ctx, f.repo, locate.NewDefaultLocateOptions(), f.chrootFS(t, "."))

	rootNode, err := pfs.Root()
	require.NoError(t, err)
	sub := lookupDir(t, rootNode, "subdir")
	hello := lookupFile(t, sub, "hello.txt")

	resp := &fuse.OpenResponse{}
	h, err := hello.Open(context.Background(), &fuse.OpenRequest{}, resp)
	require.NoError(t, err)
	require.NotZero(t, resp.Flags&fuse.OpenDirectIO)
	require.NotZero(t, resp.Flags&fuse.OpenKeepCache)

	// whole file in one read, with a larger buffer than the file
	require.Equal(t, helloContent, string(readAt(t, h, 0, 4096)))
	// read at an offset, partial size
	require.Equal(t, helloContent[6:11], string(readAt(t, h, 6, 5)))
	// read crossing EOF is truncated
	n := len(helloContent)
	require.Equal(t, helloContent[n-4:], string(readAt(t, h, int64(n-4), 100)))
	// read at EOF and past it returns no data, no error
	require.Empty(t, readAt(t, h, int64(n), 10))
	require.Empty(t, readAt(t, h, int64(n+100), 10))

	// reads are independent of order
	var all []byte
	for off := 0; off < n; off += 7 {
		all = append(all, readAt(t, h, int64(off), 7)...)
	}
	require.Equal(t, helloContent, string(all))

	require.NoError(t, h.(*fileHandle).Access(context.Background(), &fuse.AccessRequest{}))
	require.NoError(t, h.(fusefs.HandleReleaser).Release(context.Background(), &fuse.ReleaseRequest{}))
}

func TestChrootedRoot(t *testing.T) {
	f := newFixture(t, false)
	cfs := f.chrootFS(t, "subdir")
	pfs := NewFS(f.ctx, f.repo, locate.NewDefaultLocateOptions(), cfs)

	rootNode, err := pfs.Root()
	require.NoError(t, err)
	root := rootNode.(*Dir)
	require.True(t, root.IsRoot())
	require.False(t, root.IsSnapshotLister())

	// The root of a single-snapshot mount takes the mounted directory's mtime.
	st, err := fs.Stat(cfs, ".")
	require.NoError(t, err)
	var a fuse.Attr
	require.NoError(t, root.Attr(context.Background(), &a))
	require.True(t, a.Mode.IsDir())
	require.True(t, st.ModTime().Equal(a.Mtime))

	ents, err := root.ReadDirAll(context.Background())
	require.NoError(t, err)
	require.Equal(t, map[string]fuse.DirentType{"hello.txt": fuse.DT_File}, direntNames(ents))

	// Lookup without a prior ReadDirAll must work (kernel may lookup directly).
	pfs2 := NewFS(f.ctx, f.repo, locate.NewDefaultLocateOptions(), cfs)
	root2, err := pfs2.Root()
	require.NoError(t, err)
	hello := lookupFile(t, root2, "hello.txt")
	h, err := hello.Open(context.Background(), &fuse.OpenRequest{}, &fuse.OpenResponse{})
	require.NoError(t, err)
	require.Equal(t, helloContent, string(readAt(t, h, 0, 4096)))

	// outside the chroot is unreachable
	_, err = root2.(*Dir).Lookup(context.Background(), "top.txt")
	require.ErrorIs(t, err, syscall.ENOENT)
}

func TestSnapshotListerMultipleSnapshots(t *testing.T) {
	f := newFixture(t, true)
	snap2 := ptesting.GenerateSnapshot(t, f.repo, []ptesting.MockFile{
		ptesting.NewMockFile("other.txt", 0644, "other"),
	})
	t.Cleanup(func() { snap2.Close() })

	pfs := NewFS(f.ctx, f.repo, locate.NewDefaultLocateOptions(), nil)
	root, err := pfs.Root()
	require.NoError(t, err)

	// Lookup of a snapshot without a prior ReadDirAll must load the list.
	id2 := snap2.Header.Identifier
	name2 := hex.EncodeToString(id2[:4])
	s2 := lookupDir(t, root, name2)
	ents, err := s2.ReadDirAll(context.Background())
	require.NoError(t, err)
	require.Equal(t, map[string]fuse.DirentType{"other.txt": fuse.DT_File}, direntNames(ents))

	ents, err = root.(*Dir).ReadDirAll(context.Background())
	require.NoError(t, err)
	var names []string
	for _, e := range ents {
		require.Equal(t, fuse.DT_Dir, e.Type)
		names = append(names, e.Name)
	}
	sort.Strings(names)
	want := []string{f.snapName(), name2}
	sort.Strings(want)
	require.Equal(t, want, names)

	// The two snapshots have distinct inodes and contents.
	s1 := lookupDir(t, root, f.snapName())
	require.NotSame(t, s1, s2)
	_, err = s1.Lookup(context.Background(), "other.txt")
	require.ErrorIs(t, err, syscall.ENOENT)
}

func TestSnapshotListerRequiresCached(t *testing.T) {
	// Without cached and without a store config, the state refresh fails
	// and the lister reports it instead of showing a stale/empty tree.
	f := newFixture(t, false)
	pfs := NewFS(f.ctx, f.repo, locate.NewDefaultLocateOptions(), nil)
	root, err := pfs.Root()
	require.NoError(t, err)
	_, err = root.(*Dir).Lookup(context.Background(), f.snapName())
	if err == nil {
		t.Skip("cached reachable in this environment")
	}
	require.ErrorIs(t, err, syscall.ENOENT)
}

func TestNodeAttrTypeMismatch(t *testing.T) {
	pfs := NewFS(nil, nil, nil, nil)
	d := &Dir{pfs: pfs, attr: &fuse.Attr{Mode: 0o644}}
	var a fuse.Attr
	require.ErrorIs(t, d.Attr(context.Background(), &a), syscall.ENOTDIR)

	fl := &File{pfs: pfs, attr: &fuse.Attr{Mode: os.ModeDir | 0o755}}
	require.ErrorIs(t, fl.Attr(context.Background(), &a), syscall.EISDIR)

	// Dir.Stat before any listing knows nothing.
	_, err := d.Stat("x")
	require.ErrorIs(t, err, fs.ErrNotExist)
}

type nonReaderAt struct{}

func (nonReaderAt) Read([]byte) (int, error) { return 0, nil }
func (nonReaderAt) Close() error             { return nil }

func TestFileHandleReadWithoutReaderAt(t *testing.T) {
	h := &fileHandle{f: nonReaderAt{}}
	err := h.Read(context.Background(), &fuse.ReadRequest{Size: 10}, &fuse.ReadResponse{})
	require.ErrorIs(t, err, syscall.EIO)
}

func TestInodeCache(t *testing.T) {
	ic := newInodeCache()
	require.Equal(t, "a/b/c", stableKey("a", "b", "c"))

	_, ok := ic.getFile("k")
	require.False(t, ok)
	f := &File{}
	ic.setFile("k", f)
	got, ok := ic.getFile("k")
	require.True(t, ok)
	require.Same(t, f, got)
	ic.removeFile("k")
	_, ok = ic.getFile("k")
	require.False(t, ok)

	d := &Dir{}
	ic.setDir("k", d)
	gotd, ok := ic.getDir("k")
	require.True(t, ok)
	require.Same(t, d, gotd)
	// files and dirs live in separate namespaces
	_, ok = ic.getFile("k")
	require.False(t, ok)
	ic.removeDir("k")
	_, ok = ic.getDir("k")
	require.False(t, ok)
}

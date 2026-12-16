//go:build linux || darwin

package fuse

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/PlakarKorp/plakar/appcontext"
	"github.com/stretchr/testify/require"
)

func TestLooksLikeMountpoint_Root(t *testing.T) {
	mp, err := looksLikeMountpoint("/")
	require.NoError(t, err)
	require.True(t, mp, "/ is always a mountpoint")
}

func TestLooksLikeMountpoint_PlainDirectory(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "sub")
	require.NoError(t, os.Mkdir(sub, 0o700))

	mp, err := looksLikeMountpoint(sub)
	require.NoError(t, err)
	require.False(t, mp)

	// unclean paths are normalized before checking
	mp, err = looksLikeMountpoint(sub + "/./")
	require.NoError(t, err)
	require.False(t, mp)
}

func TestLooksLikeMountpoint_Missing(t *testing.T) {
	_, err := looksLikeMountpoint(filepath.Join(t.TempDir(), "does-not-exist"))
	require.ErrorIs(t, err, os.ErrNotExist)
}

func TestLooksLikeMountpoint_DifferentDevice(t *testing.T) {
	// /dev is a separate filesystem (devfs/devtmpfs) on both darwin and
	// linux; skip when that does not hold on this host.
	var stDev, stRoot syscall.Stat_t
	if syscall.Lstat("/dev", &stDev) != nil || syscall.Lstat("/", &stRoot) != nil || stDev.Dev == stRoot.Dev {
		t.Skip("/dev is not a separate mount on this host")
	}
	mp, err := looksLikeMountpoint("/dev")
	require.NoError(t, err)
	require.True(t, mp)
}

func TestExecuteFUSE_RefusesExistingMountpoint(t *testing.T) {
	ctx := appcontext.NewAppContext()
	defer ctx.Close()

	status, err := ExecuteFUSE(ctx, nil, "/", nil, nil, false)
	require.Error(t, err)
	require.Equal(t, 1, status)
	require.Contains(t, err.Error(), "already looks like a mountpoint")
}

func TestExecuteFUSE_MissingMountpoint(t *testing.T) {
	ctx := appcontext.NewAppContext()
	defer ctx.Close()

	status, err := ExecuteFUSE(ctx, nil, filepath.Join(t.TempDir(), "missing"), nil, nil, false)
	require.ErrorIs(t, err, os.ErrNotExist)
	require.Equal(t, 1, status)
}

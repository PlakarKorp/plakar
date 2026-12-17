package digest

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"testing"

	"github.com/PlakarKorp/kloset/hashing"
	"github.com/stretchr/testify/require"
)

// The printed digest is the actual digest of the file contents.
func TestDigestValuesMatchContent(t *testing.T) {
	bufOut := bytes.NewBuffer(nil)
	repo, snap, ctx := generateSnapshot(t, bufOut, bytes.NewBuffer(nil))
	defer snap.Close()
	id := snap.Header.GetIndexID()
	prefix := hex.EncodeToString(id[:])

	cmd := &Digest{}
	require.NoError(t, cmd.Parse(ctx, []string{prefix + ":/subdir/dummy.txt", prefix + ":/another_subdir/bar.txt"}))
	status, err := cmd.Execute(ctx, repo)
	require.NoError(t, err)
	require.Equal(t, 0, status)

	want := fmt.Sprintf("SHA256 (/subdir/dummy.txt) = %x\nSHA256 (/another_subdir/bar.txt) = %x\n",
		sha256.Sum256([]byte("hello dummy")), sha256.Sum256([]byte("hello bar")))
	require.Equal(t, want, bufOut.String())
}

func TestDigestHashingOptionIsCaseInsensitive(t *testing.T) {
	bufOut := bytes.NewBuffer(nil)
	repo, snap, ctx := generateSnapshot(t, bufOut, bytes.NewBuffer(nil))
	defer snap.Close()
	id := snap.Header.GetIndexID()

	cmd := &Digest{}
	require.NoError(t, cmd.Parse(ctx, []string{"-hashing", "blake3", hex.EncodeToString(id[:]) + ":/subdir/foo.txt"}))
	require.Equal(t, "BLAKE3", cmd.HashingFunction)
	status, err := cmd.Execute(ctx, repo)
	require.NoError(t, err)
	require.Equal(t, 0, status)

	h := hashing.GetHasher("BLAKE3")
	h.Write([]byte("hello foo"))
	require.Equal(t, fmt.Sprintf("BLAKE3 (/subdir/foo.txt) = %x\n", h.Sum(nil)), bufOut.String())
}

func TestDigestParseRejectsUnknownFlag(t *testing.T) {
	_, snap, ctx := generateSnapshot(t, nil, nil)
	defer snap.Close()
	require.Error(t, (&Digest{}).Parse(ctx, []string{"-no-such-flag", "x"}))
}

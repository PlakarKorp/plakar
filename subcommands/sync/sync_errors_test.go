package sync

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	ptesting "github.com/PlakarKorp/plakar/testing"
	"github.com/stretchr/testify/require"
)

func TestSyncParseRejectsUnknownFlag(t *testing.T) {
	fixture := setupSync(t, nil, nil)
	require.Error(t, (&Sync{}).Parse(fixture.localCtx, []string{"-no-such-flag", "to", fixture.peerArg}))
}

// Opening a plaintext peer requires explicit consent.
func TestSyncParseRefusesPlaintextPeerWithoutConsent(t *testing.T) {
	fixture := setupSync(t, nil, nil)
	if v, ok := os.LookupEnv("PLAKAR_INSECURE_PLAINTEXT"); ok {
		os.Unsetenv("PLAKAR_INSECURE_PLAINTEXT")
		t.Cleanup(func() { os.Setenv("PLAKAR_INSECURE_PLAINTEXT", v) })
	}

	err := (&Sync{}).Parse(fixture.localCtx, []string{"to", fixture.peerArg})
	require.ErrorContains(t, err, "plaintext")
}

func TestSyncParsePassphraseCmdFails(t *testing.T) {
	fixture := setupSync(t, nil, []byte("peer-pass"))
	fixture.localCtx.Config.Repositories["peer"] = map[string]string{
		"location":       fixture.peerRepo.Root(),
		"passphrase_cmd": "exit 3",
	}

	err := (&Sync{}).Parse(fixture.localCtx, []string{"to", "@peer"})
	require.ErrorContains(t, err, "failed to read passphrase from command")
}

func TestSyncExecutePeerVanished(t *testing.T) {
	fixture := setupSync(t, nil, nil)
	snap := ptesting.GenerateSnapshot(t, fixture.localRepo, mockFiles)
	defer snap.Close()

	cmd := &Sync{}
	require.NoError(t, cmd.Parse(fixture.localCtx, []string{"to", fixture.peerArg}))
	require.NoError(t, os.RemoveAll(fixture.peerRepo.Root()))

	status, err := cmd.Execute(fixture.localCtx, fixture.localRepo)
	require.Equal(t, 1, status)
	require.ErrorContains(t, err, "could not open peer store")
}

func TestSyncExecuteInvalidDirection(t *testing.T) {
	fixture := setupSync(t, nil, nil)
	cmd := &Sync{}
	require.NoError(t, cmd.Parse(fixture.localCtx, []string{"to", fixture.peerArg}))
	cmd.Direction = "sideways"

	status, err := cmd.Execute(fixture.localCtx, fixture.localRepo)
	require.Equal(t, 1, status)
	require.ErrorContains(t, err, "invalid direction")
}

func TestSyncExecuteBadPackfilesDir(t *testing.T) {
	fixture := setupSync(t, nil, nil)
	notADir := filepath.Join(t.TempDir(), "file")
	require.NoError(t, os.WriteFile(notADir, nil, 0o600))

	cmd := &Sync{}
	require.NoError(t, cmd.Parse(fixture.localCtx, []string{"-packfiles", notADir, "to", fixture.peerArg}))
	status, err := cmd.Execute(fixture.localCtx, fixture.localRepo)
	require.Equal(t, 1, status)
	require.Error(t, err)
}

// A store copied byte-for-byte (the deprecated `plakar clone`) shares its
// identifier with the original: syncing between the two is refused.
func TestSyncExecuteRefusesClonedStore(t *testing.T) {
	fixture := setupSync(t, nil, nil)
	snap := ptesting.GenerateSnapshot(t, fixture.localRepo, mockFiles)
	defer snap.Close()

	clone := filepath.Join(t.TempDir(), "clone")
	out, err := exec.Command("cp", "-R", fixture.localRepo.Root(), clone).CombinedOutput()
	require.NoError(t, err, string(out))

	cmd := &Sync{}
	require.NoError(t, cmd.Parse(fixture.localCtx, []string{"to", clone}))
	status, err := cmd.Execute(fixture.localCtx, fixture.localRepo)
	require.Equal(t, 1, status)
	require.ErrorContains(t, err, "cloned stores")
}

// Syncing "with" a peer that already holds every snapshot is a no-op that
// succeeds.
func TestSyncWithAlreadyInSync(t *testing.T) {
	fixture := setupSync(t, nil, nil)
	snap := ptesting.GenerateSnapshot(t, fixture.localRepo, mockFiles)
	defer snap.Close()

	runSync(t, fixture, []string{"with", fixture.peerArg})
	runSync(t, fixture, []string{"with", fixture.peerArg})

	local := snapshotIDs(t, fixture.localRepo)
	peer := snapshotIDs(t, fixture.peerRepo)
	require.Equal(t, local, peer)
	require.Len(t, peer, 1)
}

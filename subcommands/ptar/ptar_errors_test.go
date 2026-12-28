package ptar

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/PlakarKorp/plakar/config"
	ptesting "github.com/PlakarKorp/plakar/testing"
	"github.com/stretchr/testify/require"
)

func TestPtarParseRejectsUnknownFlag(t *testing.T) {
	_, ctx := ptesting.GenerateRepositoryWithoutConfig(t, nil, nil, nil)
	cmd := &Ptar{}
	require.Error(t, cmd.Parse(ctx, []string{"-no-such-flag", "-o", "x.ptar"}))
}

func TestPtarParseMissingIgnoreFile(t *testing.T) {
	_, ctx := ptesting.GenerateRepositoryWithoutConfig(t, nil, nil, nil)
	tmp := t.TempDir()
	cmd := &Ptar{}
	err := cmd.Parse(ctx, []string{
		"-plaintext",
		"-ignore-file", filepath.Join(tmp, "missing"),
		"-o", filepath.Join(tmp, "a.ptar"),
		tmp,
	})
	require.Error(t, err)
}

func TestPtarParseIgnoreSourcesAreMerged(t *testing.T) {
	_, ctx := ptesting.GenerateRepositoryWithoutConfig(t, nil, nil, nil)
	tmp := t.TempDir()
	ignoreFile := filepath.Join(tmp, "ignore")
	require.NoError(t, os.WriteFile(ignoreFile, []byte("*.log\nbuild/\n"), 0o600))

	cmd := &Ptar{}
	require.NoError(t, cmd.Parse(ctx, []string{
		"-plaintext",
		"-ignore-file", ignoreFile,
		"-ignore", ".git",
		"-o", filepath.Join(tmp, "a.ptar"),
		tmp,
	}))
	require.ElementsMatch(t, []string{"*.log", "build/", ".git"}, cmd.Excludes)
}

// Opening a plaintext -k kloset requires explicit consent through
// PLAKAR_INSECURE_PLAINTEXT.
func TestPtarParseRefusesPlaintextPeerWithoutConsent(t *testing.T) {
	if v, ok := os.LookupEnv("PLAKAR_INSECURE_PLAINTEXT"); ok {
		os.Unsetenv("PLAKAR_INSECURE_PLAINTEXT")
		t.Cleanup(func() { os.Setenv("PLAKAR_INSECURE_PLAINTEXT", v) })
	}

	srcRepo, _ := ptesting.GenerateRepository(t, nil, nil, nil)
	_, ctx := ptesting.GenerateRepositoryWithoutConfig(t, nil, nil, nil)
	tmp := t.TempDir()

	cmd := &Ptar{}
	err := cmd.Parse(ctx, []string{"-plaintext", "-o", filepath.Join(tmp, "a.ptar"), "-k", srcRepo.Root()})
	require.ErrorContains(t, err, "plaintext")
}

func TestPtarExecuteAtSourceWithoutLocation(t *testing.T) {
	repo, ctx := ptesting.GenerateRepositoryWithoutConfig(t, nil, nil, nil)
	tmp := t.TempDir()
	out := filepath.Join(tmp, "a.ptar")

	ctx.Config = config.NewConfig()
	ctx.Config.Sources["noloc"] = map[string]string{"foo": "bar"}

	cmd := &Ptar{}
	require.NoError(t, cmd.Parse(ctx, []string{"-plaintext", "-o", out, "@noloc"}))
	status, err := cmd.Execute(ctx, repo)
	require.Equal(t, 1, status)
	require.ErrorContains(t, err, "could not resolve importer location")
}

func TestPtarExecuteBadImporterScheme(t *testing.T) {
	repo, ctx := ptesting.GenerateRepositoryWithoutConfig(t, nil, nil, nil)
	tmp := t.TempDir()

	cmd := &Ptar{}
	require.NoError(t, cmd.Parse(ctx, []string{"-plaintext", "-o", filepath.Join(tmp, "a.ptar"), "nosuchscheme://whatever"}))
	status, err := cmd.Execute(ctx, repo)
	require.Equal(t, 1, status)
	require.Error(t, err)
}

// If the -k kloset vanished between Parse and Execute, Execute reports it
// rather than producing a partial archive silently.
func TestPtarExecutePeerVanished(t *testing.T) {
	srcRepo, _ := ptesting.GenerateRepository(t, nil, nil, nil)
	dstRepo, ctx := ptesting.GenerateRepositoryWithoutConfig(t, nil, nil, nil)
	tmp := t.TempDir()

	cmd := &Ptar{}
	require.NoError(t, cmd.Parse(ctx, []string{"-plaintext", "-o", filepath.Join(tmp, "a.ptar"), "-k", srcRepo.Root()}))

	require.NoError(t, os.RemoveAll(srcRepo.Root()))

	status, err := cmd.Execute(ctx, dstRepo)
	require.Equal(t, 1, status)
	require.ErrorContains(t, err, "could not open source store")
}

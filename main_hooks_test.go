package main

import (
	"bytes"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	gosignify "github.com/PlakarKorp/go-signify"
	"github.com/PlakarKorp/pkg"
	"github.com/PlakarKorp/plakar/utils"
	"github.com/stretchr/testify/require"
)

// captureStderr runs fn with os.Stderr redirected and returns what it wrote.
func captureStderr(t *testing.T, fn func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	require.NoError(t, err)
	old := os.Stderr
	os.Stderr = w
	done := make(chan string)
	go func() {
		b, _ := io.ReadAll(r)
		done <- string(b)
	}()
	func() {
		defer func() { os.Stderr = old }()
		fn()
	}()
	w.Close()
	out := <-done
	r.Close()
	return out
}

// ---------- package manager hooks ----------

// A package that cannot be loaded is reported by name and version, and does
// not take the process down.
func TestPkgLoadHookReportsFailure(t *testing.T) {
	m := manifestWith("importer", "cov-broken-proto")
	m.Name = "brokenpkg"
	p := &pkg.Package{Name: "brokenpkg", Version: "v1.2.3"}

	out := captureStderr(t, func() {
		pkgloadhook(m, p, t.TempDir(), io.Discard)
	})
	require.Contains(t, out, "failed to load brokenpkg@v1.2.3")
}

func TestPkgUnloadHookReportsFailure(t *testing.T) {
	m := manifestWith("importer", "cov-never-registered-proto")
	m.Name = "ghostpkg"
	p := &pkg.Package{Name: "ghostpkg", Version: "v0.0.1"}

	out := captureStderr(t, func() {
		pkgunloadhook(m, p)
	})
	require.Contains(t, out, "failed to unload ghostpkg@v0.0.1")
}

func TestPkgPreloadHookUnknownConnectorTypeIsSkipped(t *testing.T) {
	m := manifestWith("frobnicator", "whatever")
	var err error
	out := captureStderr(t, func() {
		err = pkgpreloadhook(m)
	})
	require.NoError(t, err)
	require.Contains(t, out, "skipping unknown connector type: frobnicator")
}

// ---------- checkUpdate ----------

type cannedFeed string

func (c cannedFeed) RoundTrip(req *http.Request) (*http.Response, error) {
	return &http.Response{
		StatusCode: http.StatusOK,
		Body:       io.NopCloser(strings.NewReader(string(c))),
		Request:    req,
	}, nil
}

// pretendRelease makes utils.CheckUpdate believe it runs as release v1.0.0
// and feeds it the given atom entries instead of reaching the network.
func pretendRelease(t *testing.T, entries ...[2]string) {
	t.Helper()
	oldVersion, oldTransport := utils.VERSION, http.DefaultTransport
	t.Cleanup(func() { utils.VERSION, http.DefaultTransport = oldVersion, oldTransport })
	utils.VERSION = "v1.0.0"

	var sb strings.Builder
	sb.WriteString(`<feed xmlns="http://www.w3.org/2005/Atom"><title>t</title><id>t</id><updated>2026-01-01T00:00:00Z</updated>`)
	for _, e := range entries {
		sb.WriteString(`<entry><title>` + e[0] + `</title><id>` + e[0] + `</id><updated>2026-01-01T00:00:00Z</updated><content type="text">` + e[1] + `</content></entry>`)
	}
	sb.WriteString(`</feed>`)
	http.DefaultTransport = cannedFeed(sb.String())

	if v, ok := os.LookupEnv("DISABLE_SECURITY_CHECK"); ok {
		t.Setenv("DISABLE_SECURITY_CHECK", v)
		os.Unsetenv("DISABLE_SECURITY_CHECK")
	}
}

func TestCheckUpdateWarnsAboutSecurityAndReliability(t *testing.T) {
	pretendRelease(t, [2]string{"v1.1.0", "SECURITY and RELIABILITY fixes"})
	ctx := newTestCtx(t)

	out := captureStderr(t, func() { checkUpdate(ctx) })
	require.Contains(t, out, "WARNING: security and reliability concerns affect your current version")
	require.Contains(t, out, "please upgrade to v1.1.0 (+1 releases)")
}

func TestCheckUpdateWarnsAboutReliabilityOnly(t *testing.T) {
	pretendRelease(t, [2]string{"v1.1.0", "RELIABILITY"})
	ctx := newTestCtx(t)

	out := captureStderr(t, func() { checkUpdate(ctx) })
	require.Contains(t, out, "WARNING: reliability concerns")
	require.NotContains(t, out, "security")
}

func TestCheckUpdateSilentWithoutConcerns(t *testing.T) {
	pretendRelease(t, [2]string{"v1.1.0", "new features"})
	ctx := newTestCtx(t)

	out := captureStderr(t, func() { checkUpdate(ctx) })
	require.Empty(t, out)
}

func TestCheckUpdateDisabledByEnvironment(t *testing.T) {
	pretendRelease(t, [2]string{"v1.1.0", "SECURITY"})
	t.Setenv("DISABLE_SECURITY_CHECK", "1")
	ctx := newTestCtx(t)

	out := captureStderr(t, func() { checkUpdate(ctx) })
	require.Empty(t, out)
}

// ---------- setupPkgManager ----------

func TestSetupPkgManager(t *testing.T) {
	ctx := newTestCtx(t)
	defer ctx.Close()

	require.NoError(t, setupPkgManager(ctx, t.TempDir(), t.TempDir(), t.TempDir(), io.Discard))
	require.NotNil(t, ctx.GetPkgManager())
}

// A key under <configDir>/trust is trusted for the origins its scope file
// lists, and only for those.
func TestSetupPkgManagerTrustDir(t *testing.T) {
	ctx := newTestCtx(t)
	defer ctx.Close()

	pk, sk, err := gosignify.GenerateKey("mine")
	require.NoError(t, err)
	pub, err := pk.Marshal()
	require.NoError(t, err)

	trust := filepath.Join(t.TempDir(), "trust")
	require.NoError(t, os.MkdirAll(trust, 0700))
	require.NoError(t, os.WriteFile(filepath.Join(trust, "mine.pub"), pub, 0600))
	require.NoError(t, os.WriteFile(filepath.Join(trust, "mine.scope"), []byte("https://mine.example/\n"), 0600))

	require.NoError(t, setupPkgManager(ctx, filepath.Dir(trust), t.TempDir(), t.TempDir(), io.Discard))

	content := []byte("hello\n")
	sum, err := gosignify.ChecksumFile("pkg.ptar", bytes.NewReader(content))
	require.NoError(t, err)
	sig, err := sk.SignEmbedded([]byte(sum.String()+"\n"), "").Marshal()
	require.NoError(t, err)

	verifier := ctx.GetPkgVerifier()
	res, err := verifier.VerifyArtifact("https://mine.example/x/", "pkg.ptar", sig, bytes.NewReader(content))
	require.NoError(t, err)
	require.Equal(t, "mine", res.Key.Name)

	_, err = verifier.VerifyArtifact("https://plakar.io/dist/plugins/kloset/", "pkg.ptar", sig, bytes.NewReader(content))
	require.Error(t, err, "a user key must not be trusted outside its scope")
}

// A trust store the user configured but that cannot be read is fatal: going
// on with fewer keys would silently change what gets trusted.
func TestSetupPkgManagerUnreadableTrustStore(t *testing.T) {
	ctx := newTestCtx(t)
	defer ctx.Close()

	configDir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(configDir, "trust"), 0700))
	require.NoError(t, os.WriteFile(filepath.Join(configDir, "trust", "bad.pub"), []byte("not a key"), 0600))

	err := setupPkgManager(ctx, configDir, t.TempDir(), t.TempDir(), io.Discard)
	require.ErrorContains(t, err, "failed to load the package trust store")
	require.Nil(t, ctx.GetPkgManager())
}

func TestSetupPkgManagerUnusableDataDir(t *testing.T) {
	ctx := newTestCtx(t)
	defer ctx.Close()

	err := setupPkgManager(ctx, t.TempDir(), notADir(t), t.TempDir(), io.Discard)
	require.Error(t, err)
	require.Nil(t, ctx.GetPkgManager())
}

func TestProgName(t *testing.T) {
	saved := os.Args
	t.Cleanup(func() { os.Args = saved })

	os.Args = []string{"/usr/local/bin/plakar-custom", "ls"}
	require.Equal(t, "plakar-custom", progName())

	os.Args = nil
	require.Equal(t, "plakar", progName())
}

package utils

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// withVersion pretends the binary is a release build for the duration of
// the test, so that the update-check paths behind the "devel" short-circuit
// can be exercised.
func withVersion(t *testing.T, v string) {
	t.Helper()
	old := VERSION
	VERSION = v
	t.Cleanup(func() { VERSION = old })
}

// feedTransport serves a canned atom feed for every request and records
// the requests it saw.
type feedTransport struct {
	body string
	reqs []*http.Request
}

func (f *feedTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	f.reqs = append(f.reqs, req)
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"application/atom+xml"}},
		Body:       io.NopCloser(strings.NewReader(f.body)),
		Request:    req,
	}, nil
}

// withFeed routes CheckUpdate's HTTP client (which uses the default
// transport) to a canned feed so no network access happens.
func withFeed(t *testing.T, body string) *feedTransport {
	t.Helper()
	ft := &feedTransport{body: body}
	old := http.DefaultTransport
	http.DefaultTransport = ft
	t.Cleanup(func() { http.DefaultTransport = old })
	return ft
}

type feedEntry struct{ title, content string }

func atomFeed(entries ...feedEntry) string {
	var sb strings.Builder
	sb.WriteString(`<?xml version="1.0" encoding="utf-8"?>` + "\n")
	sb.WriteString(`<feed xmlns="http://www.w3.org/2005/Atom"><title>plakar releases</title><id>x</id><updated>2026-01-01T00:00:00Z</updated>`)
	for _, e := range entries {
		sb.WriteString(`<entry><title>` + e.title + `</title><id>` + e.title + `</id><updated>2026-01-01T00:00:00Z</updated>`)
		if e.content != "" {
			sb.WriteString(`<content type="text">` + e.content + `</content>`)
		}
		sb.WriteString(`</entry>`)
	}
	sb.WriteString(`</feed>`)
	return sb.String()
}

func TestShouldCheckUpdateReleaseBuildCookieLifecycle(t *testing.T) {
	withVersion(t, "v1.0.0")
	dir := t.TempDir()
	cookie := filepath.Join(dir, "last-update-check")

	require.True(t, shouldCheckUpdate(dir), "no cookie yet: must check")
	_, err := os.Stat(cookie)
	require.NoError(t, err, "a check must leave a cookie behind")

	require.False(t, shouldCheckUpdate(dir), "fresh cookie: must not check again within 24h")

	old := time.Now().Add(-25 * time.Hour)
	require.NoError(t, os.Chtimes(cookie, old, old))
	require.True(t, shouldCheckUpdate(dir), "stale cookie: must check again")
}

func TestShouldCheckUpdateUnwritableCacheDirStillChecks(t *testing.T) {
	withVersion(t, "v1.0.0")
	// The cache dir does not exist so the cookie cannot be created; the
	// check is best effort and must still go ahead without crashing.
	dir := filepath.Join(t.TempDir(), "missing")
	require.True(t, shouldCheckUpdate(dir))
}

func TestCheckUpdateDevelBuildSkipsNetwork(t *testing.T) {
	withVersion(t, "v1.0.0-devel.abc")
	ft := withFeed(t, atomFeed(feedEntry{"v9.0.0", "SECURITY"}))

	rus, err := CheckUpdate(t.TempDir())
	require.NoError(t, err)
	require.Equal(t, ReleaseUpdateSummary{}, rus)
	require.Empty(t, ft.reqs, "devel builds must not query the release feed")
}

func TestCheckUpdateRecentCookieSkipsNetwork(t *testing.T) {
	withVersion(t, "v1.0.0")
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "last-update-check"), nil, 0644))
	ft := withFeed(t, atomFeed(feedEntry{"v9.0.0", "SECURITY"}))

	rus, err := CheckUpdate(dir)
	require.NoError(t, err)
	require.Equal(t, ReleaseUpdateSummary{}, rus)
	require.Empty(t, ft.reqs)
}

func TestCheckUpdateCountsNewerReleasesAndFlags(t *testing.T) {
	withVersion(t, "v1.2.0")
	ft := withFeed(t, atomFeed(
		feedEntry{"v1.1.0", "SECURITY RELIABILITY"}, // older: ignored
		feedEntry{"v1.2.0", "SECURITY"},             // same: ignored
		feedEntry{"not-a-version", "SECURITY"},      // invalid: ignored
		feedEntry{"v1.2.1", "RELIABILITY fixes"},
	))

	rus, err := CheckUpdate(t.TempDir())
	require.NoError(t, err)
	require.Len(t, ft.reqs, 1)
	require.Equal(t, "https://plakar.io/releases/plakar/feed.atom", ft.reqs[0].URL.String())
	require.True(t, strings.HasPrefix(ft.reqs[0].Header.Get("User-Agent"), "plakar/v1.2.0 "))

	require.Equal(t, 1, rus.FoundCount)
	require.True(t, rus.ReliabilityFix)
	require.False(t, rus.SecurityFix, "only older/same/invalid releases mention SECURITY")
}

func TestCheckUpdateNoNewerRelease(t *testing.T) {
	withVersion(t, "v2.0.0")
	withFeed(t, atomFeed(feedEntry{"v1.9.0", "SECURITY"}, feedEntry{"v2.0.0", "RELIABILITY"}))

	rus, err := CheckUpdate(t.TempDir())
	require.NoError(t, err)
	require.Equal(t, ReleaseUpdateSummary{}, rus)
}

func TestCheckUpdateMalformedFeed(t *testing.T) {
	withVersion(t, "v1.0.0")
	withFeed(t, "this is not xml")

	_, err := CheckUpdate(t.TempDir())
	require.Error(t, err)
}

// A security fix in any release newer than the running one means the
// running version is affected, regardless of the order of the feed.
func TestCheckUpdateSecurityFixInNonLatestRelease(t *testing.T) {
	withVersion(t, "v1.0.0")
	withFeed(t, atomFeed(
		feedEntry{"v1.3.0", "features"},
		feedEntry{"v1.2.0", "SECURITY fix"},
	))

	rus, err := CheckUpdate(t.TempDir())
	require.NoError(t, err)
	require.Equal(t, 2, rus.FoundCount)
	require.True(t, rus.SecurityFix)
}

// main.checkUpdate prints "please upgrade to <Latest>", so Latest must name
// the newest release found.
func TestCheckUpdateReportsLatest(t *testing.T) {
	withVersion(t, "v1.0.0")
	withFeed(t, atomFeed(
		feedEntry{"v1.1.0", ""},
		feedEntry{"v1.3.0", ""},
		feedEntry{"v1.2.0", ""},
	))

	rus, err := CheckUpdate(t.TempDir())
	require.NoError(t, err)
	require.Equal(t, 3, rus.FoundCount)
	require.Equal(t, "v1.3.0", rus.Latest)
}

func TestCheckUpdateIgnoresPrereleases(t *testing.T) {
	withVersion(t, "v1.1.7")
	withFeed(t, atomFeed(
		feedEntry{"v1.2.0-beta.1", "SECURITY"},
		feedEntry{"v1.1.8", "RELIABILITY"},
	))

	rus, err := CheckUpdate(t.TempDir())
	require.NoError(t, err)
	require.Equal(t, ReleaseUpdateSummary{FoundCount: 1, Latest: "v1.1.8", ReliabilityFix: true}, rus)
}

func TestCheckPlaintext(t *testing.T) {
	os.Unsetenv("PLAKAR_INSECURE_PLAINTEXT")
	require.NoError(t, CheckPlaintext("fs:///repo", true), "encrypted repositories are always fine")
	require.Error(t, CheckPlaintext("fs:///repo", false), "plaintext requires explicit consent")

	t.Setenv("PLAKAR_INSECURE_PLAINTEXT", "")
	require.NoError(t, CheckPlaintext("fs:///repo", false), "presence of the variable is consent")
	require.NoError(t, CheckPlaintext("fs:///repo", true))
}

func TestReadPassphraseNotATerminal(t *testing.T) {
	r, w, err := os.Pipe()
	require.NoError(t, err)
	defer r.Close()
	defer w.Close()

	outR, outW, err := os.Pipe()
	require.NoError(t, err)
	defer outR.Close()

	_, err = readpassphrase(r, outW, "repository passphrase: ")
	require.Error(t, err, "a passphrase must not be read from a non-terminal")
	outW.Close()

	prompt, err := io.ReadAll(outR)
	require.NoError(t, err)
	require.Equal(t, "repository passphrase: ", string(prompt))
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

func TestYAMLEncode(t *testing.T) {
	var sb strings.Builder
	require.NoError(t, YAMLEncode(&sb, map[string]int{"a": 1}))
	require.Equal(t, "a: 1\n", sb.String())

	require.Error(t, YAMLEncode(failingWriter{}, map[string]int{"a": 1}))
}

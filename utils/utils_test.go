package utils

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"
)

func TestParseSnapshotID(t *testing.T) {
	// Test case: Snapshot ID with prefix and pattern
	id := "snapshot123:/path/to/file"
	prefix, pattern := ParseSnapshotID(id)
	require.Equal(t, "snapshot123", prefix)
	require.Equal(t, "/path/to/file", pattern)

	// Test case: Snapshot ID without pattern
	id = "snapshot123"
	prefix, pattern = ParseSnapshotID(id)
	require.Equal(t, "snapshot123", prefix)
	require.Equal(t, "", pattern)

	// Test case: Empty input
	id = ""
	prefix, pattern = ParseSnapshotID(id)
	require.Equal(t, "", prefix)
	require.Equal(t, "", pattern)

	// Test case: Pattern without leading slash on non-Windows systems
	if runtime.GOOS != "windows" {
		id = "snapshot123:path/to/file"
		prefix, pattern = ParseSnapshotID(id)
		require.Equal(t, "snapshot123", prefix)
		require.Equal(t, "/path/to/file", pattern)
	}
}

func TestGetVersion(t *testing.T) {
	// Use the VERSION constant from the package
	expectedVersion := VERSION

	// Call GetVersion and compare the result
	version := GetVersion()
	require.Equal(t, expectedVersion, version, "GetVersion should return the correct version string")
}

func TestIssafe(t *testing.T) {
	// Test case: Safe string (all printable characters)
	require.True(t, issafe("Hello, World!"))

	// Test case: Unsafe string (contains non-printable characters)
	require.False(t, issafe("Hello\x00World"))
	require.False(t, issafe("Hello\x1FWorld"))

	// Test case: Empty string
	require.True(t, issafe(""))
}

func TestSanitizeText(t *testing.T) {
	// Test case: Safe string (no changes expected)
	input := "Hello, World!"
	output := SanitizeText(input)
	require.Equal(t, input, output)

	// Test case: Unsafe string (non-printable characters replaced with '?')
	input = "Hello\x00World"
	expected := "Hello?World"
	output = SanitizeText(input)
	require.Equal(t, expected, output)

	// Test case: String with multiple unsafe characters
	input = "Hello\x00\x1FWorld"
	expected = "Hello??World"
	output = SanitizeText(input)
	require.Equal(t, expected, output)

	// Test case: Empty string
	input = ""
	output = SanitizeText(input)
	require.Equal(t, input, output)
}

func TestGetConfigDir(t *testing.T) {
	// Create a temporary directory for testing
	tempDir := t.TempDir()

	// Override the XDG_CONFIG_HOME/LocalAppData environment variable
	configEnv := "XDG_CONFIG_HOME"
	if runtime.GOOS == "windows" {
		configEnv = "LocalAppData"
	}
	originalXDGConfigHome := os.Getenv(configEnv)
	defer os.Setenv(configEnv, originalXDGConfigHome) // Restore the original value after the test
	os.Setenv(configEnv, tempDir)

	// Call GetConfigDir with a test app name
	appName := "testapp"
	configDir, err := GetConfigDir(appName)
	require.NoError(t, err)
	err = os.MkdirAll(configDir, 0700)
	require.NoError(t, err)

	// Verify that the config directory is inside the temporary directory
	expectedDir := filepath.Join(tempDir, appName)
	require.Equal(t, expectedDir, configDir)

	// Verify that the directory was created
	_, err = os.Stat(configDir)
	require.NoError(t, err)
	require.True(t, filepath.IsAbs(configDir), "Config directory should be an absolute path")
}

func TestGetCacheDir(t *testing.T) {
	// Create a temporary directory for testing
	tempDir := t.TempDir()

	// Override the XDG_CACHE_HOME/LocalAppData environment variable
	cacheEnv := "XDG_CACHE_HOME"
	if runtime.GOOS == "windows" {
		cacheEnv = "LocalAppData"
	}
	originalXDGCacheHome := os.Getenv(cacheEnv)
	defer os.Setenv(cacheEnv, originalXDGCacheHome) // Restore the original value after the test
	os.Setenv(cacheEnv, tempDir)

	// Call GetCacheDir with a test app name
	appName := "testapp"
	cacheDir, err := GetCacheDir(appName)
	require.NoError(t, err)
	err = os.MkdirAll(cacheDir, 0700)
	require.NoError(t, err)

	// Verify that the cache directory is inside the temporary directory
	expectedDir := filepath.Join(tempDir, appName)
	require.Equal(t, expectedDir, cacheDir)

	// Verify that the directory was created
	_, err = os.Stat(cacheDir)
	require.NoError(t, err)
	require.True(t, filepath.IsAbs(cacheDir), "Cache directory should be an absolute path")
}

func TestIsLoopbackHost(t *testing.T) {
	tests := []struct {
		host string
		want bool
	}{
		{"localhost", true},
		{"LOCALHOST", true},
		{"127.0.0.1", true},
		{"127.1.2.3", true},
		{"::1", true},
		{"", false},
		{"0.0.0.0", false},
		{"::", false},
		{"192.0.2.1", false},
		{"example.com", false},
	}
	for _, tt := range tests {
		t.Run(tt.host, func(t *testing.T) {
			require.Equal(t, tt.want, IsLoopbackHost(t.Context(), tt.host))
		})
	}
}

// roundTripFunc lets a plain function stand in as an http.RoundTripper.
type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func withTransport(t *testing.T, rt http.RoundTripper) {
	t.Helper()
	old := http.DefaultTransport
	http.DefaultTransport = rt
	t.Cleanup(func() { http.DefaultTransport = old })
}

// The feed is asked for before the command runs, so a peer that accepts
// the request and then says nothing must not block it indefinitely.
func TestCheckUpdateGivesUpOnSilentFeed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		withVersion(t, "v1.0.0")
		withTransport(t, roundTripFunc(func(req *http.Request) (*http.Response, error) {
			<-req.Context().Done()
			return nil, req.Context().Err()
		}))

		started := time.Now()
		_, err := CheckUpdate(t.TempDir())
		require.Error(t, err)
		require.LessOrEqual(t, time.Since(started), updateCheckTimeout)
	})
}

// stalledBody is a response body that yields no data for as long as the
// request is still wanted.
type stalledBody struct{ ctx context.Context }

func (b stalledBody) Read([]byte) (int, error) {
	<-b.ctx.Done()
	return 0, b.ctx.Err()
}

func (b stalledBody) Close() error { return nil }

// Likewise when the response headers come through but the feed never does.
func TestCheckUpdateGivesUpOnStalledFeed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		withVersion(t, "v1.0.0")
		withTransport(t, roundTripFunc(func(req *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: http.StatusOK, Body: stalledBody{req.Context()}, Request: req}, nil
		}))

		started := time.Now()
		_, err := CheckUpdate(t.TempDir())
		require.Error(t, err)
		require.LessOrEqual(t, time.Since(started), updateCheckTimeout)
	})
}

// oversizedFeed opens like a valid feed and then keeps producing entries
// up to 16 times the size that is accepted, recording how many bytes were
// taken from it.
type oversizedFeed struct{ read int }

func (f *oversizedFeed) Read(p []byte) (int, error) {
	if f.read > 16*updateFeedMaxSize {
		return 0, io.EOF
	}
	chunk := "<entry><title>v9.9.9</title></entry>"
	if f.read == 0 {
		chunk = `<feed xmlns="http://www.w3.org/2005/Atom">`
	}
	n := copy(p, chunk)
	f.read += n
	return n, nil
}

func TestCheckUpdateBoundsFeedSize(t *testing.T) {
	withVersion(t, "v1.0.0")
	feed := &oversizedFeed{}
	withTransport(t, roundTripFunc(func(req *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(feed), Request: req}, nil
	}))

	_, err := CheckUpdate(t.TempDir())
	require.Error(t, err, "a feed cut off at the limit must be rejected")
	require.LessOrEqual(t, feed.read, updateFeedMaxSize)
}

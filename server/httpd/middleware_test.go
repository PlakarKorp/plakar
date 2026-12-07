package httpd

import (
	"bytes"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// captureLog redirects the standard logger for the duration of the test.
func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	flags := log.Flags()
	log.SetOutput(&buf)
	log.SetFlags(0)
	t.Cleanup(func() {
		log.SetOutput(os.Stderr)
		log.SetFlags(flags)
	})
	return &buf
}

func TestLogging_RecordsExplicitStatus(t *testing.T) {
	buf := captureLog(t)

	h := Logging(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTeapot)
		_, _ = w.Write([]byte("short and stout"))
	}))

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/resources/states/abc", nil))

	// The wrapped writer forwards status and body unchanged.
	require.Equal(t, http.StatusTeapot, rec.Code)
	require.Equal(t, "short and stout", rec.Body.String())

	line := buf.String()
	require.True(t, strings.HasPrefix(line, "418 PUT /resources/states/abc "),
		"log line should start with status, method and path, got %q", line)
}

func TestLogging_DefaultsTo200WhenHandlerOnlyWrites(t *testing.T) {
	buf := captureLog(t)

	h := Logging(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

	require.Equal(t, http.StatusOK, rec.Code)
	require.True(t, strings.HasPrefix(buf.String(), "200 GET / "), "got %q", buf.String())
}

func TestLogging_RecordsErrorStatusFromMux(t *testing.T) {
	buf := captureLog(t)

	h := Logging(Mux(&fakeStore{}, false))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/resources/bogus", nil))

	require.Equal(t, http.StatusBadRequest, rec.Code)
	require.True(t, strings.HasPrefix(buf.String(), "400 GET /resources/bogus "), "got %q", buf.String())
}

func TestAuth_EmptyTokenDisablesAuth(t *testing.T) {
	called := false
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.WriteHeader(http.StatusNoContent)
	})

	h := Auth("", next)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil)) // no Authorization header

	require.True(t, called, "with no token configured every request is let through")
	require.Equal(t, http.StatusNoContent, rec.Code)
}

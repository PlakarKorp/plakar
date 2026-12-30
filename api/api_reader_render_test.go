package api

import (
	"bytes"
	"net/http"
	"strings"
	"testing"

	ptesting "github.com/PlakarKorp/plakar/testing"
	"github.com/stretchr/testify/require"
)

// TestSnapshotReaderRenderingIsSafe: file content rendered as html never
// reaches the page as markup, and every rendering is sandboxed.
func TestSnapshotReaderRenderingIsSafe(t *testing.T) {
	const payload = `<script>alert("x")</script>`
	big := strings.Repeat("a", 64<<10) + payload // above the highlighting limit

	repo, ctx := ptesting.GenerateRepository(t, bytes.NewBuffer(nil), bytes.NewBuffer(nil), nil)
	snap := ptesting.GenerateSnapshot(t, repo, []ptesting.MockFile{
		ptesting.NewMockFile("evil.html", 0644, payload),
		ptesting.NewMockFile("big.go", 0644, big),
		ptesting.NewMockFile("main.go", 0644, "package main\n\nfunc main() {}\n"),
	})
	defer snap.Close()

	mux := http.NewServeMux()
	SetupRoutes(mux, repo, ctx, "", true)
	base := "/api/snapshot/reader/" + snapid(snap) + ":"

	for _, render := range []string{"auto", "text", "text_styled", "code"} {
		t.Run("headers "+render, func(t *testing.T) {
			w := get(t, mux, base+"/evil.html?render="+render)
			require.Equal(t, http.StatusOK, w.Code)
			require.Equal(t, "sandbox", w.Header().Get("Content-Security-Policy"))
			require.Equal(t, "nosniff", w.Header().Get("X-Content-Type-Options"))
			require.Empty(t, w.Header().Get("Content-Disposition"), "inline unless download=true")
		})
	}

	t.Run("text_styled escapes", func(t *testing.T) {
		w := get(t, mux, base+"/evil.html?render=text_styled")
		require.Equal(t, http.StatusOK, w.Code)
		require.Equal(t, "text/html; charset=utf-8", w.Header().Get("Content-Type"))
		require.NotContains(t, w.Body.String(), payload)
		require.Contains(t, w.Body.String(), "&lt;script&gt;")
		require.True(t, strings.HasSuffix(w.Body.String(), "</pre></body></html>"))
	})

	t.Run("code escapes", func(t *testing.T) {
		w := get(t, mux, base+"/evil.html?render=code")
		require.Equal(t, http.StatusOK, w.Code)
		require.Equal(t, "text/html; charset=utf-8", w.Header().Get("Content-Type"))
		require.NotContains(t, w.Body.String(), payload)
		require.Contains(t, w.Body.String(), "&lt;")
	})

	t.Run("code highlights source", func(t *testing.T) {
		w := get(t, mux, base+"/main.go?render=code")
		require.Equal(t, http.StatusOK, w.Code)
		body := w.Body.String()
		require.True(t, strings.HasPrefix(body, "<!DOCTYPE html>"))
		require.Contains(t, body, "<span", "the go lexer produced tokens")
		require.Contains(t, body, "main")
	})

	t.Run("code falls back to plain styled text for large files", func(t *testing.T) {
		w := get(t, mux, base+"/big.go?render=code")
		require.Equal(t, http.StatusOK, w.Code)
		body := w.Body.String()
		require.Contains(t, body, "<pre>")
		require.NotContains(t, body, "<span", "no highlighting above 64 KiB")
		require.NotContains(t, body, payload)
		require.True(t, strings.HasSuffix(body, "&lt;script&gt;alert(&#34;x&#34;)&lt;/script&gt;</pre></body></html>"))
	})

	t.Run("download names the file", func(t *testing.T) {
		w := get(t, mux, base+"/main.go?download=true&render=text")
		require.Equal(t, http.StatusOK, w.Code)
		require.Equal(t, `attachment; filename="main.go"`, w.Header().Get("Content-Disposition"))
		require.Equal(t, "package main\n\nfunc main() {}\n", w.Body.String())
	})

	t.Run("bad snapshot path is a 400", func(t *testing.T) {
		w := get(t, mux, "/api/snapshot/reader/not-hex:/main.go")
		require.Equal(t, http.StatusBadRequest, w.Code, "body=%s", w.Body.String())
	})
}

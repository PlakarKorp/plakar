package api

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/PlakarKorp/kloset/caching"
	"github.com/PlakarKorp/kloset/connectors/storage"
	"github.com/PlakarKorp/kloset/logging"
	"github.com/PlakarKorp/kloset/objects"
	"github.com/PlakarKorp/kloset/repository"
	"github.com/PlakarKorp/kloset/snapshot"
	"github.com/PlakarKorp/kloset/snapshot/header"
	"github.com/PlakarKorp/pkg"
	"github.com/PlakarKorp/plakar/appcontext"
	"github.com/PlakarKorp/plakar/cached"
	ptesting "github.com/PlakarKorp/plakar/testing"
	"github.com/stretchr/testify/require"
)

// server builds a real repository with a richer snapshot than newAPIServer
// (nested dirs, multiple files) and wires SetupRoutes with norefresh=true.
// Distinct name to avoid clashing with the team's newAPIServer helper.
func server(t *testing.T, token string) (*http.ServeMux, *repository.Repository, *snapshot.Snapshot, *appcontext.AppContext) {
	t.Helper()
	repo, ctx := ptesting.GenerateRepository(t, bytes.NewBuffer(nil), bytes.NewBuffer(nil), nil)
	snap := ptesting.GenerateSnapshot(t, repo, []ptesting.MockFile{
		ptesting.NewMockDir("subdir"),
		ptesting.NewMockFile("subdir/dummy.txt", 0644, "hello dummy"),
		ptesting.NewMockFile("subdir/foo.txt", 0644, "hello foo"),
		ptesting.NewMockFile("subdir/noext", 0644, "hello noext"),
		ptesting.NewMockDir("subdir/nested"),
		ptesting.NewMockFile("subdir/nested/deep.txt", 0644, "deep content"),
		ptesting.NewMockFile("top.txt", 0644, "top level"),
	})
	mux := http.NewServeMux()
	SetupRoutes(mux, repo, ctx, token, true /* norefresh */)
	return mux, repo, snap, ctx
}

func get(t *testing.T, h http.Handler, url string) *httptest.ResponseRecorder {
	t.Helper()
	req, err := http.NewRequest("GET", url, nil)
	require.NoError(t, err)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

func snapid(snap *snapshot.Snapshot) string {
	id := snap.Header.GetIndexID()
	return hex.EncodeToString(id[:])
}

// signReader posts to the sign endpoint (auth via Bearer token) and returns the
// JWT signature for a snapshot path.
func signReader(t *testing.T, mux *http.ServeMux, token, snapPath string) string {
	t.Helper()
	req, _ := http.NewRequest("POST", "/api/snapshot/reader-sign-url/"+snapPath, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code, "body=%s", w.Body.String())
	var resp struct {
		Item struct {
			Signature string `json:"signature"`
		} `json:"item"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	require.NotEmpty(t, resp.Item.Signature)
	return resp.Item.Signature
}

// attachPkgManager installs a real (but empty, hermetic) pkg.Manager onto ctx so
// the integration/uninstall handlers have a backend that resolves locally
// against an empty temp directory without touching the network.
func attachPkgManager(t *testing.T, ctx *appcontext.AppContext) {
	t.Helper()
	dir := t.TempDir()
	backend, err := pkg.NewFlatBackend(ctx.GetInner(),
		filepath.Join(dir, "plugins"), filepath.Join(dir, "cache"), &pkg.FlatBackendOptions{})
	require.NoError(t, err)
	mgr, err := pkg.New(backend, &pkg.Options{})
	require.NoError(t, err)
	ctx.SetPkgManager(mgr)
}

// openAsUI opens the store of repo the way main.go does for plakar ui: with
// a cache directory of its own, whose caches the given constructor opens,
// and a local state that only cached rebuilds.
func openAsUI(t *testing.T, repo *repository.Repository, caches func(dir string) caching.Constructor) (*repository.Repository, *appcontext.AppContext) {
	t.Helper()

	// t.TempDir is too long a path for the socket of cached.
	cacheDir, err := os.MkdirTemp("", "ui_cache")
	require.NoError(t, err)
	t.Cleanup(func() { os.RemoveAll(cacheDir) })

	ctx := appcontext.NewAppContext()
	ctx.CacheDir = cacheDir
	ctx.SetCache(caching.NewManager(caches(cacheDir)))
	ctx.SetLogger(logging.NewLogger(io.Discard, io.Discard))
	ctx.StoreConfig = map[string]string{"location": "fs://" + repo.Root()}

	store, config, err := storage.Open(ctx.GetInner(), ctx.StoreConfig)
	require.NoError(t, err)
	t.Cleanup(func() { store.Close(ctx) })
	opened, err := repository.NewNoRebuild(ctx.GetInner(), nil, store, config, true)
	require.NoError(t, err)
	t.Cleanup(func() { opened.Close() })

	ptesting.StartCached(t, ctx)
	_, err = cached.RebuildStateFromStore(ctx, opened.Configuration().RepositoryID, ctx.StoreConfig, false)
	require.NoError(t, err)

	return opened, ctx
}

// indexOver is a snapshot index over hand-built headers, for what a
// generated snapshot cannot record. A nil header is a snapshot that cannot
// be read.
func indexOver(headers ...*header.Header) *snapshotIndex {
	fake := newFakeSnapshots(len(headers))
	idx := fake.index()
	idx.loader = func() headerLoader {
		return func(id objects.MAC) (*header.Header, error) {
			return headers[slices.Index(fake.ids, id)], nil
		}
	}
	return idx
}

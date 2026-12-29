package http

import (
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "github.com/PlakarKorp/integrations/fs/exporter"
	"github.com/PlakarKorp/kloset/locate"
	"github.com/PlakarKorp/kloset/repository"
	"github.com/PlakarKorp/plakar/appcontext"
	"github.com/PlakarKorp/plakar/cached"
	ptesting "github.com/PlakarKorp/plakar/testing"
	"github.com/PlakarKorp/plakar/utils"
	"github.com/stretchr/testify/require"
	"github.com/vmihailenco/msgpack/v5"
)

// fakeCached stands in for the cached daemon on ctx.CacheDir/cached.sock so
// that the index handler's RebuildStateFromStore call never spawns a real
// daemon. It performs the version handshake, reads the request and then
// answers with success or with replyErr.
func fakeCached(t *testing.T, ctx *appcontext.AppContext, replyErr string) {
	t.Helper()

	dir := t.TempDir()
	if len(dir) > 80 { // unix socket paths are limited to ~104 bytes
		var err error
		dir, err = os.MkdirTemp("/tmp", "pkc")
		require.NoError(t, err)
		t.Cleanup(func() { os.RemoveAll(dir) })
	}
	ctx.CacheDir = dir

	l, err := net.Listen("unix", filepath.Join(dir, "cached.sock"))
	require.NoError(t, err)
	t.Cleanup(func() { l.Close() })

	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				dec := msgpack.NewDecoder(c)
				enc := msgpack.NewEncoder(c)
				var vers []byte
				if dec.Decode(&vers) != nil {
					return
				}
				if enc.Encode([]byte(utils.GetVersion())) != nil {
					return
				}
				var req cached.RequestPkt
				if dec.Decode(&req) != nil {
					return
				}
				if replyErr != "" {
					enc.Encode(&cached.ResponsePkt{Err: replyErr, ExitCode: 1})
					return
				}
				enc.Encode(&cached.ResponsePkt{})
			}(conn)
		}
	}()
}

func startHTTP(t *testing.T, ctx *appcontext.AppContext, repo *repository.Repository, opts ...locate.Option) string {
	t.Helper()
	addr := freePort(t)
	type result struct {
		status int
		err    error
	}
	done := make(chan result, 1)
	go func() {
		status, err := ExecuteHTTP(ctx, repo, "http://"+addr, locate.NewDefaultLocateOptions(opts...), nil, "")
		done <- result{status, err}
	}()
	t.Cleanup(func() {
		ctx.GetInner().Cancel(nil)
		select {
		case res := <-done:
			require.NoError(t, res.err)
			require.Equal(t, 0, res.status)
		case <-time.After(8 * time.Second):
			t.Error("ExecuteHTTP did not return after context cancellation")
		}
	})

	base := "http://" + addr
	require.Eventually(t, func() bool {
		c, err := net.Dial("tcp", addr)
		if err != nil {
			return false
		}
		c.Close()
		return true
	}, 5*time.Second, 25*time.Millisecond)
	return base
}

func get(t *testing.T, url string) (int, string) {
	t.Helper()
	resp, err := http.Get(url)
	require.NoError(t, err)
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return resp.StatusCode, string(b)
}

func TestExecuteHTTPIndexListsSnapshots(t *testing.T) {
	repo, ctx := ptesting.GenerateRepository(t, nil, nil, nil)
	snap1 := ptesting.GenerateSnapshot(t, repo, []ptesting.MockFile{
		ptesting.NewMockFile("a.txt", 0644, "a"),
	})
	id1 := snap1.Header.Identifier
	snap1.Close()
	snap2 := ptesting.GenerateSnapshot(t, repo, []ptesting.MockFile{
		ptesting.NewMockFile("b.txt", 0644, "b"),
	})
	id2 := snap2.Header.Identifier
	snap2.Close()

	fakeCached(t, ctx, "")
	base := startHTTP(t, ctx, repo)

	status, body := get(t, base+"/")
	require.Equal(t, http.StatusOK, status)
	require.True(t, strings.HasPrefix(body, "<!doctype html>"), body)
	for _, id := range [][32]byte{id1, id2} {
		link := fmt.Sprintf("<a href=\"/%x/\">%x</a>", id, id[:4])
		require.Contains(t, body, link)
	}

	// entries are sorted by snapshot identifier
	first, second := id1, id2
	if hex.EncodeToString(first[:]) > hex.EncodeToString(second[:]) {
		first, second = second, first
	}
	require.Less(t,
		strings.Index(body, hex.EncodeToString(first[:])),
		strings.Index(body, hex.EncodeToString(second[:])))
}

func TestExecuteHTTPIndexRebuildFailure(t *testing.T) {
	repo, ctx := ptesting.GenerateRepository(t, nil, nil, nil)
	fakeCached(t, ctx, "nope")
	base := startHTTP(t, ctx, repo)

	status, body := get(t, base+"/")
	require.Equal(t, http.StatusInternalServerError, status)
	require.Contains(t, body, "failed to build candidate snapshot list")
}

func TestExecuteHTTPServesFileFromSnapshot(t *testing.T) {
	repo, ctx := ptesting.GenerateRepository(t, nil, nil, nil)
	snap := ptesting.GenerateSnapshot(t, repo, []ptesting.MockFile{
		ptesting.NewMockDir("subdir"),
		ptesting.NewMockFile("subdir/hello.txt", 0644, "served-from-snapshot"),
	})
	id := snap.Header.Identifier
	dir := snap.Header.GetSource(0).Importer.Directory
	snap.Close()

	fakeCached(t, ctx, "")
	base := startHTTP(t, ctx, repo)

	status, body := get(t, base+"/"+hex.EncodeToString(id[:])+dir+"/subdir/hello.txt")
	require.Equal(t, http.StatusOK, status)
	require.Equal(t, "served-from-snapshot", body)
}

func TestExecuteHTTPUnknownSnapshot(t *testing.T) {
	repo, ctx := ptesting.GenerateRepository(t, nil, nil, nil)
	fakeCached(t, ctx, "")
	base := startHTTP(t, ctx, repo)

	status, _ := get(t, base+"/"+strings.Repeat("ab", 32)+"/")
	require.Equal(t, http.StatusNotFound, status)
}

// The locate options apply to the snapshot named in the URL, not only to the
// index.
func TestExecuteHTTPUnselectedSnapshot(t *testing.T) {
	repo, ctx := ptesting.GenerateRepository(t, nil, nil, nil)
	var urls []string
	for range 2 {
		snap := ptesting.GenerateSnapshot(t, repo, []ptesting.MockFile{
			ptesting.NewMockFile("hello.txt", 0644, "hello"),
		})
		urls = append(urls, fmt.Sprintf("/%x%s/hello.txt", snap.Header.Identifier, snap.Header.GetSource(0).Importer.Directory))
		snap.Close()
	}

	fakeCached(t, ctx, "")
	base := startHTTP(t, ctx, repo, locate.WithLatest(true))

	status, _ := get(t, base+urls[0])
	require.Equal(t, http.StatusNotFound, status)

	status, body := get(t, base+urls[1])
	require.Equal(t, http.StatusOK, status)
	require.Equal(t, "hello", body)
}

// The data of a removed snapshot is still in the repository, but the mount
// must not serve it. The index refreshes the list, so once it is requested the
// removal shows without waiting for rebuildInterval.
func TestExecuteHTTPRemovedSnapshot(t *testing.T) {
	repo, ctx := ptesting.GenerateRepository(t, nil, nil, nil)
	snap := ptesting.GenerateSnapshot(t, repo, []ptesting.MockFile{
		ptesting.NewMockFile("hello.txt", 0644, "hello"),
	})
	id := snap.Header.Identifier
	url := fmt.Sprintf("/%x%s/hello.txt", id, snap.Header.GetSource(0).Importer.Directory)
	snap.Close()

	ctx.StoreConfig = map[string]string{"location": "fs://" + repo.Root()}
	ptesting.StartCached(t, ctx)
	base := startHTTP(t, ctx, repo)

	status, body := get(t, base+url)
	require.Equal(t, http.StatusOK, status)
	require.Equal(t, "hello", body)

	require.NoError(t, repo.DeleteSnapshot(id))

	status, body = get(t, base+"/")
	require.Equal(t, http.StatusOK, status)
	require.NotContains(t, body, hex.EncodeToString(id[:]))

	status, _ = get(t, base+url)
	require.Equal(t, http.StatusNotFound, status)
}

package mount

import (
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/http"
	"testing"
	"time"

	_ "github.com/PlakarKorp/integrations/fs/exporter"
	"github.com/PlakarKorp/kloset/repository"
	"github.com/PlakarKorp/plakar/appcontext"
	ptesting "github.com/PlakarKorp/plakar/testing"
	"github.com/stretchr/testify/require"
)

func freeAddr(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer l.Close()
	return l.Addr().String()
}

const testToken = "test-token"

// runHTTPMount parses and executes `mount -to http://ADDR <snapshotPath>` in
// the background, with PLAKAR_MOUNT_TOKEN set to testToken, and returns the
// base URL once the server accepts connections. The server is shut down (and its exit status checked) when
// the test ends.
func runHTTPMount(t *testing.T, ctx *appcontext.AppContext, repo *repository.Repository, snapshotPath string) string {
	t.Helper()
	addr := freeAddr(t)
	t.Setenv("PLAKAR_MOUNT_TOKEN", testToken)

	cmd := &Mount{}
	require.NoError(t, cmd.Parse(ctx, []string{"-to", "http://" + addr, snapshotPath}))

	type result struct {
		status int
		err    error
	}
	done := make(chan result, 1)
	go func() {
		status, err := cmd.Execute(ctx, repo)
		done <- result{status, err}
	}()
	t.Cleanup(func() {
		ctx.GetInner().Cancel(nil)
		select {
		case res := <-done:
			require.NoError(t, res.err)
			require.Equal(t, 0, res.status)
		case <-time.After(8 * time.Second):
			t.Error("mount did not return after context cancellation")
		}
	})

	require.Eventually(t, func() bool {
		c, err := net.Dial("tcp", addr)
		if err != nil {
			return false
		}
		c.Close()
		return true
	}, 5*time.Second, 25*time.Millisecond)
	return "http://" + addr
}

// httpGet fetches url, authenticated with token unless it is empty.
func httpGet(t *testing.T, url, token string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, url, nil)
	require.NoError(t, err)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return resp.StatusCode, string(b)
}

func mountFixture(t *testing.T) (*repository.Repository, *appcontext.AppContext, string, string) {
	repo, ctx := ptesting.GenerateRepository(t, nil, nil, nil)
	snap := ptesting.GenerateSnapshot(t, repo, []ptesting.MockFile{
		ptesting.NewMockDir("subdir"),
		ptesting.NewMockFile("subdir/hello.txt", 0644, "hello world"),
		ptesting.NewMockFile("top.txt", 0644, "top"),
	})
	t.Cleanup(func() { snap.Close() })
	id := snap.Header.Identifier
	return repo, ctx, hex.EncodeToString(id[:4]), snap.Header.GetSource(0).Importer.Directory
}

func TestMountExecuteHTTPChrootedToSubdir(t *testing.T) {
	repo, ctx, prefix, _ := mountFixture(t)

	// A relative path is resolved under the importer root, and the HTTP
	// server is chrooted to it.
	base := runHTTPMount(t, ctx, repo, prefix+":subdir")

	status, _ := httpGet(t, base+"/hello.txt", "")
	require.Equal(t, http.StatusUnauthorized, status)
	status, _ = httpGet(t, base+"/hello.txt", "wrong")
	require.Equal(t, http.StatusUnauthorized, status)

	status, body := httpGet(t, base+"/hello.txt", testToken)
	require.Equal(t, http.StatusOK, status)
	require.Equal(t, "hello world", body)

	// files outside the chroot are not reachable
	status, _ = httpGet(t, base+"/top.txt", testToken)
	require.Equal(t, http.StatusNotFound, status)
}

func TestMountExecuteHTTPSnapshotRoot(t *testing.T) {
	repo, ctx, prefix, importerDir := mountFixture(t)

	// "/" mounts the whole snapshot filesystem: files are reachable under
	// their absolute snapshot path.
	base := runHTTPMount(t, ctx, repo, prefix+":/")

	status, body := httpGet(t, base+importerDir+"/subdir/hello.txt", testToken)
	require.Equal(t, http.StatusOK, status)
	require.Equal(t, "hello world", body)
}

func TestMountExecuteHTTPSnapshotIDOnly(t *testing.T) {
	repo, ctx, prefix, _ := mountFixture(t)

	// Without a path, the snapshot is mounted at its importer root.
	base := runHTTPMount(t, ctx, repo, prefix)

	status, body := httpGet(t, base+"/top.txt", testToken)
	require.Equal(t, http.StatusOK, status)
	require.Equal(t, "top", body)
	status, body = httpGet(t, fmt.Sprintf("%s/subdir/hello.txt", base), testToken)
	require.Equal(t, http.StatusOK, status)
	require.Equal(t, "hello world", body)
}

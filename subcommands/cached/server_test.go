package cached

import (
	"bytes"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	bfs "github.com/PlakarKorp/integrations/fs/storage"
	"github.com/PlakarKorp/kloset/caching"
	"github.com/PlakarKorp/kloset/connectors/storage"
	"github.com/PlakarKorp/kloset/encryption"
	"github.com/PlakarKorp/kloset/hashing"
	"github.com/PlakarKorp/kloset/objects"
	"github.com/PlakarKorp/kloset/repository"
	"github.com/PlakarKorp/kloset/resources"
	"github.com/PlakarKorp/kloset/versioning"
	"github.com/PlakarKorp/plakar/appcontext"
	"github.com/PlakarKorp/plakar/cached"
	"github.com/PlakarKorp/plakar/exitcodes"
	"github.com/PlakarKorp/plakar/utils"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/vmihailenco/msgpack/v5"
)

// lockedBuffer is a goroutine-safe log sink: the server logs from its
// connection goroutines while the test reads.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// testRepo is an on-disk fs repository that cached can be asked to rebuild.
type testRepo struct {
	location string
	cacheID  uuid.UUID
	secret   []byte
}

func createTestRepo(t *testing.T, ctx *appcontext.AppContext, passphrase []byte) *testRepo {
	t.Helper()
	return createTestRepoWithID(t, ctx, passphrase, uuid.New())
}

func createTestRepoWithID(t *testing.T, ctx *appcontext.AppContext, passphrase []byte, repositoryID uuid.UUID) *testRepo {
	t.Helper()

	root, err := os.MkdirTemp("", "cr")
	require.NoError(t, err)
	t.Cleanup(func() { os.RemoveAll(root) })
	location := filepath.Join(root, "repo")

	store, err := bfs.NewStore(ctx, "fs", map[string]string{"location": "fs://" + location})
	require.NoError(t, err)

	config := storage.NewConfiguration()
	config.RepositoryID = repositoryID
	hasher := hashing.GetHasher(hashing.DEFAULT_HASHING_ALGORITHM)

	var key []byte
	if passphrase != nil {
		key, err = encryption.DeriveKey(config.Encryption.KDFParams, passphrase)
		require.NoError(t, err)
		canary, err := encryption.DeriveCanary(config.Encryption, key)
		require.NoError(t, err)
		config.Encryption.Canary = canary
		hasher = hashing.GetMACHasher(storage.DEFAULT_HASHING_ALGORITHM, key)
	} else {
		config.Encryption = nil
	}

	serialized, err := config.ToBytes()
	require.NoError(t, err)
	rd, err := storage.Serialize(hasher, resources.RT_CONFIG,
		versioning.GetCurrentVersion(resources.RT_CONFIG), bytes.NewReader(serialized))
	require.NoError(t, err)
	wrapped, err := io.ReadAll(rd)
	require.NoError(t, err)
	require.NoError(t, store.Create(ctx, wrapped))

	// Opened in a context of its own, not to create the cache the tests look for.
	repo, err := repository.New(newCachedCtx(t).GetInner(), key, store, wrapped)
	require.NoError(t, err)
	defer repo.Close()

	return &testRepo{location: location, cacheID: repo.CacheID(), secret: key}
}

func (r *testRepo) stateDB(ctx *appcontext.AppContext) string {
	return filepath.Join(ctx.CacheDir, caching.CACHE_VERSION, "store", r.cacheID.String(), "state.db")
}

// startServer runs ListenAndServe on a short socket and returns once it
// accepts connections. The server is stopped by cancelling ctx at cleanup.
func startServer(t *testing.T) (*Cached, *appcontext.AppContext, *lockedBuffer) {
	t.Helper()

	ctx := newCachedCtx(t)
	ctx.ConfigDir = t.TempDir()
	logs := &lockedBuffer{}
	ctx.GetLogger().SetOutput(logs)
	ctx.GetLogger().EnableInfo()

	cmd := &Cached{
		socketPath:  shortSocket(t),
		teardown:    time.Hour,
		jobQueue:    make(map[uuid.UUID]chan jobReq),
		runningJobs: make(chan int),
	}

	done := make(chan error, 1)
	go func() { done <- cmd.ListenAndServe(ctx) }()
	t.Cleanup(func() {
		ctx.GetInner().Cancel(nil)
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("server did not stop after cancellation")
		}
	})

	require.Eventually(t, func() bool {
		c, err := net.Dial("unix", cmd.socketPath)
		if err != nil {
			return false
		}
		c.Close()
		return true
	}, 5*time.Second, 5*time.Millisecond)

	return cmd, ctx, logs
}

// dialAndHandshake performs the version handshake and returns the codec.
func dialAndHandshake(t *testing.T, sock string) (net.Conn, *msgpack.Encoder, *msgpack.Decoder) {
	t.Helper()

	conn, err := net.Dial("unix", sock)
	require.NoError(t, err)
	t.Cleanup(func() { conn.Close() })
	require.NoError(t, conn.SetDeadline(time.Now().Add(30*time.Second)))

	enc := msgpack.NewEncoder(conn)
	dec := msgpack.NewDecoder(conn)

	require.NoError(t, enc.Encode([]byte("client-version")))
	var serverVers []byte
	require.NoError(t, dec.Decode(&serverVers))
	require.Equal(t, utils.GetVersion(), string(serverVers),
		"the server must answer the handshake with its own version")

	return conn, enc, dec
}

func rpc(t *testing.T, sock string, req *cached.RequestPkt) *cached.ResponsePkt {
	t.Helper()

	_, enc, dec := dialAndHandshake(t, sock)
	require.NoError(t, enc.Encode(req))

	resp := &cached.ResponsePkt{}
	require.NoError(t, dec.Decode(resp))
	return resp
}

func storeConfig(r *testRepo) map[string]string {
	return map[string]string{"location": r.location}
}

func TestServerRebuildsState(t *testing.T) {
	cmd, ctx, _ := startServer(t)
	repo := createTestRepo(t, ctx, nil)

	resp := rpc(t, cmd.socketPath, &cached.RequestPkt{
		CacheID:     repo.cacheID,
		StoreConfig: storeConfig(repo),
	})
	require.Equal(t, 0, resp.ExitCode, resp.Err)
	require.Empty(t, resp.Err)

	require.FileExists(t, repo.stateDB(ctx), "a rebuild must leave a state cache behind")

	// A second request for the same repository reuses the job goroutine.
	resp = rpc(t, cmd.socketPath, &cached.RequestPkt{
		CacheID:     repo.cacheID,
		StoreConfig: storeConfig(repo),
	})
	require.Equal(t, 0, resp.ExitCode, resp.Err)

	cmd.jobMtx.Lock()
	n := len(cmd.jobQueue)
	_, ok := cmd.jobQueue[repo.cacheID]
	cmd.jobMtx.Unlock()
	require.Equal(t, 1, n)
	require.True(t, ok)
}

func TestServerFireAndForget(t *testing.T) {
	cmd, ctx, _ := startServer(t)
	repo := createTestRepo(t, ctx, nil)

	resp := rpc(t, cmd.socketPath, &cached.RequestPkt{
		CacheID:       repo.cacheID,
		StoreConfig:   storeConfig(repo),
		FireAndForget: true,
	})
	require.Equal(t, 0, resp.ExitCode, resp.Err)
	require.Empty(t, resp.Err)
}

func TestServerEncryptedRepository(t *testing.T) {
	cmd, ctx, _ := startServer(t)
	repo := createTestRepo(t, ctx, []byte("correct horse battery staple"))

	resp := rpc(t, cmd.socketPath, &cached.RequestPkt{
		CacheID:     repo.cacheID,
		StoreConfig: storeConfig(repo),
		Secret:      []byte("definitely not the derived key"),
	})
	require.Equal(t, exitcodes.Failure, resp.ExitCode)
	require.Contains(t, resp.Err, "failed to setup secret")

	// A failed setup must not leave a job registered for the repository.
	cmd.jobMtx.Lock()
	_, ok := cmd.jobQueue[repo.cacheID]
	cmd.jobMtx.Unlock()
	require.False(t, ok)

	resp = rpc(t, cmd.socketPath, &cached.RequestPkt{
		CacheID:     repo.cacheID,
		StoreConfig: storeConfig(repo),
		Secret:      repo.secret,
	})
	require.Equal(t, 0, resp.ExitCode, resp.Err)
}

// The cache id in the request must match the repository: otherwise state for
// one repository could be written under another's cache directory.
func TestServerRejectsMismatchedCacheID(t *testing.T) {
	cmd, ctx, _ := startServer(t)
	repo := createTestRepo(t, ctx, nil)

	wrong := uuid.New()
	resp := rpc(t, cmd.socketPath, &cached.RequestPkt{
		CacheID:     wrong,
		StoreConfig: storeConfig(repo),
	})
	require.Equal(t, exitcodes.Failure, resp.ExitCode)
	require.Contains(t, resp.Err, "invalid cache id given")
	require.Contains(t, resp.Err, repo.cacheID.String())

	cmd.jobMtx.Lock()
	_, ok := cmd.jobQueue[wrong]
	cmd.jobMtx.Unlock()
	require.False(t, ok)
}

func TestServerRejectsUnopenableStore(t *testing.T) {
	cmd, _, _ := startServer(t)

	resp := rpc(t, cmd.socketPath, &cached.RequestPkt{
		CacheID:     uuid.New(),
		StoreConfig: map[string]string{"location": filepath.Join(t.TempDir(), "nope")},
	})
	require.Equal(t, exitcodes.Failure, resp.ExitCode)
	require.Contains(t, resp.Err, "failed to open storage")
}

// Ingesting a state file that does not exist is an error reported back to the
// client; but if the state cache vanished under cached's feet, it must fall
// back to a full rebuild instead of ingesting.
func TestServerIngestAndReopen(t *testing.T) {
	cmd, ctx, _ := startServer(t)
	repo := createTestRepo(t, ctx, nil)
	req := func(stateID objects.MAC) *cached.ResponsePkt {
		return rpc(t, cmd.socketPath, &cached.RequestPkt{
			CacheID:     repo.cacheID,
			StoreConfig: storeConfig(repo),
			StateID:     stateID,
		})
	}

	resp := req(objects.NilMac)
	require.Equal(t, 0, resp.ExitCode, resp.Err)

	bogus := objects.MAC{0xde, 0xad, 0xbe, 0xef}
	resp = req(bogus)
	require.Equal(t, exitcodes.Failure, resp.ExitCode, "ingesting a missing state file must fail")
	require.NotEmpty(t, resp.Err)

	// Remove the state cache: the pinned repository notices and reopens,
	// and the request is served by a full rebuild.
	require.NoError(t, os.RemoveAll(filepath.Dir(repo.stateDB(ctx))))

	resp = req(bogus)
	require.Equal(t, 0, resp.ExitCode, resp.Err)
	require.FileExists(t, repo.stateDB(ctx))
}

func TestServerClientDisconnects(t *testing.T) {
	cmd, _, logs := startServer(t)

	t.Run("before handshake", func(t *testing.T) {
		conn, err := net.Dial("unix", cmd.socketPath)
		require.NoError(t, err)
		conn.Close()
	})

	t.Run("after handshake", func(t *testing.T) {
		conn, _, _ := dialAndHandshake(t, cmd.socketPath)
		conn.Close()
		require.Eventually(t, func() bool {
			return bytes.Contains([]byte(logs.String()), []byte("client disconnected during initial request"))
		}, 5*time.Second, 10*time.Millisecond)
	})

	t.Run("garbage request", func(t *testing.T) {
		conn, enc, dec := dialAndHandshake(t, cmd.socketPath)

		// The server drops the connection without a response. It may hang
		// up before the write completes, which fails it with EPIPE.
		if err := enc.Encode("not a request packet"); err == nil {
			var resp cached.ResponsePkt
			require.Error(t, dec.Decode(&resp))
		}
		conn.Close()

		require.Eventually(t, func() bool {
			return bytes.Contains([]byte(logs.String()), []byte("Failed to decode RPC"))
		}, 5*time.Second, 10*time.Millisecond)
	})

	// The server must still be serving after misbehaving clients.
	_, _, _ = dialAndHandshake(t, cmd.socketPath)
}

// ---------------------------------------------------------------------------
// pinnedRepo
// ---------------------------------------------------------------------------

func TestOpenPinnedRepoErrors(t *testing.T) {
	t.Run("opener fails", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "a", "state.db")
		boom := errors.New("boom")
		p, err := openPinnedRepo(path, func() (*repository.Repository, error) { return nil, boom })
		require.ErrorIs(t, err, boom)
		require.Nil(t, p)
		// The directory and pin file are created before opening.
		require.FileExists(t, path)
	})

	t.Run("directory cannot be created", func(t *testing.T) {
		dir := t.TempDir()
		blocker := filepath.Join(dir, "file")
		require.NoError(t, os.WriteFile(blocker, nil, 0600))

		called := false
		_, err := openPinnedRepo(filepath.Join(blocker, "state.db"), func() (*repository.Repository, error) {
			called = true
			return nil, nil
		})
		require.Error(t, err)
		require.False(t, called, "the repository must not be opened if the state file cannot be pinned")
	})
}

func TestPinnedRepoReopenFailureKeepsOldPin(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.db")
	f, err := os.OpenFile(path, os.O_RDONLY|os.O_CREATE, 0600)
	require.NoError(t, err)
	t.Cleanup(func() { f.Close() })

	boom := errors.New("boom")
	pr := &pinnedRepo{
		filePath: path,
		f:        f,
		opener:   func() (*repository.Repository, error) { return nil, boom },
	}

	// Unchanged file: the pinned repository is returned as is, opener untouched.
	repo, reopened, err := pr.Repository()
	require.NoError(t, err)
	require.False(t, reopened)
	require.Nil(t, repo)

	require.NoError(t, os.Remove(path))

	_, reopened, err = pr.Repository()
	require.ErrorIs(t, err, boom)
	require.Contains(t, err.Error(), "failed to reopen repository")
	require.False(t, reopened)
	require.Same(t, f, pr.f, "a failed reopen must not replace the pinned descriptor")
}

func TestPinnedRepoClosedDescriptor(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.db")
	f, err := os.OpenFile(path, os.O_RDONLY|os.O_CREATE, 0600)
	require.NoError(t, err)
	f.Close()

	pr := &pinnedRepo{filePath: path, f: f}
	_, _, err = pr.Repository()
	require.ErrorContains(t, err, "failed to stat pinned state file")
}

// When the teardown delay elapses with nothing in flight, the watcher closes
// the listener and Execute reports a graceful stop.
func TestExecuteStopsGracefullyOnTeardown(t *testing.T) {
	ctx := newCachedCtx(t)
	cmd := &Cached{
		socketPath:  shortSocket(t),
		teardown:    50 * time.Millisecond,
		jobQueue:    make(map[uuid.UUID]chan jobReq),
		runningJobs: make(chan int),
	}

	type result struct {
		status int
		err    error
	}
	done := make(chan result, 1)
	go func() {
		status, err := cmd.Execute(ctx, nil)
		done <- result{status, err}
	}()

	select {
	case r := <-done:
		require.NoError(t, r.err)
		require.Equal(t, 0, r.status)
	case <-time.After(10 * time.Second):
		ctx.GetInner().Cancel(nil)
		t.Fatal("Execute did not return after the teardown delay")
	}

	require.FileExists(t, filepath.Join(ctx.CacheDir, "crash-cached.log"))
}

// Cancelling the context stops the server and surfaces the cancellation.
func TestListenAndServeCancelled(t *testing.T) {
	ctx := newCachedCtx(t)
	cmd := &Cached{
		socketPath:  shortSocket(t),
		teardown:    time.Hour,
		jobQueue:    make(map[uuid.UUID]chan jobReq),
		runningJobs: make(chan int),
	}

	done := make(chan error, 1)
	go func() { done <- cmd.ListenAndServe(ctx) }()

	require.Eventually(t, func() bool {
		_, err := os.Stat(cmd.socketPath)
		return err == nil
	}, 5*time.Second, 5*time.Millisecond)

	ctx.GetInner().Cancel(nil)
	select {
	case err := <-done:
		require.Error(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("ListenAndServe did not return after cancellation")
	}
}

// Concurrent clients must not race on the shared AppContext; only -race catches it.
func TestServerConcurrentClients(t *testing.T) {
	cmd, _, _ := startServer(t)

	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			conn, _, _ := dialAndHandshake(t, cmd.socketPath)
			conn.Close()
		}()
	}
	wg.Wait()
}

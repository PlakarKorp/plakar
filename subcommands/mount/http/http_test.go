package http

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"testing/synctest"
	"time"

	_ "github.com/PlakarKorp/integrations/fs/exporter"
	ptesting "github.com/PlakarKorp/plakar/testing"
	"github.com/stretchr/testify/require"
)

func TestDynamicHandlerRootCallsList(t *testing.T) {
	called := false
	h := NewDynamicSnapshotHandler(
		func(ctx context.Context, w http.ResponseWriter, r *http.Request) {
			called = true
			fmt.Fprint(w, "INDEX")
		},
		func(ctx context.Context, id string) (fs.FS, error) {
			t.Fatal("open should not be called for /")
			return nil, nil
		},
	)

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)

	require.True(t, called, "list should be called for the root path")
	require.Equal(t, http.StatusOK, w.Code)
	require.Contains(t, w.Body.String(), "INDEX")
}

func TestDynamicHandlerEmptyPathNormalizesToRoot(t *testing.T) {
	// path.Clean("") -> "." -> "/" so list is invoked.
	called := false
	h := NewDynamicSnapshotHandler(
		func(ctx context.Context, w http.ResponseWriter, r *http.Request) { called = true },
		func(ctx context.Context, id string) (fs.FS, error) { return nil, nil },
	)

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.URL.Path = "" // force the "." normalization branch
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	require.True(t, called)
}

func TestDynamicHandlerServesSnapshotFile(t *testing.T) {
	memFS := fstest.MapFS{
		"hello.txt": &fstest.MapFile{Data: []byte("world")},
	}
	var gotID string
	h := NewDynamicSnapshotHandler(
		func(ctx context.Context, w http.ResponseWriter, r *http.Request) {},
		func(ctx context.Context, id string) (fs.FS, error) {
			gotID = id
			return memFS, nil
		},
	)

	req := httptest.NewRequest(http.MethodGet, "/abc123/hello.txt", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)

	require.Equal(t, "abc123", gotID, "the first path segment is the snapshot id")
	require.Equal(t, http.StatusOK, w.Code)
	require.Contains(t, w.Body.String(), "world")
}

func TestDynamicHandlerNotFound(t *testing.T) {
	h := NewDynamicSnapshotHandler(
		func(ctx context.Context, w http.ResponseWriter, r *http.Request) {},
		func(ctx context.Context, id string) (fs.FS, error) {
			return nil, fs.ErrNotExist
		},
	)

	req := httptest.NewRequest(http.MethodGet, "/missing/x", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	require.Equal(t, http.StatusNotFound, w.Code)
}

func TestDynamicHandlerOpenError(t *testing.T) {
	h := NewDynamicSnapshotHandler(
		func(ctx context.Context, w http.ResponseWriter, r *http.Request) {},
		func(ctx context.Context, id string) (fs.FS, error) {
			return nil, errors.New("boom")
		},
	)

	req := httptest.NewRequest(http.MethodGet, "/bad/x", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	require.Equal(t, http.StatusInternalServerError, w.Code)
}

func freePort(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	addr := l.Addr().(*net.TCPAddr)
	_ = l.Close()
	return fmt.Sprintf("127.0.0.1:%d", addr.Port)
}

func TestExecuteHTTPChrootStartServeShutdown(t *testing.T) {
	// With a chroot fs, ExecuteHTTP serves a plain file server and never touches
	// the cached daemon / dynamic handler. Drive start -> request -> shutdown.
	repo, ctx := ptesting.GenerateRepository(t, nil, nil, nil)

	chroot := fstest.MapFS{
		"file.txt": &fstest.MapFile{Data: []byte("chroot-content")},
	}

	addr := freePort(t)
	errCh := make(chan struct {
		status int
		err    error
	}, 1)
	go func() {
		status, err := ExecuteHTTP(ctx, repo, "http://"+addr, nil, chroot, "")
		errCh <- struct {
			status int
			err    error
		}{status, err}
	}()

	base := "http://" + addr
	var reached bool
	for waited := time.Duration(0); waited < 3*time.Second; waited += 25 * time.Millisecond {
		if resp, err := http.Get(base + "/file.txt"); err == nil {
			require.Equal(t, http.StatusOK, resp.StatusCode)
			_ = resp.Body.Close()
			reached = true
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	require.True(t, reached, "server never became reachable")

	// Cancel the app context to trigger graceful shutdown.
	ctx.GetInner().Cancel(nil)

	select {
	case res := <-errCh:
		require.NoError(t, res.err)
		require.Equal(t, 0, res.status)
	case <-time.After(8 * time.Second):
		t.Fatal("ExecuteHTTP did not return after context cancellation")
	}
}

func TestExecuteHTTPListenError(t *testing.T) {
	// A malformed address makes ListenAndServe fail immediately, returning
	// status 1.
	repo, ctx := ptesting.GenerateRepository(t, nil, nil, nil)

	chroot := fstest.MapFS{}
	status, err := ExecuteHTTP(ctx, repo, "http://256.256.256.256:99999", nil, chroot, "")
	require.Error(t, err)
	require.Equal(t, 1, status)
}

func TestExecuteHTTPRequiresToken(t *testing.T) {
	// With a token, a request without the matching Authorization header is
	// refused before any file is served.
	repo, ctx := ptesting.GenerateRepository(t, nil, nil, nil)

	chroot := fstest.MapFS{
		"file.txt": &fstest.MapFile{Data: []byte("chroot-content")},
	}

	addr := freePort(t)
	errCh := make(chan error, 1)
	go func() {
		_, err := ExecuteHTTP(ctx, repo, "http://"+addr, nil, chroot, "s3cret")
		errCh <- err
	}()

	url := "http://" + addr + "/file.txt"
	var resp *http.Response
	var err error
	for waited := time.Duration(0); waited < 3*time.Second; waited += 25 * time.Millisecond {
		if resp, err = http.Get(url); err == nil {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	require.NoError(t, err, "server never became reachable")
	require.Equal(t, http.StatusUnauthorized, resp.StatusCode)
	_ = resp.Body.Close()

	req, err := http.NewRequest(http.MethodGet, url, nil)
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer wrong")
	resp, err = http.DefaultClient.Do(req)
	require.NoError(t, err)
	require.Equal(t, http.StatusUnauthorized, resp.StatusCode)
	_ = resp.Body.Close()

	req.Header.Set("Authorization", "Bearer s3cret")
	resp, err = http.DefaultClient.Do(req)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	_ = resp.Body.Close()

	ctx.GetInner().Cancel(nil)
	select {
	case err := <-errCh:
		require.NoError(t, err)
	case <-time.After(8 * time.Second):
		t.Fatal("ExecuteHTTP did not return after context cancellation")
	}
}

func TestExecuteHTTPRejectsShortSnapshotID(t *testing.T) {
	repo, ctx := ptesting.GenerateRepository(t, nil, nil, nil)
	addr := freePort(t)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ExecuteHTTP(ctx, repo, "http://"+addr, nil, nil, "")
	}()
	t.Cleanup(func() { ctx.GetInner().Cancel(nil); <-done })

	require.Eventually(t, func() bool {
		resp, err := http.Get("http://" + addr + "/abcd/")
		if err != nil {
			return false
		}
		resp.Body.Close()
		return resp.StatusCode == http.StatusInternalServerError
	}, 3*time.Second, 25*time.Millisecond)
}

// gatedFS counts its open files, and blocks their reads until gate is closed.
type gatedFS struct {
	fs.FS
	open atomic.Int32
	gate chan struct{}
}

type gatedFile struct {
	fs.File
	io.Seeker
	fs *gatedFS
}

func (g *gatedFS) Open(name string) (fs.File, error) {
	f, err := g.FS.Open(name)
	if err != nil {
		return nil, err
	}
	g.open.Add(1)
	return &gatedFile{File: f, Seeker: f.(io.Seeker), fs: g}, nil
}

func (f *gatedFile) Read(p []byte) (int, error) {
	<-f.fs.gate
	return f.File.Read(p)
}

func (f *gatedFile) Close() error {
	f.fs.open.Add(-1)
	return f.File.Close()
}

func TestExecuteHTTPBoundsOpenFiles(t *testing.T) {
	repo, ctx := ptesting.GenerateRepository(t, nil, nil, nil)

	content := []byte("chroot-content")
	chroot := &gatedFS{
		FS:   fstest.MapFS{"file.txt": {Data: content}},
		gate: make(chan struct{}),
	}

	addr := freePort(t)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ExecuteHTTP(ctx, repo, "http://"+addr, nil, chroot, "")
	}()
	t.Cleanup(func() { ctx.GetInner().Cancel(nil); <-done })

	require.Eventually(t, func() bool {
		conn, err := net.Dial("tcp", addr)
		if err != nil {
			return false
		}
		conn.Close()
		return true
	}, 3*time.Second, 25*time.Millisecond)

	const clients = 3 * maxClientCount
	client := &http.Client{Timeout: 30 * time.Second}
	errs := make(chan error, clients)
	var served, rejected atomic.Int32
	for range clients {
		go func() {
			resp, err := client.Get("http://" + addr + "/file.txt")
			if err != nil {
				errs <- err
				return
			}
			defer resp.Body.Close()
			body, err := io.ReadAll(resp.Body)
			switch {
			case err != nil:
			case resp.StatusCode == http.StatusServiceUnavailable:
				rejected.Add(1)
			case bytes.Equal(body, content):
				served.Add(1)
			default:
				err = fmt.Errorf("status %d, body %q", resp.StatusCode, body)
			}
			errs <- err
		}()
	}

	// Record the peak and assert later: the gate has to open for cleanup.
	var peak int32
	for range 40 {
		peak = max(peak, chroot.open.Load())
		time.Sleep(25 * time.Millisecond)
	}
	close(chroot.gate)
	require.EqualValues(t, maxClientCount, peak)

	for range clients {
		require.NoError(t, <-errs)
	}
	require.EqualValues(t, maxClientCount, served.Load())
	require.EqualValues(t, clients-maxClientCount, rejected.Load())
}

func TestLimitTransfersIndexBypassesLimit(t *testing.T) {
	var indexed atomic.Int32
	entered := make(chan struct{})
	release := make(chan struct{})
	h := limitTransfersHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			indexed.Add(1)
			fmt.Fprint(w, "INDEX")
			return
		}
		entered <- struct{}{}
		<-release
	}), false, 1)
	get := func(path string) *httptest.ResponseRecorder {
		w := &deadlineRecorder{httptest.NewRecorder()}
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		return w.ResponseRecorder
	}

	w := get("/")
	require.Equal(t, http.StatusOK, w.Code)
	require.Equal(t, "INDEX", w.Body.String())
	require.EqualValues(t, 1, indexed.Load())

	done := make(chan struct{})
	go func() {
		defer close(done)
		get("/file.txt")
	}()
	<-entered
	defer func() { close(release); <-done }()

	w = get("/file.txt")
	require.Equal(t, http.StatusServiceUnavailable, w.Code)
	require.NotEmpty(t, w.Header().Get("Retry-After"))

	w = get("/")
	require.Equal(t, http.StatusOK, w.Code)
	require.Equal(t, "INDEX", w.Body.String())
	require.EqualValues(t, 2, indexed.Load())
}

func TestLimitTransfersChrootRootIsLimited(t *testing.T) {
	// With a chroot, / can be an index.html from the snapshot.
	entered := make(chan struct{}, 2)
	release := make(chan struct{})
	h := limitTransfersHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		entered <- struct{}{}
		<-release
	}), true, 1)

	done := make(chan struct{})
	go func() {
		defer close(done)
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	}()
	<-entered
	// Bounds the test if the second request is let through.
	timer := time.AfterFunc(5*time.Second, func() { close(release) })

	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
	if timer.Stop() {
		close(release)
	}
	<-done
	require.Equal(t, http.StatusServiceUnavailable, w.Code)
}

// deadlineRecorder accepts the write deadlines httptest's recorder refuses.
type deadlineRecorder struct{ *httptest.ResponseRecorder }

func (deadlineRecorder) SetWriteDeadline(time.Time) error { return nil }

// pipeListener serves in-memory connections. They have no kernel buffers and
// work with synctest's fake clock, so timeouts are exact and cost no time.
type pipeListener struct {
	conns  chan net.Conn
	closed chan struct{}
}

func (l *pipeListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.conns:
		return c, nil
	case <-l.closed:
		return nil, net.ErrClosed
	}
}

func (l *pipeListener) Close() error   { close(l.closed); return nil }
func (l *pipeListener) Addr() net.Addr { return &net.TCPAddr{} }

// get sends a GET and leaves the response unread.
func (l *pipeListener) get(t *testing.T) net.Conn {
	t.Helper()
	client, server := net.Pipe()
	l.conns <- server
	t.Cleanup(func() { client.Close() })
	// Fail instead of blocking for ever.
	require.NoError(t, client.SetDeadline(time.Now().Add(time.Hour)))
	_, err := io.WriteString(client, "GET /file.txt HTTP/1.1\r\nHost: localhost\r\n\r\n")
	require.NoError(t, err)
	return client
}

// serveSingleSlot serves size bytes as /file.txt, to one client at a time.
func serveSingleSlot(t *testing.T, size int) *pipeListener {
	t.Helper()
	l := &pipeListener{conns: make(chan net.Conn), closed: make(chan struct{})}
	files := http.FileServerFS(fstest.MapFS{"file.txt": {Data: make([]byte, size)}})
	srv := &http.Server{Handler: limitTransfersHandler(files, true, 1)}
	go srv.Serve(l)
	t.Cleanup(func() { srv.Close() })
	return l
}

func TestLimitTransfersDropsStalledClient(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const size = 1 << 20
		l := serveSingleSlot(t, size)

		// Takes the only slot and never reads.
		l.get(t)

		time.Sleep(time.Second)
		resp, err := http.ReadResponse(bufio.NewReader(l.get(t)), nil)
		require.NoError(t, err)
		require.Equal(t, http.StatusServiceUnavailable, resp.StatusCode, "the stalled client was given no time to read")

		time.Sleep(10 * time.Minute)
		resp, err = http.ReadResponse(bufio.NewReader(l.get(t)), nil)
		require.NoError(t, err)
		require.Equal(t, http.StatusOK, resp.StatusCode, "the stalled client kept its slot")
		n, err := io.Copy(io.Discard, resp.Body)
		require.NoError(t, err)
		require.EqualValues(t, size, n)
	})
}

func TestLimitTransfersServesSlowClient(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const size = 1 << 20
		l := serveSingleSlot(t, size)

		resp, err := http.ReadResponse(bufio.NewReader(l.get(t)), nil)
		require.NoError(t, err)

		// Far longer than the timeout overall, but never idle for that long.
		start := time.Now()
		var read int64
		for read < size {
			time.Sleep(5 * time.Second)
			n, err := io.CopyN(io.Discard, resp.Body, 32<<10)
			read += n
			require.NoError(t, err, "cut off after %d bytes and %s", read, time.Since(start))
		}
		require.Greater(t, time.Since(start), 2*time.Minute)
	})
}

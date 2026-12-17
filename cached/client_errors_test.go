//go:build !windows

package cached

import (
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/PlakarKorp/plakar/utils"
	"github.com/google/uuid"
	"github.com/vmihailenco/msgpack/v5"
)

// startRawServer serves a single handshake and then answers the request with
// whatever reply writes.
func startRawServer(t *testing.T, socketPath string, reply func(enc *msgpack.Encoder)) {
	t.Helper()

	ln, err := net.Listen("unix", socketPath)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	t.Cleanup(func() { ln.Close(); <-done })

	go func() {
		defer close(done)
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()

		enc := msgpack.NewEncoder(conn)
		dec := msgpack.NewDecoder(conn)

		var vers []byte
		if dec.Decode(&vers) != nil {
			return
		}
		if enc.Encode([]byte(utils.GetVersion())) != nil {
			return
		}
		pkt := &RequestPkt{}
		if dec.Decode(pkt) != nil {
			return
		}
		reply(enc)
	}()
}

// A reply that is not a response packet is a protocol error, not a success.
func TestRebuildStateMalformedResponse(t *testing.T) {
	ctx := newTestContext(t)
	startRawServer(t, filepath.Join(ctx.CacheDir, "cached.sock"), func(enc *msgpack.Encoder) {
		_ = enc.Encode("this is not a ResponsePkt")
	})

	code, err := RebuildStateFromStore(ctx, uuid.New(), nil, false)
	if err == nil {
		t.Fatal("expected an error for a malformed response")
	}
	if !strings.Contains(err.Error(), "failed to decode response") {
		t.Errorf("error = %v, want a decode failure", err)
	}
	if code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
}

// Without a server and without a usable cache directory, the client cannot
// even take the spawn lock and must say so.
func TestNewClientLockfileError(t *testing.T) {
	ctx := newTestContext(t)
	ctx.CacheDir = filepath.Join(ctx.CacheDir, "missing")

	code, err := RebuildStateFromStore(ctx, uuid.New(), nil, false)
	if err == nil {
		t.Fatal("expected an error")
	}
	if !strings.Contains(err.Error(), "failed to create lockfile") {
		t.Errorf("error = %v, want a lockfile error", err)
	}
	if code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
}

// With no server running the client spawns `<self> -cachedir DIR cached`.
// Here <self> is the test binary, which rejects those flags, so the spawn
// fails: that must be reported, and the spawn lock must be cleaned up.
func TestNewClientSpawnFailure(t *testing.T) {
	ctx := newTestContext(t)
	socketPath := filepath.Join(ctx.CacheDir, "cached.sock")

	done := make(chan error, 1)
	go func() {
		_, err := newClient(ctx, socketPath, false)
		done <- err
	}()

	var err error
	select {
	case err = <-done:
	case <-time.After(30 * time.Second):
		t.Fatal("newClient did not return")
	}

	if err == nil || !strings.Contains(err.Error(), "failed to start cached") {
		t.Fatalf("error = %v, want a spawn failure", err)
	}
	if _, statErr := os.Stat(socketPath + ".lock"); !os.IsNotExist(statErr) {
		t.Errorf("spawn lock left behind: %v", statErr)
	}
}

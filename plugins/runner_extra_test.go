//go:build !windows

package plugins

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/PlakarKorp/kloset/connectors"
	"github.com/PlakarKorp/kloset/connectors/exporter"
	"github.com/PlakarKorp/kloset/connectors/importer"
	"github.com/PlakarKorp/kloset/connectors/storage"
	"github.com/PlakarKorp/kloset/kcontext"
)

// shortTmp points MkdirTemp at a short directory: the plugin socket lives
// under it and unix socket paths are capped at ~104 bytes on macOS, which a
// t.TempDir() path can exceed.
func shortTmp(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "pl")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	t.Setenv("TMPDIR", dir)
	return dir
}

func TestDockerRunnerRoundTripShortPath(t *testing.T) {
	bin, _, statedir := fakeDocker(t, "ok")
	tmpdir := shortTmp(t)

	// StartTimeout left at zero: the default applies.
	runner := &DockerRunner{Binary: bin, Image: "sha256:feedface"}
	conn, err := runner.Run(context.Background())
	if err != nil {
		t.Fatalf("run: %v", err)
	}

	if _, err := conn.Write([]byte("ping")); err != nil {
		t.Fatalf("write: %v", err)
	}
	buf := make([]byte, 4)
	if _, err := io.ReadFull(conn, buf); err != nil {
		t.Fatalf("read: %v", err)
	}
	if string(buf) != "ping" {
		t.Fatalf("got %q, want ping", buf)
	}

	if err := conn.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	if ents, err := os.ReadDir(tmpdir); err != nil || len(ents) != 0 {
		t.Fatalf("socket dir not cleaned up: %v %v", ents, err)
	}
	if ents, _ := os.ReadDir(filepath.Join(statedir, "pids")); len(ents) != 0 {
		t.Fatalf("container not reaped: %v", ents)
	}
}

func TestDockerRunnerCancelTearsDownShortPath(t *testing.T) {
	bin, _, _ := fakeDocker(t, "ok")
	tmpdir := shortTmp(t)

	ctx, cancel := context.WithCancel(context.Background())
	runner := &DockerRunner{Binary: bin, Image: "sha256:feedface", StartTimeout: 5 * time.Second}
	if _, err := runner.Run(ctx); err != nil {
		cancel()
		t.Fatalf("run: %v", err)
	}

	cancel()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if ents, err := os.ReadDir(tmpdir); err == nil && len(ents) == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("socket dir still present after context cancellation")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// A container that is running but never serves its socket must time out.
func TestContainerDialTimeout(t *testing.T) {
	bin := writeScript(t, "echo true\n") // inspect always says running
	c := &container{bin: bin, name: "x"}

	start := time.Now()
	_, err := c.dial(context.Background(), filepath.Join(shortTmp(t), "nope.sock"), 700*time.Millisecond)
	if err == nil {
		t.Fatal("expected a timeout")
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("error = %v, want DeadlineExceeded", err)
	}
	if time.Since(start) > 5*time.Second {
		t.Errorf("dial took %s, the timeout was not honoured", time.Since(start))
	}
}

func writeScript(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "docker")
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body), 0755); err != nil {
		t.Fatal(err)
	}
	return p
}

// teardown removes the container once, reports a failing "rm", and still
// cleans up the socket directory.
func TestContainerTeardownFailure(t *testing.T) {
	counter := filepath.Join(t.TempDir(), "calls")
	bin := writeScript(t, "echo rm >> "+counter+"\necho 'no such container' >&2\nexit 1\n")

	dir := t.TempDir()
	c := &container{bin: bin, name: "x", dir: dir}

	err := c.teardown()
	if err == nil || !strings.Contains(err.Error(), "failed to remove plugin container") {
		t.Fatalf("teardown error = %v", err)
	}
	if !strings.Contains(err.Error(), "no such container") {
		t.Errorf("error should carry the CLI output: %v", err)
	}
	if _, statErr := os.Stat(dir); !os.IsNotExist(statErr) {
		t.Errorf("socket dir not removed despite rm failure: %v", statErr)
	}

	// Idempotent: the same error, and rm is not run again.
	if err2 := c.teardown(); err2 != err {
		t.Errorf("second teardown = %v, want the first error", err2)
	}
	data, _ := os.ReadFile(counter)
	if n := strings.Count(string(data), "rm"); n != 1 {
		t.Errorf("rm ran %d times, want 1", n)
	}
}

// Closing the connection surfaces a teardown failure when the close itself
// succeeded.
func TestDockerConnCloseReportsTeardownError(t *testing.T) {
	bin := writeScript(t, "exit 1\n")
	a, b := net.Pipe()
	defer b.Close()

	dc := &dockerConn{Conn: a, container: &container{bin: bin, name: "x", dir: t.TempDir()}}
	err := dc.Close()
	if err == nil || !strings.Contains(err.Error(), "failed to remove plugin container") {
		t.Fatalf("close error = %v, want the teardown failure", err)
	}
}

func TestDockerConnCloseOK(t *testing.T) {
	bin := writeScript(t, "exit 0\n")
	a, b := net.Pipe()
	defer b.Close()

	dir := t.TempDir()
	dc := &dockerConn{Conn: a, container: &container{bin: bin, name: "x", dir: dir}}
	if err := dc.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("socket dir not removed: %v", err)
	}
	// The peer sees the connection closed.
	if _, err := b.Read(make([]byte, 1)); err == nil {
		t.Error("peer read succeeded on a closed connection")
	}
}

type failingRunner struct{ err error }

func (r failingRunner) Run(context.Context) (net.Conn, error) { return nil, r.err }

// When the plugin cannot be started, every connector kind reports it as a
// connection failure wrapping the runner's error.
func TestRegisteredFactoriesReportRunnerFailure(t *testing.T) {
	boom := errors.New("runner exploded")

	check := func(t *testing.T, err error) {
		t.Helper()
		if !errors.Is(err, boom) {
			t.Fatalf("error = %v, want it to wrap the runner error", err)
		}
		if !strings.Contains(err.Error(), "failed to connect to plugin") {
			t.Errorf("error = %v, want a connection failure", err)
		}
	}

	ctx := kcontext.NewKContext()
	defer ctx.Close()

	t.Run("storage", func(t *testing.T) {
		proto := factoryProto(t)
		t.Cleanup(func() { _ = storage.Unregister(proto) })
		if err := RegisterStorage(proto, 0, failingRunner{boom}); err != nil {
			t.Fatal(err)
		}
		_, err := storage.New(ctx, map[string]string{"location": proto + "://x"})
		check(t, err)
	})

	t.Run("importer", func(t *testing.T) {
		proto := factoryProto(t)
		t.Cleanup(func() { _ = importer.Unregister(proto) })
		if err := RegisterImporter(proto, 0, failingRunner{boom}); err != nil {
			t.Fatal(err)
		}
		_, err := importer.NewImporter(ctx, &connectors.Options{}, map[string]string{"location": proto + "://x"})
		check(t, err)
	})

	t.Run("exporter", func(t *testing.T) {
		proto := factoryProto(t)
		t.Cleanup(func() { _ = exporter.Unregister(proto) })
		if err := RegisterExporter(proto, 0, failingRunner{boom}); err != nil {
			t.Fatal(err)
		}
		_, err := exporter.NewExporter(ctx, &connectors.Options{}, map[string]string{"location": proto + "://x"})
		check(t, err)
	})
}

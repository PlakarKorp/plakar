package cached

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"time"

	"github.com/PlakarKorp/kloset/objects"
	"github.com/PlakarKorp/plakar/appcontext"
	"github.com/PlakarKorp/plakar/exitcodes"
	"github.com/PlakarKorp/plakar/utils"
	"github.com/google/uuid"
	"github.com/vmihailenco/msgpack/v5"
)

type RequestPkt struct {
	Secret      []byte
	CacheID     uuid.UUID
	StoreConfig map[string]string

	// Push the request but don't wait for the actual execution.
	FireAndForget bool

	// If empty do a full rebuild otherwise ingest that file from disk.
	StateID objects.MAC
}

type ResponsePkt struct {
	Err      string
	ExitCode int
}

type Client struct {
	conn net.Conn
	enc  *msgpack.Encoder
	dec  *msgpack.Decoder
}

var (
	ErrWrongVersion = errors.New("cached is running with a different version of plakar")
)

func rebuildStateRequest(ctx *appcontext.AppContext, req *RequestPkt) (int, error) {
	client, err := newClient(ctx, filepath.Join(ctx.CacheDir, "cached.sock"), false)
	if errors.Is(err, ErrWrongVersion) {
		return exitcodes.CachedVersionMismatch, err
	}
	if err != nil {
		return 1, err
	}
	defer client.Close()

	// Closing the connection is what makes the Decode below return: without
	// it a cancelled context leaves us parked on a response that never comes.
	// The returned func unregisters the hook once the request is done.
	stopCloseOnCancel := context.AfterFunc(ctx, func() { _ = client.Close() })
	defer stopCloseOnCancel()

	if err := client.enc.Encode(req); err != nil {
		return 1, err
	}

	response := &ResponsePkt{}
	if err := client.dec.Decode(response); err != nil {
		if err := ctx.Err(); err != nil {
			return 1, err
		}
		// The server closed the connection without a response packet.
		if err == io.EOF {
			return 0, nil
		}
		return 1, fmt.Errorf("failed to decode response: %w", err)
	}

	if response.Err != "" {
		return response.ExitCode, fmt.Errorf("%s", response.Err)
	}

	return response.ExitCode, nil
}

func newClient(ctx *appcontext.AppContext, socketPath string, ignoreVersion bool) (*Client, error) {
	var lockfile *os.File
	var spawned bool

	defer func() {
		if lockfile != nil {
			lockfile.Close()
			os.Remove(lockfile.Name())
		}
	}()

	var (
		attempt int
		conn    net.Conn
		err     error
	)

	for {
		conn, err = net.Dial("unix", socketPath)
		if err == nil {
			// connected successfully!
			break
		}

		attempt++
		if attempt > 1000 {
			return nil, fmt.Errorf("failed to run cached")
		}

		if lockfile == nil {
			lockfile, err = os.OpenFile(socketPath+".lock",
				os.O_WRONLY|os.O_CREATE, 0600)
			if err != nil {
				return nil, fmt.Errorf("failed to create lockfile: %w", err)
			}

			err = flock(lockfile)
			if err != nil {
				return nil, fmt.Errorf("failed to take the lock: %w", err)
			}

			// Always retry at least once, even if we got
			// the lock, because another client could have
			// taken the lock, started the server and
			// released the lock between our net.Dial and
			// unix.Flock.

			continue
		}

		if !spawned {
			me, err := os.Executable()
			if err != nil {
				return nil, fmt.Errorf("failed to get executable: %w", err)
			}

			plakar := exec.Command(me, "-cachedir", ctx.CacheDir, "cached")

			// Cached is daemonized, so we can, and need to wait for the return
			// of the direct child to avoid zombies.
			// The grand children will get reparented to PID 0 as a daemon and
			// will be reaped by PID 0 avoiding zonmbies.
			if err := plakar.Run(); err != nil {
				return nil, fmt.Errorf("failed to start cached: %w", err)
			}
			spawned = true
		}

		time.Sleep(5 * time.Millisecond)
	}

	encoder := msgpack.NewEncoder(conn)
	decoder := msgpack.NewDecoder(conn)

	c := &Client{
		conn: conn,
		enc:  encoder,
		dec:  decoder,
	}

	if err := c.handshake(ignoreVersion); err != nil {
		return nil, err
	}

	return c, nil
}

func (c *Client) handshake(ignoreVersion bool) error {
	ourvers := []byte(utils.GetVersion())

	if err := c.enc.Encode(ourvers); err != nil {
		return err
	}

	var cachedvers []byte
	if err := c.dec.Decode(&cachedvers); err != nil {
		return err
	}

	if !ignoreVersion && !slices.Equal(ourvers, cachedvers) {
		return fmt.Errorf("%w (%v)", ErrWrongVersion, string(cachedvers))
	}

	return nil
}

func (c *Client) Close() error {
	return c.conn.Close()
}

func RebuildStateFromStateFile(ctx *appcontext.AppContext, stateID objects.MAC, cacheID uuid.UUID, storeConfig map[string]string, fireAndForget bool) (int, error) {
	t0 := time.Now()
	defer func() {
		ctx.GetLogger().Trace("cached", "rebuild from local statefile (file=%x, store=%s): %s", stateID, cacheID, time.Since(t0))
	}()

	req := &RequestPkt{
		Secret:        ctx.GetSecret(),
		CacheID:       cacheID,
		StoreConfig:   storeConfig,
		StateID:       stateID,
		FireAndForget: fireAndForget,
	}

	return rebuildStateRequest(ctx, req)
}

func RebuildStateFromStore(ctx *appcontext.AppContext, cacheID uuid.UUID, storeConfig map[string]string, fireAndForget bool) (int, error) {
	t0 := time.Now()
	defer func() {
		ctx.GetLogger().Trace("cached", "rebuild from store (store=%s): %s", cacheID, time.Since(t0))
	}()
	req := &RequestPkt{
		Secret:        ctx.GetSecret(),
		CacheID:       cacheID,
		StoreConfig:   storeConfig,
		FireAndForget: fireAndForget,
	}

	return rebuildStateRequest(ctx, req)
}

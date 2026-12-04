/*
 * Copyright (c) 2025 Mathieu Masson <mathieu@plakar.io>
 *
 * Permission to use, copy, modify, and distribute this software for any
 * purpose with or without fee is hereby granted, provided that the above
 * copyright notice and this permission notice appear in all copies.
 *
 * THE SOFTWARE IS PROVIDED "AS IS" AND THE AUTHOR DISCLAIMS ALL WARRANTIES
 * WITH REGARD TO THIS SOFTWARE INCLUDING ALL IMPLIED WARRANTIES OF
 * MERCHANTABILITY AND FITNESS. IN NO EVENT SHALL THE AUTHOR BE LIABLE FOR
 * ANY SPECIAL, DIRECT, INDIRECT, OR CONSEQUENTIAL DAMAGES OR ANY DAMAGES
 * WHATSOEVER RESULTING FROM LOSS OF USE, DATA OR PROFITS, WHETHER IN AN
 * ACTION OF CONTRACT, NEGLIGENCE OR OTHER TORTIOUS ACTION, ARISING OUT OF
 * OR IN CONNECTION WITH THE USE OR PERFORMANCE OF THIS SOFTWARE.
 */

package cached

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"sync"
	"time"

	"github.com/PlakarKorp/kloset/caching"
	"github.com/PlakarKorp/kloset/connectors/storage"
	"github.com/PlakarKorp/kloset/encryption"
	"github.com/PlakarKorp/kloset/objects"
	"github.com/PlakarKorp/kloset/repository"
	"github.com/PlakarKorp/plakar/appcontext"
	"github.com/PlakarKorp/plakar/cached"
	"github.com/PlakarKorp/plakar/exitcodes"
	"github.com/PlakarKorp/plakar/reporting/v2"
	"github.com/PlakarKorp/plakar/subcommands"
	"github.com/PlakarKorp/plakar/utils"
	"github.com/google/uuid"

	"github.com/spf13/cobra"
	"github.com/vmihailenco/msgpack/v5"
)

func init() {
	subcommands.Register(func() subcommands.Subcommand { return &Cached{} },
		subcommands.BeforeRepositoryOpen, "cached")
}

type Cached struct {
	subcommands.SubcommandBase

	socketPath string
	listener   net.Listener

	teardown time.Duration

	foreground bool
	logfile    string

	jobMtx   sync.Mutex
	jobQueue map[uuid.UUID](chan jobReq)

	runningJobs chan int
}

type jobReq struct {
	stateID objects.MAC
	ch      chan error
}

const (
	newJob  = 1
	jobDone = -1
)

func (cmd *Cached) CobraCommand() *cobra.Command {
	c := &cobra.Command{
		Use: "cached [OPTIONS]",
	}
	c.Flags().StringVar(&cmd.logfile, "log", "", "log file")
	c.Flags().BoolVar(&cmd.foreground, "foreground", false, "run in foreground")
	c.Flags().DurationVar(&cmd.teardown, "teardown", 5*time.Second, "delay before tearing down cached")
	return c
}

func (cmd *Cached) Parse(ctx *appcontext.AppContext, args []string) error {
	rest, err := subcommands.ParseCobra(cmd, args)
	if err != nil {
		return err
	}

	if len(rest) != 0 {
		return fmt.Errorf("too many arguments")
	}

	if !cmd.foreground && os.Getenv("REEXEC") == "" {
		err := daemonize(os.Args)
		return err
	}

	if cmd.logfile != "" {
		f, err := os.OpenFile(cmd.logfile, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		ctx.GetLogger().SetOutput(f)
	} else if !cmd.foreground {
		if err := setupSyslog(ctx); err != nil {
			ctx.GetLogger().Error("failed to setup syslog: %s", err)
			ctx.GetLogger().Error("will discard all future logs")
			ctx.GetLogger().SetOutput(io.Discard)
		}
	}

	cmd.socketPath = filepath.Join(ctx.CacheDir, "cached.sock")

	cmd.jobMtx = sync.Mutex{}
	cmd.jobQueue = make(map[uuid.UUID]chan jobReq)
	cmd.runningJobs = make(chan int)

	return nil
}

func (cmd *Cached) Close() error {
	if cmd.listener != nil {
		cmd.listener.Close()
	}
	if err := os.Remove(cmd.socketPath); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func (cmd *Cached) Execute(ctx *appcontext.AppContext, repo *repository.Repository) (int, error) {
	// Since we are detaching, we lose all stack traces, with no possibility
	// to recover them, try to log them to a known location.
	crashLog := filepath.Join(ctx.GetInner().CacheDir, "crash-cached.log")
	f, err := os.OpenFile(crashLog, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0600)
	if err != nil {
		return 1, err
	}

	debug.SetCrashOutput(f, debug.CrashOptions{})

	// Safe to ignore here.
	f.Close()

	if err := cmd.ListenAndServe(ctx); err != nil {
		return 1, err
	}

	ctx.GetLogger().Info("Server gracefully stopped")
	return 0, nil
}

// Background task dealing with the teardown, basically anything running sends a
// message over the channel, when task is done we get another message. If the
// teardown time passes and nothing is in flight we are free to stop, otherwise
// someone is running and we need to stay alive. This is not a perfect "last
// request + teardown seconds" implementation but it's close enough for our need
// and is simpler. This is conceptually a waitgroup, except we can't use a
// waitgroup as it has one special property (you can't reincrement the semaphore
// while a Wait() is in progress) that our use case would transgress.
func (cmd *Cached) Watcher(listener net.Listener) {
	var inflight int

	for {
		select {
		case n := <-cmd.runningJobs:
			inflight += n
		case <-time.After(cmd.teardown):
			if inflight == 0 {
				listener.Close()
			}
		}
	}
}

func (cmd *Cached) reportsWorker(ctx context.Context, appCtx *appcontext.AppContext) {
	db, err := reporting.OpenReportDB(appCtx.CacheDir)
	if err != nil {
		appCtx.GetLogger().Error("failed to open reports db: %s", err)
		return
	}
	defer db.Close()

	const interval = 2 * time.Second
	timer := time.NewTimer(interval)
	defer timer.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			cmd.flushReports(appCtx, db)
			timer.Reset(interval)
		}
	}
}

func (cmd *Cached) flushReports(appCtx *appcontext.AppContext, db *reporting.Store) {
	const deletionPeriod = 30 * 24 * time.Hour

	rep, err := db.GetUnsentReports()
	if err != nil {
		appCtx.GetLogger().Error("reports worker failed to get reports: %s", err)
		return
	}

	for _, r := range rep {
		fmt.Printf("%s\n", r.Payload)
		// Send them
	}

	if err := db.MarkAsSent(rep); err != nil {
		appCtx.GetLogger().Error("reports worker failed to mark as sent: %s", err)
	}

	if err := db.DeleteOlderThan(time.Now().Add(-deletionPeriod)); err != nil {
		appCtx.GetLogger().Error("reports worker failed to delete older reports: %s", err)
	}
}

func (cmd *Cached) ListenAndServe(ctx *appcontext.AppContext) error {
	// A stat failure surfaces when binding.
	if runtime.GOOS != "windows" {
		dir := filepath.Dir(cmd.socketPath)
		if info, err := os.Stat(dir); err == nil && info.Mode().Perm()&0077 != 0 {
			ctx.GetLogger().Warn("socket directory %s is accessible by other users (mode %04o)", dir, info.Mode().Perm())
		}
	}

	lock, err := cached.LockedFile(cmd.socketPath + ".cached-lock")
	if err != nil {
		return fmt.Errorf("failed to obtain lock")
	}
	conn, err := net.Dial("unix", cmd.socketPath)
	if err == nil {
		lock.Unlock()
		conn.Close()
		return fmt.Errorf("cached already running")
	}
	os.Remove(cmd.socketPath)

	listener, err := net.Listen("unix", cmd.socketPath)
	lock.Unlock()

	if err != nil {
		return fmt.Errorf("failed to bind the socket: %w", err)
	}

	if err := os.Chmod(cmd.socketPath, 0600); err != nil {
		listener.Close()
		return fmt.Errorf("failed to restrict the socket: %w", err)
	}

	// Start the reports worker.
	wctx, cancel := context.WithCancel(ctx)
	wg := sync.WaitGroup{}
	wg.Go(func() { cmd.reportsWorker(wctx, ctx) })

	defer func() {
		// when we exit, signal the reports worker that we stop and wait for it
		cancel()
		wg.Wait()
	}()

	go cmd.Watcher(listener)

	cancelled := false
	go func() {
		<-ctx.Done()
		cancelled = true
		listener.Close()
	}()

	for {
		conn, err := listener.Accept()
		if err != nil {
			if cancelled {
				return ctx.Err()
			}

			if opErr, ok := err.(*net.OpError); ok && opErr.Err.Error() == "use of closed network connection" {
				return nil
			}
			// TODO: we should retry / wait and retry on
			// some errors, not everything is fatal.
			return err
		}

		cmd.runningJobs <- newJob
		go func() {
			defer func() { cmd.runningJobs <- jobDone }()

			if err := ctx.ReloadConfig(); err != nil {
				ctx.GetLogger().Warn("could not load configuration: %v", err)
			}

			cmd.handleCachedClient(ctx, conn)
		}()
	}

}

func (cmd *Cached) handleCachedClient(ctx *appcontext.AppContext, conn net.Conn) {
	defer conn.Close()

	encoder := msgpack.NewEncoder(conn)
	decoder := msgpack.NewDecoder(conn)

	// handshake
	var (
		clientvers []byte
		ourvers    = []byte(utils.GetVersion())
	)
	if err := decoder.Decode(&clientvers); err != nil {
		return
	}
	if err := encoder.Encode(ourvers); err != nil {
		return
	}

	pkt := &cached.RequestPkt{}
	if err := decoder.Decode(pkt); err != nil {
		if isDisconnectError(err) {
			ctx.GetLogger().Warn("client disconnected during initial request")
			return
		}
		ctx.GetLogger().Warn("Failed to decode RPC: %v", err)
		return
	}

	ctx.GetLogger().Info("cached rebuild request for %s", pkt.RepoID)

	// Is there already a job goroutine running for this repo:
	var jq chan jobReq
	var ok bool
	var err error
	cmd.jobMtx.Lock()
	if jq, ok = cmd.jobQueue[pkt.RepoID]; !ok {
		jq = make(chan jobReq, 1024)
		err = cmd.rebuildJob(ctx, jq, pkt.RepoID, pkt.Secret, pkt.StoreConfig)

		if err == nil {
			cmd.jobQueue[pkt.RepoID] = jq
		}
	}
	cmd.jobMtx.Unlock()

	if err == nil {
		j := jobReq{
			stateID: pkt.StateID,
		}

		if !pkt.FireAndForget {
			j.ch = make(chan error, 1)
		}

		jq <- j

		if !pkt.FireAndForget {
			err = <-j.ch
		}
	}

	errStr := ""
	exitCode := 0
	if err != nil {
		errStr = err.Error()
		exitCode = exitcodes.Failure
	}

	response := &cached.ResponsePkt{
		ExitCode: exitCode,
		Err:      errStr,
	}
	if err := encoder.Encode(&response); err != nil {
		ctx.GetLogger().Warn("client write error: %v", err)
	}
}

func (cmd *Cached) rebuildJob(ctx *appcontext.AppContext, jobChan chan jobReq, repoID uuid.UUID, secret []byte, storeConfig map[string]string) error {
	var serializedConfig []byte
	store, serializedConfig, err := storage.Open(ctx.GetInner(), storeConfig)
	if err != nil {
		return fmt.Errorf("failed to open storage: %w", err)
	}

	key, err := getSecret(secret, serializedConfig)
	if err != nil {
		return fmt.Errorf("failed to setup secret: %w", err)
	}

	// lifted from repository. At some point this will get cleaned up
	stateDBPath := filepath.Join(ctx.CacheDir, caching.CACHE_VERSION, "store", repoID.String(), "state.db")

	p, err := openPinnedRepo(stateDBPath, func() (*repository.Repository, error) {
		return repository.NewRepository(ctx.GetInner(), key, store, serializedConfig, &repository.RepositoryOpts{RWStateCache: true})
	})
	if err != nil {
		return fmt.Errorf("failed to open repository: %w", err)
	}

	if repo, _, err := p.Repository(); err != nil {
		p.Close()
		return fmt.Errorf("failed to open repository: %w", err)
	} else {
		if repoID != repo.Configuration().RepositoryID {
			p.Close()
			return fmt.Errorf("invalid uuid given %q repository id is %q", repoID.String(), repo.Configuration().RepositoryID.String())
		}
	}

	go func() {
		defer store.Close(ctx)
		defer p.Close()

	jobLoop:
		for {
			select {
			case job := <-jobChan:
				cmd.runningJobs <- newJob

				var err error
				var repo *repository.Repository
				var reopened bool
				if repo, reopened, err = p.Repository(); err == nil {
					// In case the state was removed under our feet, we can't
					// just ingest the state file, we have to do a full rebuild
					if job.stateID == objects.NilMac || reopened {
						err = repo.RebuildState()
					} else {
						err = repo.IngestStateFile(job.stateID)
					}
				}

				// Notify that we ended
				if job.ch != nil {
					job.ch <- err
					close(job.ch)
				}

				cmd.runningJobs <- jobDone

			// Debounce a bit to avoid halting and creating too many jobs.
			case <-ctx.Done():
				break jobLoop
			}
		}

		// Ok, no more job enqueued let's just remove ourself.
		cmd.jobMtx.Lock()
		delete(cmd.jobQueue, repoID)
		cmd.jobMtx.Unlock()
	}()

	return nil

}

func getSecret(secret []byte, storageConfig []byte) ([]byte, error) {
	config, err := storage.NewConfigurationFromWrappedBytes(storageConfig)
	if err != nil {
		return nil, err
	}

	if config.Encryption == nil {
		return nil, nil
	}

	key := secret
	if !encryption.VerifyCanary(config.Encryption, key) {
		return nil, fmt.Errorf("failed to verify key")
	}

	return key, nil
}

func isDisconnectError(err error) bool {
	if err == io.EOF || err == io.ErrUnexpectedEOF {
		return true
	}
	var netErr net.Error
	return errors.As(err, &netErr) && netErr.Timeout()
}

// cached can only open repositories through this structure. This allows
// detecting if the database file changed under our feet (by keeping an fd open
// on it). To access the repo you _must_ use the method pinnedRepo.Repository().
type pinnedRepo struct {
	filePath string
	f        *os.File
	_repo    *repository.Repository

	opener func() (*repository.Repository, error)
}

func openPinnedRepo(path string, opener func() (*repository.Repository, error)) (*pinnedRepo, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}

	f, err := os.OpenFile(path, os.O_RDONLY|os.O_CREATE, 0600)
	if err != nil {
		return nil, err
	}

	repo, err := opener()
	if err != nil {
		f.Close()
		return nil, err
	}

	return &pinnedRepo{
		filePath: path,
		f:        f,
		_repo:    repo,
		opener:   opener,
	}, nil
}

func (pr *pinnedRepo) Repository() (*repository.Repository, bool, error) {
	liveStat, err := os.Stat(pr.filePath)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, false, fmt.Errorf("failed to stat state file: %w", err)
	}

	ourStat, err := pr.f.Stat()
	if err != nil {
		return nil, false, fmt.Errorf("failed to stat pinned state file: %w", err)
	}

	if os.SameFile(liveStat, ourStat) {
		return pr._repo, false, nil
	}

	if err := os.MkdirAll(filepath.Dir(pr.filePath), 0700); err != nil {
		return nil, false, fmt.Errorf("failed to recreate state directory: %w", err)
	}

	newF, err := os.OpenFile(pr.filePath, os.O_RDONLY|os.O_CREATE, 0600)
	if err != nil {
		return nil, false, fmt.Errorf("failed to pin state file: %w", err)
	}

	newRepo, err := pr.opener()
	if err != nil {
		newF.Close()
		return nil, false, fmt.Errorf("failed to reopen repository: %w", err)
	}

	// Close the old descriptors before setting the new ones.
	pr.Close()

	pr.f = newF
	pr._repo = newRepo

	return pr._repo, true, nil
}

func (pr *pinnedRepo) Close() error {
	return errors.Join(pr._repo.Close(), pr.f.Close())
}

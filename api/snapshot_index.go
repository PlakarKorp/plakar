/*
 * Copyright (c) 2026 Gilles Chehade <gilles@poolp.org>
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

package api

import (
	"errors"
	"fmt"
	"iter"
	"net/http"
	"runtime/debug"
	"sync"
	"time"

	"github.com/PlakarKorp/kloset/objects"
	"github.com/PlakarKorp/kloset/repository"
	"github.com/PlakarKorp/kloset/resources"
	"github.com/PlakarKorp/kloset/snapshot"
	"github.com/PlakarKorp/kloset/snapshot/header"
	"github.com/PlakarKorp/plakar/appcontext"
	"github.com/PlakarKorp/plakar/cached"
	"golang.org/x/sync/errgroup"
	"golang.org/x/sync/singleflight"
)

const (
	// snapshotIndexWorkers bounds the concurrent header reads of an update.
	snapshotIndexWorkers = 16

	// stateRefreshWindow is how long one refresh of the local state serves
	// every use of the index.
	stateRefreshWindow = 2 * time.Second
)

// errIndexInterrupted is the error of an update the server stopped under.
var errIndexInterrupted = errors.New("snapshot index update interrupted")

type indexedSnapshot struct {
	header *header.Header
	err    error
}

// snapshotIndex holds the decoded header of every snapshot of a repository,
// so that a header is read once per process rather than once per request. A
// header is written once under its identifier: an entry never goes stale,
// it only goes away with its snapshot.
type snapshotIndex struct {
	list    func() iter.Seq2[objects.MAC, error]
	loader  func() headerLoader // what one update reads its headers with
	refresh func() error        // nil when the local state is not to be refreshed
	now     func() time.Time
	stopped func() error // the error of the context of the server, once it stops

	// Through Do only: DoChan turns a panic in an update into a crash.
	flight    singleflight.Group
	refreshed time.Time // guarded by flight: updates never overlap

	mu      sync.Mutex
	entries map[objects.MAC]indexedSnapshot
}

// headerLoader reads the header of one snapshot.
type headerLoader func(objects.MAC) (*header.Header, error)

// snapshotLoader picks how an update reads its headers. GetSnapshot tries
// the header cache at every call, which is slow while another process holds
// it: then the headers are read from the store and the cache is left alone.
func snapshotLoader(repo *repository.Repository) headerLoader {
	if _, err := repo.AppContext().GetCache().Repository(repo.Configuration().RepositoryID); err != nil {
		return func(id objects.MAC) (*header.Header, error) {
			buf, err := repo.GetBlobBytes(resources.RT_SNAPSHOT, id)
			if err != nil {
				return nil, err
			}
			return header.NewFromBytes(buf)
		}
	}
	return func(id objects.MAC) (*header.Header, error) {
		hdr, _, err := snapshot.GetSnapshot(repo, id)
		return hdr, err
	}
}

func newSnapshotIndex(repo *repository.Repository, ctx *appcontext.AppContext, norefresh bool) *snapshotIndex {
	idx := &snapshotIndex{
		list:    repo.ListSnapshots,
		loader:  func() headerLoader { return snapshotLoader(repo) },
		now:     time.Now,
		stopped: repo.AppContext().Err,
		entries: make(map[objects.MAC]indexedSnapshot),
	}
	if !norefresh {
		idx.refresh = func() error {
			_, err := cached.RebuildStateFromStore(ctx, repo.Configuration().RepositoryID, ctx.StoreConfig, false)
			return err
		}
	}
	return idx
}

// snapshots brings the index up to date with the repository, then returns
// the header of every snapshot it could read, in no particular order, and
// one error per snapshot it could not. The headers are shared between
// callers and must not be modified.
//
// An update follows the server, not the request that started it: what it
// loads serves every later request, and a client may close its writing side
// and still read the answer.
func (idx *snapshotIndex) snapshots() ([]*header.Header, []error, error) {
	_, err, _ := idx.flight.Do("update", func() (any, error) {
		return nil, idx.update()
	})
	if err != nil {
		return nil, nil, err
	}

	idx.mu.Lock()
	defer idx.mu.Unlock()

	headers := make([]*header.Header, 0, len(idx.entries))
	var unreadable []error
	for _, entry := range idx.entries {
		if entry.header == nil {
			unreadable = append(unreadable, entry.err)
			continue
		}
		headers = append(headers, entry.header)
	}
	return headers, unreadable, nil
}

// readHeader loads one header. A panic under it is the error of that
// snapshot: in a worker nothing else would catch it, and the process would
// end. The error keeps the stack, and quotes the value, which may come from
// the store.
func readHeader(load headerLoader, id objects.MAC) (hdr *header.Header, err error) {
	defer func() {
		if r := recover(); r != nil {
			hdr, err = nil, fmt.Errorf("snapshot %x: panic: %q\n%s", id, fmt.Sprint(r), debug.Stack())
		}
	}()

	hdr, err = load(id)
	if err != nil {
		return nil, fmt.Errorf("snapshot %x: %w", id, err)
	}
	// An entry without a header counts as unreadable, and needs its error.
	if hdr == nil {
		return nil, fmt.Errorf("snapshot %x: no header", id)
	}
	return hdr, nil
}

// update refreshes the local state when its window has passed, forgets the
// snapshots that are gone and loads the headers the index lacks, those that
// could not be read last time included.
func (idx *snapshotIndex) update() error {
	if idx.refresh != nil && idx.now().Sub(idx.refreshed) >= stateRefreshWindow {
		if err := idx.refresh(); err != nil {
			return fmt.Errorf("refresh state: %w", err)
		}
		idx.refreshed = idx.now()
	}

	// Nothing is forgotten on a listing that failed part way.
	listed := make(map[objects.MAC]struct{})
	for id, err := range idx.list() {
		if err != nil {
			return fmt.Errorf("list snapshots: %w", err)
		}
		listed[id] = struct{}{}
	}

	idx.mu.Lock()
	for id := range idx.entries {
		if _, ok := listed[id]; !ok {
			delete(idx.entries, id)
		}
	}
	var missing []objects.MAC
	for id := range listed {
		if idx.entries[id].header == nil {
			missing = append(missing, id)
		}
	}
	idx.mu.Unlock()
	if len(missing) == 0 {
		return nil
	}

	load := idx.loader()
	var workers errgroup.Group
	workers.SetLimit(snapshotIndexWorkers)
	for _, id := range missing {
		if err := idx.stopped(); err != nil {
			_ = workers.Wait()
			return fmt.Errorf("%w: %w", errIndexInterrupted, err)
		}
		workers.Go(func() error {
			hdr, err := readHeader(load, id)
			idx.mu.Lock()
			idx.entries[id] = indexedSnapshot{header: hdr, err: err}
			idx.mu.Unlock()
			return nil
		})
	}
	_ = workers.Wait()
	return nil
}

// indexedSnapshots is what the index holds, for a handler. An update the
// server stopped under is answered as such, not logged as an unknown error.
func (ui *uiserver) indexedSnapshots() ([]*header.Header, []error, error) {
	headers, unreadable, err := ui.snapshots.snapshots()
	if errors.Is(err, errIndexInterrupted) {
		return nil, nil, &ApiError{
			HttpCode: http.StatusServiceUnavailable,
			ErrCode:  "interrupted",
			Message:  "server stopped before the snapshots were read",
		}
	}
	return headers, unreadable, err
}

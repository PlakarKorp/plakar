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
	"bytes"
	"context"
	"errors"
	"iter"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/PlakarKorp/kloset/caching"
	"github.com/PlakarKorp/kloset/caching/pebble"
	"github.com/PlakarKorp/kloset/objects"
	"github.com/PlakarKorp/kloset/snapshot/header"
	ptesting "github.com/PlakarKorp/plakar/testing"
	"github.com/stretchr/testify/require"
)

// fakeSnapshots stands for the repository under a snapshotIndex: the
// identifiers it lists, what each one loads, and a count of every call.
type fakeSnapshots struct {
	mu         sync.Mutex
	ids        []objects.MAC
	listErr    error // yielded once half of the identifiers are
	loadErr    map[objects.MAC]error
	loadPanic  map[objects.MAC]bool
	refreshErr error
	stopErr    error
	clock      time.Time
	hold       chan struct{} // when set, loads wait for it to be closed

	lists     int
	loads     map[objects.MAC]int
	refreshes int
	reading   int
	peak      int
}

func newFakeSnapshots(n int) *fakeSnapshots {
	f := &fakeSnapshots{
		loadErr:   make(map[objects.MAC]error),
		loadPanic: make(map[objects.MAC]bool),
		loads:     make(map[objects.MAC]int),
		clock:     time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC),
	}
	for i := range n {
		f.ids = append(f.ids, objects.MAC{byte(i >> 8), byte(i)})
	}
	return f
}

func (f *fakeSnapshots) index() *snapshotIndex {
	return &snapshotIndex{
		list:    f.list,
		loader:  func() headerLoader { return f.load },
		refresh: f.refresh,
		now:     f.now,
		stopped: f.stopped,
		entries: make(map[objects.MAC]indexedSnapshot),
	}
}

func (f *fakeSnapshots) list() iter.Seq2[objects.MAC, error] {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lists++
	ids, err := slices.Clone(f.ids), f.listErr

	return func(yield func(objects.MAC, error) bool) {
		if err != nil {
			ids = ids[:len(ids)/2]
		}
		for _, id := range ids {
			if !yield(id, nil) {
				return
			}
		}
		if err != nil {
			yield(objects.NilMac, err)
		}
	}
}

func (f *fakeSnapshots) load(id objects.MAC) (*header.Header, error) {
	f.mu.Lock()
	f.loads[id]++
	f.reading++
	f.peak = max(f.peak, f.reading)
	err, panics, hold := f.loadErr[id], f.loadPanic[id], f.hold
	f.mu.Unlock()

	if hold != nil {
		<-hold
	}

	f.mu.Lock()
	f.reading--
	f.mu.Unlock()

	if panics {
		panic("malformed header")
	}
	if err != nil {
		return nil, err
	}
	return &header.Header{Identifier: id}, nil
}

func (f *fakeSnapshots) refresh() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.refreshes++
	return f.refreshErr
}

func (f *fakeSnapshots) now() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.clock
}

func (f *fakeSnapshots) stopped() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.stopErr
}

// set changes what the fake answers from now on.
func (f *fakeSnapshots) set(change func(f *fakeSnapshots)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change(f)
}

// loaded returns how many times each identifier was loaded, in the order
// of the identifiers given.
func (f *fakeSnapshots) loaded(ids []objects.MAC) []int {
	f.mu.Lock()
	defer f.mu.Unlock()
	counts := make([]int, len(ids))
	for i, id := range ids {
		counts[i] = f.loads[id]
	}
	return counts
}

func headerIDs(headers []*header.Header) []objects.MAC {
	ids := make([]objects.MAC, len(headers))
	for i, h := range headers {
		ids[i] = h.Identifier
	}
	slices.SortFunc(ids, func(a, b objects.MAC) int { return bytes.Compare(a[:], b[:]) })
	return ids
}

func times(n, count int) []int {
	return slices.Repeat([]int{n}, count)
}

// TestSnapshotIndex pins what a use of the index returns and reads as the
// repository under it changes or fails.
func TestSnapshotIndex(t *testing.T) {
	errBoom := errors.New("boom")

	t.Run("a header is loaded once", func(t *testing.T) {
		f := newFakeSnapshots(3)
		idx := f.index()

		for range 2 {
			headers, unreadable, err := idx.snapshots()
			require.NoError(t, err)
			require.Empty(t, unreadable)
			require.Equal(t, f.ids, headerIDs(headers))
		}
		require.Equal(t, times(1, 3), f.loaded(f.ids))

		added := objects.MAC{0xff}
		f.set(func(f *fakeSnapshots) { f.ids = append(f.ids, added) })
		headers, _, err := idx.snapshots()
		require.NoError(t, err)
		require.Equal(t, f.ids, headerIDs(headers))
		require.Equal(t, times(1, 4), f.loaded(f.ids))
	})

	t.Run("a snapshot gone from the listing is forgotten", func(t *testing.T) {
		f := newFakeSnapshots(3)
		idx := f.index()
		_, _, err := idx.snapshots()
		require.NoError(t, err)

		f.set(func(f *fakeSnapshots) { f.ids = f.ids[1:] })
		headers, unreadable, err := idx.snapshots()
		require.NoError(t, err)
		require.Empty(t, unreadable)
		require.Equal(t, f.ids, headerIDs(headers))
	})

	t.Run("a listing error fails the use and forgets nothing", func(t *testing.T) {
		f := newFakeSnapshots(4)
		idx := f.index()
		_, _, err := idx.snapshots()
		require.NoError(t, err)

		// The failing listing only yields half of the snapshots first.
		f.set(func(f *fakeSnapshots) { f.listErr = errBoom })
		_, _, err = idx.snapshots()
		require.ErrorIs(t, err, errBoom)

		f.set(func(f *fakeSnapshots) { f.listErr = nil })
		headers, unreadable, err := idx.snapshots()
		require.NoError(t, err)
		require.Empty(t, unreadable)
		require.Equal(t, f.ids, headerIDs(headers))
		require.Equal(t, times(1, 4), f.loaded(f.ids))
	})

	t.Run("an unreadable header is counted and read again", func(t *testing.T) {
		f := newFakeSnapshots(3)
		bad := f.ids[1]
		f.loadErr[bad] = errBoom
		idx := f.index()

		for range 2 {
			headers, unreadable, err := idx.snapshots()
			require.NoError(t, err)
			require.Equal(t, []objects.MAC{f.ids[0], f.ids[2]}, headerIDs(headers))
			require.Len(t, unreadable, 1)
			require.ErrorIs(t, unreadable[0], errBoom)
		}
		require.Equal(t, []int{1, 2, 1}, f.loaded(f.ids))

		f.set(func(f *fakeSnapshots) { delete(f.loadErr, bad) })
		headers, unreadable, err := idx.snapshots()
		require.NoError(t, err)
		require.Empty(t, unreadable)
		require.Equal(t, f.ids, headerIDs(headers))
		require.Equal(t, []int{1, 3, 1}, f.loaded(f.ids))
	})

	t.Run("a load that panics is an unreadable header", func(t *testing.T) {
		f := newFakeSnapshots(3)
		bad := f.ids[1]
		f.loadPanic[bad] = true
		idx := f.index()

		headers, unreadable, err := idx.snapshots()
		require.NoError(t, err)
		require.Equal(t, []objects.MAC{f.ids[0], f.ids[2]}, headerIDs(headers))
		require.Len(t, unreadable, 1)
		require.ErrorContains(t, unreadable[0], `panic: "malformed header"`)
		require.ErrorContains(t, unreadable[0], "(*fakeSnapshots).load", "the stack of the panic")

		f.set(func(f *fakeSnapshots) { delete(f.loadPanic, bad) })
		headers, unreadable, err = idx.snapshots()
		require.NoError(t, err)
		require.Empty(t, unreadable)
		require.Equal(t, f.ids, headerIDs(headers))
		require.Equal(t, []int{1, 2, 1}, f.loaded(f.ids))
	})

	t.Run("a load that answers nothing is an unreadable header", func(t *testing.T) {
		f := newFakeSnapshots(1)
		idx := f.index()
		idx.loader = func() headerLoader {
			return func(objects.MAC) (*header.Header, error) { return nil, nil }
		}

		headers, unreadable, err := idx.snapshots()
		require.NoError(t, err)
		require.Empty(t, headers)
		require.Len(t, unreadable, 1)
		require.ErrorContains(t, unreadable[0], "no header")
	})

	t.Run("an unreadable snapshot that is gone is no longer counted", func(t *testing.T) {
		f := newFakeSnapshots(2)
		f.loadErr[f.ids[0]] = errBoom
		idx := f.index()
		_, unreadable, err := idx.snapshots()
		require.NoError(t, err)
		require.Len(t, unreadable, 1)

		f.set(func(f *fakeSnapshots) { f.ids = f.ids[1:] })
		headers, unreadable, err := idx.snapshots()
		require.NoError(t, err)
		require.Empty(t, unreadable)
		require.Equal(t, f.ids, headerIDs(headers))
	})

	t.Run("the state is refreshed once per window", func(t *testing.T) {
		f := newFakeSnapshots(1)
		idx := f.index()

		for _, step := range []struct {
			advance time.Duration
			want    int
		}{
			{0, 1},
			{0, 1},
			{stateRefreshWindow - time.Nanosecond, 1},
			{time.Nanosecond, 2},
			{stateRefreshWindow, 3},
		} {
			f.set(func(f *fakeSnapshots) { f.clock = f.clock.Add(step.advance) })
			_, _, err := idx.snapshots()
			require.NoError(t, err)
			require.Equal(t, step.want, f.refreshes)
		}
	})

	t.Run("a failed state refresh fails the use and is tried again", func(t *testing.T) {
		f := newFakeSnapshots(1)
		f.refreshErr = errBoom
		idx := f.index()

		_, _, err := idx.snapshots()
		require.ErrorIs(t, err, errBoom)
		require.Zero(t, f.lists)

		f.set(func(f *fakeSnapshots) { f.refreshErr = nil })
		headers, _, err := idx.snapshots()
		require.NoError(t, err)
		require.Len(t, headers, 1)
		require.Equal(t, 2, f.refreshes)
	})

	t.Run("without a refresh the state is left alone", func(t *testing.T) {
		f := newFakeSnapshots(1)
		idx := f.index()
		idx.refresh = nil

		headers, _, err := idx.snapshots()
		require.NoError(t, err)
		require.Len(t, headers, 1)
		require.Zero(t, f.refreshes)
	})
}

// TestSnapshotIndexConcurrentUses pins how uses at the same time share the
// header reads. Loads are held until the test lets them go, and
// synctest.Wait tells when every caller is parked.
func TestSnapshotIndexConcurrentUses(t *testing.T) {
	type result struct {
		headers []*header.Header
		err     error
	}
	use := func(idx *snapshotIndex) <-chan result {
		done := make(chan result, 1)
		go func() {
			headers, _, err := idx.snapshots()
			done <- result{headers, err}
		}()
		return done
	}

	t.Run("callers share one bounded update", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			f := newFakeSnapshots(3 * snapshotIndexWorkers)
			f.hold = make(chan struct{})
			idx := f.index()

			first := use(idx)
			synctest.Wait()
			second := use(idx)
			synctest.Wait()
			close(f.hold)

			for _, done := range []<-chan result{first, second} {
				res := <-done
				require.NoError(t, res.err)
				require.Equal(t, f.ids, headerIDs(res.headers))
			}
			require.Equal(t, 1, f.lists)
			require.Equal(t, 1, f.refreshes)
			require.Equal(t, times(1, len(f.ids)), f.loaded(f.ids))
			require.Equal(t, snapshotIndexWorkers, f.peak)
		})
	})

	t.Run("a server that stops interrupts the update for every caller", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			f := newFakeSnapshots(3 * snapshotIndexWorkers)
			f.hold = make(chan struct{})
			idx := f.index()

			first := use(idx)
			synctest.Wait()
			second := use(idx)
			synctest.Wait()
			f.set(func(f *fakeSnapshots) { f.stopErr = context.Canceled })
			close(f.hold)

			for _, done := range []<-chan result{first, second} {
				res := <-done
				require.ErrorIs(t, res.err, errIndexInterrupted)
				require.ErrorIs(t, res.err, context.Canceled)
			}
			// The reads under way ended, the others were not started.
			require.Zero(t, f.reading)
			require.Contains(t, f.loaded(f.ids), 0)
			require.Equal(t, 1, f.lists)
		})
	})
}

// TestSnapshotIndexStopsWithItsServer: an update reads no header once the
// context its server runs on is done.
func TestSnapshotIndexStopsWithItsServer(t *testing.T) {
	repo, ctx := ptesting.GenerateRepository(t, bytes.NewBuffer(nil), bytes.NewBuffer(nil), nil)
	snap := ptesting.GenerateSnapshot(t, repo, []ptesting.MockFile{ptesting.NewMockFile("a.txt", 0644, "a")})
	defer snap.Close()
	idx := newSnapshotIndex(repo, ctx, true)

	ctx.Cancel(nil)
	_, _, err := idx.snapshots()
	require.ErrorIs(t, err, errIndexInterrupted)
	require.ErrorIs(t, err, context.Canceled)
}

// TestSnapshotIndexHeaderCacheHeld: while another process holds the header
// cache, an update tries it once and reads its headers from the store, and
// the index is back on the cache once it opens again.
func TestSnapshotIndexHeaderCacheHeld(t *testing.T) {
	writer, _ := ptesting.GenerateRepository(t, bytes.NewBuffer(nil), bytes.NewBuffer(nil), nil)
	files := []ptesting.MockFile{ptesting.NewMockFile("a.txt", 0644, "a")}
	var want []*header.Header
	for range 4 {
		snap := ptesting.GenerateSnapshot(t, writer, files)
		defer snap.Close()
		want = append(want, snap.Header)
	}

	var (
		held  atomic.Bool
		opens atomic.Int32
	)
	held.Store(true)
	repo, ctx := openAsUI(t, writer, func(dir string) caching.Constructor {
		open := pebble.Constructor(dir)
		return func(version, name, repoid string, opt caching.Option) (caching.Cache, error) {
			// Every cache is opened here: the headers are in "repository".
			if name == "repository" {
				opens.Add(1)
				if held.Load() {
					return nil, pebble.ErrInUse
				}
			}
			return open(version, name, repoid, opt)
		}
	})
	opens.Store(0)

	idx := newSnapshotIndex(repo, ctx, false)
	now := time.Now()
	idx.now = func() time.Time { return now }

	// One open is tried for the whole fill, none when nothing is missing.
	for range 2 {
		headers, unreadable, err := idx.snapshots()
		require.NoError(t, err)
		require.Empty(t, unreadable)
		require.ElementsMatch(t, want, headers)
		require.EqualValues(t, 1, opens.Load())
	}

	held.Store(false)
	added := ptesting.GenerateSnapshot(t, writer, files)
	defer added.Close()
	now = now.Add(stateRefreshWindow)

	headers, unreadable, err := idx.snapshots()
	require.NoError(t, err)
	require.Empty(t, unreadable)
	require.ElementsMatch(t, append(want, added.Header), headers)
	require.EqualValues(t, 2, opens.Load())

	// The cache holds what was read through it, not what was read past it.
	cache, err := ctx.GetCache().Repository(repo.Configuration().RepositoryID)
	require.NoError(t, err)
	throughCache, err := cache.GetSnapshot(added.Header.Identifier)
	require.NoError(t, err)
	require.NotEmpty(t, throughCache)
	pastCache, err := cache.GetSnapshot(want[0].Identifier)
	require.NoError(t, err)
	require.Empty(t, pastCache)
}

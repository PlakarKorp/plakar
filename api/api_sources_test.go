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
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"iter"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/PlakarKorp/kloset/caching/pebble"
	"github.com/PlakarKorp/kloset/connectors"
	"github.com/PlakarKorp/kloset/objects"
	"github.com/PlakarKorp/kloset/snapshot/header"
	ptesting "github.com/PlakarKorp/plakar/testing"
	"github.com/stretchr/testify/require"
)

var (
	sourceData   = ptesting.MockSource{Type: "fs", Origin: "host-a", Root: "/data"}
	sourceBucket = ptesting.MockSource{Type: "s3", Origin: "bucket", Root: "/"}
)

// getSources answers a sources request, with its timestamps in UTC so that
// they compare with those of the headers.
func getSources(t *testing.T, h http.Handler, query string) RepositorySources {
	t.Helper()
	w := get(t, h, "/api/repository/sources"+query)
	require.Equal(t, http.StatusOK, w.Code, "body=%s", w.Body.String())

	var res RepositorySources
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res))
	for i := range res.Items {
		res.Items[i].First = res.Items[i].First.UTC()
		res.Items[i].Latest.Timestamp = res.Items[i].Latest.Timestamp.UTC()
	}
	return res
}

// sourceNames lists the sources of a page as type://origin+root, in order.
func sourceNames(res RepositorySources) []string {
	names := []string{}
	for _, source := range res.Items {
		name := source.Type + "://" + source.Origin + source.Root
		if source.NoSource {
			name = "no source"
		}
		names = append(names, name)
	}
	return names
}

// at is a time some minutes into a fixed hour, for hand-built values.
func at(minutes int) time.Time {
	return time.Date(2026, 12, 6, 12, minutes, 0, 0, time.UTC)
}

// headerSource is a source as a hand-built header records it.
func headerSource(typ, origin, root string, size uint64) header.Source {
	source := header.NewSource()
	source.Importer = header.Importer{Type: typ, Origin: origin, Directory: root}
	source.Summary.Directory.Size = size
	return source
}

// sourcesOver serves the sources endpoint over hand-built headers, for what
// a generated snapshot cannot record.
func sourcesOver(headers ...*header.Header) http.Handler {
	ui := &uiserver{snapshots: indexOver(headers...)}
	return JSONAPIView(ui.repositorySources)
}

// TestRepositorySources drives the sources endpoint over a repository whose
// snapshots have one source, two sources and none.
func TestRepositorySources(t *testing.T) {
	repo, ctx := ptesting.GenerateRepository(t, bytes.NewBuffer(nil), bytes.NewBuffer(nil), nil)
	file := ptesting.NewMockFile

	data1 := ptesting.GenerateSnapshot(t, repo, []ptesting.MockFile{file("a.txt", 0644, "a")},
		ptesting.WithSources(sourceData))
	defer data1.Close()
	data2 := ptesting.GenerateSnapshot(t, repo, []ptesting.MockFile{file("a.txt", 0644, "aa"), file("b.txt", 0644, "bbb")},
		ptesting.WithSources(sourceData))
	defer data2.Close()
	bucket := ptesting.GenerateSnapshot(t, repo, []ptesting.MockFile{file("c.txt", 0644, "cccc")},
		ptesting.WithSources(sourceBucket))
	defer bucket.Close()
	// In each of its two sources: a file of six bytes and an import error at
	// the root, a file of two bytes and an import error below it.
	both := ptesting.GenerateSnapshot(t, repo, nil,
		ptesting.WithSources(sourceData, sourceBucket),
		ptesting.WithGenerator(func(records chan<- *connectors.Record) {
			root, sub := ptesting.NewMockDir("/"), ptesting.NewMockDir("/sub")
			d, g := file("/d.txt", 0644, "dddddd"), file("/sub/g.txt", 0644, "gg")
			records <- root.ScanResult()
			records <- d.ScanResult()
			records <- connectors.NewError("/e.txt", errors.New("permission denied"))
			records <- sub.ScanResult()
			records <- g.ScanResult()
			records <- connectors.NewError("/sub/h.txt", errors.New("permission denied"))
		}))
	defer both.Close()
	none := ptesting.GenerateSnapshot(t, repo, nil, ptesting.WithSources())
	defer none.Close()

	mux := http.NewServeMux()
	SetupRoutes(mux, repo, ctx, "", true)

	t.Run("one entry per source", func(t *testing.T) {
		require.Equal(t, RepositorySources{
			Total: 3,
			// The snapshot with two sources is under both and counts once.
			Snapshots:  5,
			Unreadable: 0,
			Items: []RepositorySource{
				{
					NoSource:  true,
					Snapshots: 1,
					First:     none.Header.Timestamp.UTC(),
					Latest: RepositorySourceLatest{
						Snapshot:    none.Header.Identifier,
						Timestamp:   none.Header.Timestamp.UTC(),
						SourceIndex: -1,
					},
				},
				{
					Type: "fs", Origin: "host-a", Root: "/data",
					Snapshots: 3,
					TotalSize: 1 + 5 + 8,
					First:     data1.Header.Timestamp.UTC(),
					Latest: RepositorySourceLatest{
						Snapshot:    both.Header.Identifier,
						Timestamp:   both.Header.Timestamp.UTC(),
						SourceIndex: 0,
						Size:        6 + 2,
						Files:       1 + 1,
						Errors:      1 + 1,
					},
				},
				{
					Type: "s3", Origin: "bucket", Root: "/",
					Snapshots: 2,
					TotalSize: 4 + 8,
					First:     bucket.Header.Timestamp.UTC(),
					Latest: RepositorySourceLatest{
						Snapshot:    both.Header.Identifier,
						Timestamp:   both.Header.Timestamp.UTC(),
						SourceIndex: 1,
						Size:        6 + 2,
						Files:       1 + 1,
						Errors:      1 + 1,
					},
				},
			},
		}, getSources(t, mux, ""))
	})

	t.Run("the fields of an answer", func(t *testing.T) {
		w := get(t, mux, "/api/repository/sources?type=s3")
		require.Equal(t, http.StatusOK, w.Code, "body=%s", w.Body.String())
		require.JSONEq(t, fmt.Sprintf(`{
			"total": 1,
			"snapshots": 2,
			"unreadable": 0,
			"items": [{
				"type": "s3",
				"origin": "bucket",
				"root": "/",
				"no_source": false,
				"snapshots": 2,
				"total_size": 12,
				"first": %q,
				"latest": {
					"snapshot": %q,
					"timestamp": %q,
					"source_index": 1,
					"size": 8,
					"files": 2,
					"errors": 2
				}
			}]
		}`,
			bucket.Header.Timestamp.Format(time.RFC3339Nano),
			hex.EncodeToString(both.Header.Identifier[:]),
			both.Header.Timestamp.Format(time.RFC3339Nano),
		), w.Body.String())
	})

	t.Run("filters", func(t *testing.T) {
		for _, tc := range []struct {
			query     string
			want      []string
			snapshots int
		}{
			{"?type=fs", []string{"fs://host-a/data"}, 3},
			{"?type=FS", []string{"fs://host-a/data"}, 3},
			{"?type=f", []string{}, 0},
			{"?origin=bucket", []string{"s3://bucket/"}, 2},
			{"?origin=Bucket", []string{}, 0},
			{"?origin=buck", []string{}, 0},
			{"?origin=-a", []string{}, 0},
			{"?root=/data", []string{"fs://host-a/data"}, 3},
			{"?root=/DATA", []string{}, 0},
			{"?root=data", []string{}, 0},
			{"?root=/data/", []string{}, 0},
			{"?root=/", []string{"s3://bucket/"}, 2},
			{"?type=s3&origin=bucket&root=/", []string{"s3://bucket/"}, 2},
			{"?type=s3&origin=host-a", []string{}, 0},
			// Given empty, a parameter matches what records nothing there.
			{"?type=", []string{"no source"}, 1},
			{"?type=&origin=&root=", []string{"no source"}, 1},
			{"?type=fs&origin=", []string{}, 0},
		} {
			t.Run(tc.query, func(t *testing.T) {
				res := getSources(t, mux, tc.query)
				require.Equal(t, tc.want, sourceNames(res))
				require.Equal(t, len(tc.want), res.Total)
				require.Equal(t, tc.snapshots, res.Snapshots)
			})
		}
	})

	t.Run("sort", func(t *testing.T) {
		const none, data, bucket = "no source", "fs://host-a/data", "s3://bucket/"
		for _, tc := range []struct {
			sort string
			want []string
		}{
			{"", []string{none, data, bucket}},
			{"-Latest", []string{none, data, bucket}},
			{"Snapshots", []string{none, bucket, data}},
			// Both real sources hold 8 bytes in their latest snapshot.
			{"-Size,-Type", []string{bucket, data, none}},
			{" -Size , -Type ", []string{bucket, data, none}},
		} {
			t.Run(tc.sort, func(t *testing.T) {
				query := "?sort=" + url.QueryEscape(tc.sort)
				require.Equal(t, tc.want, sourceNames(getSources(t, mux, query)))
			})
		}
	})

	t.Run("paging", func(t *testing.T) {
		for _, tc := range []struct {
			query string
			want  []string
		}{
			{"?limit=2", []string{"no source", "fs://host-a/data"}},
			{"?offset=1&limit=1", []string{"fs://host-a/data"}},
			{"?offset=2&limit=5", []string{"s3://bucket/"}},
			{"?offset=3", []string{}},
			{"?offset=9", []string{}},
		} {
			t.Run(tc.query, func(t *testing.T) {
				res := getSources(t, mux, tc.query)
				require.Equal(t, tc.want, sourceNames(res))
				require.Equal(t, 3, res.Total)
				require.Equal(t, 5, res.Snapshots)
			})
		}

		w := get(t, mux, "/api/repository/sources?offset=9")
		require.JSONEq(t, `{"total":3,"snapshots":5,"unreadable":0,"items":[]}`, w.Body.String())
	})

	t.Run("bad parameters are a 400", func(t *testing.T) {
		for _, query := range []string{
			"offset=-1", "offset=x", "limit=0", "limit=x",
			"sort=Bogus", "sort=-", "sort=Type,nope", "sort=Type,Type", "sort=Type,-Type",
			// A query that does not decode is refused whole, not read in part.
			"root=%ZZ", "type=%", "type=fs;origin=host-a", "limit=%ZZ", "nothing=%ZZ",
		} {
			t.Run(query, func(t *testing.T) {
				w := get(t, mux, "/api/repository/sources?"+query)
				require.Equal(t, http.StatusBadRequest, w.Code, "body=%s", w.Body.String())
			})
		}

		// No parameter is to blame for a query that does not decode.
		w := get(t, mux, "/api/repository/sources?nothing=%ZZ")
		var res ApiErrorRes
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res))
		require.Equal(t, "bad-request", res.Error.ErrCode)
		require.Empty(t, res.Error.Params)
		require.Contains(t, res.Error.Message, "failed to decode request query")
	})

	// Last: it deletes snapshots from the shared repository.
	t.Run("a deleted snapshot no longer counts", func(t *testing.T) {
		require.NoError(t, repo.DeleteSnapshot(both.Header.Identifier))
		require.NoError(t, repo.DeleteSnapshot(none.Header.Identifier))
		require.NoError(t, repo.RebuildState())

		res := getSources(t, mux, "")
		require.Equal(t, []string{"fs://host-a/data", "s3://bucket/"}, sourceNames(res))
		require.Equal(t, 3, res.Snapshots)
		require.Equal(t, 2, res.Items[0].Snapshots)
		require.Equal(t, uint64(1+5), res.Items[0].TotalSize)
		require.Equal(t, data2.Header.Identifier, res.Items[0].Latest.Snapshot)
		require.Equal(t, uint64(2), res.Items[0].Latest.Files)
		require.Equal(t, 1, res.Items[1].Snapshots)
		require.Equal(t, bucket.Header.Identifier, res.Items[1].Latest.Snapshot)
	})
}

// TestSummarizeSourcesInAnyOrder: the index hands the snapshots over in no
// particular order, and the summary of a source must not depend on it.
func TestSummarizeSourcesInAnyOrder(t *testing.T) {
	data := func(size uint64) header.Source {
		return headerSource("fs", "host-a", "/data", size)
	}
	headers := []*header.Header{
		{Identifier: objects.MAC{1}, Timestamp: at(0), Sources: []header.Source{data(1)}},
		{Identifier: objects.MAC{2}, Timestamp: at(1), Sources: []header.Source{data(2), data(4)}},
		// Two snapshots of the same minute: the greater identifier is the latest.
		{Identifier: objects.MAC{3}, Timestamp: at(2), Sources: []header.Source{data(8)}},
		{Identifier: objects.MAC{4}, Timestamp: at(2), Sources: []header.Source{data(16)}},
		{Identifier: objects.MAC{5}, Timestamp: at(0)},
		{Identifier: objects.MAC{6}, Timestamp: at(3)},
	}
	want := []RepositorySource{
		{
			NoSource:  true,
			Snapshots: 2,
			First:     at(0),
			Latest:    RepositorySourceLatest{Snapshot: objects.MAC{6}, Timestamp: at(3), SourceIndex: -1},
		},
		{
			Type: "fs", Origin: "host-a", Root: "/data",
			Snapshots: 4,
			TotalSize: 1 + 2 + 4 + 8 + 16,
			First:     at(0),
			Latest:    RepositorySourceLatest{Snapshot: objects.MAC{4}, Timestamp: at(2), Size: 16},
		},
	}

	rng := rand.New(rand.NewPCG(1, 2))
	for range 50 {
		rng.Shuffle(len(headers), func(i, j int) { headers[i], headers[j] = headers[j], headers[i] })

		sources, snapshots := summarizeSources(headers, sourceFilter(nil))
		slices.SortFunc(sources, func(a, b RepositorySource) int { return strings.Compare(a.Type, b.Type) })
		require.Equal(t, want, sources)
		require.Equal(t, len(headers), snapshots)
	}
}

// sortSources returns the sources in the order the sort parameter gives.
func sortSources(t *testing.T, sort string, sources ...RepositorySource) []RepositorySource {
	t.Helper()
	order, err := sourceOrder(url.Values{"sort": {sort}}, "sort")
	require.NoError(t, err)
	slices.SortFunc(sources, order)
	return sources
}

func TestSourceOrder(t *testing.T) {
	low := RepositorySource{
		Type: "a", Origin: "a", Root: "a",
		Snapshots: 1, TotalSize: 1, First: at(1),
		Latest: RepositorySourceLatest{Timestamp: at(1), Size: 1},
	}
	high := RepositorySource{
		Type: "b", Origin: "b", Root: "b",
		Snapshots: 2, TotalSize: 2, First: at(2),
		Latest: RepositorySourceLatest{Timestamp: at(2), Size: 2},
	}

	t.Run("a key orders on its own field", func(t *testing.T) {
		for _, tc := range []struct {
			key string
			set func(to *RepositorySource, from RepositorySource)
		}{
			{"Type", func(to *RepositorySource, from RepositorySource) { to.Type = from.Type }},
			{"Origin", func(to *RepositorySource, from RepositorySource) { to.Origin = from.Origin }},
			{"Root", func(to *RepositorySource, from RepositorySource) { to.Root = from.Root }},
			{"Snapshots", func(to *RepositorySource, from RepositorySource) { to.Snapshots = from.Snapshots }},
			{"TotalSize", func(to *RepositorySource, from RepositorySource) { to.TotalSize = from.TotalSize }},
			{"First", func(to *RepositorySource, from RepositorySource) { to.First = from.First }},
			{"Latest", func(to *RepositorySource, from RepositorySource) { to.Latest.Timestamp = from.Latest.Timestamp }},
			{"Size", func(to *RepositorySource, from RepositorySource) { to.Latest.Size = from.Latest.Size }},
		} {
			t.Run(tc.key, func(t *testing.T) {
				// a is before b on the key and after it on every other field.
				a, b := high, low
				tc.set(&a, low)
				tc.set(&b, high)

				require.Equal(t, []RepositorySource{a, b}, sortSources(t, tc.key, b, a))
				require.Equal(t, []RepositorySource{b, a}, sortSources(t, "-"+tc.key, a, b))
			})
		}
	})

	t.Run("ties fall back to type, origin and root", func(t *testing.T) {
		source := func(typ, origin, root string) RepositorySource {
			return RepositorySource{Type: typ, Origin: origin, Root: root}
		}
		for _, tc := range []struct {
			name          string
			sort          string
			first, second RepositorySource
		}{
			{"type comes first", "", source("a", "z", "z"), source("b", "a", "a")},
			{"then origin", "", source("a", "a", "z"), source("a", "b", "a")},
			{"then root", "", source("a", "a", "a"), source("a", "a", "b")},
			{"under a key", "Snapshots", source("a", "a", "z"), source("a", "b", "a")},
			{"ascending under a descending key", "-Snapshots", source("a", "a", "z"), source("a", "b", "a")},
			{"no source before a source of empty values", "", RepositorySource{NoSource: true}, RepositorySource{}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				want := []RepositorySource{tc.first, tc.second}
				require.Equal(t, want, sortSources(t, tc.sort, tc.first, tc.second))
				require.Equal(t, want, sortSources(t, tc.sort, tc.second, tc.first))
			})
		}
	})

	t.Run("a key is known and given once", func(t *testing.T) {
		for _, tc := range []struct {
			sort string
			want string
		}{
			{"Bogus", "invalid sort key: Bogus"},
			{"-", "invalid sort key: -"},
			{"type", "invalid sort key: type"},
			{"Type,nope", "invalid sort key: nope"},
			{"Type,Type", "duplicate sort key: Type"},
			{"Type,-Type", "duplicate sort key: -Type"},
			{"-Size,Type, -Size", "duplicate sort key: -Size"},
		} {
			t.Run(tc.sort, func(t *testing.T) {
				_, err := sourceOrder(url.Values{"sort": {tc.sort}}, "sort")

				var apiErr *ApiError
				require.ErrorAs(t, err, &apiErr)
				require.Equal(t, http.StatusBadRequest, apiErr.HttpCode)
				require.Equal(t, tc.want, apiErr.Params["sort"].Message)
			})
		}
	})
}

// TestRepositorySourcesEdges covers what the shared fixture cannot hold.
func TestRepositorySourcesEdges(t *testing.T) {
	t.Run("an empty repository has no source", func(t *testing.T) {
		repo, ctx := ptesting.GenerateRepository(t, bytes.NewBuffer(nil), bytes.NewBuffer(nil), nil)
		mux := http.NewServeMux()
		SetupRoutes(mux, repo, ctx, "", true)

		w := get(t, mux, "/api/repository/sources")
		require.Equal(t, http.StatusOK, w.Code, "body=%s", w.Body.String())
		require.JSONEq(t, `{"total":0,"snapshots":0,"unreadable":0,"items":[]}`, w.Body.String())
	})

	t.Run("the same source twice in a snapshot is one snapshot", func(t *testing.T) {
		repo, ctx := ptesting.GenerateRepository(t, bytes.NewBuffer(nil), bytes.NewBuffer(nil), nil)
		files := []ptesting.MockFile{ptesting.NewMockFile("a.txt", 0644, "aaa")}
		// The older snapshot is the one with the source twice.
		twice := ptesting.GenerateSnapshot(t, repo, files, ptesting.WithSources(sourceData, sourceData))
		defer twice.Close()
		once := ptesting.GenerateSnapshot(t, repo, files, ptesting.WithSources(sourceData))
		defer once.Close()
		mux := http.NewServeMux()
		SetupRoutes(mux, repo, ctx, "", true)

		res := getSources(t, mux, "")
		require.Equal(t, []string{"fs://host-a/data"}, sourceNames(res))
		require.Equal(t, 2, res.Snapshots)
		require.Equal(t, 2, res.Items[0].Snapshots)
		require.Equal(t, uint64(3*3), res.Items[0].TotalSize)
		require.Equal(t, once.Header.Identifier, res.Items[0].Latest.Snapshot)
	})

	// By hand: a backup counts every error under Below, a header need not.
	t.Run("the figures of a source add up its root and what is below", func(t *testing.T) {
		source := headerSource("fs", "host-a", "/data", 1)
		source.Summary.Directory.Files = 2
		source.Summary.Directory.Errors = 4
		source.Summary.Below.Size = 8
		source.Summary.Below.Files = 16
		source.Summary.Below.Errors = 32

		res := getSources(t, sourcesOver(&header.Header{Sources: []header.Source{source}}), "")
		require.Len(t, res.Items, 1)
		require.Equal(t, uint64(1+8), res.Items[0].TotalSize)
		require.Equal(t, uint64(1+8), res.Items[0].Latest.Size)
		require.Equal(t, uint64(2+16), res.Items[0].Latest.Files)
		require.Equal(t, uint64(4+32), res.Items[0].Latest.Errors)
	})

	t.Run("a parameter given empty matches what records nothing there", func(t *testing.T) {
		handler := sourcesOver(
			&header.Header{Identifier: objects.MAC{1}, Sources: []header.Source{headerSource("fs", "host-a", "/data", 1)}},
			&header.Header{Identifier: objects.MAC{2}, Sources: []header.Source{headerSource("fs", "", "/data", 1)}},
			&header.Header{Identifier: objects.MAC{3}, Sources: []header.Source{headerSource("fs", "host-a", "", 1)}},
			&header.Header{Identifier: objects.MAC{4}, Sources: []header.Source{headerSource("", "", "", 1)}},
			&header.Header{Identifier: objects.MAC{5}},
		)
		const none, empty, noOrigin, noRoot, full = "no source", "://", "fs:///data", "fs://host-a", "fs://host-a/data"
		for _, tc := range []struct {
			query string
			want  []string
		}{
			{"", []string{none, empty, noOrigin, noRoot, full}},
			{"?type=fs", []string{noOrigin, noRoot, full}},
			{"?origin=", []string{none, empty, noOrigin}},
			{"?type=fs&origin=", []string{noOrigin}},
			{"?root=", []string{none, empty, noRoot}},
			{"?type=fs&root=", []string{noRoot}},
			{"?type=", []string{none, empty}},
			{"?type=&origin=&root=", []string{none, empty}},
			{"?sort=-Type", []string{noOrigin, noRoot, full, none, empty}},
		} {
			t.Run(tc.query, func(t *testing.T) {
				res := getSources(t, handler, tc.query)
				require.Equal(t, tc.want, sourceNames(res))
				require.Equal(t, len(tc.want), res.Snapshots)
			})
		}
	})

	t.Run("a page holds 50 sources unless told otherwise", func(t *testing.T) {
		var headers []*header.Header
		for i := range 60 {
			headers = append(headers, &header.Header{
				Identifier: objects.MAC{byte(i)},
				Sources:    []header.Source{headerSource("fs", fmt.Sprintf("host-%02d", i), "/", 1)},
			})
		}
		handler := sourcesOver(headers...)

		res := getSources(t, handler, "")
		require.Len(t, res.Items, 50)
		require.Equal(t, 60, res.Total)
		require.Len(t, getSources(t, handler, "?limit=60").Items, 60)
	})

	t.Run("a token is required", func(t *testing.T) {
		mux, _, snap, _ := server(t, "secret-token")
		defer snap.Close()

		w := get(t, mux, "/api/repository/sources")
		require.Equal(t, http.StatusUnauthorized, w.Code)
	})
}

// TestRepositorySourcesFailures makes the repository fail under the index
// of the handler and checks what the endpoint answers.
func TestRepositorySourcesFailures(t *testing.T) {
	repo, ctx := ptesting.GenerateRepository(t, bytes.NewBuffer(nil), bytes.NewBuffer(nil), nil)
	files := []ptesting.MockFile{ptesting.NewMockFile("a.txt", 0644, "a")}
	data := ptesting.GenerateSnapshot(t, repo, files, ptesting.WithSources(sourceData))
	defer data.Close()
	bucket := ptesting.GenerateSnapshot(t, repo, files, ptesting.WithSources(sourceBucket))
	defer bucket.Close()

	errBoom := errors.New("boom")
	both := []string{"fs://host-a/data", "s3://bucket/"}

	newHandler := func() (http.Handler, *snapshotIndex) {
		ui := &uiserver{repository: repo, ctx: ctx, snapshots: newSnapshotIndex(repo, ctx, true)}
		return JSONAPIView(ui.repositorySources), ui.snapshots
	}

	t.Run("a listing error is a 500 and loses nothing", func(t *testing.T) {
		handler, idx := newHandler()
		require.Equal(t, both, sourceNames(getSources(t, handler, "")))

		list := idx.list
		idx.list = func() iter.Seq2[objects.MAC, error] {
			return func(yield func(objects.MAC, error) bool) { yield(objects.NilMac, errBoom) }
		}
		w := get(t, handler, "/api/repository/sources")
		require.Equal(t, http.StatusInternalServerError, w.Code, "body=%s", w.Body.String())

		idx.list = list
		var loads atomic.Int32
		loader := idx.loader
		idx.loader = func() headerLoader {
			load := loader()
			return func(id objects.MAC) (*header.Header, error) {
				loads.Add(1)
				return load(id)
			}
		}
		require.Equal(t, both, sourceNames(getSources(t, handler, "")))
		require.Zero(t, loads.Load())
	})

	t.Run("an unreadable snapshot is counted and left out until it reads", func(t *testing.T) {
		handler, idx := newHandler()
		loader := idx.loader
		idx.loader = func() headerLoader {
			load := loader()
			return func(id objects.MAC) (*header.Header, error) {
				if id == bucket.Header.Identifier {
					return nil, errBoom
				}
				return load(id)
			}
		}

		// At every request, and whatever the filter.
		for _, tc := range []struct {
			query string
			want  []string
		}{
			{"", []string{"fs://host-a/data"}},
			{"?type=fs", []string{"fs://host-a/data"}},
			{"?type=s3", []string{}},
		} {
			res := getSources(t, handler, tc.query)
			require.Equal(t, tc.want, sourceNames(res))
			require.Equal(t, len(tc.want), res.Snapshots)
			require.Equal(t, 1, res.Unreadable)
		}

		idx.loader = loader
		res := getSources(t, handler, "")
		require.Equal(t, both, sourceNames(res))
		require.Equal(t, 2, res.Snapshots)
		require.Zero(t, res.Unreadable)
	})

	t.Run("a request that has ended still gets the whole answer", func(t *testing.T) {
		handler, idx := newHandler()
		ended, cancel := context.WithCancel(t.Context())
		cancel()
		getEnded := func() RepositorySources {
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, httptest.NewRequest("GET", "/api/repository/sources", nil).WithContext(ended))
			require.Equal(t, http.StatusOK, w.Code, "body=%s", w.Body.String())
			var res RepositorySources
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res))
			return res
		}

		// On an index that read nothing yet.
		loader := idx.loader
		idx.loader = func() headerLoader {
			load := loader()
			return func(id objects.MAC) (*header.Header, error) {
				if id == bucket.Header.Identifier {
					return nil, errBoom
				}
				return load(id)
			}
		}
		res := getEnded()
		require.Equal(t, []string{"fs://host-a/data"}, sourceNames(res))
		require.Equal(t, 1, res.Unreadable)

		// And on one with a header left to read.
		idx.loader = loader
		res = getEnded()
		require.Equal(t, both, sourceNames(res))
		require.Zero(t, res.Unreadable)
	})

	t.Run("a server that stops before the headers are read is a 503", func(t *testing.T) {
		repo, ctx := ptesting.GenerateRepository(t, bytes.NewBuffer(nil), bytes.NewBuffer(nil), nil)
		snap := ptesting.GenerateSnapshot(t, repo, files)
		defer snap.Close()
		ui := &uiserver{repository: repo, ctx: ctx, snapshots: newSnapshotIndex(repo, ctx, true)}

		ctx.Cancel(nil)
		w := get(t, JSONAPIView(ui.repositorySources), "/api/repository/sources")
		require.Equal(t, http.StatusServiceUnavailable, w.Code, "body=%s", w.Body.String())
		var res ApiErrorRes
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res))
		require.Equal(t, "interrupted", res.Error.ErrCode)
	})
}

// TestRepositorySourcesRefreshesState: what another process writes to or
// deletes from the store shows once the refresh window of the index has
// passed, and never with norefresh.
func TestRepositorySourcesRefreshesState(t *testing.T) {
	writer, _ := ptesting.GenerateRepository(t, bytes.NewBuffer(nil), bytes.NewBuffer(nil), nil)
	files := []ptesting.MockFile{ptesting.NewMockFile("a.txt", 0644, "a")}
	first := ptesting.GenerateSnapshot(t, writer, files, ptesting.WithSources(sourceData))
	defer first.Close()

	repo, ctx := openAsUI(t, writer, pebble.Constructor)
	now := time.Now()
	handler := func(norefresh bool) http.Handler {
		ui := &uiserver{repository: repo, ctx: ctx, snapshots: newSnapshotIndex(repo, ctx, norefresh)}
		ui.snapshots.now = func() time.Time { return now }
		return JSONAPIView(ui.repositorySources)
	}
	stale, fresh := handler(true), handler(false)

	require.Equal(t, []string{"fs://host-a/data"}, sourceNames(getSources(t, fresh, "")))

	second := ptesting.GenerateSnapshot(t, writer, files, ptesting.WithSources(sourceBucket))
	defer second.Close()

	require.Equal(t, []string{"fs://host-a/data"}, sourceNames(getSources(t, stale, "")))
	require.Equal(t, []string{"fs://host-a/data"}, sourceNames(getSources(t, fresh, "")))

	now = now.Add(stateRefreshWindow)
	require.Equal(t, []string{"fs://host-a/data", "s3://bucket/"}, sourceNames(getSources(t, fresh, "")))

	require.NoError(t, writer.DeleteSnapshot(first.Header.Identifier))
	require.Equal(t, []string{"fs://host-a/data", "s3://bucket/"}, sourceNames(getSources(t, fresh, "")))

	now = now.Add(stateRefreshWindow)
	require.Equal(t, []string{"s3://bucket/"}, sourceNames(getSources(t, fresh, "")))
}

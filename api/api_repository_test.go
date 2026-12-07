package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"iter"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/PlakarKorp/kloset/objects"
	"github.com/PlakarKorp/kloset/repository"
	"github.com/PlakarKorp/kloset/snapshot"
	"github.com/PlakarKorp/kloset/snapshot/header"
	ptesting "github.com/PlakarKorp/plakar/testing"
	"github.com/stretchr/testify/require"
)

// TestRepositoryEmpty checks some basic things on an empty kloset.
func TestRepositoryEmpty(t *testing.T) {
	repo, ctx := ptesting.GenerateRepository(t, bytes.NewBuffer(nil), bytes.NewBuffer(nil), nil)
	mux := http.NewServeMux()
	SetupRoutes(mux, repo, ctx, "", true)

	t.Run("empty repository serves 200", func(t *testing.T) {
		for _, path := range []string{
			"/api/repository/snapshots",
			"/api/repository/importer-types",
			"/api/repository/locate-pathname",
			"/api/repository/info",
		} {
			w := get(t, mux, path)
			require.Equal(t, http.StatusOK, w.Code, "path=%s body=%s", path, w.Body.String())
		}
	})

	t.Run("info empty efficiency", func(t *testing.T) {
		// A repository with no snapshots has logicalSize == 0, which drives the
		// efficiency = -1 branch in repositoryInfo.
		w := get(t, mux, "/api/repository/info")
		require.Equal(t, http.StatusOK, w.Code, "body=%s", w.Body.String())

		var resp Item[RepositoryInfoResponse]
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
		require.Equal(t, float64(-1), resp.Item.Snapshots.Efficiency)
		require.Equal(t, 0, resp.Item.Snapshots.Total)
		require.Len(t, resp.Item.Snapshots.SnapshotsPerDay, 30)
		require.Nil(t, resp.Item.Snapshots.LastSnapshot)
	})
}

// TestRepository drives the repository endpoints against a single populated
// repository.
func TestRepository(t *testing.T) {
	mux, _, snap, _ := server(t, "")
	defer snap.Close()

	t.Run("info", func(t *testing.T) {
		// The populated-efficiency branch (logicalSize > 0).
		w := get(t, mux, "/api/repository/info")
		require.Equal(t, http.StatusOK, w.Code, "body=%s", w.Body.String())

		var resp Item[RepositoryInfoResponse]
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
		require.GreaterOrEqual(t, resp.Item.Snapshots.Total, 1)
		require.NotNil(t, resp.Item.Snapshots.LastSnapshot)
		require.NotEmpty(t, resp.Item.OS)
		require.NotEmpty(t, resp.Item.Arch)
		require.True(t, resp.Item.Browsable)
	})

	t.Run("importer types", func(t *testing.T) {
		w := get(t, mux, "/api/repository/importer-types")
		require.Equal(t, http.StatusOK, w.Code, "body=%s", w.Body.String())
		var items Items[map[string]string]
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &items))
		require.Equal(t, items.Total, len(items.Items))
	})

	t.Run("locate-pathname exact window", func(t *testing.T) {
		// A resource that resolves in the single snapshot. With limit=1 and offset=0,
		// offset+limit == len(locations), exercising the exact-window slice branch
		// (locations[offset:offset+limit]) rather than the tail branch.
		w := get(t, mux, "/api/repository/locate-pathname?resource=/subdir/dummy.txt&limit=1&offset=0")
		require.Equal(t, http.StatusOK, w.Code, "body=%s", w.Body.String())
		var items Items[json.RawMessage]
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &items))
		require.GreaterOrEqual(t, items.Total, 1)
	})

	t.Run("locate-pathname default sort asc", func(t *testing.T) {
		// No explicit sort -> default ascending Timestamp sortFunc branch.
		w := get(t, mux, "/api/repository/locate-pathname?resource=/subdir/dummy.txt")
		require.Equal(t, http.StatusOK, w.Code, "body=%s", w.Body.String())
		require.Contains(t, w.Body.String(), "total")
	})

	t.Run("locate-pathname filters", func(t *testing.T) {
		// Resource that exists in the snapshot.
		w := get(t, mux, "/api/repository/locate-pathname?resource=/subdir/dummy.txt&sort=-Timestamp")
		require.Equal(t, http.StatusOK, w.Code, "body=%s", w.Body.String())
		require.Contains(t, w.Body.String(), "total")

		// importerType filter that matches nothing.
		w = get(t, mux, "/api/repository/locate-pathname?resource=/subdir/dummy.txt&importerType=nope")
		require.Equal(t, http.StatusOK, w.Code, "body=%s", w.Body.String())

		// importerOrigin filter that matches nothing.
		w = get(t, mux, "/api/repository/locate-pathname?resource=/subdir/dummy.txt&importerOrigin=nope")
		require.Equal(t, http.StatusOK, w.Code, "body=%s", w.Body.String())

		// importerDirectory filter that matches nothing.
		w = get(t, mux, "/api/repository/locate-pathname?resource=/subdir/dummy.txt&importerDirectory=nope")
		require.Equal(t, http.StatusOK, w.Code, "body=%s", w.Body.String())

		// Resource that does not resolve in any snapshot -> empty result, 200.
		w = get(t, mux, "/api/repository/locate-pathname?resource=/no/such/file")
		require.Equal(t, http.StatusOK, w.Code, "body=%s", w.Body.String())

		// invalid sort key -> 400.
		w = get(t, mux, "/api/repository/locate-pathname?resource=/subdir/dummy.txt&sort=Bogus")
		require.Equal(t, http.StatusBadRequest, w.Code, "body=%s", w.Body.String())

		// offset beyond results.
		w = get(t, mux, "/api/repository/locate-pathname?resource=/subdir/dummy.txt&offset=1000")
		require.Equal(t, http.StatusOK, w.Code, "body=%s", w.Body.String())
	})

	t.Run("locate-pathname param errors", func(t *testing.T) {
		for _, q := range []string{"offset=abc", "limit=abc", "sort=NoSuchKey"} {
			t.Run(q, func(t *testing.T) {
				w := get(t, mux, "/api/repository/locate-pathname?"+q)
				require.GreaterOrEqual(t, w.Code, 400, "body=%s", w.Body.String())
			})
		}
	})
}

// listSnapshots answers a snapshots request: the identifiers of its page, in
// order, and the total of the whole result.
func listSnapshots(t *testing.T, h http.Handler, query string) ([]objects.MAC, int) {
	t.Helper()
	w := get(t, h, "/api/repository/snapshots"+query)
	require.Equal(t, http.StatusOK, w.Code, "body=%s", w.Body.String())

	var res Items[header.Header]
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res))
	ids := []objects.MAC{}
	for _, h := range res.Items {
		ids = append(ids, h.Identifier)
	}
	return ids, res.Total
}

// builtHeaders returns n hand-built headers, the i-th identified by i, in one
// of three minutes in turn.
func builtHeaders(n int) []*header.Header {
	headers := make([]*header.Header, n)
	for i := range headers {
		headers[i] = &header.Header{Identifier: objects.MAC{byte(i)}, Timestamp: at(i % 3)}
	}
	return headers
}

// TestRepositorySnapshots drives the snapshot list over a repository whose
// snapshots have one source, two sources and none.
func TestRepositorySnapshots(t *testing.T) {
	repo, ctx := ptesting.GenerateRepository(t, bytes.NewBuffer(nil), bytes.NewBuffer(nil), nil)
	files := []ptesting.MockFile{ptesting.NewMockFile("a.txt", 0644, "a")}

	// Oldest first.
	names := make(map[objects.MAC]string)
	generate := func(name string, sources ...ptesting.MockSource) *snapshot.Snapshot {
		snap := ptesting.GenerateSnapshot(t, repo, files, ptesting.WithSources(sources...))
		t.Cleanup(func() { snap.Close() })
		names[snap.Header.Identifier] = name
		return snap
	}
	generate("data1", sourceData)
	data2 := generate("data2", sourceData)
	bucket := generate("bucket", sourceBucket)
	both := generate("both", sourceData, sourceBucket)
	generate("none")

	mux := http.NewServeMux()
	SetupRoutes(mux, repo, ctx, "", true)

	list := func(t *testing.T, query string) ([]string, int) {
		t.Helper()
		ids, total := listSnapshots(t, mux, query)
		page := []string{}
		for _, id := range ids {
			page = append(page, names[id])
		}
		return page, total
	}
	timestamp := func(snap *snapshot.Snapshot) string {
		return url.QueryEscape(snap.Header.Timestamp.Format(time.RFC3339Nano))
	}

	t.Run("filters, order and paging", func(t *testing.T) {
		for _, tc := range []struct {
			query string
			want  []string
			total int
		}{
			{"", []string{"data1", "data2", "bucket", "both", "none"}, 5},
			{"?sort=Timestamp", []string{"data1", "data2", "bucket", "both", "none"}, 5},
			{"?sort=-Timestamp", []string{"none", "both", "bucket", "data2", "data1"}, 5},
			{"?limit=2", []string{"data1", "data2"}, 5},
			{"?offset=1&limit=2", []string{"data2", "bucket"}, 5},
			{"?offset=3&limit=5", []string{"both", "none"}, 5},
			{"?sort=-Timestamp&offset=4&limit=1", []string{"data1"}, 5},
			{"?offset=5", []string{}, 5},
			{"?offset=9", []string{}, 5},
			// The importer is the type of the first source, whatever its case.
			{"?importer=fs", []string{"data1", "data2", "both"}, 3},
			{"?importer=FS", []string{"data1", "data2", "both"}, 3},
			{"?importer=s3", []string{"bucket"}, 1},
			{"?importer=nope", []string{}, 0},
			{"?importer=", []string{"data1", "data2", "bucket", "both", "none"}, 5},
			// The path is a part of the root of any source.
			{"?path=dat", []string{"data1", "data2", "both"}, 3},
			{"?path=/", []string{"data1", "data2", "bucket", "both"}, 4},
			{"?since=2000-01-01T00:00:00Z", []string{"data1", "data2", "bucket", "both", "none"}, 5},
			{"?since=2999-01-01T00:00:00Z", []string{}, 0},
			{"?since=" + timestamp(bucket), []string{"bucket", "both", "none"}, 3},
			{"?before=" + timestamp(data2), []string{"data1", "data2"}, 2},
			{"?importer=fs&path=/&since=" + timestamp(data2) + "&sort=-Timestamp&limit=1", []string{"both"}, 2},
		} {
			t.Run(tc.query, func(t *testing.T) {
				page, total := list(t, tc.query)
				require.Equal(t, tc.want, page)
				require.Equal(t, tc.total, total)
			})
		}

		// An empty page is a list, not null.
		w := get(t, mux, "/api/repository/snapshots?offset=9")
		require.JSONEq(t, `{"total":5,"items":[]}`, w.Body.String())
	})

	t.Run("source filters", func(t *testing.T) {
		for _, tc := range []struct {
			query string
			want  []string
			total int
		}{
			{"?type=fs", []string{"data1", "data2", "both"}, 3},
			{"?type=FS", []string{"data1", "data2", "both"}, 3},
			{"?type=f", []string{}, 0},
			{"?origin=bucket", []string{"bucket", "both"}, 2},
			{"?origin=Bucket", []string{}, 0},
			{"?origin=buck", []string{}, 0},
			{"?root=/data", []string{"data1", "data2", "both"}, 3},
			{"?root=/DATA", []string{}, 0},
			{"?root=dat", []string{}, 0},
			{"?root=/", []string{"bucket", "both"}, 2},
			{"?type=s3&origin=bucket&root=/", []string{"bucket", "both"}, 2},
			// One source has to match them all: not the type of one and the
			// root or origin of another.
			{"?type=fs&root=/", []string{}, 0},
			{"?type=s3&origin=host-a", []string{}, 0},
			// Given empty, a parameter matches what records nothing there.
			{"?type=", []string{"none"}, 1},
			{"?origin=", []string{"none"}, 1},
			{"?root=", []string{"none"}, 1},
			{"?type=&origin=&root=", []string{"none"}, 1},
			{"?type=fs&origin=", []string{}, 0},
			// Along with the other parameters.
			{"?type=s3&importer=fs", []string{"both"}, 1},
			{"?root=/&path=dat", []string{"both"}, 1},
			{"?type=fs&sort=-Timestamp&offset=1&limit=1", []string{"data2"}, 3},
		} {
			t.Run(tc.query, func(t *testing.T) {
				page, total := list(t, tc.query)
				require.Equal(t, tc.want, page)
				require.Equal(t, tc.total, total)
			})
		}
	})

	t.Run("an entry of the sources leads to its snapshots", func(t *testing.T) {
		sources := getSources(t, mux, "")
		require.Equal(t, []string{"no source", "fs://host-a/data", "s3://bucket/"}, sourceNames(sources))
		for _, source := range sources.Items {
			query := "?" + url.Values{"type": {source.Type}, "origin": {source.Origin}, "root": {source.Root}}.Encode()
			page, total := list(t, query)
			require.Equal(t, source.Snapshots, total, "query=%s", query)
			require.Equal(t, names[source.Latest.Snapshot], page[len(page)-1], "query=%s", query)
		}
	})

	t.Run("a query that does not decode is a 400", func(t *testing.T) {
		for _, query := range []string{"root=%ZZ", "type=%", "type=fs;origin=host-a", "limit=%ZZ", "nothing=%ZZ"} {
			t.Run(query, func(t *testing.T) {
				w := get(t, mux, "/api/repository/snapshots?"+query)
				require.Equal(t, http.StatusBadRequest, w.Code, "body=%s", w.Body.String())

				// As the sources answer it: no parameter is to blame.
				var res ApiErrorRes
				require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res))
				require.Equal(t, "bad-request", res.Error.ErrCode)
				require.Empty(t, res.Error.Params)
				require.Contains(t, res.Error.Message, "failed to decode request query")
			})
		}
	})

	t.Run("an item is the whole header", func(t *testing.T) {
		w := get(t, mux, "/api/repository/snapshots?offset=3&limit=1")
		require.Equal(t, http.StatusOK, w.Code, "body=%s", w.Body.String())
		var res Items[header.Header]
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res))
		require.Len(t, res.Items, 1)

		// The header as JSON carries it, with its timestamp in UTC to compare.
		raw, err := json.Marshal(both.Header)
		require.NoError(t, err)
		var want header.Header
		require.NoError(t, json.Unmarshal(raw, &want))
		want.Timestamp, res.Items[0].Timestamp = want.Timestamp.UTC(), res.Items[0].Timestamp.UTC()
		require.Len(t, want.Sources, 2)
		require.Equal(t, want, res.Items[0])
	})

	t.Run("a bad parameter is a 400 that names it", func(t *testing.T) {
		for _, tc := range []struct{ query, param string }{
			{"offset=abc", "offset"},
			{"offset=-1", "offset"},
			{"limit=abc", "limit"},
			{"limit=0", "limit"},
			{"since=not-a-date", "since"},
			{"before=not-a-date", "before"},
			{"sort=NoSuchKey", "sort"},
			{"sort=Timestamp,-Timestamp", "sort"},
		} {
			t.Run(tc.query, func(t *testing.T) {
				w := get(t, mux, "/api/repository/snapshots?"+tc.query)
				require.Equal(t, http.StatusBadRequest, w.Code, "body=%s", w.Body.String())

				var res ApiErrorRes
				require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res))
				require.Len(t, res.Error.Params, 1)
				require.Contains(t, res.Error.Params, tc.param)
			})
		}
	})

	// Last: it deletes a snapshot from the shared repository.
	t.Run("a deleted snapshot leaves the list", func(t *testing.T) {
		require.NoError(t, repo.DeleteSnapshot(both.Header.Identifier))
		require.NoError(t, repo.RebuildState())

		page, total := list(t, "")
		require.Equal(t, []string{"data1", "data2", "bucket", "none"}, page)
		require.Equal(t, 4, total)
	})
}

// TestRepositorySnapshotsOrder: the index hands the snapshots over in no
// particular order, and the list has one whatever the sort.
func TestRepositorySnapshotsOrder(t *testing.T) {
	list := func(t *testing.T, h http.Handler, query string) []int {
		t.Helper()
		ids, _ := listSnapshots(t, h, query)
		page := []int{}
		for _, id := range ids {
			page = append(page, int(id[0]))
		}
		return page
	}

	// More than twelve headers: below, the sort of SortHeaders is stable.
	t.Run("the identifier settles equal keys", func(t *testing.T) {
		handler := JSONAPIView((&uiserver{snapshots: indexOver(builtHeaders(15)...)}).repositorySnapshots)
		for _, tc := range []struct {
			sort string
			want []int
		}{
			{"", []int{0, 3, 6, 9, 12, 1, 4, 7, 10, 13, 2, 5, 8, 11, 14}},
			{"Timestamp", []int{0, 3, 6, 9, 12, 1, 4, 7, 10, 13, 2, 5, 8, 11, 14}},
			{"-Timestamp", []int{2, 5, 8, 11, 14, 1, 4, 7, 10, 13, 0, 3, 6, 9, 12}},
			{"Timestamp,-Identifier", []int{12, 9, 6, 3, 0, 13, 10, 7, 4, 1, 14, 11, 8, 5, 2}},
			{"-Identifier", []int{14, 13, 12, 11, 10, 9, 8, 7, 6, 5, 4, 3, 2, 1, 0}},
			// Every header has the same version and no tag.
			{"Version", []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14}},
			{"-Tags", []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14}},
			// A key SortHeaders does not compare leaves the identifier alone.
			{"Name", []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14}},
		} {
			t.Run(tc.sort, func(t *testing.T) {
				require.Equal(t, tc.want, list(t, handler, "?sort="+url.QueryEscape(tc.sort)))

				paged := []int{}
				for offset := 0; offset < 15; offset += 4 {
					paged = append(paged, list(t, handler, fmt.Sprintf("?sort=%s&offset=%d&limit=4", url.QueryEscape(tc.sort), offset))...)
				}
				require.Equal(t, tc.want, paged)
			})
		}
	})

	t.Run("a page holds 50 snapshots unless told otherwise", func(t *testing.T) {
		handler := JSONAPIView((&uiserver{snapshots: indexOver(builtHeaders(60)...)}).repositorySnapshots)

		ids, total := listSnapshots(t, handler, "")
		require.Len(t, ids, 50)
		require.Equal(t, 60, total)
		require.Len(t, list(t, handler, "?limit=60"), 60)
	})
}

// TestRepositorySnapshotsFailures makes the index fail under the handler and
// checks what the snapshot list answers.
func TestRepositorySnapshotsFailures(t *testing.T) {
	const path = "/api/repository/snapshots"

	t.Run("an unreadable snapshot fails the list with its error", func(t *testing.T) {
		headers := builtHeaders(20)
		for i := range headers {
			if i%2 == 1 {
				headers[i] = nil
			}
		}
		get := func(t *testing.T, idx *snapshotIndex, query string) (int, ApiErrorRes) {
			t.Helper()
			w := get(t, JSONAPIView((&uiserver{snapshots: idx}).repositorySnapshots), path+query)
			var res ApiErrorRes
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res), "body=%s", w.Body.String())
			return w.Code, res
		}

		// Even when the page or the filter leaves that snapshot out.
		idx := indexOver(headers...)
		for _, query := range []string{"", "?limit=1", "?importer=fs"} {
			status, res := get(t, idx, query)
			require.Equal(t, http.StatusInternalServerError, status, "query=%s", query)
			require.Equal(t, "internal-error", res.Error.ErrCode)
		}

		// The error is the snapshot's own: a missing blob stays a 404. Its
		// message names one snapshot, the same at every request.
		idx = indexOver(headers...)
		load := idx.loader()
		idx.loader = func() headerLoader {
			return func(id objects.MAC) (*header.Header, error) {
				if h, _ := load(id); h != nil {
					return h, nil
				}
				return nil, repository.ErrBlobNotFound
			}
		}
		status, first := get(t, idx, "")
		require.Equal(t, http.StatusNotFound, status)
		require.Equal(t, "not-found", first.Error.ErrCode)
		for range 20 {
			_, res := get(t, idx, "")
			require.Equal(t, first, res)
		}
	})

	t.Run("a listing error is a 500", func(t *testing.T) {
		ui := &uiserver{snapshots: indexOver(builtHeaders(3)...)}
		ui.snapshots.list = func() iter.Seq2[objects.MAC, error] {
			return func(yield func(objects.MAC, error) bool) { yield(objects.NilMac, errors.New("boom")) }
		}

		w := get(t, JSONAPIView(ui.repositorySnapshots), path)
		require.Equal(t, http.StatusInternalServerError, w.Code, "body=%s", w.Body.String())
	})

	t.Run("a request that has ended still gets the whole answer", func(t *testing.T) {
		handler := JSONAPIView((&uiserver{snapshots: indexOver(builtHeaders(3)...)}).repositorySnapshots)
		ended, cancel := context.WithCancel(t.Context())
		cancel()

		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest("GET", path, nil).WithContext(ended))
		require.Equal(t, http.StatusOK, w.Code, "body=%s", w.Body.String())
		var res Items[header.Header]
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res))
		require.Len(t, res.Items, 3)
	})

	t.Run("a server that stops before the headers are read is a 503", func(t *testing.T) {
		ui := &uiserver{snapshots: indexOver(builtHeaders(3)...)}
		ui.snapshots.stopped = func() error { return context.Canceled }

		w := get(t, JSONAPIView(ui.repositorySnapshots), path)
		require.Equal(t, http.StatusServiceUnavailable, w.Code, "body=%s", w.Body.String())
		var res ApiErrorRes
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res))
		require.Equal(t, "interrupted", res.Error.ErrCode)
	})
}

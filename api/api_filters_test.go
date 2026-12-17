package api

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/PlakarKorp/kloset/snapshot/header"
	ptesting "github.com/PlakarKorp/plakar/testing"
	"github.com/stretchr/testify/require"
)

// TestQueryParamToStrings: a repeated query parameter yields every
// non-empty value in order; an absent one yields nil.
func TestQueryParamToStrings(t *testing.T) {
	cases := []struct {
		query string
		want  []string
	}{
		{"", nil},
		{"other=x", nil},
		{"tag=a", []string{"a"}},
		{"tag=a&tag=b", []string{"a", "b"}},
		{"tag=&tag=b&tag=", []string{"b"}},
		{"tag=", []string{}},
	}
	for _, tc := range cases {
		t.Run(tc.query, func(t *testing.T) {
			req := httptest.NewRequest("GET", "/x?"+tc.query, nil)
			require.Equal(t, tc.want, QueryParamToStrings(req, "tag"))
		})
	}
}

// TestMatchesFilters pins the snapshot list filters: since/before bound the
// timestamp inclusively, every requested tag must be present, and path is a
// substring of any source directory.
func TestMatchesFilters(t *testing.T) {
	ts := time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC)
	h := &header.Header{
		Timestamp: ts,
		Tags:      []string{"prod", "daily"},
		Sources: []header.Source{
			{Importer: header.Importer{Directory: "/etc"}},
			{Importer: header.Importer{Directory: "/var/www"}},
		},
	}
	var zero time.Time

	cases := []struct {
		name          string
		since, before time.Time
		tags          []string
		path          string
		want          bool
	}{
		{"no filter", zero, zero, nil, "", true},
		{"since before ts", ts.Add(-time.Hour), zero, nil, "", true},
		{"since equals ts", ts, zero, nil, "", true},
		{"since after ts", ts.Add(time.Second), zero, nil, "", false},
		{"before after ts", zero, ts.Add(time.Hour), nil, "", true},
		{"before equals ts", zero, ts, nil, "", true},
		{"before before ts", zero, ts.Add(-time.Second), nil, "", false},
		{"window contains ts", ts.Add(-time.Hour), ts.Add(time.Hour), nil, "", true},
		{"one tag present", zero, zero, []string{"prod"}, "", true},
		{"all tags present", zero, zero, []string{"prod", "daily"}, "", true},
		{"one tag missing", zero, zero, []string{"prod", "weekly"}, "", false},
		{"tag is exact, not substring", zero, zero, []string{"pro"}, "", false},
		{"path exact", zero, zero, nil, "/etc", true},
		{"path part of second source", zero, zero, nil, "www", true},
		{"path absent", zero, zero, nil, "/home", false},
		{"all filters match", ts.Add(-time.Hour), ts.Add(time.Hour), []string{"daily"}, "var", true},
		{"all but path match", ts.Add(-time.Hour), ts.Add(time.Hour), []string{"daily"}, "/opt", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, matchesFilters(h, tc.since, tc.before, tc.tags, tc.path))
		})
	}

	t.Run("path filter on snapshot without sources", func(t *testing.T) {
		require.False(t, matchesFilters(&header.Header{}, zero, zero, nil, "x"))
		require.True(t, matchesFilters(&header.Header{}, zero, zero, nil, ""))
	})
}

// TestRepositoryTagsAndFacets drives the tag filter of the snapshot list and
// the facets endpoint over a repository holding differently tagged
// snapshots.
func TestRepositoryTagsAndFacets(t *testing.T) {
	repo, ctx := ptesting.GenerateRepository(t, bytes.NewBuffer(nil), bytes.NewBuffer(nil), nil)
	files := []ptesting.MockFile{ptesting.NewMockFile("a.txt", 0644, "a")}
	s1 := ptesting.GenerateSnapshot(t, repo, files, ptesting.WithTags([]string{"prod", "daily"}))
	defer s1.Close()
	s2 := ptesting.GenerateSnapshot(t, repo, files, ptesting.WithTags([]string{"prod", "  "}))
	defer s2.Close()
	s3 := ptesting.GenerateSnapshot(t, repo, files)
	defer s3.Close()

	mux := http.NewServeMux()
	SetupRoutes(mux, repo, ctx, "", true)

	listTotal := func(t *testing.T, query string) int {
		t.Helper()
		w := get(t, mux, "/api/repository/snapshots"+query)
		require.Equal(t, http.StatusOK, w.Code, "body=%s", w.Body.String())
		var items Items[header.Header]
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &items))
		require.Len(t, items.Items, items.Total)
		return items.Total
	}

	t.Run("tag filters", func(t *testing.T) {
		require.Equal(t, 3, listTotal(t, ""))
		require.Equal(t, 2, listTotal(t, "?tag=prod"))
		require.Equal(t, 1, listTotal(t, "?tag=prod&tag=daily"))
		require.Equal(t, 0, listTotal(t, "?tag=weekly"))
	})

	t.Run("time filters", func(t *testing.T) {
		future := time.Now().Add(24 * time.Hour).UTC().Format(time.RFC3339)
		past := time.Now().Add(-24 * time.Hour).UTC().Format(time.RFC3339)
		require.Equal(t, 0, listTotal(t, "?since="+future))
		require.Equal(t, 3, listTotal(t, "?since="+past))
		require.Equal(t, 0, listTotal(t, "?before="+past))
	})

	t.Run("bad since is a 400", func(t *testing.T) {
		w := get(t, mux, "/api/repository/snapshots?since=yesterday")
		require.Equal(t, http.StatusBadRequest, w.Code, "body=%s", w.Body.String())
	})

	t.Run("path filter", func(t *testing.T) {
		dir := s1.Header.GetSource(0).Importer.Directory
		require.NotEmpty(t, dir)
		require.Equal(t, 3, listTotal(t, "?path="+dir))
		require.Equal(t, 0, listTotal(t, "?path=/definitely/not/there"))
	})

	t.Run("facets", func(t *testing.T) {
		w := get(t, mux, "/api/repository/facets")
		require.Equal(t, http.StatusOK, w.Code, "body=%s", w.Body.String())
		var facets struct {
			Tags  []string `json:"tags"`
			Paths []string `json:"paths"`
		}
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &facets))
		// Sorted, deduplicated, blank tags dropped.
		require.Equal(t, []string{"daily", "prod"}, facets.Tags)
		require.Equal(t, []string{s1.Header.GetSource(0).Importer.Directory}, facets.Paths)
	})
}

// TestRepositoryFacetsEmpty: an empty repository has empty, non-null facets.
func TestRepositoryFacetsEmpty(t *testing.T) {
	repo, ctx := ptesting.GenerateRepository(t, bytes.NewBuffer(nil), bytes.NewBuffer(nil), nil)
	mux := http.NewServeMux()
	SetupRoutes(mux, repo, ctx, "", true)

	w := get(t, mux, "/api/repository/facets")
	require.Equal(t, http.StatusOK, w.Code, "body=%s", w.Body.String())
	require.JSONEq(t, `{"tags":[],"paths":[]}`, w.Body.String())
}

// TestRepositoryLocatePathnameTimeline: the timeline of a pathname lists
// one location per snapshot holding it, oldest first unless -Timestamp is
// asked, and pages over them.
func TestRepositoryLocatePathnameTimeline(t *testing.T) {
	repo, ctx := ptesting.GenerateRepository(t, bytes.NewBuffer(nil), bytes.NewBuffer(nil), nil)
	files := []ptesting.MockFile{ptesting.NewMockFile("a.txt", 0644, "a")}
	var snaps []string
	for range 3 {
		s := ptesting.GenerateSnapshot(t, repo, files)
		snaps = append(snaps, snapid(s))
		s.Close()
		time.Sleep(5 * time.Millisecond) // distinct timestamps
	}
	// A snapshot without the pathname is not part of its timeline.
	other := ptesting.GenerateSnapshot(t, repo, []ptesting.MockFile{ptesting.NewMockFile("b.txt", 0644, "b")})
	other.Close()

	mux := http.NewServeMux()
	SetupRoutes(mux, repo, ctx, "", true)

	locate := func(t *testing.T, query string) Items[TimelineLocation] {
		t.Helper()
		w := get(t, mux, "/api/repository/locate-pathname?resource=/a.txt"+query)
		require.Equal(t, http.StatusOK, w.Code, "body=%s", w.Body.String())
		var res Items[TimelineLocation]
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res))
		return res
	}
	ids := func(res Items[TimelineLocation]) []string {
		out := []string{}
		for _, loc := range res.Items {
			id := loc.Snapshot.GetIndexID()
			out = append(out, hex.EncodeToString(id[:]))
		}
		return out
	}
	reversed := func(s []string) []string {
		out := slices.Clone(s)
		slices.Reverse(out)
		return out
	}

	t.Run("ascending by default", func(t *testing.T) {
		res := locate(t, "")
		require.Equal(t, 3, res.Total)
		require.Equal(t, snaps, ids(res))
		for _, loc := range res.Items {
			require.Equal(t, "a.txt", loc.Entry.Name())
		}
	})

	t.Run("descending", func(t *testing.T) {
		require.Equal(t, reversed(snaps), ids(locate(t, "&sort=-Timestamp")))
	})

	t.Run("paging", func(t *testing.T) {
		res := locate(t, "&offset=1&limit=1")
		require.Equal(t, 3, res.Total)
		require.Equal(t, snaps[1:2], ids(res))

		res = locate(t, "&offset=2&limit=5")
		require.Equal(t, snaps[2:], ids(res))

		res = locate(t, "&offset=9")
		require.Equal(t, 3, res.Total)
		require.Empty(t, res.Items)
	})

	t.Run("importer filters are case-insensitive", func(t *testing.T) {
		require.Equal(t, 3, locate(t, "&importerType=MOCK").Total)
		require.Equal(t, 3, locate(t, "&importerOrigin=Mock").Total)
		require.Equal(t, 0, locate(t, "&importerOrigin=elsewhere").Total)
		require.Equal(t, 0, locate(t, "&importerDirectory=/nowhere").Total)
	})

	t.Run("unknown pathname", func(t *testing.T) {
		w := get(t, mux, "/api/repository/locate-pathname?resource=/nope")
		require.Equal(t, http.StatusOK, w.Code)
		require.JSONEq(t, `{"total":0,"items":[]}`, w.Body.String())
	})

	t.Run("bad parameters are a 400", func(t *testing.T) {
		for _, q := range []string{"offset=-1", "offset=x", "limit=0", "limit=x", "sort=Bogus"} {
			w := get(t, mux, "/api/repository/locate-pathname?resource=/a.txt&"+q)
			require.Equal(t, http.StatusBadRequest, w.Code, "query=%s body=%s", q, w.Body.String())
		}
	})
}

// TestRepositoryRefreshesState: without norefresh the listing endpoints
// rebuild the local state from the store through cached first, and still
// answer with the store's snapshots.
func TestRepositoryRefreshesState(t *testing.T) {
	repo, ctx := ptesting.GenerateRepository(t, bytes.NewBuffer(nil), bytes.NewBuffer(nil), nil)
	s := ptesting.GenerateSnapshot(t, repo, []ptesting.MockFile{ptesting.NewMockFile("a.txt", 0644, "a")},
		ptesting.WithTags([]string{"t1"}))
	s.Close()
	ctx.StoreConfig = map[string]string{"location": "fs://" + repo.Root()}
	ptesting.StartCached(t, ctx)

	mux := http.NewServeMux()
	SetupRoutes(mux, repo, ctx, "", false)

	w := get(t, mux, "/api/repository/snapshots")
	require.Equal(t, http.StatusOK, w.Code, "body=%s", w.Body.String())
	var items Items[header.Header]
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &items))
	require.Equal(t, 1, items.Total)

	w = get(t, mux, "/api/repository/facets")
	require.Equal(t, http.StatusOK, w.Code, "body=%s", w.Body.String())
	require.Contains(t, w.Body.String(), `"t1"`)

	w = get(t, mux, "/api/repository/importer-types")
	require.Equal(t, http.StatusOK, w.Code, "body=%s", w.Body.String())
	require.JSONEq(t, `{"total":1,"items":[{"name":"mock"}]}`, w.Body.String())

	w = get(t, mux, "/api/repository/locate-pathname?resource=/a.txt")
	require.Equal(t, http.StatusOK, w.Code, "body=%s", w.Body.String())
	var locs Items[TimelineLocation]
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &locs))
	require.Equal(t, 1, locs.Total)
}

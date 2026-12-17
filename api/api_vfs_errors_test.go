package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"testing"

	"github.com/PlakarKorp/kloset/connectors"
	"github.com/PlakarKorp/kloset/snapshot/vfs"
	ptesting "github.com/PlakarKorp/plakar/testing"
	"github.com/stretchr/testify/require"
)

// TestSnapshotVFSErrorsListing drives the errors endpoint over a snapshot
// that recorded import errors at several depths.
func TestSnapshotVFSErrorsListing(t *testing.T) {
	repo, ctx := ptesting.GenerateRepository(t, bytes.NewBuffer(nil), bytes.NewBuffer(nil), nil)
	snap := ptesting.GenerateSnapshot(t, repo, nil, ptesting.WithGenerator(func(ch chan<- *connectors.Record) {
		for _, d := range []string{"/", "/d", "/d/sub", "/clean"} {
			f := ptesting.NewMockDir(d)
			ch <- f.ScanResult()
		}
		f := ptesting.NewMockFile("/clean/ok.txt", 0644, "ok")
		ch <- f.ScanResult()
		ch <- connectors.NewError("/d/b-err", errors.New("permission denied"))
		ch <- connectors.NewError("/d/a-err", errors.New("i/o error"))
		ch <- connectors.NewError("/d/sub/c-err", errors.New("vanished"))
	}))
	defer snap.Close()

	mux := http.NewServeMux()
	SetupRoutes(mux, repo, ctx, "", true)
	id := snapid(snap)

	list := func(t *testing.T, query string) Items[vfs.ErrorItem] {
		t.Helper()
		w := get(t, mux, "/api/snapshot/vfs/errors/"+id+":"+query)
		require.Equal(t, http.StatusOK, w.Code, "body=%s", w.Body.String())
		var res Items[vfs.ErrorItem]
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res))
		return res
	}
	names := func(res Items[vfs.ErrorItem]) []string {
		out := []string{}
		for _, it := range res.Items {
			out = append(out, it.Name)
		}
		return out
	}

	t.Run("errors below a directory, recursively", func(t *testing.T) {
		res := list(t, "/d")
		require.Equal(t, 3, res.Total)
		require.ElementsMatch(t, []string{"/d/a-err", "/d/b-err", "/d/sub/c-err"}, names(res))
		for _, it := range res.Items {
			require.NotEmpty(t, it.Error)
		}
	})

	t.Run("root sees every error", func(t *testing.T) {
		require.Equal(t, 3, list(t, "/").Total)
		require.Equal(t, 3, list(t, "").Total, "an empty path is the root")
	})

	t.Run("subdirectory", func(t *testing.T) {
		res := list(t, "/d/sub")
		require.Equal(t, 1, res.Total)
		require.Equal(t, []string{"/d/sub/c-err"}, names(res))
		require.Equal(t, "vanished", res.Items[0].Error)
	})

	t.Run("clean directory", func(t *testing.T) {
		res := list(t, "/clean")
		require.Equal(t, 0, res.Total)
		require.NotNil(t, res.Items)
		require.Empty(t, res.Items)
	})

	t.Run("paging keeps the total", func(t *testing.T) {
		all := names(list(t, "/d"))

		p1 := list(t, "/d?limit=2")
		require.Equal(t, 3, p1.Total)
		require.Equal(t, all[:2], names(p1))

		p2 := list(t, "/d?offset=2&limit=2")
		require.Equal(t, 3, p2.Total)
		require.Equal(t, all[2:], names(p2))

		p3 := list(t, "/d?offset=5")
		require.Equal(t, 3, p3.Total)
		require.Empty(t, p3.Items)
	})

	t.Run("bad limit is a 400", func(t *testing.T) {
		w := get(t, mux, "/api/snapshot/vfs/errors/"+id+":/d?limit=0")
		require.Equal(t, http.StatusBadRequest, w.Code, "body=%s", w.Body.String())
	})
}

package testing

import (
	"bytes"
	"testing"

	"github.com/PlakarKorp/kloset/snapshot/header"
	"github.com/stretchr/testify/require"
)

// TestGenerateSnapshotSources: a generated snapshot records one mock source
// unless told otherwise, and as many as asked for, none included, with the
// type, origin and root given.
func TestGenerateSnapshotSources(t *testing.T) {
	repo, _ := GenerateRepository(t, bytes.NewBuffer(nil), bytes.NewBuffer(nil), nil)
	files := []MockFile{NewMockFile("a.txt", 0644, "a")}

	for _, tc := range []struct {
		name string
		opts []TestingOptions
		want []header.Importer
	}{
		{"default", nil, []header.Importer{{Type: "mock", Origin: "mock", Directory: "/"}}},
		{
			"one source",
			[]TestingOptions{WithSources(MockSource{Type: "fs", Origin: "host-a", Root: "/data"})},
			[]header.Importer{{Type: "fs", Origin: "host-a", Directory: "/data"}},
		},
		{
			"two sources",
			[]TestingOptions{WithSources(
				MockSource{Type: "fs", Origin: "host-a", Root: "/data"},
				MockSource{Type: "s3", Origin: "bucket", Root: "/"},
			)},
			[]header.Importer{
				{Type: "fs", Origin: "host-a", Directory: "/data"},
				{Type: "s3", Origin: "bucket", Directory: "/"},
			},
		},
		{"no source", []TestingOptions{WithSources()}, []header.Importer{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			snap := GenerateSnapshot(t, repo, files, tc.opts...)
			defer snap.Close()

			got := []header.Importer{}
			for _, source := range snap.Header.Sources {
				got = append(got, source.Importer)
			}
			require.Equal(t, tc.want, got)
		})
	}
}

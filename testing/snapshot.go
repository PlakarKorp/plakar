package testing

import (
	"bytes"
	"io"
	"os"
	"path"
	"path/filepath"
	"testing"
	"time"

	_ "github.com/PlakarKorp/integrations/fs/importer"

	"github.com/PlakarKorp/kloset/connectors"
	"github.com/PlakarKorp/kloset/objects"
	"github.com/PlakarKorp/kloset/repository"
	"github.com/PlakarKorp/kloset/snapshot"
	"github.com/stretchr/testify/require"
)

type MockFile struct {
	Path    string
	IsDir   bool
	Mode    os.FileMode
	Content []byte
	Target  string
}

func NewMockDir(path string) MockFile {
	return MockFile{
		Path:  path,
		IsDir: true,
		Mode:  0755,
	}
}

func NewMockFile(path string, mode os.FileMode, content string) MockFile {
	return MockFile{
		Path:    path,
		Mode:    mode,
		Content: []byte(content),
	}
}

func NewMockSymlink(path, target string) MockFile {
	return MockFile{
		Path:   path,
		Mode:   os.ModeSymlink | 0777,
		Target: target,
	}
}

func (m *MockFile) ScanResult() *connectors.Record {
	switch {
	case m.IsDir:
		return &connectors.Record{
			Pathname: m.Path,
			FileInfo: objects.FileInfo{
				Lname:      path.Base(m.Path),
				Lmode:      os.ModeDir | 0755,
				Lnlink:     1,
				Lusername:  "flan",
				Lgroupname: "hacker",
			},
		}
	default:
		info := objects.FileInfo{
			Lname:      path.Base(m.Path),
			Lsize:      int64(len(m.Content)),
			Lmode:      m.Mode,
			Lnlink:     1,
			Lusername:  "flan",
			Lgroupname: "hacker",
		}
		return connectors.NewRecord(m.Path, m.Target, info, nil, func() (io.ReadCloser, error) {
			if m.IsDir {
				return nil, os.ErrNotExist
			}
			if m.Mode&0400 == 0 {
				return nil, os.ErrPermission
			}
			return io.NopCloser(bytes.NewReader(m.Content)), nil
		})
	}
}

type testingOptions struct {
	name string
	tags []string
	gen  func(chan<- *connectors.Record)

	timestamp time.Time
}

func newTestingOptions() *testingOptions {
	return &testingOptions{
		name: "test_backup",
	}
}

type TestingOptions func(o *testingOptions)

func WithName(name string) TestingOptions {
	return func(o *testingOptions) {
		o.name = name
	}
}

func WithTags(tags []string) TestingOptions {
	return func(o *testingOptions) {
		o.tags = tags
	}
}

func WithTimestamp(timestamp time.Time) TestingOptions {
	return func(o *testingOptions) {
		o.timestamp = timestamp
	}
}

func GenerateFiles(t *testing.T, files []MockFile) string {
	tmpBackupDir, err := os.MkdirTemp("", "tmp_to_backup")
	require.NoError(t, err)
	t.Cleanup(func() {
		os.RemoveAll(tmpBackupDir)
	})

	for _, file := range files {
		dest := filepath.Join(tmpBackupDir, filepath.FromSlash(file.Path))
		switch {
		case file.IsDir:
			err = os.MkdirAll(dest, file.Mode)
		case file.Mode&os.ModeSymlink != 0:
			err = os.Symlink(file.Target, dest)
		default:
			err = os.WriteFile(dest, file.Content, file.Mode)
		}
		require.NoError(t, err)
	}

	return tmpBackupDir
}

func WithGenerator(gen func(chan<- *connectors.Record)) TestingOptions {
	return func(o *testingOptions) {
		o.gen = gen
	}
}

func GenerateSnapshot(t *testing.T, repo *repository.Repository, files []MockFile, opts ...TestingOptions) *snapshot.Snapshot {
	o := newTestingOptions()
	for _, f := range opts {
		f(o)
	}

	// create a snapshot
	builder, err := snapshot.Create(repo, repository.DefaultType, "", objects.NilMac, &snapshot.BuilderOptions{
		Name: o.name,
		Tags: o.tags,

		ForcedTimestamp: o.timestamp,
	})
	require.NoError(t, err)
	require.NotNil(t, builder)

	imp, err := NewMockImporter(repo.AppContext(), &connectors.Options{},
		"mock", map[string]string{"location": "mock://place"})
	require.NoError(t, err)
	require.NotNil(t, imp)

	if o.gen != nil {
		imp.(*MockImporter).SetGenerator(o.gen)
	} else {
		imp.(*MockImporter).SetFiles(files)
	}

	s, err := snapshot.NewSource(repo.AppContext(), imp)
	require.NoError(t, err)

	err = builder.Backup(s)
	require.NoError(t, err)

	err = builder.Commit()
	require.NoError(t, err)

	err = builder.Close()
	require.NoError(t, err)

	err = builder.Repository().RebuildState()
	require.NoError(t, err)

	// reopen it
	snap, err := snapshot.Load(repo, builder.Header.Identifier)
	require.NoError(t, err)
	require.NotNil(t, snap)

	checkCache, err := repo.AppContext().GetCache().Check()
	require.NoError(t, err)
	snap.SetCheckCache(checkCache)

	return snap
}

//go:build !windows

package pkg

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	ppkg "github.com/PlakarKorp/pkg"
	"github.com/PlakarKorp/pkg/signify"
	"github.com/PlakarKorp/plakar/appcontext"
	ptesting "github.com/PlakarKorp/plakar/testing"
	"github.com/stretchr/testify/require"
)

// pkgEnv is a context with a package manager backed by a scratch directory.
type pkgEnv struct {
	ctx    *appcontext.AppContext
	out    *bytes.Buffer
	errOut *bytes.Buffer
	mgr    *ppkg.Manager
}

func newPkgEnv(t *testing.T, opts *ppkg.Options) *pkgEnv {
	t.Helper()

	out := bytes.NewBuffer(nil)
	errOut := bytes.NewBuffer(nil)
	_, ctx := ptesting.GenerateRepository(t, out, errOut, nil)
	ctx.CWD = t.TempDir()

	base := t.TempDir()
	backend, err := ppkg.NewFlatBackend(ctx.GetInner(),
		filepath.Join(base, "plugins"), filepath.Join(base, "cache"),
		&ppkg.FlatBackendOptions{})
	require.NoError(t, err)

	mgr, err := ppkg.New(backend, opts)
	require.NoError(t, err)
	ctx.SetPkgManager(mgr)

	return &pkgEnv{ctx: ctx, out: out, errOut: errOut, mgr: mgr}
}

// buildPackage creates name_version_GOOS_GOARCH.ptar in dir with pkg create.
func (e *pkgEnv) buildPackage(t *testing.T, dir, name, version string) string {
	t.Helper()

	src := t.TempDir()
	manifest := fmt.Sprintf("name: %s\nconnectors:\n  - type: importer\n    protocols:\n      - %s\n    executable: %s\n",
		name, name, name)
	require.NoError(t, os.WriteFile(filepath.Join(src, "manifest.yaml"), []byte(manifest), 0644))
	require.NoError(t, os.WriteFile(filepath.Join(src, name), []byte("#!/bin/sh\necho hi\n"), 0755))

	out := filepath.Join(dir, fmt.Sprintf("%s_%s_%s_%s.ptar", name, version, runtime.GOOS, runtime.GOARCH))

	create := &PkgCreate{}
	require.NoError(t, create.Parse(e.ctx, []string{"-out", out, filepath.Join(src, "manifest.yaml"), version}))
	status, err := create.Execute(e.ctx, nil)
	require.NoError(t, err)
	require.Equal(t, 0, status)

	return out
}

func (e *pkgEnv) installed(t *testing.T) map[string]string {
	t.Helper()
	got := map[string]string{}
	for p, err := range e.mgr.List() {
		require.NoError(t, err)
		got[p.Name] = p.Version
	}
	return got
}

func (e *pkgEnv) run(t *testing.T, cmd interface {
	Parse(*appcontext.AppContext, []string) error
}, args ...string) (int, error) {
	t.Helper()
	require.NoError(t, cmd.Parse(e.ctx, args))
	switch c := cmd.(type) {
	case *PkgAdd:
		return c.Execute(e.ctx, nil)
	case *PkgRm:
		return c.Execute(e.ctx, nil)
	case *PkgList:
		return c.Execute(e.ctx, nil)
	}
	t.Fatalf("unsupported command %T", cmd)
	return 0, nil
}

func TestPkgAddListRmLocalPackage(t *testing.T) {
	e := newPkgEnv(t, nil)
	file := e.buildPackage(t, e.ctx.CWD, "myplugin", "v1.2.3")

	// Relative path, resolved against ctx.CWD.
	status, err := e.run(t, &PkgAdd{}, filepath.Base(file))
	require.NoError(t, err)
	require.Equal(t, 0, status)
	require.Equal(t, map[string]string{"myplugin": "v1.2.3"}, e.installed(t))

	// Installing it again is not an error, but the user is told.
	status, err = e.run(t, &PkgAdd{}, file)
	require.NoError(t, err)
	require.Equal(t, 0, status)
	require.Contains(t, e.errOut.String(), "already installed; skipping")

	e.out.Reset()
	status, err = e.run(t, &PkgList{})
	require.NoError(t, err)
	require.Equal(t, 0, status)
	require.Equal(t, "myplugin@v1.2.3\n", e.out.String())

	e.out.Reset()
	status, err = e.run(t, &PkgList{}, "-long")
	require.NoError(t, err)
	require.Equal(t, 0, status)
	require.Equal(t, fmt.Sprintf("myplugin_v1.2.3_%s_%s.ptar\n", runtime.GOOS, runtime.GOARCH), e.out.String())

	status, err = e.run(t, &PkgRm{}, "myplugin")
	require.NoError(t, err)
	require.Equal(t, 0, status)
	require.Empty(t, e.installed(t))

	e.out.Reset()
	status, err = e.run(t, &PkgList{})
	require.NoError(t, err)
	require.Equal(t, 0, status)
	require.Empty(t, e.out.String())
}

// Removing a package that is not installed is a no-op for the package
// manager; it must not disturb what is installed.
func TestPkgRmUnknownPackageLeavesOthers(t *testing.T) {
	e := newPkgEnv(t, nil)
	file := e.buildPackage(t, e.ctx.CWD, "keepme", "v1.0.0")
	_, err := e.run(t, &PkgAdd{}, file)
	require.NoError(t, err)

	status, err := e.run(t, &PkgRm{}, "nosuchplugin")
	require.NoError(t, err)
	require.Equal(t, 0, status)
	require.Equal(t, map[string]string{"keepme": "v1.0.0"}, e.installed(t))
}

func TestPkgRmStopsAtFirstFailure(t *testing.T) {
	e := newPkgEnv(t, nil)
	file := e.buildPackage(t, e.ctx.CWD, "keepme", "v1.0.0")
	_, err := e.run(t, &PkgAdd{}, file)
	require.NoError(t, err)

	// An empty name is not a package name.
	status, err := e.run(t, &PkgRm{}, "", "keepme")
	require.Equal(t, 1, status)
	require.ErrorIs(t, err, ppkg.ErrBadPackageName)
	require.ErrorContains(t, err, `failed to remove ""`)
	require.Contains(t, e.installed(t), "keepme", "names after the failing one must not be processed")
}

func TestPkgListSigners(t *testing.T) {
	e := newPkgEnv(t, nil)
	file := e.buildPackage(t, e.ctx.CWD, "myplugin", "v1.2.3")
	_, err := e.run(t, &PkgAdd{}, file)
	require.NoError(t, err)

	// Without a verifier there is nobody to name.
	e.out.Reset()
	_, err = e.run(t, &PkgList{}, "-signers")
	require.NoError(t, err)
	require.Equal(t, "myplugin@v1.2.3\t\n", e.out.String())

	// With one, a package installed without a signature reads "unsigned".
	e.ctx.SetPkgVerifier(signify.NewVerifier(signify.NewTrustStore()))
	e.out.Reset()
	_, err = e.run(t, &PkgList{}, "-signers")
	require.NoError(t, err)
	require.Equal(t, "myplugin@v1.2.3\tunsigned\n", e.out.String())
}

func TestPkgListAvailable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer srv.Close()

	e := newPkgEnv(t, &ppkg.Options{DistURL: srv.URL, ApiURL: srv.URL})

	status, err := e.run(t, &PkgList{}, "-available")
	require.Equal(t, 1, status)
	require.Error(t, err, "a failing package index must be reported")
}

func TestPkgAddAllowUnsignedNeedsVerifier(t *testing.T) {
	e := newPkgEnv(t, nil)
	file := e.buildPackage(t, e.ctx.CWD, "myplugin", "v1.2.3")

	status, err := e.run(t, &PkgAdd{}, "-allow-unsigned", file)
	require.Equal(t, 1, status)
	require.ErrorContains(t, err, "no package verifier configured")
	require.Empty(t, e.installed(t), "nothing must be installed when the flag cannot be honoured")
}

func TestPkgAddAllowUnsigned(t *testing.T) {
	// The verifier rejects unsigned artifacts unless told otherwise.
	verifier := signify.NewVerifier(signify.NewTrustStore())

	// Wired as setupPkgManager does.
	var e *pkgEnv
	e = newPkgEnv(t, &ppkg.Options{
		Verifier: signify.AllowUnsigned(verifier, func(*ppkg.Artifact) bool {
			return e.ctx.PkgAllowUnsigned()
		}),
	})
	e.ctx.SetPkgVerifier(verifier)
	file := e.buildPackage(t, e.ctx.CWD, "myplugin", "v1.2.3")

	status, err := e.run(t, &PkgAdd{}, file)
	require.Equal(t, 1, status)
	require.Error(t, err, "an unsigned package must be refused by default")
	require.Empty(t, e.installed(t))

	status, err = e.run(t, &PkgAdd{}, "-allow-unsigned", file)
	require.NoError(t, err)
	require.Equal(t, 0, status)
	require.Contains(t, e.errOut.String(), "WARNING: -allow-unsigned")
	require.Equal(t, map[string]string{"myplugin": "v1.2.3"}, e.installed(t))
}

// pkg add -u with no argument upgrades every installed package from the
// package repository.
func TestPkgAddUpgradeAll(t *testing.T) {
	recipe := path.Join("/community/", ppkg.PLUGIN_API_VERSION, "myplugin", "recipe.yaml")

	t.Run("up to date", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == recipe {
				fmt.Fprint(w, "name: myplugin\nversion: v1.2.3\nrepository: https://example.com/x\n")
				return
			}
			http.NotFound(w, r)
		}))
		defer srv.Close()

		e := newPkgEnv(t, &ppkg.Options{DistURL: srv.URL})
		file := e.buildPackage(t, e.ctx.CWD, "myplugin", "v1.2.3")
		_, err := e.run(t, &PkgAdd{}, file)
		require.NoError(t, err)

		e.errOut.Reset()
		status, err := e.run(t, &PkgAdd{}, "-u")
		require.NoError(t, err)
		require.Equal(t, 0, status)
		require.NotContains(t, e.errOut.String(), "already installed",
			"-u must not complain about packages already at the latest version")
		require.Equal(t, map[string]string{"myplugin": "v1.2.3"}, e.installed(t))
	})

	t.Run("repository fails", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.NotFound(w, r)
		}))
		defer srv.Close()

		e := newPkgEnv(t, &ppkg.Options{DistURL: srv.URL})
		file := e.buildPackage(t, e.ctx.CWD, "myplugin", "v1.2.3")
		_, err := e.run(t, &PkgAdd{}, file)
		require.NoError(t, err)

		status, err := e.run(t, &PkgAdd{}, "-u")
		require.Equal(t, 1, status)
		require.ErrorContains(t, err, "failed to update myplugin")
		// A failed upgrade leaves the installed version in place.
		require.Equal(t, map[string]string{"myplugin": "v1.2.3"}, e.installed(t))
	})
}

// ---------------------------------------------------------------------------
// pkg build, against a local git repository
// ---------------------------------------------------------------------------

func requireTools(t *testing.T, tools ...string) {
	t.Helper()
	for _, tool := range tools {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s not available", tool)
		}
	}
}

func gitRun(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com",
		"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "git %s: %s", strings.Join(args, " "), out)
}

// pluginSource makes a git repository with a buildable plugin in subdir,
// tagged with tag.
func pluginSource(t *testing.T, name, subdir, tag, makeRule string) string {
	t.Helper()

	repo := t.TempDir()
	gitRun(t, repo, "init", "-q")

	dir := filepath.Join(repo, subdir)
	require.NoError(t, os.MkdirAll(dir, 0755))
	manifest := fmt.Sprintf("name: %s\nconnectors:\n  - type: importer\n    protocols:\n      - %s\n    executable: %s\n",
		name, name, name)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "manifest.yaml"), []byte(manifest), 0644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "Makefile"), []byte(makeRule), 0644))

	gitRun(t, repo, "add", "-A")
	gitRun(t, repo, "commit", "-q", "-m", "init")
	gitRun(t, repo, "tag", tag)
	return repo
}

func TestPkgBuildFromLocalGit(t *testing.T) {
	requireTools(t, "git", "make")
	t.Setenv("GOOS", "")
	t.Setenv("GOARCH", "")
	t.Setenv("PLAKAR_CLONE_TOKEN", "")

	makefile := "all:\n\tprintf '#!/bin/sh\\necho hi\\n' > myplugin\n\tchmod +x myplugin\n"

	for _, tc := range []struct {
		name, subdir, version string
	}{
		{"single repo", ".", "v1.0.0"},
		{"mono repo", "plugins/myplugin", "plugins/myplugin/v1.0.0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := pluginSource(t, "myplugin", tc.subdir, tc.version, makefile)

			e := newPkgEnv(t, nil)
			// The package is written to the working directory.
			t.Chdir(e.ctx.CWD)

			cmd := &PkgBuild{Recipe: ppkg.Recipe{Name: "myplugin", Version: tc.version, Repository: src}}
			status, err := cmd.Execute(e.ctx, nil)
			require.NoError(t, err)
			require.Equal(t, 0, status)

			out := filepath.Join(e.ctx.CWD, fmt.Sprintf("myplugin_v1.0.0_%s_%s.ptar", runtime.GOOS, runtime.GOARCH))
			require.FileExists(t, out)

			// The result is an installable package.
			_, err = e.run(t, &PkgAdd{}, out)
			require.NoError(t, err)
			require.Equal(t, map[string]string{"myplugin": "v1.0.0"}, e.installed(t))
		})
	}
}

func TestPkgBuildFailures(t *testing.T) {
	requireTools(t, "git", "make")
	t.Setenv("PLAKAR_CLONE_TOKEN", "")

	t.Run("clone fails", func(t *testing.T) {
		e := newPkgEnv(t, nil)
		cmd := &PkgBuild{Recipe: ppkg.Recipe{Name: "x", Version: "v1.0.0",
			Repository: filepath.Join(t.TempDir(), "missing")}}
		status, err := cmd.Execute(e.ctx, nil)
		require.Equal(t, 1, status)
		require.ErrorContains(t, err, "failed to clone")
	})

	t.Run("unknown tag", func(t *testing.T) {
		src := pluginSource(t, "x", ".", "v1.0.0", "all:\n\ttrue\n")
		e := newPkgEnv(t, nil)
		cmd := &PkgBuild{Recipe: ppkg.Recipe{Name: "x", Version: "v9.9.9", Repository: src}}
		status, err := cmd.Execute(e.ctx, nil)
		require.Equal(t, 1, status)
		require.ErrorContains(t, err, "failed to clone")
	})

	t.Run("make fails", func(t *testing.T) {
		src := pluginSource(t, "x", ".", "v1.0.0", "all:\n\tfalse\n")
		e := newPkgEnv(t, nil)
		cmd := &PkgBuild{Recipe: ppkg.Recipe{Name: "x", Version: "v1.0.0", Repository: src}}
		status, err := cmd.Execute(e.ctx, nil)
		require.Equal(t, 1, status)
		require.ErrorContains(t, err, "make failed")
	})

	t.Run("token with unparsable repository", func(t *testing.T) {
		t.Setenv("PLAKAR_CLONE_TOKEN", "secret")
		err := clone(t.TempDir(), &ppkg.Recipe{Name: "x", Version: "v1.0.0", Repository: "://bad"})
		require.ErrorContains(t, err, "failed to parse repository URL")
	})

	t.Run("token is injected into the URL", func(t *testing.T) {
		t.Setenv("PLAKAR_CLONE_TOKEN", "secret")
		r := &ppkg.Recipe{Name: "x", Version: "v1.0.0",
			Repository: "file://" + filepath.Join(t.TempDir(), "missing")}
		_ = clone(t.TempDir(), r)
		require.True(t, strings.HasPrefix(r.Repository, "file://secret@"),
			"the clone token must be used as URL credentials, got %s", r.Repository)
	})
}

// ---------------------------------------------------------------------------
// containerize failure modes, with a docker stand-in
// ---------------------------------------------------------------------------

func fakeDocker(t *testing.T, script string) {
	t.Helper()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "docker"), []byte("#!/bin/sh\n"+script), 0755))
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func containerCmd(t *testing.T) *PkgCreate {
	t.Helper()
	base := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(base, "Dockerfile"), []byte("FROM scratch\n"), 0644))
	cmd := &PkgCreate{Base: base, Version: "v1.0.0", Arch: "amd64", Container: true}
	require.NoError(t, cmd.Manifest.Parse(strings.NewReader(
		"name: myplugin\nconnectors:\n  - type: importer\n    protocols:\n      - myproto\n    executable: myplugin\n")))
	return cmd
}

func TestContainerizeDockerBuildFails(t *testing.T) {
	fakeDocker(t, "exit 1\n")
	cmd := containerCmd(t)

	err := cmd.containerize(newCtx(t))
	require.ErrorContains(t, err, "docker build failed")
	require.Equal(t, "myplugin", cmd.Manifest.Connectors[0].Executable,
		"a failed build must leave the manifest untouched")
	require.Empty(t, cmd.Manifest.Connectors[0].ImageID)
}

func TestContainerizeEmptyImageID(t *testing.T) {
	fakeDocker(t, "exit 0\n")
	cmd := containerCmd(t)

	err := cmd.containerize(newCtx(t))
	require.ErrorContains(t, err, "produced no image ID")
}

func TestPkgCreateExecuteContainerizeFails(t *testing.T) {
	fakeDocker(t, "exit 1\n")
	cmd := containerCmd(t)
	cmd.Out = filepath.Join(t.TempDir(), "out.ptar")

	status, err := cmd.Execute(newCtx(t), nil)
	require.Equal(t, 1, status)
	require.ErrorContains(t, err, "docker build failed")
	require.NoFileExists(t, cmd.Out)
}

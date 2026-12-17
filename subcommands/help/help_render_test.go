package help

import (
	"bytes"
	"io"
	"os"
	"testing"

	"github.com/PlakarKorp/kloset/repository"
	"github.com/PlakarKorp/plakar/appcontext"
	"github.com/stretchr/testify/require"
)

// captureHelp runs `help args...` with stdout redirected to a pipe and
// returns the exit status, error and everything printed.
func captureHelp(t *testing.T, args ...string) (int, error, string) {
	t.Helper()

	r, w, err := os.Pipe()
	require.NoError(t, err)
	old := os.Stdout
	os.Stdout = w

	var buf bytes.Buffer
	done := make(chan struct{})
	go func() {
		io.Copy(&buf, r)
		close(done)
	}()

	ctx := appcontext.NewAppContext()
	cmd := &Help{}
	perr := cmd.Parse(ctx, args)
	var status int
	var xerr error
	if perr == nil {
		status, xerr = cmd.Execute(ctx, &repository.Repository{})
	}

	os.Stdout = old
	w.Close()
	<-done
	require.NoError(t, perr)
	return status, xerr, buf.String()
}

func TestHelpParseMultiWordCommandJoinsWithDash(t *testing.T) {
	cmd := &Help{}
	require.NoError(t, cmd.Parse(appcontext.NewAppContext(), []string{"pkg", "add"}))
	require.Equal(t, "pkg-add", cmd.Command)
	require.Equal(t, "auto", cmd.Style, "default style")
}

func TestHelpParseRejectsUnknownFlag(t *testing.T) {
	cmd := &Help{}
	require.Error(t, cmd.Parse(appcontext.NewAppContext(), []string{"-no-such-flag"}))
}

func TestHelpRendersSubSubcommandPage(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	status, err, out := captureHelp(t, "pkg", "add")
	require.NoError(t, err)
	require.Equal(t, 0, status)
	require.Contains(t, out, "PLAKAR-PKG-ADD(1)")
}

func TestHelpWithoutCommandRendersMainPage(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	status, err, out := captureHelp(t)
	require.NoError(t, err)
	require.Equal(t, 0, status)
	require.Contains(t, out, "PLAKAR(1)")
	// NO_COLOR must produce plain text, without ANSI escape sequences.
	require.NotContains(t, out, "\x1b[")
}

func TestHelpNonTerminalOutputIsPlain(t *testing.T) {
	// stdout is a pipe (not a terminal): colors are disabled even without
	// NO_COLOR.
	if v, ok := os.LookupEnv("NO_COLOR"); ok {
		os.Unsetenv("NO_COLOR")
		t.Cleanup(func() { os.Setenv("NO_COLOR", v) })
	}
	status, err, out := captureHelp(t, "version")
	require.NoError(t, err)
	require.Equal(t, 0, status)
	require.Contains(t, out, "PLAKAR-VERSION(1)")
	require.NotContains(t, out, "\x1b[")
}

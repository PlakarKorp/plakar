package ui

import (
	"bytes"
	"net"
	"net/http"
	"syscall"
	"testing"
	"time"

	"github.com/PlakarKorp/plakar/subcommands"
	ptesting "github.com/PlakarKorp/plakar/testing"
	"github.com/stretchr/testify/require"
)

func TestUiParseRejectsUnknownFlag(t *testing.T) {
	_, ctx := ptesting.GenerateRepository(t, bytes.NewBuffer(nil), bytes.NewBuffer(nil), nil)
	err := (&Ui{}).Parse(ctx, []string{"--no-such-flag"})
	var usage subcommands.ErrUsage
	require.ErrorAs(t, err, &usage)
}

// If the listening address is taken, ui fails with the bind error and leaves
// reporting it to the caller.
func TestUiAddressInUse(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer l.Close()

	bufErr := bytes.NewBuffer(nil)
	repo, ctx := ptesting.GenerateRepository(t, bytes.NewBuffer(nil), bufErr, nil)
	cmd := &Ui{}
	require.NoError(t, cmd.Parse(ctx, []string{"-addr", l.Addr().String(), "-no-spawn", "-no-refresh", "-no-auth"}))

	done := make(chan struct{})
	var status int
	go func() {
		status, err = cmd.Execute(ctx, repo)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		ctx.GetInner().Cancel(nil)
		<-done
		t.Fatal("ui kept running although its address is in use")
	}
	require.ErrorIs(t, err, syscall.EADDRINUSE)
	require.Equal(t, 1, status)
	require.Empty(t, bufErr.String(), "the error is returned, not also printed")
}

// Without -no-auth and without PLAKAR_UI_TOKEN, ui still requires a token:
// it mints a random one, so unauthenticated and guessed requests are refused.
func TestUiGeneratesTokenByDefault(t *testing.T) {
	t.Setenv("PLAKAR_UI_TOKEN", "")

	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	addr := l.Addr().String()
	require.NoError(t, l.Close())

	repo, ctx := ptesting.GenerateRepository(t, bytes.NewBuffer(nil), bytes.NewBuffer(nil), nil)
	cmd := &Ui{}
	require.NoError(t, cmd.Parse(ctx, []string{"-addr", addr, "-no-spawn", "-no-refresh"}))

	done := make(chan struct{})
	go func() {
		cmd.Execute(ctx, repo)
		close(done)
	}()
	t.Cleanup(func() {
		ctx.GetInner().Cancel(nil)
		<-done
	})

	status := func(token string) int {
		req, err := http.NewRequest(http.MethodGet, "http://"+addr+"/api/info", nil)
		require.NoError(t, err)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			return 0
		}
		res.Body.Close()
		return res.StatusCode
	}

	require.Eventually(t, func() bool { return status("") == http.StatusUnauthorized },
		5*time.Second, 20*time.Millisecond)
	require.Equal(t, http.StatusUnauthorized, status("guessed-token"))
}

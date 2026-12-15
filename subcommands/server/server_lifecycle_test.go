package server

import (
	"bytes"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/PlakarKorp/plakar/subcommands"
	ptesting "github.com/PlakarKorp/plakar/testing"
	"github.com/stretchr/testify/require"
)

func TestServerParseRejectsUnknownFlag(t *testing.T) {
	_, ctx := ptesting.GenerateRepository(t, bytes.NewBuffer(nil), bytes.NewBuffer(nil), nil)
	err := (&Server{}).Parse(ctx, []string{"--no-such-flag"})
	var usage subcommands.ErrUsage
	require.ErrorAs(t, err, &usage)
}

func TestServerExecuteCancelReturns0(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	addr := l.Addr().String()
	require.NoError(t, l.Close())

	repo, ctx := ptesting.GenerateRepository(t, bytes.NewBuffer(nil), bytes.NewBuffer(nil), nil)
	defer ctx.Close()
	cmd := &Server{}
	require.NoError(t, cmd.Parse(ctx, []string{"-listen", addr}))

	type result struct {
		status int
		err    error
	}
	done := make(chan result, 1)
	go func() {
		status, err := cmd.Execute(ctx, repo)
		done <- result{status, err}
	}()

	require.Eventually(t, func() bool {
		res, err := http.Get("http://" + addr + "/")
		if err != nil {
			return false
		}
		res.Body.Close()
		return true
	}, 5*time.Second, 20*time.Millisecond)

	ctx.GetInner().Cancel(nil)
	select {
	case r := <-done:
		require.NoError(t, r.err)
		require.Equal(t, 0, r.status)
	case <-time.After(5 * time.Second):
		t.Fatal("server did not stop after context cancellation")
	}
}

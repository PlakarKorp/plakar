package services

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/PlakarKorp/kloset/repository"
	"github.com/PlakarKorp/plakar/subcommands"
	"github.com/stretchr/testify/require"
)

// TestServiceParseRejectsUnknownFlag checks every service action rejects an
// unknown option as a usage error.
func TestServiceParseRejectsUnknownFlag(t *testing.T) {
	cmds := map[string]subcommands.Subcommand{
		"service": &Service{},
		"add":     &ServiceAdd{},
		"disable": &ServiceDisable{},
		"enable":  &ServiceEnable{},
		"list":    &ServiceList{},
		"rm":      &ServiceRm{},
		"set":     &ServiceSet{},
		"show":    &ServiceShow{},
		"status":  &ServiceStatus{},
		"unset":   &ServiceUnset{},
	}
	for name, cmd := range cmds {
		t.Run(name, func(t *testing.T) {
			ctx := newCtx(t)
			err := cmd.Parse(ctx, []string{"--no-such-flag", "alerting"})
			var usage subcommands.ErrUsage
			require.ErrorAs(t, err, &usage)
		})
	}
}

// failingServer answers the services listing and fails the request matching
// failMethod/failPath with a 500; every other request succeeds. It records
// whether the failing request was reached.
func failingServer(t *testing.T, getBody, failMethod, failPath string, reached *bool) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v1/account/services":
			_, _ = io.WriteString(w, `[{"name":"alerting"}]`)
		case r.Method == failMethod && r.URL.Path == failPath:
			*reached = true
			http.Error(w, "boom", http.StatusInternalServerError)
		case r.Method == "GET":
			_, _ = io.WriteString(w, getBody)
		default:
			w.WriteHeader(http.StatusOK)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// TestServiceSecondCallFailures checks that actions doing two writes (or a
// read then a write) report the failure of the second call.
func TestServiceSecondCallFailures(t *testing.T) {
	cases := []struct {
		name       string
		cmd        subcommands.Subcommand
		args       []string
		failMethod string
		failPath   string
	}{
		{"add/enable", &ServiceAdd{}, []string{"alerting", "k=v"}, "PUT", "/v1/account/services/alerting"},
		{"rm/clear-config", &ServiceRm{}, []string{"alerting"}, "PUT", "/v1/account/services/alerting/configuration"},
		{"set/write", &ServiceSet{}, []string{"alerting", "k=v"}, "PUT", "/v1/account/services/alerting/configuration"},
		{"unset/write", &ServiceUnset{}, []string{"alerting", "k"}, "PUT", "/v1/account/services/alerting/configuration"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var reached bool
			srv := failingServer(t, `{"k":"old"}`, tc.failMethod, tc.failPath, &reached)
			ctx := netcovCtx(t, srv.URL)

			require.NoError(t, tc.cmd.Parse(ctx, tc.args))
			status, err := tc.cmd.Execute(ctx, &repository.Repository{})
			require.True(t, reached, "the failing request must have been sent")
			require.Error(t, err)
			require.Equal(t, 1, status)
		})
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("write failed") }

func TestServiceShowEncodeFailure(t *testing.T) {
	for _, args := range [][]string{{"alerting"}, {"-json", "alerting"}} {
		t.Run(args[0], func(t *testing.T) {
			var reached bool
			srv := failingServer(t, `{"k":"v"}`, "", "", &reached)
			ctx := netcovCtx(t, srv.URL)
			ctx.Stdout = failingWriter{}

			cmd := &ServiceShow{}
			require.NoError(t, cmd.Parse(ctx, args))
			status, err := cmd.Execute(ctx, &repository.Repository{})
			require.Equal(t, 1, status)
			require.ErrorContains(t, err, "failed to encode config")
		})
	}
}

package login

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCompletionCodePromptDisabled(t *testing.T) {
	flow := newTestFlow(t)
	require.Nil(t, flow.completionCodePrompt(false),
		"without a completion code, no prompt is installed")
}

func TestCompletionCodePromptReadsTrimmedLines(t *testing.T) {
	flow := newTestFlow(t)
	flow.appCtx.Stdin = strings.NewReader("  first-code \nsecond\n")

	prompt := flow.completionCodePrompt(true)
	require.NotNil(t, prompt)

	code, err := prompt(false)
	require.NoError(t, err)
	require.Equal(t, "first-code", code)

	code, err = prompt(true)
	require.NoError(t, err)
	require.Equal(t, "second", code)

	_, err = prompt(true)
	require.ErrorContains(t, err, "failed to read completion code")
}

// End to end: the github sign-in asks for a completion code, the user types
// it on stdin, and the token is released against it.
func TestRunGithubWithCompletionCode(t *testing.T) {
	var gotPayload string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v1/auth/login/github":
			b := make([]byte, 512)
			n, _ := r.Body.Read(b)
			gotPayload = string(b[:n])
			w.Write([]byte(`{"URL":"https://example/login","poll_id":"gh1","completion_code":true}`))
		case r.URL.Path == "/v1/auth/poll/gh1":
			if r.Header.Get("X-Completion-Code") != "1234" {
				w.WriteHeader(http.StatusUnauthorized)
				w.Write([]byte(`{"code":"completion_code_required"}`))
				return
			}
			w.Write([]byte(`{"token":"gh-token"}`))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	flow := newTestFlow(t)
	flow.baseURL = srv.URL
	flow.appCtx.Stdin = strings.NewReader("1234\n")

	token, err := flow.Run("github", map[string]string{})
	require.NoError(t, err)
	require.Equal(t, "gh-token", token)
	require.Contains(t, gotPayload, `"completion_code":true`,
		"the client advertises completion code support")
}

func TestRunEmailWithCompletionCodeNoInput(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v1/auth/login/email":
			w.Write([]byte(`{"poll_id":"em1","completion_code":true}`))
		default:
			w.WriteHeader(http.StatusUnauthorized)
			w.Write([]byte(`{"code":"completion_code_required"}`))
		}
	}))
	defer srv.Close()

	flow := newTestFlow(t)
	flow.baseURL = srv.URL
	flow.appCtx.Stdin = strings.NewReader("")

	_, err := flow.Run("email", map[string]string{"email": "a@b.c"})
	require.ErrorContains(t, err, "failed to read completion code")
}

func TestRunMalformedLoginResponse(t *testing.T) {
	for _, provider := range []string{"github", "email"} {
		t.Run(provider, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Write([]byte(`not json`))
			}))
			defer srv.Close()

			flow := newTestFlow(t)
			flow.baseURL = srv.URL
			_, err := flow.Run(provider, map[string]string{})
			require.ErrorContains(t, err, "failed to decode response JSON")
		})
	}
}

func TestRunUIMalformedResponse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`not json`))
	}))
	defer srv.Close()

	flow := newTestFlow(t)
	flow.baseURL = srv.URL
	_, err := flow.RunUI("github", nil)
	require.ErrorContains(t, err, "failed to decode response JSON")
}

func TestRunUnreachableServer(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close()

	flow := newTestFlow(t)
	flow.baseURL = url
	_, err := flow.Run("github", nil)
	require.ErrorContains(t, err, "unable to get the login URL")
	_, err = flow.RunUI("github", nil)
	require.ErrorContains(t, err, "unable to get the login URL")
}

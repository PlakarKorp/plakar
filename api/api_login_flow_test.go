package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"

	"github.com/PlakarKorp/plakar/cookies"
	"github.com/stretchr/testify/require"
)

// redirectAuthAPI routes the requests the login flow sends to the auth api
// (whose address is fixed in the login package) to handler instead, for the
// duration of the test. None of the api tests run in parallel, so swapping
// the default client's transport is safe.
func redirectAuthAPI(t *testing.T, handler http.Handler) {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	target, err := url.Parse(srv.URL)
	require.NoError(t, err)

	orig := http.DefaultClient.Transport
	base := orig
	if base == nil {
		base = http.DefaultTransport
	}
	http.DefaultClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host == "api.plakar.io" {
			r = r.Clone(r.Context())
			r.URL.Scheme = target.Scheme
			r.URL.Host = target.Host
			r.Host = target.Host
		}
		return base.RoundTrip(r)
	})
	t.Cleanup(func() { http.DefaultClient.Transport = orig })
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func post(t *testing.T, mux *http.ServeMux, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req, _ := http.NewRequest("POST", path, bytes.NewBufferString(body))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	return w
}

const pollID = "4ee1ee40-1026-4621-a8e3-996712dfc414"

func TestLoginStart(t *testing.T) {
	mux, _, snap, _ := server(t, "")
	defer snap.Close()

	for _, provider := range []string{"github", "email"} {
		t.Run(provider, func(t *testing.T) {
			var mu sync.Mutex
			var bodies []map[string]any
			redirectAuthAPI(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				require.Equal(t, "POST", r.Method)
				require.Equal(t, "/v1/auth/login/"+provider, r.URL.Path)
				var body map[string]any
				require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
				mu.Lock()
				bodies = append(bodies, body)
				mu.Unlock()
				_, _ = w.Write([]byte(`{"URL":"https://confirm.example","poll_id":"` + pollID + `","completion_code":true}`))
			}))

			reqBody := `{}`
			if provider == "email" {
				reqBody = `{"email":"nestor@plakar.io"}`
			}
			w := post(t, mux, "/api/authentication/login/"+provider, reqBody)
			require.Equal(t, http.StatusOK, w.Code, "body=%s", w.Body.String())

			var res struct {
				URL    string `json:"URL"`
				PollID string `json:"poll_id"`
			}
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res))
			require.Equal(t, pollID, res.PollID)
			require.Equal(t, "https://confirm.example", res.URL)

			require.Len(t, bodies, 1)
			require.Equal(t, true, bodies[0]["completion_code"])
			if provider == "email" {
				require.Equal(t, "nestor@plakar.io", bodies[0]["email"])
			}
		})
	}

	t.Run("rate limited is a 429", func(t *testing.T) {
		redirectAuthAPI(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusTooManyRequests)
		}))
		w := post(t, mux, "/api/authentication/login/github", `{}`)
		require.Equal(t, http.StatusTooManyRequests, w.Code, "body=%s", w.Body.String())
		w = post(t, mux, "/api/authentication/login/email", `{"email":"nestor@plakar.io"}`)
		require.Equal(t, http.StatusTooManyRequests, w.Code, "body=%s", w.Body.String())
	})

	t.Run("auth api failure is a 500", func(t *testing.T) {
		redirectAuthAPI(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusBadGateway)
		}))
		w := post(t, mux, "/api/authentication/login/github", `{}`)
		require.Equal(t, http.StatusInternalServerError, w.Code, "body=%s", w.Body.String())
		w = post(t, mux, "/api/authentication/login/email", `{"email":"nestor@plakar.io"}`)
		require.Equal(t, http.StatusInternalServerError, w.Code, "body=%s", w.Body.String())
	})
}

func TestLoginPoll(t *testing.T) {
	mux, _, snap, ctx := server(t, "")
	defer snap.Close()
	t.Setenv("PLAKAR_TOKEN", "")
	jar, err := cookies.NewManager(t.TempDir())
	require.NoError(t, err)
	ctx.SetCookies(jar)

	type upstream struct {
		status int
		body   string
	}
	poll := func(t *testing.T, up upstream, reqBody string) (*httptest.ResponseRecorder, *http.Request) {
		t.Helper()
		var seen *http.Request
		redirectAuthAPI(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			seen = r.Clone(r.Context())
			w.WriteHeader(up.status)
			_, _ = w.Write([]byte(up.body))
		}))
		w := post(t, mux, "/api/authentication/login/poll", reqBody)
		return w, seen
	}
	status := func(t *testing.T, w *httptest.ResponseRecorder) string {
		t.Helper()
		require.Equal(t, http.StatusOK, w.Code, "body=%s", w.Body.String())
		var res LoginPollResponse
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res))
		require.NotContains(t, w.Body.String(), "token", "the token never reaches the ui")
		return res.Status
	}
	codeRequired := upstream{http.StatusUnauthorized, `{"code":"completion_code_required"}`}

	t.Run("pending", func(t *testing.T) {
		w, seen := poll(t, upstream{http.StatusAccepted, ""}, `{"poll_id":"`+pollID+`"}`)
		require.Equal(t, "pending", status(t, w))
		require.Equal(t, "/v1/auth/poll/"+pollID, seen.URL.Path)
		require.Empty(t, seen.Header.Get("X-Completion-Code"))
	})

	t.Run("code required", func(t *testing.T) {
		w, _ := poll(t, codeRequired, `{"poll_id":"`+pollID+`"}`)
		require.Equal(t, "code-required", status(t, w))
	})

	t.Run("wrong code", func(t *testing.T) {
		w, seen := poll(t, codeRequired, `{"poll_id":"`+pollID+`","completion_code":"M4TP-K7WQ"}`)
		require.Equal(t, "invalid-code", status(t, w))
		require.Equal(t, "M4TP-K7WQ", seen.Header.Get("X-Completion-Code"))
	})

	t.Run("unknown poll id is a 404", func(t *testing.T) {
		w, _ := poll(t, upstream{http.StatusNotFound, ""}, `{"poll_id":"`+pollID+`"}`)
		require.Equal(t, http.StatusNotFound, w.Code, "body=%s", w.Body.String())
		var res ApiErrorRes
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res))
		require.Equal(t, "not-found", res.Error.ErrCode)
	})

	t.Run("rate limited is a 429", func(t *testing.T) {
		w, _ := poll(t, upstream{http.StatusTooManyRequests, ""}, `{"poll_id":"`+pollID+`"}`)
		require.Equal(t, http.StatusTooManyRequests, w.Code, "body=%s", w.Body.String())
	})

	t.Run("unexpected answer is a 500", func(t *testing.T) {
		w, _ := poll(t, upstream{http.StatusTeapot, ""}, `{"poll_id":"`+pollID+`"}`)
		require.Equal(t, http.StatusInternalServerError, w.Code, "body=%s", w.Body.String())
	})

	t.Run("nothing stored before ok", func(t *testing.T) {
		_, err := jar.GetAuthToken()
		require.Error(t, err)
	})

	t.Run("ok stores the token", func(t *testing.T) {
		w, _ := poll(t, upstream{http.StatusOK, `{"token":"released-token"}`},
			`{"poll_id":"`+pollID+`","completion_code":"M4TP-K7WQ"}`)
		require.Equal(t, "ok", status(t, w))
		tok, err := jar.GetAuthToken()
		require.NoError(t, err)
		require.Equal(t, "released-token", tok)
	})
}

package login

import (
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
)

// `token create` derives a token from the stored login and prints it.
func TestTokenCreatePrintsDerivedToken(t *testing.T) {
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/v1/account/derive-token", r.URL.Path)
		gotAuth = r.Header.Get("Authorization")
		w.Write([]byte(`{"token":"derived-123"}`))
	}))
	defer srv.Close()
	t.Setenv("PLAKAR_API_URL", srv.URL)
	t.Setenv("PLAKAR_TOKEN", "")

	ctx, out, mgr := cov3Ctx(t)
	require.NoError(t, mgr.PutAuthToken("stored-token"))

	cmd := &TokenCreate{}
	require.NoError(t, cmd.Parse(ctx, nil))
	status, err := cmd.Execute(ctx, nil)
	require.NoError(t, err)
	require.Equal(t, 0, status)
	require.Equal(t, "derived-123\n", out.String())
	require.Equal(t, "Bearer stored-token", gotAuth)
}

func TestTokenCreateNotLoggedIn(t *testing.T) {
	t.Setenv("PLAKAR_TOKEN", "")
	ctx, out, _ := cov3Ctx(t)

	status, err := (&TokenCreate{}).Execute(ctx, nil)
	require.Error(t, err)
	require.Equal(t, 1, status)
	require.Empty(t, out.String())
}

// `login -env` persists the PLAKAR_TOKEN value so that later invocations,
// without the variable, are logged in.
func TestLoginEnvPersistsToken(t *testing.T) {
	ctx, _, mgr := cov3Ctx(t)
	t.Setenv("PLAKAR_TOKEN", "env-supplied-token")

	cmd := &Login{}
	require.NoError(t, cmd.Parse(ctx, []string{"-env"}))
	status, err := cmd.Execute(ctx, nil)
	require.NoError(t, err)
	require.Equal(t, 0, status)

	os.Unsetenv("PLAKAR_TOKEN") // restored by t.Setenv's cleanup
	tok, err := mgr.GetAuthToken()
	require.NoError(t, err)
	require.Equal(t, "env-supplied-token", tok)

	// and the status reflects it
	ctx2, out2, _ := cov3Ctx(t)
	ctx2.SetCookies(mgr)
	status, err = (&Login{Status: true}).Execute(ctx2, nil)
	require.NoError(t, err)
	require.Equal(t, 0, status)
	require.Equal(t, "logged in\n", out2.String())
}

func TestLoginParseRejectsUnknownFlag(t *testing.T) {
	require.Error(t, (&Login{}).Parse(newCtx(t), []string{"-no-such-flag"}))
	require.Error(t, (&Logout{}).Parse(newCtx(t), []string{"-no-such-flag"}))
	require.Error(t, (&TokenCreate{}).Parse(newCtx(t), []string{"-no-such-flag"}))
}

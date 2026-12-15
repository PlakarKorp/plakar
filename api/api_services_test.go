package api

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/PlakarKorp/pkg"
	"github.com/PlakarKorp/plakar/appcontext"
	"github.com/stretchr/testify/require"
)

// catalogIndex is the integrations index served to the package manager.
func catalogIndex() pkg.IntegrationIndex {
	mk := func(name, display, version string, tags []string, connType string) pkg.Integration {
		return pkg.Integration{
			Edition:     "community",
			API:         pkg.PLUGIN_API_VERSION,
			Name:        name,
			DisplayName: display,
			Version:     version,
			Tags:        tags,
			Connectors:  []pkg.Connector{{Type: connType}},
		}
	}
	return pkg.IntegrationIndex{
		Version: pkg.PLUGIN_BUNDLE_VERSION,
		Integrations: []pkg.Integration{
			mk("s3", "Amazon S3", "v1.0.0", []string{"cloud"}, "storage"),
			mk("sftp", "SFTP", "v1.1.0", []string{"network"}, "importer"),
			mk("imap", "IMAP", "v0.2.0", []string{"mail"}, "importer"),
			mk("notion", "Notion", "v0.1.0", []string{"cloud", "saas"}, "exporter"),
			// filtered out by Query: other edition / api.
			{Edition: "enterprise", API: pkg.PLUGIN_API_VERSION, Name: "secret", Version: "v1.0.0"},
			{Edition: "community", API: "v0.0.1", Name: "ancient", Version: "v1.0.0"},
		},
	}
}

// attachCatalog installs a pkg.Manager whose integration index is served by
// a local server, and returns a counter of index fetches.
func attachCatalog(t *testing.T, ctx *appcontext.AppContext) *atomic.Int32 {
	t.Helper()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_ = json.NewEncoder(w).Encode(catalogIndex())
	}))
	t.Cleanup(srv.Close)

	dir := t.TempDir()
	backend, err := pkg.NewFlatBackend(ctx.GetInner(),
		filepath.Join(dir, "plugins"), filepath.Join(dir, "cache"), &pkg.FlatBackendOptions{})
	require.NoError(t, err)
	mgr, err := pkg.New(backend, &pkg.Options{IndexURL: srv.URL})
	require.NoError(t, err)
	ctx.SetPkgManager(mgr)
	return &hits
}

func TestServicesIntegrationCatalog(t *testing.T) {
	mux, _, snap, ctx := server(t, "")
	defer snap.Close()
	hits := attachCatalog(t, ctx)

	list := func(t *testing.T, query string) Items[pkg.Integration] {
		t.Helper()
		w := get(t, mux, "/api/proxy/v1/integration"+query)
		require.Equal(t, http.StatusOK, w.Code, "body=%s", w.Body.String())
		var res Items[pkg.Integration]
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res))
		return res
	}
	names := func(res Items[pkg.Integration]) []string {
		out := []string{}
		for _, it := range res.Items {
			out = append(out, it.Name)
		}
		return out
	}

	t.Run("full list", func(t *testing.T) {
		res := list(t, "")
		require.Equal(t, 4, res.Total, "other editions and api versions are not offered")
		require.ElementsMatch(t, []string{"s3", "sftp", "imap", "notion"}, names(res))
		for _, it := range res.Items {
			require.Equal(t, "not-installed", it.Installation.Status)
		}
	})

	t.Run("catalog is cached across requests", func(t *testing.T) {
		before := hits.Load()
		list(t, "")
		list(t, "?search=s3")
		w := get(t, mux, "/api/proxy/v1/integration/s3")
		require.Equal(t, http.StatusOK, w.Code)
		require.Equal(t, before, hits.Load())
		require.GreaterOrEqual(t, before, int32(1))
	})

	t.Run("pagination", func(t *testing.T) {
		all := names(list(t, ""))

		res := list(t, "?limit=2")
		require.Equal(t, 4, res.Total, "total counts every match, not the page")
		require.Equal(t, all[:2], names(res))

		res = list(t, "?offset=2&limit=2")
		require.Equal(t, 4, res.Total)
		require.Equal(t, all[2:], names(res))

		res = list(t, "?offset=10")
		require.Equal(t, 4, res.Total)
		require.Empty(t, res.Items)
		require.NotNil(t, res.Items, "an empty page is [], not null")
	})

	t.Run("bad pagination is a 400", func(t *testing.T) {
		for _, q := range []string{"?offset=-1", "?offset=abc", "?limit=0", "?limit=x"} {
			w := get(t, mux, "/api/proxy/v1/integration"+q)
			require.Equal(t, http.StatusBadRequest, w.Code, "query=%s body=%s", q, w.Body.String())
		}
	})

	t.Run("search", func(t *testing.T) {
		require.Equal(t, []string{"s3"}, names(list(t, "?search=amazon")))
		require.Equal(t, []string{"sftp"}, names(list(t, "?search=SFTP")))
		require.Empty(t, names(list(t, "?search=nothing-like-this")))
	})

	t.Run("type", func(t *testing.T) {
		require.Equal(t, []string{"s3"}, names(list(t, "?type=storage")))
		require.ElementsMatch(t, []string{"sftp", "imap"}, names(list(t, "?type=source")))
		require.Equal(t, []string{"notion"}, names(list(t, "?type=destination")))
		require.ElementsMatch(t, []string{"s3", "notion"}, names(list(t, "?type=storage&type=destination")))
	})

	t.Run("tag", func(t *testing.T) {
		require.ElementsMatch(t, []string{"s3", "notion"}, names(list(t, "?tag=cloud")))
		require.Equal(t, []string{"imap"}, names(list(t, "?tag=mail")))
	})

	t.Run("installation status and legacy alias", func(t *testing.T) {
		require.Equal(t, 4, list(t, "?installation_status=not-installed").Total)
		require.Equal(t, 0, list(t, "?installation_status=installed").Total)
		require.Equal(t, 0, list(t, "?status=installed").Total)
		// installation_status wins over status.
		require.Equal(t, 4, list(t, "?installation_status=not-installed&status=installed").Total)
		require.Equal(t, 0, list(t, "?installation_status=bogus").Total)
	})

	t.Run("combined filters", func(t *testing.T) {
		require.Equal(t, []string{"notion"}, names(list(t, "?tag=cloud&type=destination&search=no")))
	})

	t.Run("by id", func(t *testing.T) {
		w := get(t, mux, "/api/proxy/v1/integration/sftp")
		require.Equal(t, http.StatusOK, w.Code, "body=%s", w.Body.String())
		var it pkg.Integration
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &it))
		require.Equal(t, "sftp", it.Id)
		require.Equal(t, "SFTP", it.DisplayName)
		require.Equal(t, "v1.1.0", it.LatestVersion)
		require.True(t, it.Types.Source)
	})

	t.Run("unknown id is a 404", func(t *testing.T) {
		w := get(t, mux, "/api/proxy/v1/integration/no-such-integration")
		require.Equal(t, http.StatusNotFound, w.Code, "body=%s", w.Body.String())
	})

	t.Run("failed install keeps the cache", func(t *testing.T) {
		// No DistURL is configured, so the install fails before touching
		// the network; the response says so.
		before := hits.Load()
		req, _ := http.NewRequest("POST", "/api/integrations/install",
			bytes.NewBufferString(`{"id":"s3","version":"v1.0.0"}`))
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		require.Equal(t, http.StatusOK, w.Code, "body=%s", w.Body.String())

		var resp IntegrationsResponse
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
		require.Equal(t, "pkg_install", resp.Type)
		require.Equal(t, "failed", resp.Status)
		require.Len(t, resp.Messages, 1)
		require.Contains(t, resp.Messages[0].Message, "install command failed")

		list(t, "")
		require.Equal(t, before, hits.Load(), "nothing changed, the cache stays valid")
	})

	t.Run("uninstall is idempotent and drops the cache", func(t *testing.T) {
		// Del removes every matching installed package: none is a no-op,
		// and like any DELETE, uninstalling what is absent succeeds.
		list(t, "")
		before := hits.Load()

		req, _ := http.NewRequest("DELETE", "/api/integrations/s3", nil)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		require.Equal(t, http.StatusOK, w.Code, "body=%s", w.Body.String())

		var resp IntegrationsResponse
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
		require.Equal(t, "pkg_uninstall", resp.Type)
		require.Equal(t, "ok", resp.Status)
		require.Len(t, resp.Messages, 1)
		require.Contains(t, resp.Messages[0].Message, `"s3" uninstalled`)

		list(t, "")
		require.Equal(t, before+1, hits.Load(), "the catalog is refetched after an uninstall")
	})
}

// TestServicesIntegrationCatalogUnavailable: when the index cannot be
// fetched, the list and the detail endpoints fail instead of answering an
// empty catalog, and nothing is cached.
func TestServicesIntegrationCatalogUnavailable(t *testing.T) {
	mux, _, snap, ctx := server(t, "")
	defer snap.Close()

	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		http.Error(w, "down", http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	dir := t.TempDir()
	backend, err := pkg.NewFlatBackend(ctx.GetInner(),
		filepath.Join(dir, "plugins"), filepath.Join(dir, "cache"), &pkg.FlatBackendOptions{})
	require.NoError(t, err)
	mgr, err := pkg.New(backend, &pkg.Options{IndexURL: srv.URL})
	require.NoError(t, err)
	ctx.SetPkgManager(mgr)

	w := get(t, mux, "/api/proxy/v1/integration")
	require.Equal(t, http.StatusInternalServerError, w.Code, "body=%s", w.Body.String())
	w = get(t, mux, "/api/proxy/v1/integration/s3")
	require.Equal(t, http.StatusInternalServerError, w.Code, "body=%s", w.Body.String())
	require.Equal(t, int32(2), hits.Load(), "a failed fetch is not cached")
}

// alertingUpstream fakes the account services api.
type alertingUpstream struct {
	mu       sync.Mutex
	enabled  bool
	config   map[string]string
	requests []string
	auth     []string
	fail     string // "METHOD path" answered with a 500
}

func (u *alertingUpstream) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	u.mu.Lock()
	defer u.mu.Unlock()
	key := r.Method + " " + r.URL.Path
	u.requests = append(u.requests, key)
	u.auth = append(u.auth, r.Header.Get("Authorization"))
	if key == u.fail {
		http.Error(w, "boom", http.StatusInternalServerError)
		return
	}
	switch key {
	case "GET /v1/account/services":
		_, _ = io.WriteString(w, `[{"name":"alerting","display_name":"Alerting"}]`)
	case "GET /v1/account/services/alerting":
		_ = json.NewEncoder(w).Encode(map[string]bool{"enabled": u.enabled})
	case "PUT /v1/account/services/alerting":
		var body struct{ Enabled bool }
		_ = json.NewDecoder(r.Body).Decode(&body)
		u.enabled = body.Enabled
		w.WriteHeader(http.StatusNoContent)
	case "GET /v1/account/services/alerting/configuration":
		_ = json.NewEncoder(w).Encode(u.config)
	case "PUT /v1/account/services/alerting/configuration":
		_ = json.NewDecoder(r.Body).Decode(&u.config)
		w.WriteHeader(http.StatusOK)
	default:
		http.NotFound(w, r)
	}
}

func TestServicesAlerting(t *testing.T) {
	mux, _, snap, ctx := server(t, "")
	defer snap.Close()

	setup := func(t *testing.T, up *alertingUpstream) {
		t.Helper()
		srv := httptest.NewServer(up)
		t.Cleanup(srv.Close)
		t.Setenv("PLAKAR_API_URL", srv.URL)
		require.NoError(t, ctx.GetCookies().PutAuthToken("ui-token"))
		t.Cleanup(func() { _ = ctx.GetCookies().DeleteAuthToken() })
	}
	getConfig := func(t *testing.T) *httptest.ResponseRecorder {
		return get(t, mux, "/api/proxy/v1/account/services/alerting")
	}
	putConfig := func(t *testing.T, body string) *httptest.ResponseRecorder {
		req, _ := http.NewRequest("PUT", "/api/proxy/v1/account/services/alerting", bytes.NewBufferString(body))
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		return w
	}

	t.Run("get", func(t *testing.T) {
		for _, tc := range []struct {
			name    string
			enabled bool
			config  map[string]string
			want    AlertServiceConfiguration
		}{
			{"enabled with email", true, map[string]string{"report.email": "true"}, AlertServiceConfiguration{true, true}},
			{"enabled without email", true, map[string]string{"report.email": "false"}, AlertServiceConfiguration{true, false}},
			{"disabled, key missing", false, map[string]string{}, AlertServiceConfiguration{false, false}},
			{"non-boolean value is false", true, map[string]string{"report.email": "yes"}, AlertServiceConfiguration{true, false}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				up := &alertingUpstream{enabled: tc.enabled, config: tc.config}
				setup(t, up)

				w := getConfig(t)
				require.Equal(t, http.StatusOK, w.Code, "body=%s", w.Body.String())
				require.Equal(t, "application/json", w.Header().Get("Content-Type"))
				var got AlertServiceConfiguration
				require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
				require.Equal(t, tc.want, got)
				for _, a := range up.auth {
					require.Equal(t, "Bearer ui-token", a)
				}
			})
		}
	})

	t.Run("get fails when the status fails", func(t *testing.T) {
		up := &alertingUpstream{fail: "GET /v1/account/services/alerting"}
		setup(t, up)
		w := getConfig(t)
		require.Equal(t, http.StatusInternalServerError, w.Code, "body=%s", w.Body.String())
		require.Equal(t, []string{"GET /v1/account/services/alerting"}, up.requests)
	})

	t.Run("get fails when the configuration fails", func(t *testing.T) {
		up := &alertingUpstream{enabled: true, fail: "GET /v1/account/services/alerting/configuration"}
		setup(t, up)
		w := getConfig(t)
		require.Equal(t, http.StatusInternalServerError, w.Code, "body=%s", w.Body.String())
	})

	t.Run("set", func(t *testing.T) {
		for _, tc := range []AlertServiceConfiguration{{true, true}, {true, false}, {false, false}} {
			up := &alertingUpstream{config: map[string]string{}}
			setup(t, up)

			body, _ := json.Marshal(tc)
			w := putConfig(t, string(body))
			require.Equal(t, http.StatusOK, w.Code, "body=%s", w.Body.String())
			var got AlertServiceConfiguration
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
			require.Equal(t, tc, got, "the stored configuration is echoed back")

			// The upstream received both halves of the configuration.
			require.Equal(t, tc.Enabled, up.enabled)
			want := "false"
			if tc.EmailReport {
				want = "true"
			}
			require.Equal(t, map[string]string{"report.email": want}, up.config)

			// And reading it back agrees.
			w = getConfig(t)
			require.Equal(t, http.StatusOK, w.Code)
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
			require.Equal(t, tc, got)
		}
	})

	t.Run("set fails when the status update fails", func(t *testing.T) {
		up := &alertingUpstream{fail: "PUT /v1/account/services/alerting"}
		setup(t, up)
		w := putConfig(t, `{"enabled":true,"email_report":true}`)
		require.Equal(t, http.StatusInternalServerError, w.Code, "body=%s", w.Body.String())
		require.NotContains(t, up.requests, "PUT /v1/account/services/alerting/configuration")
	})

	t.Run("set fails when the configuration update fails", func(t *testing.T) {
		up := &alertingUpstream{fail: "PUT /v1/account/services/alerting/configuration"}
		setup(t, up)
		w := putConfig(t, `{"enabled":true,"email_report":true}`)
		require.Equal(t, http.StatusInternalServerError, w.Code, "body=%s", w.Body.String())
	})

	t.Run("set with a malformed body is a 400", func(t *testing.T) {
		up := &alertingUpstream{}
		setup(t, up)
		w := putConfig(t, `{not-json`)
		require.Empty(t, up.requests, "nothing reaches the service")
		require.Equal(t, http.StatusBadRequest, w.Code, "body=%s", w.Body.String())
	})
}

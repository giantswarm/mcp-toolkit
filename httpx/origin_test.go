package httpx_test

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/giantswarm/mcp-toolkit/httpx"
)

const (
	attackerOrigin = "https://attacker.example.test"
	portalOrigin   = "https://portal.example.test"
	publicHost     = "mcp.example.test"
	attackerHost   = "attacker.example.test"
	serviceHost    = "svc.example.test:8080"
)

func TestOriginProtection(t *testing.T) {
	for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodDelete} {
		t.Run(method, func(t *testing.T) {
			for _, test := range []struct {
				origin, fetchSite string
				status            int
			}{
				{"", "", http.StatusNoContent},
				{"http://service.example.test", "", http.StatusNoContent},
				{attackerOrigin, "", http.StatusForbidden},
				{attackerOrigin, "same-origin", http.StatusForbidden},
				{"", "cross-site", http.StatusForbidden},
				{"null", "", http.StatusForbidden},
				{"http://service.example.test/path", "", http.StatusForbidden},
				{"http://user@service.example.test", "", http.StatusForbidden},
				{"http://service.example.test?", "", http.StatusForbidden},
			} {
				var calls atomic.Int32
				protected := httpx.ProtectOrigin(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
					calls.Add(1)
					require.Equal(t, method, request.Method)
					require.Equal(t, test.fetchSite, request.Header.Get("Sec-Fetch-Site"))
					writer.WriteHeader(http.StatusNoContent)
				}))
				request := httptest.NewRequest(method, "http://service.example.test/mcp", nil)
				request.Header.Set("Origin", test.origin)
				request.Header.Set("Sec-Fetch-Site", test.fetchSite)
				response := httptest.NewRecorder()
				protected.ServeHTTP(response, request)
				require.Equal(t, test.status, response.Code, "origin %s", test.origin)
				require.Equal(t, test.status == http.StatusNoContent, calls.Load() == 1)
			}
		})
	}
}

func TestOriginDuplicateHeaders(t *testing.T) {
	protected := httpx.ProtectOrigin(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Fatal("duplicate Origin reached handler") }))
	request := httptest.NewRequest(http.MethodPost, "http://service.example.test/mcp", nil)
	request.Header.Add("Origin", "http://service.example.test")
	request.Header.Add("Origin", "http://attacker.example.test")
	response := httptest.NewRecorder()
	protected.ServeHTTP(response, request)
	require.Equal(t, http.StatusForbidden, response.Code)
}

func TestOriginLoopbackHost(t *testing.T) {
	protected := httpx.ProtectOrigin(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) { writer.WriteHeader(http.StatusNoContent) }))
	server := httptest.NewServer(protected)
	defer server.Close()
	for _, host := range []string{"localhost", "127.0.0.1", "[::1]", attackerHost} {
		request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, server.URL, nil)
		require.NoError(t, err)
		request.Host = host
		response, err := server.Client().Do(request)
		require.NoError(t, err)
		require.NoError(t, response.Body.Close())
		expected := http.StatusNoContent
		if host == attackerHost {
			expected = http.StatusForbidden
		}
		require.Equal(t, expected, response.StatusCode, host)
	}
}

func serveOrigin(t *testing.T, policy httpx.OriginPolicy) *httptest.Server {
	t.Helper()
	protected, err := httpx.ProtectOriginWith(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.WriteHeader(http.StatusNoContent)
	}), policy)
	require.NoError(t, err)
	server := httptest.NewServer(protected)
	t.Cleanup(server.Close)
	return server
}

func originStatus(t *testing.T, server *httptest.Server, host string, header http.Header) int {
	t.Helper()
	request, err := http.NewRequestWithContext(t.Context(), http.MethodPost, server.URL, nil)
	require.NoError(t, err)
	request.Host = host
	for name, values := range header {
		request.Header[name] = values
	}
	response, err := server.Client().Do(request)
	require.NoError(t, err)
	require.NoError(t, response.Body.Close())
	return response.StatusCode
}

// A proxy in the same pod forwards to the loopback listener with the public
// Host: listing that host lets the request through, and only that host.
func TestOriginAllowedHostsBehindLoopbackProxy(t *testing.T) {
	server := serveOrigin(t, httpx.OriginPolicy{AllowedHosts: []string{publicHost}})
	for _, test := range []struct {
		host   string
		status int
	}{
		{publicHost, http.StatusNoContent},
		{"MCP.example.test:443", http.StatusNoContent},
		{"localhost:8080", http.StatusNoContent},
		{attackerHost, http.StatusForbidden},
	} {
		require.Equal(t, test.status, originStatus(t, server, test.host, nil), test.host)
	}
}

// With hosts listed, a Host outside the list is refused on any listener, as
// mcp-go's WithAllowedHosts does, so one setting means the same in both.
func TestOriginAllowedHostsMatching(t *testing.T) {
	protected, err := httpx.ProtectOriginWith(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.WriteHeader(http.StatusNoContent)
	}), httpx.OriginPolicy{AllowedHosts: []string{publicHost, serviceHost, "[fe80::1]"}})
	require.NoError(t, err)
	for _, test := range []struct {
		host   string
		status int
	}{
		{publicHost, http.StatusNoContent},
		{"mcp.example.test:9090", http.StatusNoContent},
		{serviceHost, http.StatusNoContent},
		{"svc.example.test:9090", http.StatusForbidden},
		{"[FE80:0::1]:8080", http.StatusNoContent},
		{"127.0.0.1:8080", http.StatusNoContent},
		{"other.example.test", http.StatusForbidden},
	} {
		request := httptest.NewRequest(http.MethodPost, "http://"+test.host+"/mcp", nil)
		response := httptest.NewRecorder()
		protected.ServeHTTP(response, request)
		require.Equal(t, test.status, response.Code, test.host)
	}
}

// A browser application on another origin is served once that origin is
// trusted; other origins are still refused.
func TestOriginTrustedOrigins(t *testing.T) {
	server := serveOrigin(t, httpx.OriginPolicy{TrustedOrigins: []string{portalOrigin}})
	host := "localhost"
	require.Equal(t, http.StatusNoContent, originStatus(t, server, host, http.Header{"Origin": {portalOrigin}, "Sec-Fetch-Site": {"cross-site"}}))
	require.Equal(t, http.StatusForbidden, originStatus(t, server, host, http.Header{"Origin": {attackerOrigin}}))
}

func TestOriginPolicyRefusesInvalidOrigins(t *testing.T) {
	for _, origin := range []string{"portal.example.test", "https://portal.example.test/path", "ftp://portal.example.test"} {
		_, err := httpx.ProtectOriginWith(http.NotFoundHandler(), httpx.OriginPolicy{TrustedOrigins: []string{origin}})
		require.Error(t, err, origin)
	}
}

func TestOriginPolicyFromEnv(t *testing.T) {
	t.Setenv("MCP_ALLOWED_HOSTS", " mcp.example.test, ,svc.example.test:8080 ")
	t.Setenv("MCP_ALLOWED_ORIGINS", portalOrigin)
	require.Equal(t, httpx.OriginPolicy{
		AllowedHosts:   []string{publicHost, serviceHost},
		TrustedOrigins: []string{portalOrigin},
	}, httpx.OriginPolicyFromEnv())

	t.Setenv("MCP_ALLOWED_HOSTS", "")
	t.Setenv("MCP_ALLOWED_ORIGINS", "")
	require.Equal(t, httpx.OriginPolicy{}, httpx.OriginPolicyFromEnv())
}

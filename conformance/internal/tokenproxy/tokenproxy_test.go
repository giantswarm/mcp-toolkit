package tokenproxy_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/giantswarm/mcp-toolkit/conformance/internal/tokenproxy"
)

const (
	endpoint = "/mcp"
	bearer   = "Bearer secret"
)

type seen struct {
	host, origin, authorization, path string
}

func TestNew(t *testing.T) {
	var got seen
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = seen{r.Host, r.Header.Get("Origin"), r.Header.Get("Authorization"), r.URL.Path}
	}))
	t.Cleanup(upstream.Close)
	target, err := url.Parse(upstream.URL)
	require.NoError(t, err)
	proxy := httptest.NewServer(tokenproxy.New(target, "secret"))
	t.Cleanup(proxy.Close)
	proxied, err := url.Parse(proxy.URL)
	require.NoError(t, err)

	tests := map[string]struct {
		host, origin string
		want         seen
	}{
		"loopback host and origin become the target's": {
			host: proxied.Host, origin: "http://" + proxied.Host,
			want: seen{target.Host, upstream.URL, bearer, endpoint},
		},
		"localhost by name": {
			host: "localhost:1234", origin: "http://localhost:1234",
			want: seen{target.Host, upstream.URL, bearer, endpoint},
		},
		"foreign host and origin pass through": {
			host: "evil.example", origin: "http://evil.example",
			want: seen{"evil.example", "http://evil.example", bearer, endpoint},
		},
		"no origin stays absent": {
			host: proxied.Host,
			want: seen{target.Host, "", bearer, endpoint},
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, proxy.URL+endpoint, nil)
			require.NoError(t, err)
			req.Host = tc.host
			if tc.origin != "" {
				req.Header.Set("Origin", tc.origin)
			}
			req.Header.Set("Authorization", "Bearer from-the-runner")
			resp, err := http.DefaultClient.Do(req)
			require.NoError(t, err)
			require.NoError(t, resp.Body.Close())
			require.Equal(t, tc.want, got)
		})
	}
}

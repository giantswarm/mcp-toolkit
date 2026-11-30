// Package tokenproxy forwards a conformance runner's requests to a protected
// MCP server with a bearer token the runner cannot send itself.
package tokenproxy

import (
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
)

// New returns a reverse proxy to target that adds token as a bearer
// credential. A loopback Host or Origin, which is the proxy's own address,
// becomes the target's; any other value passes through unchanged, so the
// server judges a foreign Host or Origin itself. Responses stream unbuffered.
func New(target *url.URL, token string) http.Handler {
	origin := (&url.URL{Scheme: target.Scheme, Host: target.Host}).String()
	return &httputil.ReverseProxy{
		Rewrite: func(r *httputil.ProxyRequest) {
			r.Out.URL.Scheme, r.Out.URL.Host = target.Scheme, target.Host
			r.Out.Host = target.Host
			if !isLoopback(r.In.Host) {
				r.Out.Host = r.In.Host
			}
			if o := r.In.Header.Get("Origin"); o != "" {
				if u, err := url.Parse(o); err == nil && isLoopback(u.Host) {
					r.Out.Header.Set("Origin", origin)
				}
			}
			r.Out.Header.Set("Authorization", "Bearer "+token)
		},
		FlushInterval: -1,
	}
}

func isLoopback(hostport string) bool {
	host, _, err := net.SplitHostPort(hostport)
	if err != nil {
		host = hostport
	}
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

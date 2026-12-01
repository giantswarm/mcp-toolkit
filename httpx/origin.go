package httpx

import (
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"strings"
)

// Environment variables OriginPolicyFromEnv reads, each a comma-separated
// list.
const (
	EnvAllowedHosts   = "MCP_ALLOWED_HOSTS"
	EnvAllowedOrigins = "MCP_ALLOWED_ORIGINS"
)

// OriginPolicy relaxes ProtectOriginWith for deployments the defaults refuse.
type OriginPolicy struct {
	// AllowedHosts are Host header values the server is reached by, matched
	// like mcp-go's WithAllowedHosts: case-insensitively, IP literals by
	// address, an entry without a port on any port, and a Host without a port
	// also matching an entry for port 80 or 443. Loopback hosts are always
	// accepted. With none listed, only a request arriving on a loopback
	// listener has its Host checked, and it must be a loopback host; with any
	// listed, every request's Host must be one of them. List the public host
	// name when a proxy in the same pod or on the same machine forwards to a
	// loopback listener and keeps the original Host.
	AllowedHosts []string
	// TrustedOrigins are browser origins (scheme://host[:port]) served besides
	// the request's own, for a web application on another origin that calls
	// the server directly.
	TrustedOrigins []string
}

// OriginPolicyFromEnv reads MCP_ALLOWED_HOSTS and MCP_ALLOWED_ORIGINS.
// Entries are trimmed and empty ones dropped.
func OriginPolicyFromEnv() OriginPolicy {
	return OriginPolicy{
		AllowedHosts:   csvEnv(EnvAllowedHosts),
		TrustedOrigins: csvEnv(EnvAllowedOrigins),
	}
}

// ProtectOrigin enforces same-origin MCP requests on every HTTP method while
// accepting clients without browser-origin headers. Origin takes precedence over
// Sec-Fetch-Site; the standard library supplies authority and fetch-site checks.
// It is ProtectOriginWith with an empty OriginPolicy.
func ProtectOrigin(next http.Handler) http.Handler {
	handler, err := ProtectOriginWith(next, OriginPolicy{})
	if err != nil {
		panic(err)
	}
	return handler
}

// ProtectOriginWith is ProtectOrigin with the hosts and origins of policy
// accepted. It fails on a trusted origin that is not scheme://host[:port].
func ProtectOriginWith(next http.Handler, policy OriginPolicy) (http.Handler, error) {
	protection := http.NewCrossOriginProtection()
	for _, origin := range policy.TrustedOrigins {
		if !strings.HasPrefix(origin, "https://") && !strings.HasPrefix(origin, "http://") {
			return nil, fmt.Errorf("trusted origin %q: scheme must be http or https", origin)
		}
		if err := protection.AddTrustedOrigin(origin); err != nil {
			return nil, fmt.Errorf("trusted origin %q: %w", origin, err)
		}
	}
	allowedHosts := append([]string(nil), policy.AllowedHosts...)
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if !validHost(request, allowedHosts) || len(request.Header.Values("Origin")) > 1 {
			http.Error(writer, "invalid request authority", http.StatusForbidden)
			return
		}
		origin := request.Header.Get("Origin")
		if origin != "" {
			parsed, err := url.Parse(origin)
			if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" || parsed.User != nil || parsed.Path != "" || parsed.RawQuery != "" || parsed.ForceQuery || parsed.Fragment != "" {
				http.Error(writer, "invalid Origin", http.StatusForbidden)
				return
			}
		}
		probe := request.Clone(request.Context())
		probe.Method = http.MethodPost
		if origin != "" {
			probe.Header.Del("Sec-Fetch-Site")
		}
		if err := protection.Check(probe); err != nil {
			http.Error(writer, "origin is not allowed", http.StatusForbidden)
			return
		}
		next.ServeHTTP(writer, request)
	}), nil
}

func validHost(request *http.Request, allowedHosts []string) bool {
	if isLoopbackHost(request.Host) || hostAllowed(request.Host, allowedHosts) {
		return true
	}
	if len(allowedHosts) > 0 {
		return false
	}
	address, ok := request.Context().Value(http.LocalAddrContextKey).(net.Addr)
	if !ok || address == nil {
		return true
	}
	host, _, err := net.SplitHostPort(address.String())
	return err != nil || !net.ParseIP(host).IsLoopback()
}

func isLoopbackHost(authority string) bool {
	host, _ := splitAuthority(authority)
	if host == "localhost" {
		return true
	}
	address, err := netip.ParseAddr(host)
	return err == nil && address.IsLoopback()
}

func hostAllowed(requestHost string, allowedHosts []string) bool {
	requestName, requestPort := splitAuthority(requestHost)
	if requestName == "" {
		return false
	}
	for _, entry := range allowedHosts {
		name, port := splitAuthority(entry)
		if name == "" || name != requestName {
			continue
		}
		if port == "" || port == requestPort || (requestPort == "" && (port == "80" || port == "443")) {
			return true
		}
	}
	return false
}

// splitAuthority returns the lowercased host, IP literals in canonical form
// without brackets, and the port of a Host value or allowlist entry.
func splitAuthority(authority string) (string, string) {
	authority = strings.ToLower(strings.TrimSpace(authority))
	host, port, err := net.SplitHostPort(authority)
	if err != nil {
		host, port = strings.Trim(authority, "[]"), ""
	}
	if address, err := netip.ParseAddr(host); err == nil {
		host = address.String()
	}
	return host, port
}

func csvEnv(name string) []string {
	var values []string
	for value := range strings.SplitSeq(os.Getenv(name), ",") {
		if value = strings.TrimSpace(value); value != "" {
			values = append(values, value)
		}
	}
	return values
}

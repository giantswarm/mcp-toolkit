package tracing

import (
	"net/http"
	"net/url"
	"strings"

	semconv "go.opentelemetry.io/otel/semconv/v1.26.0"
	"go.opentelemetry.io/otel/trace"
)

// sensitiveQueryParameters are the query parameters, in lower case, whose
// value is a credential or names a person.
var sensitiveQueryParameters = map[string]bool{
	// The OpenTelemetry semantic conventions' defaults for url.query.
	"x-amz-signature":      true,
	"x-amz-credential":     true,
	"x-amz-security-token": true,
	"sig":                  true,
	"x-goog-signature":     true,

	// OAuth 2.0 (RFC 6749, 6750, 7009, 7521, 7636, 8693, 9101) and OpenID
	// Connect.
	"access_token":     true,
	"actor_token":      true,
	"assertion":        true,
	"client_assertion": true,
	"client_secret":    true,
	"code":             true,
	"code_verifier":    true,
	"id_token":         true,
	"id_token_hint":    true,
	"login_hint":       true,
	"nonce":            true,
	"password":         true,
	"refresh_token":    true,
	"request":          true,
	"state":            true,
	"subject_token":    true,
	"token":            true,
	"username":         true,

	// The sealed link of mcp-oauth's connect flow.
	"link": true,
}

// redactSpanQuery replaces the url.query otelhttp recorded on the request's
// span when it holds a sensitive value.
func redactSpanQuery(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if redacted := redactQuery(r.URL.RawQuery); redacted != r.URL.RawQuery {
			trace.SpanFromContext(r.Context()).SetAttributes(semconv.URLQuery(redacted))
		}
		next.ServeHTTP(w, r)
	})
}

// redactQuery returns rawQuery with the value of every sensitive parameter
// replaced by REDACTED, as the semantic conventions write it. Names, order and
// other values are kept. A sensitive name also counts after ';' and '?', which
// some parsers take for separators; its value then ends at the next '&'.
func redactQuery(rawQuery string) string {
	parameters := strings.Split(rawQuery, "&")
	for i, parameter := range parameters {
		start := 0
		for start < len(parameter) {
			end := len(parameter)
			if n := strings.IndexAny(parameter[start:], ";?"); n >= 0 {
				end = start + n
			}
			name, _, hasValue := strings.Cut(parameter[start:end], "=")
			if hasValue && sensitive(name) {
				parameters[i] = parameter[:start+len(name)] + "=REDACTED"
				break
			}
			start = end + 1
		}
	}
	return strings.Join(parameters, "&")
}

func sensitive(name string) bool {
	if decoded, err := url.QueryUnescape(name); err == nil {
		name = decoded
	}
	return sensitiveQueryParameters[strings.ToLower(name)]
}

package tracing

import (
	"net/http"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
)

// untracedPaths are the kubelet probes and the scrape endpoint: called every
// few seconds, they carry no caller and would crowd out the requests that do.
// They match the paths health.Handler and the metrics package serve.
var untracedPaths = map[string]bool{
	"/healthz": true,
	"/readyz":  true,
	"/metrics": true,
}

// HTTPHandler wraps next so every request is a server span joined to the
// caller's traceparent (through the global propagator Init installs) and
// counted in the http.server.request.duration histogram. The span is named
// after the matched http.ServeMux pattern, so the name stays low-cardinality.
// The probes and the scrape endpoint are not traced. operation names the
// handler in the span's attributes, usually the service's name.
//
// The span's url.query keeps the parameters as sent, except the values of
// credentials, such as the code and state of an OAuth redirection endpoint
// (RFC 6749 section 4.1.2), which are REDACTED. next reads the query as sent.
func HTTPHandler(next http.Handler, operation string, opts ...otelhttp.Option) http.Handler {
	opts = append([]otelhttp.Option{otelhttp.WithFilter(traced)}, opts...)
	return otelhttp.NewHandler(redactSpanQuery(next), operation, opts...)
}

func traced(r *http.Request) bool {
	return !untracedPaths[r.URL.Path]
}

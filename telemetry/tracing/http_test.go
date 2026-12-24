package tracing_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	semconv "go.opentelemetry.io/otel/semconv/v1.26.0"
	"go.opentelemetry.io/otel/trace"

	"github.com/giantswarm/mcp-toolkit/telemetry/tracing"
)

func recordSpans(t *testing.T) *tracetest.SpanRecorder {
	t.Helper()
	resetGlobals(t)
	rec := tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(rec)))
	otel.SetTextMapPropagator(propagation.TraceContext{})
	return rec
}

func serve(handler http.Handler, path string, header http.Header) {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	for k, v := range header {
		req.Header[k] = v
	}
	handler.ServeHTTP(httptest.NewRecorder(), req)
}

func TestHTTPHandler_NamesSpanAfterRouteAndJoinsCallerTrace(t *testing.T) {
	rec := recordSpans(t)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /items/{id}", func(http.ResponseWriter, *http.Request) {})

	const traceparent = "00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01"
	serve(tracing.HTTPHandler(mux, "svc"), "/items/42", http.Header{"Traceparent": {traceparent}})

	spans := rec.Ended()
	require.Len(t, spans, 1)
	require.Equal(t, "GET /items/{id}", spans[0].Name())
	require.Equal(t, trace.SpanKindServer, spans[0].SpanKind())
	require.Equal(t, "0af7651916cd43dd8448eb211c80319c", spans[0].SpanContext().TraceID().String())
}

func TestHTTPHandler_SkipsProbesAndScrape(t *testing.T) {
	rec := recordSpans(t)
	handler := tracing.HTTPHandler(http.NotFoundHandler(), "svc")

	for _, path := range []string{"/healthz", "/readyz", "/metrics"} {
		serve(handler, path, nil)
	}

	require.Empty(t, rec.Ended())
}

func TestHTTPHandler_KeepsQueryOutOfSpans(t *testing.T) {
	rec := recordSpans(t)
	var got string
	handler := tracing.HTTPHandler(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		got = r.URL.RawQuery
	}), "svc")

	serve(handler, "/oauth/callback?code=s3cret&state=xyz", nil)

	require.Equal(t, "code=s3cret&state=xyz", got, "the handler reads the query as sent")
	spans := rec.Ended()
	require.Len(t, spans, 1)
	for _, attr := range spans[0].Attributes() {
		require.NotContains(t, attr.Value.String(), "s3cret", attr.Key)
	}
	require.Contains(t, spans[0].Attributes(), semconv.URLQuery("REDACTED"))
}

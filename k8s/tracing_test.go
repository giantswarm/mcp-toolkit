package k8s

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
	"k8s.io/client-go/rest"
)

func recordSpans(t *testing.T) *tracetest.SpanRecorder {
	t.Helper()
	recorder := tracetest.NewSpanRecorder()
	previousProvider, previousPropagator := otel.GetTracerProvider(), otel.GetTextMapPropagator()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
	otel.SetTextMapPropagator(propagation.TraceContext{})
	t.Cleanup(func() {
		otel.SetTracerProvider(previousProvider)
		otel.SetTextMapPropagator(previousPropagator)
	})
	return recorder
}

func TestACallerRequestIsAClientSpanAroundTheWrapper(t *testing.T) {
	recorder := recordSpans(t)
	api := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(`{"major":"1","minor":"34","gitVersion":"v1.34.0"}`))
	}))
	t.Cleanup(api.Close)
	var traceparent string
	cache, err := NewUserClients(&rest.Config{Host: api.URL}, func(next http.RoundTripper) http.RoundTripper {
		return testTransport(func(request *http.Request) (*http.Response, error) {
			traceparent = request.Header.Get("Traceparent")
			return next.RoundTrip(request)
		})
	})
	require.NoError(t, err)
	clients, err := cache.ForToken("caller-token")
	require.NoError(t, err)

	ctx, call := otel.Tracer("test").Start(t.Context(), "tool call")
	_, err = clients.Clientset.Discovery().RESTClient().Get().AbsPath("/version").Do(ctx).Raw()
	call.End()
	require.NoError(t, err)

	var requests []sdktrace.ReadOnlySpan
	for _, span := range recorder.Ended() {
		if span.SpanKind() == trace.SpanKindClient {
			requests = append(requests, span)
		}
	}
	require.Len(t, requests, 1)
	assert.Equal(t, call.SpanContext().SpanID(), requests[0].Parent().SpanID())
	assert.Contains(t, traceparent, requests[0].SpanContext().SpanID().String())
}

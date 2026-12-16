package k8s

import (
	"context"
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
	"k8s.io/client-go/discovery"
	"k8s.io/client-go/rest"
)

func TestUserClientsTraceDiscoveryRequest(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	tracerProvider := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
	t.Cleanup(func() { require.NoError(t, tracerProvider.Shutdown(context.WithoutCancel(t.Context()))) })
	previousPropagator := otel.GetTextMapPropagator()
	otel.SetTextMapPropagator(propagation.TraceContext{})
	t.Cleanup(func() { otel.SetTextMapPropagator(previousPropagator) })

	apiTraceparent := make(chan string, 1)
	api := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		assert.Equal(t, "Bearer caller-token", request.Header.Get("Authorization"))
		assert.Equal(t, "/version", request.URL.Path)
		apiTraceparent <- request.Header.Get("Traceparent")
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

	ctx, call := tracerProvider.Tracer("test").Start(t.Context(), "tool call")
	version, err := discovery.ToDiscoveryInterfaceWithContext(clients.Discovery).ServerVersionWithContext(ctx)
	call.End()
	require.NoError(t, err)
	assert.Equal(t, "v1.34.0", version.GitVersion)

	var requests []sdktrace.ReadOnlySpan
	for _, span := range recorder.Ended() {
		if span.SpanKind() == trace.SpanKindClient {
			requests = append(requests, span)
		}
	}
	require.Len(t, requests, 1)
	assert.Equal(t, call.SpanContext().SpanID(), requests[0].Parent().SpanID())
	assert.Contains(t, traceparent, requests[0].SpanContext().SpanID().String())
	assert.Equal(t, traceparent, <-apiTraceparent)
}

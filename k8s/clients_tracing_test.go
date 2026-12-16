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
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/discovery"
	"k8s.io/client-go/rest"
)

func TestNewClientsInstrumentsConfiguredCredentialsAndTransport(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		assert.Equal(t, "Bearer application-token", request.Header.Get("Authorization"))
		assert.Equal(t, []string{"configured"}, request.Header.Values("X-Client-Wrapper"))
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(`{"gitVersion":"v1.34.0"}`))
	}))
	t.Cleanup(server.Close)
	config := &rest.Config{
		Host:        server.URL,
		BearerToken: "application-token",
		WrapTransport: func(next http.RoundTripper) http.RoundTripper {
			return testTransport(func(request *http.Request) (*http.Response, error) {
				withHeader := request.Clone(request.Context())
				withHeader.Header.Add("X-Client-Wrapper", "configured")
				return next.RoundTrip(withHeader)
			})
		},
	}
	_, err := NewClients(config)
	require.NoError(t, err)
	clients, err := NewClients(config)
	require.NoError(t, err)

	recorder := tracetest.NewSpanRecorder()
	tracerProvider := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
	t.Cleanup(func() { require.NoError(t, tracerProvider.Shutdown(context.WithoutCancel(t.Context()))) })
	ctx, parent := tracerProvider.Tracer("test").Start(t.Context(), "tool call")
	defer parent.End()
	version, err := discovery.ToDiscoveryInterfaceWithContext(clients.Discovery).ServerVersionWithContext(ctx)
	require.NoError(t, err)
	require.Equal(t, "v1.34.0", version.GitVersion)
	spans := recorder.Ended()
	require.Len(t, spans, 1)
	require.Equal(t, trace.SpanKindClient, spans[0].SpanKind())
	require.Equal(t, parent.SpanContext(), spans[0].Parent())
}

func TestUserClientsInstrumentHTTPRequests(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	tracerProvider := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
	t.Cleanup(func() { require.NoError(t, tracerProvider.Shutdown(context.WithoutCancel(t.Context()))) })
	reader := sdkmetric.NewManualReader()
	meterProvider := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
	previousMeterProvider := otel.GetMeterProvider()
	otel.SetMeterProvider(meterProvider)
	t.Cleanup(func() {
		otel.SetMeterProvider(previousMeterProvider)
		require.NoError(t, meterProvider.Shutdown(context.WithoutCancel(t.Context())))
	})
	previousPropagator := otel.GetTextMapPropagator()
	otel.SetTextMapPropagator(propagation.TraceContext{})
	t.Cleanup(func() { otel.SetTextMapPropagator(previousPropagator) })

	const configMapsPath = "/api/v1/namespaces/default/configmaps"
	apiTraceparents := make(chan string, 3)
	api := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		assert.Equal(t, "Bearer caller-token", request.Header.Get("Authorization"))
		apiTraceparents <- request.Header.Get("Traceparent")
		writer.Header().Set("Content-Type", "application/json")
		switch request.URL.Path {
		case "/version":
			_, _ = writer.Write([]byte(`{"major":"1","minor":"34","gitVersion":"v1.34.0"}`))
		case configMapsPath:
			_, _ = writer.Write([]byte(`{"apiVersion":"v1","kind":"ConfigMapList","items":[]}`))
		default:
			http.NotFound(writer, request)
		}
	}))
	t.Cleanup(api.Close)
	var wrapperTraceparents []string
	cache, err := NewUserClients(&rest.Config{Host: api.URL}, func(next http.RoundTripper) http.RoundTripper {
		return testTransport(func(request *http.Request) (*http.Response, error) {
			wrapperTraceparents = append(wrapperTraceparents, request.Header.Get("Traceparent"))
			return next.RoundTrip(request)
		})
	})
	require.NoError(t, err)
	clients, err := cache.ForToken("caller-token")
	require.NoError(t, err)

	ctx, call := tracerProvider.Tracer("test").Start(t.Context(), "tool call")
	defer call.End()
	version, err := discovery.ToDiscoveryInterfaceWithContext(clients.Discovery).ServerVersionWithContext(ctx)
	require.NoError(t, err)
	assert.Equal(t, "v1.34.0", version.GitVersion)
	_, err = clients.Clientset.CoreV1().ConfigMaps("default").List(ctx, metav1.ListOptions{})
	require.NoError(t, err)
	configMaps := schema.GroupVersionResource{Version: "v1", Resource: "configmaps"}
	_, err = clients.Dynamic.Resource(configMaps).Namespace("default").List(ctx, metav1.ListOptions{})
	require.NoError(t, err)

	var requests []sdktrace.ReadOnlySpan
	for _, span := range recorder.Ended() {
		if span.SpanKind() == trace.SpanKindClient {
			requests = append(requests, span)
		}
	}
	require.Len(t, requests, 3)
	require.Len(t, wrapperTraceparents, len(requests))
	require.Len(t, apiTraceparents, len(requests))
	for index, request := range requests {
		assert.Equal(t, call.SpanContext(), request.Parent())
		assert.Contains(t, wrapperTraceparents[index], request.SpanContext().SpanID().String())
		assert.Equal(t, wrapperTraceparents[index], <-apiTraceparents)
	}

	var data metricdata.ResourceMetrics
	require.NoError(t, reader.Collect(t.Context(), &data))
	var count uint64
	for _, scope := range data.ScopeMetrics {
		for _, metric := range scope.Metrics {
			if metric.Name == "http.client.request.duration" {
				histogram := metric.Data.(metricdata.Histogram[float64])
				for _, point := range histogram.DataPoints {
					count += point.Count
				}
			}
		}
	}
	require.EqualValues(t, len(requests), count)
}

package k8s

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/rest"
)

func TestDiscoverResourceVersion(t *testing.T) {
	const emptyResources = `{"kind":"APIResourceList","apiVersion":"v1","groupVersion":"widgets.example.test/v2","resources":[]}`
	const resourceList = `{"kind":"APIResourceList","apiVersion":"v1","groupVersion":"widgets.example.test/v2","resources":[{"name":"widgets","kind":"Widget"}]}`
	for _, testCase := range []struct {
		name        string
		preferred   string
		fallback    string
		wantVersion string
		wantNoMatch bool
	}{
		{name: "prefers the preferred version", preferred: resourceList, fallback: resourceList, wantVersion: "v2"},
		{name: "checks other served versions", preferred: emptyResources, fallback: resourceList, wantVersion: "v1"},
		{name: "continues after an unavailable version", fallback: resourceList, wantVersion: "v1"},
		{name: "reports incomplete discovery", fallback: emptyResources},
		{name: "reports a missing resource", preferred: emptyResources, fallback: emptyResources, wantNoMatch: true},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
				writer.Header().Set("Content-Type", "application/json")
				switch request.URL.Path {
				case "/api":
					_, _ = writer.Write([]byte(`{"kind":"APIVersions","apiVersion":"v1","versions":["v1"]}`))
				case "/apis":
					_, _ = writer.Write([]byte(`{"kind":"APIGroupList","apiVersion":"v1","groups":[{"name":"widgets.example.test","versions":[{"groupVersion":"widgets.example.test/v1","version":"v1"},{"groupVersion":"widgets.example.test/v2","version":"v2"}],"preferredVersion":{"groupVersion":"widgets.example.test/v2","version":"v2"}}]}`))
				case "/apis/widgets.example.test/v2":
					if testCase.preferred == "" {
						writer.WriteHeader(http.StatusServiceUnavailable)
						return
					}
					_, _ = writer.Write([]byte(testCase.preferred))
				case "/apis/widgets.example.test/v1":
					_, _ = writer.Write([]byte(strings.Replace(testCase.fallback, "widgets.example.test/v2", "widgets.example.test/v1", 1)))
				default:
					http.NotFound(writer, request)
				}
			}))
			t.Cleanup(server.Close)
			clients, err := NewClients(&rest.Config{Host: server.URL})
			require.NoError(t, err)

			resource := schema.GroupResource{Group: "widgets.example.test", Resource: "widgets"}
			version, err := DiscoverResourceVersion(t.Context(), clients.Discovery, resource)
			require.Equal(t, testCase.wantVersion, version)
			switch {
			case testCase.wantVersion != "":
				require.NoError(t, err)
			case testCase.wantNoMatch:
				require.True(t, meta.IsNoMatchError(err))
			default:
				require.ErrorContains(t, err, "discover widgets.example.test/v2")
				require.False(t, meta.IsNoMatchError(err))
			}
		})
	}
}

func TestDiscoverResourceVersionUsesRequestContext(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		cancel()
		select {
		case <-request.Context().Done():
		case <-time.After(time.Second):
			writer.WriteHeader(http.StatusInternalServerError)
		}
	}))
	t.Cleanup(server.Close)
	clients, err := NewClients(&rest.Config{Host: server.URL})
	require.NoError(t, err)

	_, err = DiscoverResourceVersion(ctx, clients.Discovery, schema.GroupResource{Resource: "pods"})
	require.ErrorIs(t, err, context.Canceled)
}

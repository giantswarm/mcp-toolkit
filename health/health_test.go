package health_test

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/giantswarm/mcp-toolkit/health"
)

const readinessPath = "/readyz"

func TestLiveness_AlwaysReturns200(t *testing.T) {
	h := health.New()
	// Even when not ready, liveness must succeed: a flaky liveness
	// would have kubelet restart the pod for no reason.
	for _, ready := range []bool{false, true} {
		h.SetReady(ready)
		rec := httptest.NewRecorder()
		h.Liveness(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
		require.Equal(t, http.StatusOK, rec.Code, "liveness must be 200 when ready=%v", ready)
		require.Equal(t, "ok", rec.Body.String())
	}
}

func TestReadiness_503WhenReadyFlagUnset(t *testing.T) {
	h := health.New()
	rec := httptest.NewRecorder()
	h.Readiness(rec, httptest.NewRequest(http.MethodGet, readinessPath, nil))
	require.Equal(t, http.StatusServiceUnavailable, rec.Code)
	require.Equal(t, "not ready", rec.Body.String())
}

func TestReadiness_200WhenReadyFlagSet(t *testing.T) {
	h := health.New()
	h.SetReady(true)
	rec := httptest.NewRecorder()
	h.Readiness(rec, httptest.NewRequest(http.MethodGet, readinessPath, nil))
	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, "ready", rec.Body.String())
}

func TestMount_RegistersBothEndpoints(t *testing.T) {
	h := health.New()
	h.SetReady(true)
	mux := http.NewServeMux()
	h.Mount(mux)

	for path, wantStatus := range map[string]int{
		"/healthz":    http.StatusOK,
		readinessPath: http.StatusOK,
	} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		require.Equal(t, wantStatus, rec.Code, "path %s", path)
	}
}

func TestSetReady_ConcurrentWithProbes(t *testing.T) {
	h := health.New()
	var wg sync.WaitGroup
	for i := 0; i < 100; i++ {
		wg.Add(2)
		go func() { defer wg.Done(); h.SetReady(i%2 == 0) }()
		go func() {
			defer wg.Done()
			h.Readiness(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, readinessPath, nil))
		}()
	}
	wg.Wait()
}

func TestMountedProbeHTTPContract(t *testing.T) {
	for _, ready := range []bool{false, true} {
		for _, path := range []string{"/healthz", readinessPath} {
			for _, method := range []string{http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodOptions, http.MethodPatch} {
				t.Run(fmt.Sprintf("%t/%s/%s", ready, path, method), func(t *testing.T) {
					healthState := health.New()
					healthState.SetReady(ready)
					mux := http.NewServeMux()
					healthState.Mount(mux)
					mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
						w.WriteHeader(http.StatusAccepted)
					})
					server := httptest.NewServer(mux)
					t.Cleanup(server.Close)
					request, err := http.NewRequestWithContext(t.Context(), method, server.URL+path, nil)
					require.NoError(t, err)
					response, err := server.Client().Do(request)
					require.NoError(t, err)
					defer func() { require.NoError(t, response.Body.Close()) }()
					body, err := io.ReadAll(response.Body)
					require.NoError(t, err)
					require.Equal(t, "no-store", response.Header.Get("Cache-Control"))
					if method != http.MethodGet && method != http.MethodHead {
						require.Equal(t, http.StatusMethodNotAllowed, response.StatusCode)
						require.Equal(t, "GET, HEAD", response.Header.Get("Allow"))
						return
					}
					expectedStatus := http.StatusOK
					expectedBody := "ok"
					if path == readinessPath {
						expectedBody = "ready"
						if !ready {
							expectedStatus = http.StatusServiceUnavailable
							expectedBody = "not ready"
						}
					}
					require.Equal(t, expectedStatus, response.StatusCode)
					require.Equal(t, "text/plain; charset=utf-8", response.Header.Get("Content-Type"))
					if method == http.MethodHead {
						require.Empty(t, body)
					} else {
						require.Equal(t, expectedBody, string(body))
					}
				})
			}
		}
	}
}

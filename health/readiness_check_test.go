package health_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/giantswarm/mcp-toolkit/health"
)

func probeReadiness(t *testing.T, h *health.Health) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, readinessPath, nil)
	h.Readiness(rec, request)
	return rec
}

func TestReadiness_RunsEveryReadinessCheckOnEachProbe(t *testing.T) {
	h := health.New()
	h.SetReady(true)
	var cacheRuns, organizationsRuns int
	h.AddReadinessCheck("cache", func(ctx context.Context) error {
		_, hasDeadline := ctx.Deadline()
		require.True(t, hasDeadline)
		cacheRuns++
		return nil
	})
	h.AddReadinessCheck("organizations", func(context.Context) error {
		organizationsRuns++
		return nil
	})

	for range 3 {
		rec := probeReadiness(t, h)
		require.Equal(t, http.StatusOK, rec.Code)
		require.Equal(t, "ready", rec.Body.String())
	}
	require.Equal(t, 3, cacheRuns)
	require.Equal(t, 3, organizationsRuns)
}

func TestReadiness_FailedReadinessCheckIsNamedAndLogged(t *testing.T) {
	var logs bytes.Buffer
	h := health.New(health.WithLogger(slog.New(slog.NewTextHandler(&logs, nil))))
	h.SetReady(true)
	h.AddReadinessCheck("cache", func(context.Context) error { return nil })
	h.AddReadinessCheck("organizations", func(context.Context) error {
		return errors.New("list organizations: secret-token rejected")
	})

	rec := probeReadiness(t, h)

	require.Equal(t, http.StatusServiceUnavailable, rec.Code)
	require.Equal(t, "not ready: organizations", rec.Body.String())
	require.Contains(t, logs.String(), "readiness check failed")
	require.Contains(t, logs.String(), "check=organizations")
	require.Contains(t, logs.String(), "secret-token rejected")
	require.NotContains(t, logs.String(), "check=cache")
}

func TestReadiness_NamesEveryFailedReadinessCheckInOrder(t *testing.T) {
	h := health.New(health.WithLogger(slog.New(slog.DiscardHandler)))
	h.SetReady(true)
	failing := func(context.Context) error { return errors.New("down") }
	h.AddReadinessCheck("organizations", failing)
	h.AddReadinessCheck("passing", func(context.Context) error { return nil })
	h.AddReadinessCheck("cache", failing)

	rec := probeReadiness(t, h)

	require.Equal(t, http.StatusServiceUnavailable, rec.Code)
	require.Equal(t, "not ready: organizations, cache", rec.Body.String())
}

func TestReadiness_ReadyFlagUnsetRunsNoReadinessCheck(t *testing.T) {
	h := health.New()
	h.AddReadinessCheck("cache", func(context.Context) error {
		t.Fatal("readiness check ran while the ready flag was unset")
		return nil
	})

	rec := probeReadiness(t, h)

	require.Equal(t, http.StatusServiceUnavailable, rec.Code)
	require.Equal(t, "not ready", rec.Body.String())
}

func TestReadiness_ReadyFlagUnsetAfterSet(t *testing.T) {
	h := health.New()
	h.SetReady(true)
	require.Equal(t, http.StatusOK, probeReadiness(t, h).Code)
	h.SetReady(false)
	require.Equal(t, http.StatusServiceUnavailable, probeReadiness(t, h).Code)
}

func TestReadiness_ReadinessCheckTimeout(t *testing.T) {
	for name, tc := range map[string]struct {
		options []health.Option
		timeout time.Duration
	}{
		"default":    {timeout: time.Second},
		"configured": {options: []health.Option{health.WithReadinessCheckTimeout(300 * time.Millisecond)}, timeout: 300 * time.Millisecond},
		"not positive keeps default": {
			options: []health.Option{health.WithReadinessCheckTimeout(0)},
			timeout: time.Second,
		},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				options := append([]health.Option{health.WithLogger(slog.New(slog.DiscardHandler))}, tc.options...)
				h := health.New(options...)
				h.SetReady(true)
				h.AddReadinessCheck("slow", func(ctx context.Context) error {
					<-ctx.Done()
					return ctx.Err()
				})

				start := time.Now()
				rec := probeReadiness(t, h)

				require.Equal(t, tc.timeout, time.Since(start))
				require.Equal(t, http.StatusServiceUnavailable, rec.Code)
				require.Equal(t, "not ready: slow", rec.Body.String())
			})
		})
	}
}

func TestAddReadinessCheck_Panics(t *testing.T) {
	passing := func(context.Context) error { return nil }
	for name, add := range map[string]func(*health.Health){
		"empty name": func(h *health.Health) { h.AddReadinessCheck("", passing) },
		"nil check":  func(h *health.Health) { h.AddReadinessCheck("cache", nil) },
		"duplicate name": func(h *health.Health) {
			h.AddReadinessCheck("cache", passing)
			h.AddReadinessCheck("cache", passing)
		},
	} {
		t.Run(name, func(t *testing.T) {
			require.Panics(t, func() { add(health.New()) })
		})
	}
}

func TestAddReadinessCheck_ConcurrentWithProbes(t *testing.T) {
	h := health.New()
	h.SetReady(true)
	var wg sync.WaitGroup
	for i := range 50 {
		wg.Add(2)
		go func() {
			defer wg.Done()
			h.AddReadinessCheck(fmt.Sprintf("check-%d", i), func(context.Context) error { return nil })
		}()
		go func() {
			defer wg.Done()
			h.Readiness(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, readinessPath, nil))
		}()
	}
	wg.Wait()
	require.Equal(t, http.StatusOK, probeReadiness(t, h).Code)
}

func TestMountedReadiness_FailedReadinessCheck(t *testing.T) {
	h := health.New(health.WithLogger(slog.New(slog.DiscardHandler)))
	h.SetReady(true)
	h.AddReadinessCheck("cache", func(context.Context) error { return errors.New("stopped") })
	mux := http.NewServeMux()
	h.Mount(mux)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	for method, expectedBody := range map[string]string{
		http.MethodGet:  "not ready: cache",
		http.MethodHead: "",
	} {
		t.Run(method, func(t *testing.T) {
			request, err := http.NewRequestWithContext(t.Context(), method, server.URL+readinessPath, nil)
			require.NoError(t, err)
			response, err := server.Client().Do(request)
			require.NoError(t, err)
			defer func() { require.NoError(t, response.Body.Close()) }()
			body, err := io.ReadAll(response.Body)
			require.NoError(t, err)
			require.Equal(t, http.StatusServiceUnavailable, response.StatusCode)
			require.Equal(t, "no-store", response.Header.Get("Cache-Control"))
			require.Equal(t, expectedBody, string(body))
		})
	}
}

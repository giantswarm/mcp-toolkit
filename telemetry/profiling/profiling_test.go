package profiling_test

import (
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/giantswarm/mcp-toolkit/telemetry/profiling"
)

func TestInit_Unset_ServesNothing(t *testing.T) {
	before := runtime.SetMutexProfileFraction(-1)

	shutdown, err := profiling.Init(t.Context(), profiling.WithBindAddress(""))
	require.NoError(t, err)
	require.NoError(t, shutdown(t.Context()))
	require.NoError(t, shutdown(t.Context()), "second shutdown must be safe")

	require.Equal(t, before, runtime.SetMutexProfileFraction(-1), "Init must not change the mutex profile fraction when unset")
}

func TestInit_Set_ServesProfilesAndRecordsContention(t *testing.T) {
	addr := freeAddr(t)
	before := runtime.SetMutexProfileFraction(-1)

	shutdown, err := profiling.Init(t.Context(), profiling.WithBindAddress(addr), profiling.WithMutexProfileFraction(1))
	require.NoError(t, err)
	t.Cleanup(func() { _ = shutdown(t.Context()) })

	require.Equal(t, 1, runtime.SetMutexProfileFraction(-1))

	contend(t)

	for _, name := range []string{"goroutine", "heap", "block"} {
		code, _ := get(t, "http://"+addr+"/debug/pprof/"+name+"?debug=1")
		require.Equal(t, http.StatusOK, code, name)
	}
	code, body := get(t, "http://"+addr+"/debug/pprof/mutex?debug=1")
	require.Equal(t, http.StatusOK, code)
	require.Contains(t, body, "profiling_test.contend", "the mutex profile must record the contended lock")

	require.NoError(t, shutdown(t.Context()))
	require.Equal(t, before, runtime.SetMutexProfileFraction(-1), "shutdown must restore the mutex profile fraction")
	_, err = net.DialTimeout("tcp", addr, time.Second)
	require.Error(t, err, "shutdown must close the listener")
}

func TestInit_AddressInUse_ReturnsError(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = ln.Close() })
	_, err = profiling.Init(t.Context(), profiling.WithBindAddress(ln.Addr().String()))
	require.Error(t, err)
}

func TestMount_ServesIndexAndNamedProfiles(t *testing.T) {
	mux := http.NewServeMux()
	profiling.Mount(mux)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	code, body := get(t, srv.URL+"/debug/pprof/")
	require.Equal(t, http.StatusOK, code)
	require.Contains(t, body, "goroutine")

	code, body = get(t, srv.URL+"/debug/pprof/goroutine?debug=2")
	require.Equal(t, http.StatusOK, code)
	require.Contains(t, body, "goroutine ")
}

func contend(t *testing.T) {
	t.Helper()
	var mu sync.Mutex
	var wg sync.WaitGroup
	waiters := 0
	for range 20 {
		mu.Lock()
		wg.Go(func() {
			mu.Lock()
			waiters++
			mu.Unlock()
		})
		time.Sleep(time.Millisecond)
		mu.Unlock()
		wg.Wait()
	}
	require.Equal(t, 20, waiters)
}

func freeAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	addr := ln.Addr().String()
	require.NoError(t, ln.Close())
	return addr
}

func get(t *testing.T, url string) (int, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, nil)
	require.NoError(t, err)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return resp.StatusCode, string(body)
}

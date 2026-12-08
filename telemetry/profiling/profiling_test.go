package profiling_test

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/giantswarm/mcp-toolkit/telemetry/profiling"
)

func TestInit_Off_ServesNothing(t *testing.T) {
	for _, address := range []string{"", "0"} {
		t.Run("address="+address, func(t *testing.T) {
			before := runtime.SetMutexProfileFraction(-1)

			shutdown, err := profiling.Init(t.Context(), profiling.WithBindAddress(address))
			require.NoError(t, err)
			require.NoError(t, shutdown(t.Context()))
			require.NoError(t, shutdown(t.Context()), "second shutdown must be safe")

			require.Equal(t, before, runtime.SetMutexProfileFraction(-1), "Init must not change the mutex profile fraction when off")
		})
	}
}

func TestInit_Set_ServesProfilesAndRecordsContention(t *testing.T) {
	addr := freeAddr(t)
	before := runtime.SetMutexProfileFraction(-1)

	shutdown, err := profiling.Init(t.Context(), profiling.WithBindAddress(addr))
	require.NoError(t, err)
	t.Cleanup(func() { _ = shutdown(t.Context()) })

	require.Equal(t, 10, runtime.SetMutexProfileFraction(-1), "Init must sample one mutex contention event in 10")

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

func TestInit_ShutdownDeadline_CutsOffStreamingProfile(t *testing.T) {
	addr := freeAddr(t)
	shutdown, err := profiling.Init(t.Context(), profiling.WithBindAddress(addr))
	require.NoError(t, err)

	streamed := make(chan error, 1)
	go func() {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+addr+"/debug/pprof/profile?seconds=30", nil)
		if err != nil {
			streamed <- err
			return
		}
		resp, err := http.DefaultClient.Do(req)
		if err == nil {
			_, err = io.ReadAll(resp.Body)
			_ = resp.Body.Close()
		}
		streamed <- err
	}()
	require.Eventually(t, func() bool {
		code, body := get(t, "http://"+addr+"/debug/pprof/goroutine?debug=1")
		return code == http.StatusOK && strings.Contains(body, "pprof.Profile")
	}, 5*time.Second, 10*time.Millisecond, "the CPU profile request must be in flight")

	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	require.ErrorIs(t, shutdown(ctx), context.DeadlineExceeded)

	select {
	case err := <-streamed:
		require.Error(t, err, "the cut-off CPU profile must not arrive whole")
	case <-time.After(5 * time.Second):
		t.Fatal("shutdown must cut off the CPU profile stream once its context ends")
	}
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

// contentions makes a miss at the 1-in-10 mutex sampling rate negligible:
// 0.9^200 is below 1e-9.
const contentions = 200

func contend(t *testing.T) {
	t.Helper()
	var mu sync.Mutex
	var wg sync.WaitGroup
	waiters := 0
	for range contentions {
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
	require.Equal(t, contentions, waiters)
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

package profiling

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/pprof"
	"runtime"
	"sync"
	"time"
)

const (
	// mutexProfileFraction samples one mutex contention event in 10.
	mutexProfileFraction = 10
	// blockProfileRate samples every blocking event of at least one
	// millisecond, and shorter ones in proportion to their duration.
	blockProfileRate = int(time.Millisecond)
)

// Shutdown stops the listener, restores the previous mutex profile
// fraction and turns block profiling off. A CPU profile or execution
// trace still streaming when ctx ends is cut off. Idempotent.
type Shutdown func(ctx context.Context) error

// Option configures Init.
type Option func(*config)

type config struct {
	bindAddress string
	logger      *slog.Logger
}

// WithBindAddress sets the TCP address Init serves the profiles on, such
// as "127.0.0.1:6060". "" and "0" leave profiling off, as with
// controller-runtime's PprofBindAddress.
func WithBindAddress(address string) Option {
	return func(c *config) { c.bindAddress = address }
}

// WithLogger sets the logger for the listener's address and its serve
// error. The default is slog.Default().
func WithLogger(logger *slog.Logger) Option {
	return func(c *config) {
		if logger != nil {
			c.logger = logger
		}
	}
}

// Init serves the profiles on the WithBindAddress address and turns on
// mutex profiling (one event in 10) and block profiling (one sample per
// millisecond blocked) until Shutdown. Without an address it changes
// nothing and returns a no-op Shutdown. It returns an error when the
// address cannot be bound.
func Init(ctx context.Context, opts ...Option) (Shutdown, error) {
	c := config{logger: slog.Default()}
	for _, opt := range opts {
		opt(&c)
	}

	if c.bindAddress == "" || c.bindAddress == "0" {
		return func(context.Context) error { return nil }, nil
	}

	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", c.bindAddress)
	if err != nil {
		return nil, fmt.Errorf("pprof listen %s: %w", c.bindAddress, err)
	}

	mux := http.NewServeMux()
	Mount(mux)
	// No WriteTimeout: /debug/pprof/profile and /debug/pprof/trace stream
	// for the ?seconds= asked for, and refuse any duration at or above the
	// server's WriteTimeout.
	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}
	previousMutexProfileFraction := runtime.SetMutexProfileFraction(mutexProfileFraction)
	runtime.SetBlockProfileRate(blockProfileRate)

	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			c.logger.Error("pprof listener stopped", listenAttrs(ln), slog.Any("error", err))
		}
	}()
	c.logger.Info("serving pprof profiles", listenAttrs(ln))

	var once sync.Once
	var shutdownErr error
	return func(ctx context.Context) error {
		once.Do(func() {
			defer func() {
				runtime.SetMutexProfileFraction(previousMutexProfileFraction)
				runtime.SetBlockProfileRate(0)
			}()
			if shutdownErr = srv.Shutdown(ctx); shutdownErr != nil {
				_ = srv.Close()
			}
		})
		return shutdownErr
	}, nil
}

// listenAttrs names the bound TCP address with the OpenTelemetry
// network.local.address and network.local.port attributes.
func listenAttrs(ln net.Listener) slog.Attr {
	addr := ln.Addr().(*net.TCPAddr)
	return slog.Group("",
		slog.String("network.local.address", addr.IP.String()),
		slog.Int("network.local.port", addr.Port),
	)
}

// Mount registers the net/http/pprof handlers under /debug/pprof/ on mux,
// the paths net/http/pprof registers on http.DefaultServeMux. Mount
// leaves the mutex and block profiles off; turn them on with
// runtime.SetMutexProfileFraction and runtime.SetBlockProfileRate.
func Mount(mux *http.ServeMux) {
	mux.HandleFunc("GET /debug/pprof/", pprof.Index)
	mux.HandleFunc("GET /debug/pprof/cmdline", pprof.Cmdline)
	mux.HandleFunc("GET /debug/pprof/profile", pprof.Profile)
	mux.HandleFunc("GET /debug/pprof/symbol", pprof.Symbol)
	mux.HandleFunc("POST /debug/pprof/symbol", pprof.Symbol)
	mux.HandleFunc("GET /debug/pprof/trace", pprof.Trace)
}

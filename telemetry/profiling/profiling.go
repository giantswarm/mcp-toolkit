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
	// DefaultMutexProfileFraction samples one contention event in 10.
	DefaultMutexProfileFraction = 10
	// DefaultBlockProfileRate samples every blocking event of at least
	// one millisecond, and shorter ones in proportion to their duration.
	DefaultBlockProfileRate = int(time.Millisecond)
)

// Shutdown stops the listener and restores the runtime's previous mutex
// and block profile rates. Idempotent.
type Shutdown func(ctx context.Context) error

// Option configures Init.
type Option func(*config)

type config struct {
	bindAddress          string
	mutexProfileFraction int
	blockProfileRate     int
	logger               *slog.Logger
}

// WithBindAddress sets the address Init serves the profiles on, such as
// "127.0.0.1:6060". Empty, the default, leaves profiling off.
func WithBindAddress(address string) Option {
	return func(c *config) { c.bindAddress = address }
}

// WithMutexProfileFraction sets runtime.SetMutexProfileFraction while the
// profiles are served. 0 leaves mutex profiling off.
func WithMutexProfileFraction(fraction int) Option {
	return func(c *config) { c.mutexProfileFraction = fraction }
}

// WithBlockProfileRate sets runtime.SetBlockProfileRate, in nanoseconds,
// while the profiles are served. 0 leaves block profiling off.
func WithBlockProfileRate(rate int) Option {
	return func(c *config) { c.blockProfileRate = rate }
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

// Init serves the profiles on the WithBindAddress address. Without one it
// changes nothing and returns a no-op Shutdown. It returns an error when
// the address cannot be bound.
func Init(ctx context.Context, opts ...Option) (Shutdown, error) {
	c := config{
		mutexProfileFraction: DefaultMutexProfileFraction,
		blockProfileRate:     DefaultBlockProfileRate,
		logger:               slog.Default(),
	}
	for _, opt := range opts {
		opt(&c)
	}

	if c.bindAddress == "" {
		return func(context.Context) error { return nil }, nil
	}

	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", c.bindAddress)
	if err != nil {
		return nil, fmt.Errorf("pprof listen %s: %w", c.bindAddress, err)
	}

	mux := http.NewServeMux()
	Mount(mux)
	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}
	restore := SetRates(c.mutexProfileFraction, c.blockProfileRate)

	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			c.logger.Error("pprof listener stopped", slog.String("address", ln.Addr().String()), slog.Any("error", err))
		}
	}()
	c.logger.Info("serving pprof profiles", slog.String("address", ln.Addr().String()))

	var once sync.Once
	var shutdownErr error
	return func(ctx context.Context) error {
		once.Do(func() {
			defer restore()
			shutdownErr = srv.Shutdown(ctx)
		})
		return shutdownErr
	}, nil
}

// Mount registers the pprof handlers under /debug/pprof/ on mux. Mount
// does not change the profile rates; call SetRates for the mutex and
// block profiles.
func Mount(mux *http.ServeMux) {
	mux.HandleFunc("GET /debug/pprof/", pprof.Index)
	mux.HandleFunc("GET /debug/pprof/cmdline", pprof.Cmdline)
	mux.HandleFunc("GET /debug/pprof/profile", pprof.Profile)
	mux.HandleFunc("GET /debug/pprof/symbol", pprof.Symbol)
	mux.HandleFunc("POST /debug/pprof/symbol", pprof.Symbol)
	mux.HandleFunc("GET /debug/pprof/trace", pprof.Trace)
}

// SetRates sets the runtime's mutex profile fraction and block profile
// rate, and returns a func that restores the previous values. The
// runtime does not report the previous block profile rate, so restore
// turns block profiling off.
func SetRates(mutexProfileFraction, blockProfileRate int) (restore func()) {
	previousFraction := runtime.SetMutexProfileFraction(mutexProfileFraction)
	runtime.SetBlockProfileRate(blockProfileRate)
	return func() {
		runtime.SetMutexProfileFraction(previousFraction)
		runtime.SetBlockProfileRate(0)
	}
}

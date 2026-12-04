package health

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const defaultReadinessCheckTimeout = time.Second

// ReadinessCheck returns nil when the server can serve useful requests. It
// must return once ctx is done.
type ReadinessCheck func(ctx context.Context) error

type Option func(*Health)

// WithLogger sets the logger for failed readiness checks. The default is
// slog.Default().
func WithLogger(logger *slog.Logger) Option {
	return func(h *Health) {
		if logger != nil {
			h.logger = logger
		}
	}
}

// WithReadinessCheckTimeout sets the deadline shared by the readiness checks
// of one probe, one second by default. Keep it below the probe's
// timeoutSeconds: past that, the kubelet drops the answer that names the slow
// readiness check.
func WithReadinessCheckTimeout(timeout time.Duration) Option {
	return func(h *Health) {
		if timeout > 0 {
			h.readinessCheckTimeout = timeout
		}
	}
}

// Health is not usable as a zero value; use New.
type Health struct {
	ready                 atomic.Bool
	logger                *slog.Logger
	readinessCheckTimeout time.Duration

	readinessChecksMu sync.RWMutex
	readinessChecks   []namedReadinessCheck
}

type namedReadinessCheck struct {
	name  string
	check ReadinessCheck
}

func New(options ...Option) *Health {
	h := &Health{
		logger:                slog.Default(),
		readinessCheckTimeout: defaultReadinessCheckTimeout,
	}
	for _, option := range options {
		option(h)
	}
	return h
}

func (h *Health) SetReady(ready bool) {
	h.ready.Store(ready)
}

// AddReadinessCheck panics if name is empty or already added, or if check is
// nil.
func (h *Health) AddReadinessCheck(name string, check ReadinessCheck) {
	if name == "" {
		panic("health: readiness check name is empty")
	}
	if check == nil {
		panic(fmt.Sprintf("health: readiness check %q is nil", name))
	}
	h.readinessChecksMu.Lock()
	defer h.readinessChecksMu.Unlock()
	for _, added := range h.readinessChecks {
		if added.name == name {
			panic(fmt.Sprintf("health: readiness check %q added twice", name))
		}
	}
	h.readinessChecks = append(h.readinessChecks, namedReadinessCheck{name: name, check: check})
}

func (h *Health) Mount(mux *http.ServeMux) {
	mux.HandleFunc("/healthz", h.Liveness)
	mux.HandleFunc("/readyz", h.Readiness)
}

func (h *Health) Liveness(w http.ResponseWriter, request *http.Request) {
	if !startProbeResponse(w, request) {
		return
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("ok"))
}

// Readiness answers 200 when the ready flag is set and every readiness check
// passes. Otherwise it answers 503 and, when the ready flag is set, names the
// failed readiness checks in the body and logs their errors.
func (h *Health) Readiness(w http.ResponseWriter, request *http.Request) {
	if !startProbeResponse(w, request) {
		return
	}
	if !h.ready.Load() {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte("not ready"))
		return
	}
	failed := h.failedReadinessChecks(request.Context())
	if len(failed) > 0 {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte("not ready: " + strings.Join(failed, ", ")))
		return
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("ready"))
}

func (h *Health) failedReadinessChecks(ctx context.Context) []string {
	h.readinessChecksMu.RLock()
	readinessChecks := h.readinessChecks
	h.readinessChecksMu.RUnlock()
	if len(readinessChecks) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, h.readinessCheckTimeout)
	defer cancel()
	var failed []string
	for _, readinessCheck := range readinessChecks {
		if err := readinessCheck.check(ctx); err != nil {
			failed = append(failed, readinessCheck.name)
			h.logger.WarnContext(ctx, "readiness check failed", "check", readinessCheck.name, "error", err)
		}
	}
	return failed
}

func startProbeResponse(w http.ResponseWriter, request *http.Request) bool {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if request.Method != http.MethodGet && request.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
		return false
	}
	return true
}

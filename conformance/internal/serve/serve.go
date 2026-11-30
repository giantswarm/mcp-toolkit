// Package serve runs the conformance binaries' HTTP servers until SIGINT or
// SIGTERM, draining through httpx.
package serve

import (
	"context"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/giantswarm/mcp-toolkit/httpx"
)

// Run serves handler on addr until the process is told to stop.
func Run(addr string, handler http.Handler) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return httpx.Run(ctx, &http.Server{Addr: addr, Handler: handler, ReadHeaderTimeout: 10 * time.Second}, 0)
}

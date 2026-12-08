package profiling_test

import (
	"context"

	"github.com/giantswarm/mcp-toolkit/telemetry/profiling"
)

// ExampleInit shows the composition root: pprofBindAddress comes from a
// flag such as --pprof-bind-address, and empty leaves profiling off.
func ExampleInit() {
	pprofBindAddress := "127.0.0.1:6060"
	shutdown, err := profiling.Init(context.Background(), profiling.WithBindAddress(pprofBindAddress))
	if err != nil {
		panic(err)
	}
	defer func() { _ = shutdown(context.Background()) }()
}

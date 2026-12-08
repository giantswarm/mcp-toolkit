// Package profiling serves the Go runtime profiles in the pprof format
// under /debug/pprof/, the paths `go tool pprof`, Grafana Alloy's
// pyroscope.scrape and Pyroscope's pull mode read.
//
// Init does nothing unless WithBindAddress names an address. When it does,
// Init serves the profiles on that address from a listener of its own,
// and turns on mutex and block profiling, which the runtime leaves off:
// without them the mutex and block profiles stay empty. Keep the address on localhost or
// a port no Service selects, and reach it with kubectl port-forward: a
// profile names the program's functions and a goroutine dump shows the
// arguments of each blocked call.
//
// The bind address follows controller-runtime's PprofBindAddress: a
// server takes it from a flag such as --pprof-bind-address, empty by
// default. A server that already runs an internal admin listener can call
// Mount on that listener's mux instead, together with SetRates.
//
//	kubectl port-forward pod/<pod> 6060
//	go tool pprof http://127.0.0.1:6060/debug/pprof/mutex
//	curl 'http://127.0.0.1:6060/debug/pprof/goroutine?debug=2'
package profiling

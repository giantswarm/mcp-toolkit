// Package profiling serves the Go runtime profiles in the pprof format
// under /debug/pprof/, the paths `go tool pprof` and Grafana Alloy's
// pyroscope.scrape (Pyroscope's pull mode) read.
//
// Init does nothing unless WithBindAddress names an address. When it does,
// Init serves the profiles on that address from a listener of its own,
// and turns on mutex and block profiling, which the runtime leaves off:
// without them the mutex and block profiles stay empty. Keep the address on
// localhost or a port no Service selects, and reach it with kubectl
// port-forward: the handlers check no credentials, a goroutine dump shows
// the stack of every goroutine, and /debug/pprof/cmdline returns the
// process arguments after Kubernetes expanded $(VAR) references in them.
//
// Importing this package imports net/http/pprof, whose init registers the
// same handlers on http.DefaultServeMux. A server must not serve
// http.DefaultServeMux on a listener others can reach.
//
// The bind address follows controller-runtime's PprofBindAddress: a
// server takes it from a flag such as --pprof-bind-address, empty by
// default; "0" also leaves profiling off. A server that already runs an
// internal admin listener can call Mount on that listener's mux instead.
//
//	kubectl port-forward pod/<pod> 6060
//	go tool pprof http://127.0.0.1:6060/debug/pprof/mutex
//	curl 'http://127.0.0.1:6060/debug/pprof/goroutine?debug=2'
package profiling

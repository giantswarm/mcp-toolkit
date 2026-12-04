// Package health serves the Kubernetes liveness probe on /healthz and the
// readiness probe on /readyz.
//
// /healthz answers 200 whenever the HTTP handler runs. It cannot detect a
// stalled worker that leaves the handler responsive.
//
// /readyz answers 200 when the ready flag is set and every readiness check
// passes. The ready flag starts unset: set it once initialization completes
// and unset it before HTTP shutdown starts, keeping what in-flight requests
// use available until draining completes. While the ready flag is set, each
// probe runs every readiness check, so the answer reflects the state at the
// time of the probe. A failed readiness check is named in the body; its error
// is logged, never written to the body.
//
// Keep readiness checks inexpensive and pod-local, such as whether an
// informer cache still runs. A readiness check on a shared dependency
// withdraws every replica at once when that dependency fails.
//
// A server that runs a controller-runtime manager keeps the manager's healthz
// checks instead.
package health

# HTTP health and shutdown

The `health` and `httpx` packages use only the standard library and work with
both mark3labs/mcp-go and modelcontextprotocol/go-sdk. They do not change
protocol negotiation, authorization or SDK error representations.

## Probes

`health.New` starts with the ready flag unset. Mount its handlers on an
`http.ServeMux` and set the ready flag after initialization completes. Mounted
routes accept GET and HEAD, reject other methods with 405, and disable response
caching.

`/healthz` answers 200 whenever the HTTP handler runs. It cannot detect a
stalled worker that leaves the handler responsive. `/readyz` answers 200 when
the ready flag is set and every readiness check passes. Keep readiness checks pod-local: a
readiness check on a shared dependency withdraws every replica at once when
that dependency fails. Probe bodies carry status text, never errors or
credentials.

When readiness depends on state the server has to check on each probe, add a
readiness check. While the ready flag is set, `/readyz` runs every readiness
check in the order they were added and answers 503 naming each failed one.
The error goes to the logger, not to the probe body:

```go
serverHealth := health.New(
    health.WithLogger(logger),
    health.WithReadinessCheckTimeout(800*time.Millisecond),
)
serverHealth.AddReadinessCheck("organizations", func(ctx context.Context) error {
    _, err := organizations.List(ctx)
    return err
})
serverHealth.Mount(mux)
```

The readiness checks of one probe share a deadline, one second unless
`WithReadinessCheckTimeout` sets another. Keep it below the probe's
`timeoutSeconds`: past that, the kubelet drops the answer that names the slow
readiness check.

These semantics follow [Kubernetes probe guidance](https://kubernetes.io/docs/concepts/workloads/pods/probes/).
They are operational conventions, not OAuth, MCP or A2A protocol requirements.
A server that runs a controller-runtime manager keeps the manager's healthz checks.

## Connection draining

`httpx.Run` drains on context cancellation and returns a shutdown timeout
without closing active connections. Consumers decide whether to close remaining
HTTP connections after the shutdown deadline using the standard library:

```go
err := httpx.Run(servingContext, server, 15*time.Second)
if errors.Is(err, context.DeadlineExceeded) {
    err = errors.Join(err, server.Close())
}
```

A zero timeout uses the five-second default. The caller retains the shutdown
deadline error when combining it with a connection closure error.

Use `httpx.RunWithShutdown` when a transport owns graceful shutdown. For
mark3labs/mcp-go, give the transport the same `*http.Server` through
`WithStreamableHTTPServer` and pass the transport's `Shutdown` method. The
transport ends MCP streams and drains the shared listener within the caller's
deadline.

The caller controls resource ordering:

1. Revoke readiness before canceling the serving context.
2. Drain HTTP while authentication stores and other request dependencies remain usable.
3. After the drain deadline, close remaining ordinary HTTP connections when the application requires it.
4. Complete application cleanup and flush telemetry within the total termination budget.

Separate listener contexts allow MCP traffic to drain before observability
stops. Do not use `RegisterOnShutdown` callbacks to enforce dependency ordering:
the standard library runs them asynchronously. There is no built-in delay for
endpoint propagation; determine whether one is needed from the deployment's
routing behavior rather than introducing an unconditional sleep.

As documented by [Go's HTTP server](https://pkg.go.dev/net/http#Server.Shutdown),
shutdown does not close hijacked connections. Forced ordinary connection closure
cancels request contexts, but cannot terminate handlers ignoring cancellation or
application jobs. SDK-specific stream cleanup remains the caller's responsibility.
The total [Kubernetes termination budget](https://kubernetes.io/docs/concepts/workloads/pods/pod-lifecycle/#pod-termination-flow)
must accommodate termination hooks, HTTP draining, jobs and telemetry cleanup.

## Origin and Host checks

`httpx.ProtectOrigin` refuses a browser request from another origin and, on a loopback listener, a request whose `Host` is not a loopback name: the DNS rebinding protection the MCP specification asks of local servers. Two deployments need more, and `httpx.ProtectOriginWith` takes them as an `OriginPolicy`, which `httpx.OriginPolicyFromEnv` reads from comma-separated variables:

| Variable | Field | When |
|---|---|---|
| `MCP_ALLOWED_HOSTS` | `AllowedHosts` | A proxy in the same pod or on the same machine forwards to a loopback listener and keeps the public `Host`. Once set, every request's `Host` must be listed or loopback, on any listener. |
| `MCP_ALLOWED_ORIGINS` | `TrustedOrigins` | A web application on another origin calls the server from the browser. |

`AllowedHosts` matches like mcp-go's `server.WithAllowedHosts`, whose own loopback check refuses the same proxied requests; pass it the same list so both layers agree.

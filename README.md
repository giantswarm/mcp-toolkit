# mcp-toolkit

Reusable Go policies and native adapters for [mcp-go](https://github.com/mark3labs/mcp-go) and the [official Go SDK](https://github.com/modelcontextprotocol/go-sdk).

[![Go reference](https://pkg.go.dev/badge/github.com/giantswarm/mcp-toolkit.svg)](https://pkg.go.dev/github.com/giantswarm/mcp-toolkit)
[![Go report card](https://goreportcard.com/badge/github.com/giantswarm/mcp-toolkit)](https://goreportcard.com/report/github.com/giantswarm/mcp-toolkit)

## Status

Early. APIs may shift until the first set of middleware has been adopted by two or more consumers in production.

## Scope

A home for shared tool policy and small helpers extracted from MCP servers. Protocol negotiation, registration, elicitation, errors and results stay native to each SDK. The application owns configuration, authorization, transports and process lifecycle.

Successful patterns from this module are upstream candidates for `mark3labs/mcp-go` once they have settled.

## Modules

`<feature>/` holds SDK-neutral code, `<feature>/mcpgo` the code for mcp-go and `<feature>/gosdk` the code for the official SDK. Both SDKs share the root module; packages with heavy dependencies are nested Go modules. See [package layout](./docs/package-layout.md), which also lists the paths that moved.

| Path | Purpose |
|---|---|
| [`toolpolicy`](./toolpolicy) | Limits, user log values, logger and meter for both adapters. Audit records tool and outcome without arguments or errors; the user callback owns its fields and redaction. See the [contract and migration guide](./docs/tool-policy.md). |
| [`toolpolicy/mcpgo`](./toolpolicy/mcpgo) | Native mcp-go server option using its complete-result size limit, plus shared audit, deadlines and `mcp.server.operation.duration`. |
| [`toolpolicy/gosdk`](./toolpolicy/gosdk) | Official SDK handler decorator with the same policy and a complete JSON result limit. |
| [`tooldesc`](./tooldesc) | Tool descriptions that lead with a summary line of at most 120 runes, all muster's `filter_tools` shows, and the budgets they are held to. |
| [`tooldesc/mcpgo`](./tooldesc/mcpgo), [`tooldesc/gosdk`](./tooldesc/gosdk) | `Describe(summary, details)` panics on a summary that doesn't fit as the tool is built, so the server's tests fail; `Check` holds every description, and every description in the input schemas, to a budget in a test; `CheckConventions` holds tool names, argument names, paging, annotations and output schemas to the [tool conventions](./docs/conventions.md#tool-names-arguments-and-results); `RenderDoc` writes the `docs/tools.md` reviewers read the text in. What goes where in a description is in [`docs/conventions.md`](./docs/conventions.md#tool-descriptions). |
| [`tooldesc/tooldesctest`](./tooldesc/tooldesctest) | `AssertDocFile` keeps the rendered `docs/tools.md` current in a test. |
| [`brand`](./brand) | The Giant Swarm logo as an SVG data URI, so clients such as muster and the developer portal can show the server's MCP icon (`serverInfo.icons`) without network access. |
| [`brand/mcpgo`](./brand/mcpgo), [`brand/gosdk`](./brand/gosdk) | The logo as each SDK's icon: `server.NewMCPServer("my-mcp", "1.0.0", brandmcpgo.WithGiantSwarmIcon())`. `brandmcpgo.WithIcon(svg)` sets another embedded SVG, such as an upstream project's logo; with go-sdk, put `brandgosdk.GiantSwarmIcon()` or `brandgosdk.Icon(svg)` in `Implementation.Icons`. |
| [`urlelicitation`](./urlelicitation) | Ask a tool's caller to open a URL with MCP URL mode elicitation, and relay such a request from a server the tool called through [`urlelicitation/mcpgo`](./urlelicitation/mcpgo) or [`urlelicitation/gosdk`](./urlelicitation/gosdk); the root package holds the SDK-neutral `Sealer`, `URLParams` and errors. `requestState` is sealed for the caller and originating request by a `Sealer`, which mcp-oauth's `requeststate.Sealer` implements for `*providers.UserInfo`. See [fallback policy and URL safety](./docs/urlelicitation.md). |
| [`health`](./health) | Stdlib-only `/healthz` (unconditional 200) and `/readyz` HTTP handlers. `/readyz` answers 200 when the ready flag (`SetReady`) is set and every readiness check (`AddReadinessCheck`) passes on that probe. See [probes](./docs/http-lifecycle.md#probes). |
| [`httpx`](./httpx) | Graceful HTTP shutdown, including `RunWithShutdownContext` for a caller-owned process deadline, RFC 9457 `Problem` / `WriteProblem`, and `ProtectOrigin` for every MCP HTTP method, including loopback Host validation; `ProtectOriginWith` and `OriginPolicyFromEnv` (`MCP_ALLOWED_HOSTS`, `MCP_ALLOWED_ORIGINS`) accept the hosts a proxy forwards and the browser origins a deployment trusts. `ValidateEndpointURL` refuses a configured URL that carries a credential, and `RedactEndpointURL` hides one in a stored URL. |
| [`problem`](./problem) | The RFC 9457 problems servers share (`problem.InvalidToken`, `problem.GrantRequired`, …), each with one code and status, and a documented type where the status is not enough. See [problem types](./docs/problems.md). |
| [`telemetry/logging`](./telemetry/logging) (`telemetry` module) | `slog.Logger` factory that auto-picks text vs JSON based on `KUBERNETES_SERVICE_HOST`, plus a `RedactHost` helper that scrubs IPs and URL userinfo from log strings. `logging.Init` adds an OpenTelemetry logs branch (`otelslog` bridge over an OTLP exporter) for log↔trace correlation when `OTEL_EXPORTER_OTLP_LOGS_ENDPOINT` / `OTEL_LOGS_EXPORTER` is set. |
| [`telemetry/metrics`](./telemetry/metrics) (`telemetry` module) | OpenTelemetry meter-provider init driven by `OTEL_METRICS_EXPORTER` via autoexport: `otlp` (push to a collector), `prometheus` (self-hosted `/metrics` on `localhost:9464`), `console`, or `none`. Comma-separated values enable multiple exporters from one set of instruments. Pins `exemplar.TraceBasedFilter` so histogram observations recorded inside a sampled span attach the TraceID for Grafana's latency-bucket-to-trace pivot. |
| [`telemetry/tracing`](./telemetry/tracing) (`telemetry` module) | OpenTelemetry tracer-provider init driven by standard `OTEL_*` env vars. Always installs W3C TraceContext + Baggage propagators (so inbound `traceparent` headers chain) and returns a no-op shutdown when no exporter is configured. |
| [`telemetry/profiling`](./telemetry/profiling) (`telemetry` module) | Go runtime profiles in the pprof format under `/debug/pprof/`, for `go tool pprof` and Alloy `pyroscope.scrape` (Pyroscope's pull mode). `profiling.Init` serves them on the `WithBindAddress` address (controller-runtime's `PprofBindAddress` pattern) from its own listener and turns on mutex and block profiling; with an empty address or `"0"` it does nothing. `profiling.Mount` adds the handlers to an existing internal mux. |
| [`k8s`](./k8s) (`k8s` module) | Caller-bound client-go clients and an upstream Kubernetes authorizer for the caller, with explicit transport wrappers and expiry-aware caching. |
| [`openapi`](./openapi) (`openapi` module) | A REST API whose OpenAPI 3.1 document, request validation and RFC 9457 problem details come from each operation's Go types, through huma on the standard `ServeMux`; `openapitest` keeps the committed `api/openapi.yaml` current. |

v0.16.0 removed the paths that v0.15.0 deprecated. To upgrade from an older release, see [moved packages](./docs/package-layout.md#moved-packages).

Conventions consumer MCP servers should follow are documented in [`docs/conventions.md`](./docs/conventions.md) — the paginated tool-result shape (`{ items, nextCursor }`), tool and argument names, annotations and output schemas, and what goes into a tool description.

Read request metadata through the server SDK; see the [metadata migration guide](./docs/request-metadata.md).

Check a server against the MCP conformance runner with `make conformance URL=…`; see [MCP conformance](./docs/conformance.md).

More to follow as they get extracted from real consumers.

## Usage

Each package has its own documentation. Configure policy at server construction:

```go
import (
    mcpserver "github.com/mark3labs/mcp-go/server"
    "github.com/giantswarm/mcp-toolkit/toolpolicy"
    policymcpgo "github.com/giantswarm/mcp-toolkit/toolpolicy/mcpgo"
)

s := mcpserver.NewMCPServer("my-mcp", "1.0.0",
    policymcpgo.New(toolpolicy.Options{MaxResultBytes: 128 << 10, Logger: logger}),
)
```

[`docs/kubernetes.md`](./docs/kubernetes.md) shows these packages together with the optional `k8s` module, so tools call Kubernetes with the caller's own token.

For the official SDK, wrap each native handler with `toolpolicy/gosdk.New(options)` before `Server.AddTool`. `Timeout == 0` selects 30 seconds; negative disables it. Nonpositive `MaxResultBytes` disables the limit. Applications whose existing configuration uses zero to disable timeouts translate it to a negative duration. Both adapters distinguish parent cancellation from their own deadline and leave native SDK spans intact.

The OTel signal `Init` helpers of the `telemetry` module, `tracing.Init`,
`metrics.Init` and `logging.Init`, share a functional-options API. The common shape is
one call per signal at the service composition root, with each option
opting into a specific OTel SDK knob:

```go
import (
    "github.com/giantswarm/mcp-toolkit/telemetry/logging"
    "github.com/giantswarm/mcp-toolkit/telemetry/metrics"
    "github.com/giantswarm/mcp-toolkit/telemetry/tracing"
)

ctx := context.Background()

shutdownTracing, err := tracing.Init(ctx,
    tracing.WithServiceName("my-mcp"),
    tracing.WithServiceVersion("1.2.3"),
)
// handle err; defer shutdownTracing(ctx)

shutdownMetrics, err := metrics.Init(ctx,
    metrics.WithServiceName("my-mcp"),
    metrics.WithServiceVersion("1.2.3"),
)
// handle err; defer shutdownMetrics(ctx)

logger, shutdownLogging, err := logging.Init(ctx,
    logging.WithServiceName("my-mcp"),
    logging.WithServiceVersion("1.2.3"),
    logging.WithLoggerName("github.com/your/repo"),
)
// handle err; defer shutdownLogging(ctx); slog.SetDefault(logger)
```

Override knobs are package-local `Option` functions:
`metrics.WithViews`, `metrics.WithExemplarFilter`,
`logging.WithExtraHandlers`, `*.WithResourceOptions`.
`logging.WithTraceContextAttrs` is not an option: it wraps a
`slog.Handler` so its records carry `trace_id` and `span_id`, for
example a handler passed to `logging.WithExtraHandlers`. Each package's
runnable `Example_*` functions show idiomatic combinations.

## Contributing

Before adding a module, it should be in use by at least one Giant Swarm MCP server. Speculative middleware does not belong here — extract from the real call site, not the other way around.

## License

Apache 2.0. See [LICENSE](LICENSE).

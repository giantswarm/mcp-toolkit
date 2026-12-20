# Package layout

## Folders

`<feature>/` holds the code that works with either MCP SDK. The code for one
SDK sits below it:

| Folder | Holds |
|---|---|
| `<feature>/` | SDK-neutral types, rules and helpers |
| `<feature>/mcpgo` | Code for [mark3labs/mcp-go](https://github.com/mark3labs/mcp-go) |
| `<feature>/gosdk` | Code for the [official Go SDK](https://github.com/modelcontextprotocol/go-sdk) |

For example, `toolpolicy.Options` configures tool policy for both SDKs, and
`toolpolicy/mcpgo.New` and `toolpolicy/gosdk.New` apply it to each SDK's
handlers.

### Import aliases

A server that imports several `mcpgo` or `gosdk` packages names each one after
its feature, so the package names do not clash:

```go
import (
    brandmcpgo "github.com/giantswarm/mcp-toolkit/brand/mcpgo"
    "github.com/giantswarm/mcp-toolkit/tooldesc"
    tooldescmcpgo "github.com/giantswarm/mcp-toolkit/tooldesc/mcpgo"
    "github.com/giantswarm/mcp-toolkit/toolpolicy"
    policymcpgo "github.com/giantswarm/mcp-toolkit/toolpolicy/mcpgo"
)
```

The examples in this repository use these aliases.

## Modules

Both SDKs share the root module, `github.com/giantswarm/mcp-toolkit`. A
package gets its own nested module only when it brings a heavy dependency set
that most servers do not use:

| Module | Heavy dependencies |
|---|---|
| `k8s` | client-go |
| `openapi` | huma |
| `telemetry` | OpenTelemetry SDK, autoexport, gRPC and Prometheus exporters |
| `conformance` | Test fixtures and tools, not imported by servers |

The root module depends on the standard library, both MCP SDKs and the
OpenTelemetry API. No package imports the `internal/` packages of another
module. `make check-deps` checks both rules against the per-module allowlists
in `hack/deps/`, and CI runs it on every pull request.

Each nested module is released on its own, with tags such as
`telemetry/v0.1.0`.

## Moved packages

A moved path keeps working for one minor release: its identifiers forward
to the new ones and are marked deprecated, so `staticcheck` and
`golangci-lint` report each use. The next minor release removes it.
v0.15.0 moved the paths below and v0.16.0 removed the old ones, except
the last row: v0.20.0 renamed it and v0.21.0 removes the old name.

| Old path | New path |
|---|---|
| `middleware/mcpgo` | `toolpolicy/mcpgo` |
| `middleware/gosdk` | `toolpolicy/gosdk` |
| `tooldesc`: `Describe`, `Check`, `CheckServer`, `CheckConventions`, `CheckServerConventions`, `RenderDoc`, `RenderServerDoc` | `tooldesc/mcpgo`, same names. `tooldesc.Description`, `Summary`, `Budget`, `DefaultBudget`, `SummaryMax` and `Conventions` stay in `tooldesc`. |
| `tooldesc/gosdk`: `SummaryMax`, `Budget`, `DefaultBudget`, `Conventions`, `Description`, `Summary` | `tooldesc`, same names |
| `brand`: `Icon`, `WithIcon`, `GiantSwarmIcon`, `WithGiantSwarmIcon` | `brand/mcpgo`, same names. `brand.DataURI` and `brand.GiantSwarmDataURI` stay in `brand`. |
| `tooldesctest.AssertDoc`, `tooldesctest.AssertServerDoc` | `tooldesctest.AssertDocFile` with the page from `tooldesc/mcpgo.RenderDoc`, `tooldesc/mcpgo.RenderServerDoc` or `tooldesc/gosdk.RenderDoc` |
| `logging`, `metrics`, `tracing` | `telemetry/logging`, `telemetry/metrics`, `telemetry/tracing` in the `telemetry` module |
| `urlelicitation`: `Elicitor`, `New`, `Option`, `WithTTL`, `WithExpired`, `Result`, `RequestBinding`, `SupportsURL`; `FromInputRequired`, `Relayed`, `Retry`, `RelayKey` | `urlelicitation/mcpgo` or `urlelicitation/gosdk`: the same names; the relay is `RelayMiddleware` (mcp-go) or `RelayHandler` (go-sdk) with `RelayCall` and `PendingInput`; mcp-go adds `URLElicitationRequiredMiddleware`, `ResultFromContext` and `CallerBoundSessions`. `urlelicitation.Sealer`, `URLParams`, `DefaultTTL`, `ErrInvalidRequestState`, `ErrInvalidResponse` and `ErrURLInputRequired` stay in `urlelicitation`. |
| `middleware/timeout`, `middleware/responsecap` | `toolpolicy/mcpgo` with `toolpolicy.Options`; set `MaxResultBytes: 128 << 10` to keep responsecap's default limit, since zero disables the limit |
| `urlelicitation.ErrURLInputRequired` | `urlelicitation.ErrURLElicitationRequired`, the specification's name (`URLElicitationRequiredError`) |

Most moves are an import path change. For `tooldesctest`:

```go
import (
    tooldescmcpgo "github.com/giantswarm/mcp-toolkit/tooldesc/mcpgo"
    "github.com/giantswarm/mcp-toolkit/tooldesc/tooldesctest"
)

func TestToolsDocIsCurrent(t *testing.T) {
    page, err := tooldescmcpgo.RenderServerDoc(newServer(), "# The tools")
    require.NoError(t, err)
    tooldesctest.AssertDocFile(t, "../../docs/tools.md", page)
}
```

For telemetry, add the module and change the imports:

```sh
go get github.com/giantswarm/mcp-toolkit/telemetry@latest
```

```go
import (
    "github.com/giantswarm/mcp-toolkit/telemetry/logging"
    "github.com/giantswarm/mcp-toolkit/telemetry/metrics"
    "github.com/giantswarm/mcp-toolkit/telemetry/tracing"
)
```

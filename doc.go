// Package toolkit is the module root of github.com/giantswarm/mcp-toolkit,
// reusable Go building blocks for MCP servers built on either
// [github.com/mark3labs/mcp-go] or the official
// [github.com/modelcontextprotocol/go-sdk]. The root package has no API of
// its own; the building blocks live in the sub-packages:
//
//   - [github.com/giantswarm/mcp-toolkit/toolpolicy]: SDK-neutral tool policy
//     (result size limit, deadline, audit log, duration metric), applied by
//     the adapters [github.com/giantswarm/mcp-toolkit/middleware/mcpgo] and
//     [github.com/giantswarm/mcp-toolkit/middleware/gosdk]
//   - [github.com/giantswarm/mcp-toolkit/tooldesc] and
//     [github.com/giantswarm/mcp-toolkit/tooldesc/gosdk]: tool descriptions
//     that lead with the summary line muster's discovery shows, their budgets,
//     the tool conventions and the rendered docs/tools.md page;
//     [github.com/giantswarm/mcp-toolkit/tooldesc/tooldesctest] keeps that
//     page current in a test
//   - [github.com/giantswarm/mcp-toolkit/brand] and
//     [github.com/giantswarm/mcp-toolkit/brand/gosdk]: the Giant Swarm logo
//     as the server's MCP icon
//   - [github.com/giantswarm/mcp-toolkit/urlelicitation]: MCP URL mode
//     elicitation and its relay from a called server
//   - [github.com/giantswarm/mcp-toolkit/health] and
//     [github.com/giantswarm/mcp-toolkit/httpx]: liveness and readiness
//     handlers, graceful shutdown, problem details and origin protection
//     around net/http
//   - [github.com/giantswarm/mcp-toolkit/logging],
//     [github.com/giantswarm/mcp-toolkit/metrics] and
//     [github.com/giantswarm/mcp-toolkit/tracing]: OpenTelemetry signal
//     initialisation driven by the standard OTEL_* environment variables
//
// [github.com/giantswarm/mcp-toolkit/middleware/timeout] and
// [github.com/giantswarm/mcp-toolkit/middleware/responsecap] are deprecated
// mcp-go middleware; [github.com/giantswarm/mcp-toolkit/middleware/mcpgo]
// with [github.com/giantswarm/mcp-toolkit/toolpolicy.Options] replaces both.
//
// The root package exists so that the module root is a buildable Go package:
// the CI go-build job compiles the module root, and a root without Go files
// fails with "no Go files".
package toolkit

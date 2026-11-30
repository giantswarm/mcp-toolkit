// Package toolkit is the module root of github.com/giantswarm/mcp-toolkit,
// reusable Go building blocks for MCP servers built on either
// [github.com/mark3labs/mcp-go] or the official
// [github.com/modelcontextprotocol/go-sdk]. The root package has no API of
// its own; the building blocks live in the sub-packages.
//
// A feature's folder holds its SDK-neutral code, its mcpgo sub-package the
// code for mcp-go and its gosdk sub-package the code for the official SDK:
//
//   - [github.com/giantswarm/mcp-toolkit/toolpolicy]: tool policy (result
//     size limit, deadline, audit log, duration metric), applied by
//     [github.com/giantswarm/mcp-toolkit/toolpolicy/mcpgo] and
//     [github.com/giantswarm/mcp-toolkit/toolpolicy/gosdk]
//   - [github.com/giantswarm/mcp-toolkit/tooldesc]: tool descriptions that
//     lead with the summary line muster's discovery shows, and their budgets;
//     [github.com/giantswarm/mcp-toolkit/tooldesc/mcpgo] and
//     [github.com/giantswarm/mcp-toolkit/tooldesc/gosdk] check a server's
//     tools and render its docs/tools.md page, which
//     [github.com/giantswarm/mcp-toolkit/tooldesc/tooldesctest] keeps current
//     in a test
//   - [github.com/giantswarm/mcp-toolkit/brand]: the Giant Swarm logo as a
//     data URI; [github.com/giantswarm/mcp-toolkit/brand/mcpgo] and
//     [github.com/giantswarm/mcp-toolkit/brand/gosdk] set it as the server's
//     MCP icon
//   - [github.com/giantswarm/mcp-toolkit/urlelicitation]: the SDK-neutral
//     Sealer and errors for MCP URL mode elicitation;
//     [github.com/giantswarm/mcp-toolkit/urlelicitation/mcpgo] and
//     [github.com/giantswarm/mcp-toolkit/urlelicitation/gosdk] elicit and
//     relay elicitations from a called server
//   - [github.com/giantswarm/mcp-toolkit/health] and
//     [github.com/giantswarm/mcp-toolkit/httpx]: liveness and readiness
//     handlers, graceful shutdown, problem details and origin protection
//     around net/http
//
// The nested modules github.com/giantswarm/mcp-toolkit/telemetry (logging,
// metrics and tracing initialised from the standard OTEL_* environment
// variables), github.com/giantswarm/mcp-toolkit/k8s and
// github.com/giantswarm/mcp-toolkit/openapi carry heavy dependencies that
// most servers do not need.
//
// Deprecated paths, kept for one minor release:
// [github.com/giantswarm/mcp-toolkit/middleware/mcpgo] and
// [github.com/giantswarm/mcp-toolkit/middleware/gosdk] (use the toolpolicy
// adapters), [github.com/giantswarm/mcp-toolkit/middleware/timeout] and
// [github.com/giantswarm/mcp-toolkit/middleware/responsecap] (use
// toolpolicy/mcpgo), and [github.com/giantswarm/mcp-toolkit/logging],
// [github.com/giantswarm/mcp-toolkit/metrics] and
// [github.com/giantswarm/mcp-toolkit/tracing] (use the telemetry module).
//
// The root package exists so that the module root is a buildable Go package:
// the CI go-build job compiles the module root, and a root without Go files
// fails with "no Go files".
package toolkit

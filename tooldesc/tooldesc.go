package tooldesc

import (
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/giantswarm/mcp-toolkit/internal/tooldoc"
	"github.com/giantswarm/mcp-toolkit/tooldesc/mcpgo"
)

// SummaryMax is the first-line discovery budget in runes.
const SummaryMax = tooldoc.SummaryMax

// Budget limits tool and parameter descriptions.
type Budget = tooldoc.Budget

// DefaultBudget bounds descriptions and distinct summary prefixes.
var DefaultBudget = tooldoc.DefaultBudget

// Conventions configures the convention checks of the SDK adapters.
type Conventions = tooldoc.Conventions

// Description joins summary and details with a blank line after validation.
func Description(summary, details string) (string, error) {
	return tooldoc.Description(summary, details)
}

// Summary validates the first-line discovery budget.
func Summary(summary string) error { return tooldoc.Summary(summary) }

// Describe sets the description and panics when [Summary] refuses the
// summary.
//
// Deprecated: Use [github.com/giantswarm/mcp-toolkit/tooldesc/mcpgo.Describe].
func Describe(summary, details string) mcp.ToolOption { return mcpgo.Describe(summary, details) }

// Check reports all description and schema budget violations in name order.
//
// Deprecated: Use [github.com/giantswarm/mcp-toolkit/tooldesc/mcpgo.Check].
func Check(tools []mcp.Tool, budget Budget) error { return mcpgo.Check(tools, budget) }

// CheckServer checks tools registered with AddTool or AddTools.
//
// Deprecated: Use [github.com/giantswarm/mcp-toolkit/tooldesc/mcpgo.CheckServer].
func CheckServer(target *server.MCPServer, budget Budget) error {
	return mcpgo.CheckServer(target, budget)
}

// CheckConventions reports, in name order, every way tools break the MCP
// specification's tool name rules or the toolkit's tool conventions.
//
// Deprecated: Use [github.com/giantswarm/mcp-toolkit/tooldesc/mcpgo.CheckConventions].
func CheckConventions(tools []mcp.Tool, c Conventions) error {
	return mcpgo.CheckConventions(tools, c)
}

// CheckServerConventions checks tools registered with AddTool or AddTools.
//
// Deprecated: Use [github.com/giantswarm/mcp-toolkit/tooldesc/mcpgo.CheckServerConventions].
func CheckServerConventions(target *server.MCPServer, c Conventions) error {
	return mcpgo.CheckServerConventions(target, c)
}

// RenderDoc renders registered descriptions and schemas as a Markdown page.
//
// Deprecated: Use [github.com/giantswarm/mcp-toolkit/tooldesc/mcpgo.RenderDoc].
func RenderDoc(tools []mcp.Tool, header string) (string, error) {
	return mcpgo.RenderDoc(tools, header)
}

// RenderServerDoc renders the tools registered with AddTool or AddTools.
//
// Deprecated: Use [github.com/giantswarm/mcp-toolkit/tooldesc/mcpgo.RenderServerDoc].
func RenderServerDoc(target *server.MCPServer, header string) (string, error) {
	return mcpgo.RenderServerDoc(target, header)
}

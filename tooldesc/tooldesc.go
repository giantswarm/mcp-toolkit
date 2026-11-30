package tooldesc

import (
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/giantswarm/mcp-toolkit/internal/tooldoc"
)

// SummaryMax is the first-line discovery budget in runes.
const SummaryMax = tooldoc.SummaryMax

// Budget limits tool and parameter descriptions.
type Budget = tooldoc.Budget

// DefaultBudget bounds descriptions and distinct summary prefixes.
var DefaultBudget = tooldoc.DefaultBudget

// Describe sets the description and panics when Summary refuses the summary.
func Describe(summary, details string) mcp.ToolOption {
	description, err := Description(summary, details)
	if err != nil {
		panic(err)
	}
	return mcp.WithDescription(description)
}

// Description joins summary and details with a blank line after validation.
func Description(summary, details string) (string, error) {
	return tooldoc.Description(summary, details)
}

// Summary validates the first-line discovery budget.
func Summary(summary string) error { return tooldoc.Summary(summary) }

// Check reports all description and schema budget violations in name order.
func Check(tools []mcp.Tool, budget Budget) error {
	return tooldoc.Check(documentedTools(tools), budget)
}

// CheckServer checks tools registered with AddTool or AddTools.
func CheckServer(target *server.MCPServer, budget Budget) error {
	return Check(serverTools(target), budget)
}

// Conventions configures [CheckConventions].
type Conventions = tooldoc.Conventions

// CheckConventions reports, in name order, every way tools break the MCP
// specification's tool name rules or the toolkit's tool conventions.
func CheckConventions(tools []mcp.Tool, c Conventions) error {
	return tooldoc.CheckConventions(documentedTools(tools), c)
}

// CheckServerConventions checks tools registered with AddTool or AddTools.
func CheckServerConventions(target *server.MCPServer, c Conventions) error {
	return CheckConventions(serverTools(target), c)
}

// Package gosdk checks and renders official Go SDK tool descriptions.
package gosdk

import (
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/giantswarm/mcp-toolkit/internal/tooldoc"
)

// SummaryMax is the first-line discovery budget in runes.
const SummaryMax = tooldoc.SummaryMax

// Budget limits tool and parameter descriptions.
type Budget = tooldoc.Budget

// DefaultBudget bounds descriptions and distinct summary prefixes.
var DefaultBudget = tooldoc.DefaultBudget

// Describe joins descriptions and panics when [Summary] refuses the summary.
func Describe(summary, details string) string {
	description, err := Description(summary, details)
	if err != nil {
		panic(err)
	}
	return description
}

// Description joins summary and details with a blank line after validation.
func Description(summary, details string) (string, error) {
	return tooldoc.Description(summary, details)
}

// Summary validates the first-line discovery budget.
func Summary(summary string) error { return tooldoc.Summary(summary) }

// Check reports all description and schema budget violations in name order.
func Check(tools []*mcp.Tool, budget Budget) error {
	return tooldoc.Check(documentedTools(tools), budget)
}

// Conventions configures [CheckConventions].
type Conventions = tooldoc.Conventions

// CheckConventions reports, in name order, every way tools break the MCP
// specification's tool name rules or the toolkit's tool conventions.
func CheckConventions(tools []*mcp.Tool, c Conventions) error {
	return tooldoc.CheckConventions(documentedTools(tools), c)
}

// RenderDoc renders registered descriptions and schemas as a Markdown page.
func RenderDoc(tools []*mcp.Tool, header string) (string, error) {
	return tooldoc.RenderDoc(documentedTools(tools), header)
}

func documentedTools(tools []*mcp.Tool) []tooldoc.Tool {
	documented := make([]tooldoc.Tool, 0, len(tools))
	for _, tool := range tools {
		doc := tooldoc.Tool{
			Name: tool.Name, Description: tool.Description,
			SchemaJSON: tooldoc.MarshalSchema(tool.Name, "input", tool.InputSchema),
		}
		if tool.OutputSchema != nil {
			doc.OutputSchemaJSON = tooldoc.MarshalSchema(tool.Name, "output", tool.OutputSchema)
		}
		if a := tool.Annotations; a != nil {
			// The SDK always sends readOnlyHint and idempotentHint once
			// annotations are set.
			doc.ReadOnly, doc.Idempotent = &a.ReadOnlyHint, &a.IdempotentHint
			doc.Destructive, doc.OpenWorld = a.DestructiveHint, a.OpenWorldHint
		}
		documented = append(documented, doc)
	}
	return documented
}

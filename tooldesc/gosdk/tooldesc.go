// Package gosdk checks and renders official Go SDK tool descriptions.
package gosdk

import (
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/giantswarm/mcp-toolkit/internal/tooldoc"
	"github.com/giantswarm/mcp-toolkit/tooldesc"
)

// Describe joins descriptions and panics when
// [github.com/giantswarm/mcp-toolkit/tooldesc.Summary] refuses the summary.
func Describe(summary, details string) string {
	description, err := tooldesc.Description(summary, details)
	if err != nil {
		panic(err)
	}
	return description
}

// Check reports all description and schema budget violations in name order.
func Check(tools []*mcp.Tool, budget tooldesc.Budget) error {
	return tooldoc.Check(documentedTools(tools), budget)
}

// CheckConventions reports, in name order, every way tools break the MCP
// specification's tool name rules or the toolkit's tool conventions.
func CheckConventions(tools []*mcp.Tool, c tooldesc.Conventions) error {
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

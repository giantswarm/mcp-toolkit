package tooldesc

import (
	"encoding/json"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/giantswarm/mcp-toolkit/internal/tooldoc"
)

// Describe sets the description and panics when [Summary] refuses the
// summary.
//
// Deprecated: Use [github.com/giantswarm/mcp-toolkit/tooldesc/mcpgo.Describe].
func Describe(summary, details string) mcp.ToolOption {
	description, err := Description(summary, details)
	if err != nil {
		panic(err)
	}
	return mcp.WithDescription(description)
}

// Check reports all description and schema budget violations in name order.
//
// Deprecated: Use [github.com/giantswarm/mcp-toolkit/tooldesc/mcpgo.Check].
func Check(tools []mcp.Tool, budget Budget) error {
	return tooldoc.Check(documentedTools(tools), budget)
}

// CheckServer checks tools registered with AddTool or AddTools.
//
// Deprecated: Use [github.com/giantswarm/mcp-toolkit/tooldesc/mcpgo.CheckServer].
func CheckServer(target *server.MCPServer, budget Budget) error {
	return tooldoc.Check(documentedTools(serverTools(target)), budget)
}

// CheckConventions reports, in name order, every way tools break the MCP
// specification's tool name rules or the toolkit's tool conventions.
//
// Deprecated: Use [github.com/giantswarm/mcp-toolkit/tooldesc/mcpgo.CheckConventions].
func CheckConventions(tools []mcp.Tool, c Conventions) error {
	return tooldoc.CheckConventions(documentedTools(tools), c)
}

// CheckServerConventions checks tools registered with AddTool or AddTools.
//
// Deprecated: Use [github.com/giantswarm/mcp-toolkit/tooldesc/mcpgo.CheckServerConventions].
func CheckServerConventions(target *server.MCPServer, c Conventions) error {
	return tooldoc.CheckConventions(documentedTools(serverTools(target)), c)
}

// RenderDoc renders registered descriptions and schemas as a Markdown page.
//
// Deprecated: Use [github.com/giantswarm/mcp-toolkit/tooldesc/mcpgo.RenderDoc].
func RenderDoc(tools []mcp.Tool, header string) (string, error) {
	return tooldoc.RenderDoc(documentedTools(tools), header)
}

// RenderServerDoc renders the tools registered with AddTool or AddTools.
//
// Deprecated: Use [github.com/giantswarm/mcp-toolkit/tooldesc/mcpgo.RenderServerDoc].
func RenderServerDoc(target *server.MCPServer, header string) (string, error) {
	return tooldoc.RenderDoc(documentedTools(serverTools(target)), header)
}

// serverTools and documentedTools match the mapping in
// github.com/giantswarm/mcp-toolkit/tooldesc/mcpgo, which imports this
// package and so cannot be imported here.
func serverTools(target *server.MCPServer) []mcp.Tool {
	tools := make([]mcp.Tool, 0, len(target.ListTools()))
	for _, registered := range target.ListTools() {
		tools = append(tools, registered.Tool)
	}
	return tools
}

func documentedTools(tools []mcp.Tool) []tooldoc.Tool {
	documented := make([]tooldoc.Tool, 0, len(tools))
	for _, tool := range tools {
		doc := tooldoc.Tool{
			Name: tool.Name, Description: tool.Description,
			ReadOnly:    tool.Annotations.ReadOnlyHint,
			Destructive: tool.Annotations.DestructiveHint,
			Idempotent:  tool.Annotations.IdempotentHint,
			OpenWorld:   tool.Annotations.OpenWorldHint,
			RawSchema:   tool.RawInputSchema != nil,
			SchemaJSON:  schemaJSON(tool.Name, "input", tool.RawInputSchema, tool.InputSchema),
		}
		if tool.RawOutputSchema != nil || tool.OutputSchema.Type != "" || tool.OutputSchema.Types != nil {
			doc.OutputSchemaJSON = schemaJSON(tool.Name, "output", tool.RawOutputSchema, tool.OutputSchema)
		}
		documented = append(documented, doc)
	}
	return documented
}

// schemaJSON sends a raw schema as written, the way mcp-go puts it on the
// wire in place of the structured one.
func schemaJSON(tool, kind string, raw json.RawMessage, schema any) func() ([]byte, error) {
	if raw != nil {
		return func() ([]byte, error) { return raw, nil }
	}
	return tooldoc.MarshalSchema(tool, kind, schema)
}

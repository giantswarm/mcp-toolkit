package tooldesc

import (
	"encoding/json"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/giantswarm/mcp-toolkit/internal/tooldoc"
)

// RenderDoc renders registered descriptions and schemas as a Markdown page.
func RenderDoc(tools []mcp.Tool, header string) (string, error) {
	return tooldoc.RenderDoc(documentedTools(tools), header)
}

// RenderServerDoc renders the tools registered with AddTool or AddTools.
func RenderServerDoc(target *server.MCPServer, header string) (string, error) {
	return RenderDoc(serverTools(target), header)
}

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

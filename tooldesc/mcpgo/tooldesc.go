// Package mcpgo builds mcp-go tool descriptions that lead with a summary
// line, checks a server's tools against description budgets and the tool
// conventions, and renders them as a Markdown page.
//
// [Describe] puts the summary on the first line and the details after a blank
// line, and panics on a summary that does not fit as the tool is built, so
// any test that builds the server fails. [Check] and [CheckServer] hold the
// rest of a server's descriptions to a
// [github.com/giantswarm/mcp-toolkit/tooldesc.Budget]; [CheckConventions] and
// [CheckServerConventions] hold tool names, argument names, paging arguments,
// annotations and output schemas to the toolkit's tool conventions.
// [RenderDoc] and [RenderServerDoc] write the page a server keeps as
// docs/tools.md, which [github.com/giantswarm/mcp-toolkit/tooldesc/tooldesctest.AssertDocFile]
// keeps current in a test.
//
// The rules are the same as in
// [github.com/giantswarm/mcp-toolkit/tooldesc/gosdk], which applies them to
// official Go SDK tools.
package mcpgo

import (
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/giantswarm/mcp-toolkit/internal/tooldoc"
	"github.com/giantswarm/mcp-toolkit/tooldesc"
)

// Describe sets the description and panics when
// [github.com/giantswarm/mcp-toolkit/tooldesc.Summary] refuses the summary.
func Describe(summary, details string) mcp.ToolOption {
	description, err := tooldesc.Description(summary, details)
	if err != nil {
		panic(err)
	}
	return mcp.WithDescription(description)
}

// Check reports all description and schema budget violations in name order.
func Check(tools []mcp.Tool, budget tooldesc.Budget) error {
	return tooldoc.Check(documentedTools(tools), budget)
}

// CheckServer checks tools registered with AddTool or AddTools.
func CheckServer(target *server.MCPServer, budget tooldesc.Budget) error {
	return Check(serverTools(target), budget)
}

// CheckConventions reports, in name order, every way tools break the MCP
// specification's tool name rules or the toolkit's tool conventions.
func CheckConventions(tools []mcp.Tool, c tooldesc.Conventions) error {
	return tooldoc.CheckConventions(documentedTools(tools), c)
}

// CheckServerConventions checks tools registered with AddTool or AddTools.
func CheckServerConventions(target *server.MCPServer, c tooldesc.Conventions) error {
	return CheckConventions(serverTools(target), c)
}

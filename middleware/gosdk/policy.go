// Package gosdk applies common tool policy to native official Go SDK handlers.
//
// Deprecated: Use [github.com/giantswarm/mcp-toolkit/toolpolicy/gosdk].
package gosdk

import (
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/giantswarm/mcp-toolkit/toolpolicy"
	"github.com/giantswarm/mcp-toolkit/toolpolicy/gosdk"
)

// New wraps registered tool handlers after the SDK's dispatch and validation.
//
// Deprecated: Use [github.com/giantswarm/mcp-toolkit/toolpolicy/gosdk.New].
func New(options toolpolicy.Options) func(mcp.ToolHandler) mcp.ToolHandler {
	return gosdk.New(options)
}

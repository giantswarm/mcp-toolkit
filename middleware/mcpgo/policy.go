// Package mcpgo applies common tool policy to native mcp-go handlers.
//
// Deprecated: Use [github.com/giantswarm/mcp-toolkit/toolpolicy/mcpgo].
package mcpgo

import (
	"github.com/mark3labs/mcp-go/server"

	"github.com/giantswarm/mcp-toolkit/toolpolicy"
	"github.com/giantswarm/mcp-toolkit/toolpolicy/mcpgo"
)

// New configures registered tool handlers and native whole-result limits.
//
// Deprecated: Use [github.com/giantswarm/mcp-toolkit/toolpolicy/mcpgo.New].
func New(options toolpolicy.Options) server.ServerOption { return mcpgo.New(options) }

// Package gosdk provides the Giant Swarm icon in official Go SDK types.
package gosdk

import (
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/giantswarm/mcp-toolkit/internal/brand"
)

// GiantSwarmIcon returns the embedded Giant Swarm SVG as an MCP icon.
func GiantSwarmIcon() mcp.Icon {
	return mcp.Icon{Source: brand.GiantSwarmDataURI(), MIMEType: brand.MIMEType, Sizes: []string{"any"}}
}

// Icon returns svg as an MCP icon embedded as a data URI, for
// Implementation.Icons in mcp.NewServer.
func Icon(svg []byte) mcp.Icon {
	return mcp.Icon{Source: brand.DataURI(svg), MIMEType: brand.MIMEType, Sizes: []string{"any"}}
}

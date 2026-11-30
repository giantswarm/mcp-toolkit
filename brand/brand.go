package brand

import (
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/giantswarm/mcp-toolkit/brand/mcpgo"
	brandasset "github.com/giantswarm/mcp-toolkit/internal/brand"
)

// MIMEType is the media type of the icons this package's data URIs carry.
const MIMEType = brandasset.MIMEType

// DataURI returns svg as a base64 data URI with [MIMEType], the src of an
// MCP icon in either SDK. Keep the markup free of scripts and external
// references; muster drops what it does not allow.
func DataURI(svg []byte) string { return brandasset.DataURI(svg) }

// GiantSwarmDataURI returns the embedded Giant Swarm logo as a [DataURI].
func GiantSwarmDataURI() string { return brandasset.GiantSwarmDataURI() }

// Icon returns svg as an MCP icon: an SVG data URI with sizes "any" and no
// theme.
//
// Deprecated: Use [github.com/giantswarm/mcp-toolkit/brand/mcpgo.Icon].
func Icon(svg []byte) mcp.Icon { return mcpgo.Icon(svg) }

// WithIcon returns a server option that sets [Icon] of svg as the server's
// icon.
//
// Deprecated: Use [github.com/giantswarm/mcp-toolkit/brand/mcpgo.WithIcon].
func WithIcon(svg []byte) server.ServerOption { return mcpgo.WithIcon(svg) }

// GiantSwarmIcon returns the Giant Swarm logo as an MCP icon, see [Icon].
//
// Deprecated: Use [github.com/giantswarm/mcp-toolkit/brand/mcpgo.GiantSwarmIcon].
func GiantSwarmIcon() mcp.Icon { return mcpgo.GiantSwarmIcon() }

// WithGiantSwarmIcon returns a server option that sets [GiantSwarmIcon] as the
// server's icon.
//
// Deprecated: Use [github.com/giantswarm/mcp-toolkit/brand/mcpgo.WithGiantSwarmIcon].
func WithGiantSwarmIcon() server.ServerOption { return mcpgo.WithGiantSwarmIcon() }

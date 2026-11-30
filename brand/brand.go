package brand

import brandasset "github.com/giantswarm/mcp-toolkit/internal/brand"

// DataURI returns svg as a base64 data URI of type image/svg+xml, the src of
// an MCP icon in either SDK. Keep the markup free of scripts and external
// references; muster drops what it does not allow.
func DataURI(svg []byte) string { return brandasset.DataURI(svg) }

// GiantSwarmDataURI returns the embedded Giant Swarm logo as a [DataURI].
func GiantSwarmDataURI() string { return brandasset.GiantSwarmDataURI() }

// Package brand lets a Giant Swarm-built MCP server advertise a logo as its
// MCP icon, so that clients such as muster and the developer portal can show
// it next to the server.
//
// The logo is embedded and sent as a data URI, so it works without network
// access on either side. The full-colour mark reads on light and dark
// backgrounds, so the icon names no theme. [GiantSwarmDataURI] and
// [DataURI] return the data URI an icon carries in either SDK.
//
// The SDK adapters set the icon in serverInfo.icons of the initialize result:
//
//   - [github.com/giantswarm/mcp-toolkit/brand/mcpgo] for mcp-go, with
//     WithGiantSwarmIcon, or WithIcon and a server's own embedded SVG such as
//     an upstream project's logo
//   - [github.com/giantswarm/mcp-toolkit/brand/gosdk] for the official Go SDK
package brand

// Package tooldesc holds the SDK-neutral rules for tool descriptions that
// lead with a summary line, and the budgets a server's descriptions are
// checked against.
//
// Behind muster, a model discovers tools through filter_tools and list_tools,
// which answer with each description's first line cut to [SummaryMax] runes.
// The model picks its tool from that summary; the rest of the description
// arrives with describe_tool, after the pick. [Description] puts the summary
// on that first line and the details after a blank line, and refuses a
// summary that does not fit.
//
// The SDK adapters apply these rules to each SDK's tool types:
//
//   - [github.com/giantswarm/mcp-toolkit/tooldesc/mcpgo] for mcp-go
//   - [github.com/giantswarm/mcp-toolkit/tooldesc/gosdk] for the official Go
//     SDK
//
// Each has Describe, which panics on a refused summary as the tool is built;
// Check, which holds every description, every description in the input
// schema, and a prefix no two tools may share to a [Budget]; CheckConventions,
// which holds tool names, argument names, paging arguments, annotations and
// output schemas to the toolkit's tool conventions; and RenderDoc, which
// writes the markdown page a server keeps as docs/tools.md.
// [github.com/giantswarm/mcp-toolkit/tooldesc/tooldesctest] keeps that page
// current in a test.
//
// What belongs in a summary and what in the details is in the toolkit's
// docs/conventions.md, "Tool descriptions".
package tooldesc

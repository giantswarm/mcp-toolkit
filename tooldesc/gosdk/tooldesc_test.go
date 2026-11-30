package gosdk_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"

	"github.com/giantswarm/mcp-toolkit/tooldesc"
	"github.com/giantswarm/mcp-toolkit/tooldesc/gosdk"
)

func TestNativeDescriptionAndSchemaDocumentation(t *testing.T) {
	tool := &mcp.Tool{Name: "read", Description: gosdk.Describe("Read a value.", "Return its exact value."), Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}, InputSchema: json.RawMessage(`{"type":"object","properties":{"limit":{"type":"integer","maximum":9007199254740993,"description":"Maximum value."}}}`)}
	require.NoError(t, gosdk.Check([]*mcp.Tool{tool}, tooldesc.DefaultBudget))
	document, err := gosdk.RenderDoc([]*mcp.Tool{tool}, "# Tools")
	require.NoError(t, err)
	require.Contains(t, document, "| `read` | read-only |")
	require.Contains(t, document, "9007199254740993")
	require.Contains(t, document, tool.Description)
	tool.Description = ""
	require.ErrorContains(t, gosdk.Check([]*mcp.Tool{tool}, tooldesc.DefaultBudget), "first line is empty")
	require.Panics(t, func() { gosdk.Describe(strings.Repeat("x", tooldesc.SummaryMax+1), "") })
}

func TestNativeConventions(t *testing.T) {
	tool := &mcp.Tool{
		Name:         "list_pods",
		InputSchema:  json.RawMessage(`{"type":"object","properties":{"limit":{"type":"integer"},"cursor":{"type":"string"}}}`),
		OutputSchema: json.RawMessage(`{"type":"object","properties":{"items":{"type":"array"},"nextCursor":{"type":"string"}}}`),
		Annotations:  &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true, DestructiveHint: new(false), OpenWorldHint: new(false)},
	}
	require.NoError(t, gosdk.CheckConventions([]*mcp.Tool{tool}, tooldesc.Conventions{}))

	tool.Annotations, tool.OutputSchema = nil, nil
	require.EqualError(t, gosdk.CheckConventions([]*mcp.Tool{tool}, tooldesc.Conventions{}), strings.Join([]string{
		"list_pods: convention: takes a cursor but its output schema has no string nextCursor",
		"list_pods: convention: annotations leave destructiveHint, idempotentHint, openWorldHint, readOnlyHint unset",
		"list_pods: convention: no output schema",
	}, "\n"))
}

func TestSummary_Refusals(t *testing.T) {
	require.NoError(t, tooldesc.Summary(strings.Repeat("é", tooldesc.SummaryMax)))
	require.Error(t, tooldesc.Summary(strings.Repeat("x", tooldesc.SummaryMax+1)))
}

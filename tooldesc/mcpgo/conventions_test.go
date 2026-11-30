package mcpgo_test

import (
	"strings"
	"testing"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
	"github.com/stretchr/testify/require"

	"github.com/giantswarm/mcp-toolkit/tooldesc"
	"github.com/giantswarm/mcp-toolkit/tooldesc/mcpgo"
)

type pod struct {
	Name string `json:"name"`
}

type listPodsResult struct {
	Items      []pod      `json:"items"`
	NextCursor mcp.Cursor `json:"nextCursor,omitempty"`
}

func readOnly() mcp.ToolOption {
	return mcp.WithToolAnnotation(mcp.ToolAnnotation{
		ReadOnlyHint:    new(true),
		DestructiveHint: new(false),
		IdempotentHint:  new(true),
		OpenWorldHint:   new(false),
	})
}

func listPods(opts ...mcp.ToolOption) mcp.Tool {
	return mcp.NewTool("list_pods", append([]mcp.ToolOption{
		mcp.WithString("namespace"),
		mcp.WithInteger("limit"),
		mcp.WithString("cursor"),
		mcp.WithOutputSchema[listPodsResult](),
		readOnly(),
	}, opts...)...)
}

func TestCheckConventions_PassesAConformingTool(t *testing.T) {
	require.NoError(t, mcpgo.CheckConventions([]mcp.Tool{listPods()}, tooldesc.Conventions{}))
}

func TestCheckConventions_ReportsEveryViolationInNameOrder(t *testing.T) {
	tools := []mcp.Tool{
		mcp.NewTool("get pod", mcp.WithToolAnnotation(mcp.ToolAnnotation{ReadOnlyHint: new(true)})),
		mcp.NewTool("ListPods",
			mcp.WithString("dry_run"),
			mcp.WithNumber("page_size"),
			mcp.WithObject("selector", mcp.Properties(map[string]any{"match_labels": map[string]any{}})),
			mcp.WithReadOnlyHintAnnotation(true),
		),
	}
	err := mcpgo.CheckConventions(tools, tooldesc.Conventions{})
	require.EqualError(t, err, strings.Join([]string{
		"ListPods: convention: name is not snake_case",
		"ListPods: convention: argument dry_run is not camelCase",
		"ListPods: convention: argument page_size is not camelCase",
		"ListPods: convention: argument selector.match_labels is not camelCase",
		"ListPods: convention: argument page_size pages another way: use limit and cursor",
		"ListPods: convention: readOnlyHint and destructiveHint are both true",
		"ListPods: convention: no output schema",
		"get pod: spec: name must be 1 to 128 characters of A-Z, a-z, 0-9, _, - and .",
		"get pod: convention: name is not snake_case",
		"get pod: convention: annotations leave destructiveHint, idempotentHint, openWorldHint unset",
		"get pod: convention: no output schema",
	}, "\n"))
}

func TestCheckConventions_Paging(t *testing.T) {
	tests := map[string]struct {
		tool mcp.Tool
		want string
	}{
		"limit is a number": {
			tool: listPods(mcp.WithNumber("limit")),
			want: "list_pods: convention: argument limit is not an integer",
		},
		"cursor without limit": {
			tool: mcp.NewTool("list_pods", mcp.WithString("cursor"), mcp.WithOutputSchema[listPodsResult](), readOnly()),
			want: "list_pods: convention: takes a cursor without a limit argument",
		},
		"no nextCursor in the output": {
			tool: listPods(mcp.WithOutputSchema[pod]()),
			want: "list_pods: convention: takes a cursor but its output schema has no string nextCursor",
		},
		"another paging style": {
			tool: listPods(mcp.WithString("pageToken")),
			want: "list_pods: convention: argument pageToken pages another way: use limit and cursor",
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			require.EqualError(t, mcpgo.CheckConventions([]mcp.Tool{tc.tool}, tooldesc.Conventions{}), tc.want)
		})
	}
}

func TestCheckConventions_UpstreamNamesKeepTheirNames(t *testing.T) {
	upstream := tooldesc.Conventions{UpstreamNames: []string{"searchIssues"}}
	tool := mcp.NewTool("searchIssues", mcp.WithString("per_page"), mcp.WithOutputSchema[pod](), readOnly())
	require.NoError(t, mcpgo.CheckConventions([]mcp.Tool{tool}, upstream))

	tool.Annotations = mcp.ToolAnnotation{}
	require.EqualError(t, mcpgo.CheckConventions([]mcp.Tool{tool}, upstream),
		"searchIssues: convention: annotations leave destructiveHint, idempotentHint, openWorldHint, readOnlyHint unset")
}

func TestCheckConventions_RawSchemas(t *testing.T) {
	tool := mcp.NewToolWithRawSchema("list_pods", "List pods.",
		[]byte(`{"type":"object","properties":{"limit":{"type":"integer"},"cursor":{"type":"string"}}}`))
	tool.RawOutputSchema = []byte(`{"type":"object","properties":{"items":{"type":"array"},"nextCursor":{"type":"string"}}}`)
	tool.Annotations = mcp.ToolAnnotation{
		ReadOnlyHint: new(true), DestructiveHint: new(false), IdempotentHint: new(true), OpenWorldHint: new(false),
	}
	require.NoError(t, mcpgo.CheckConventions([]mcp.Tool{tool}, tooldesc.Conventions{}))
}

func TestCheckServerConventions_ReadsTheRegisteredTools(t *testing.T) {
	s := server.NewMCPServer("test", "0")
	s.AddTool(listPods(), nil)
	s.AddTool(mcp.NewTool("GetPod", mcp.WithOutputSchema[pod](), readOnly()), nil)
	require.EqualError(t, mcpgo.CheckServerConventions(s, tooldesc.Conventions{}), "GetPod: convention: name is not snake_case")
}

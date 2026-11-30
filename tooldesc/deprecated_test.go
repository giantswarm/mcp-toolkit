package tooldesc_test

import (
	"testing"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
	"github.com/stretchr/testify/require"

	"github.com/giantswarm/mcp-toolkit/tooldesc"
	"github.com/giantswarm/mcp-toolkit/tooldesc/mcpgo"
)

func TestDeprecatedMCPGoFunctions_MatchTheMCPGoAdapter(t *testing.T) {
	tools := []mcp.Tool{
		mcp.NewTool("list_pods", tooldesc.Describe("List pods.", "Details."),
			mcp.WithReadOnlyHintAnnotation(true),
			mcp.WithString("namespace", mcp.Description("Namespace to list.")),
		),
		mcp.NewToolWithRawSchema("GetPod", "", []byte(`{"type":"object"}`)),
	}
	s := server.NewMCPServer("test", "0.0.0")
	s.AddTool(tools[0], nil)
	s.AddTool(tools[1], nil)

	require.Equal(t, "List pods.\n\nDetails.", tools[0].Description)
	require.Panics(t, func() { tooldesc.Describe("", "") })

	require.Equal(t, mcpgo.Check(tools, tooldesc.DefaultBudget), tooldesc.Check(tools, tooldesc.DefaultBudget))
	require.Equal(t, mcpgo.CheckServer(s, tooldesc.DefaultBudget), tooldesc.CheckServer(s, tooldesc.DefaultBudget))
	require.Equal(t, mcpgo.CheckConventions(tools, tooldesc.Conventions{}), tooldesc.CheckConventions(tools, tooldesc.Conventions{}))
	require.Equal(t, mcpgo.CheckServerConventions(s, tooldesc.Conventions{}), tooldesc.CheckServerConventions(s, tooldesc.Conventions{}))

	want, err := mcpgo.RenderDoc(tools, "# Tools")
	require.NoError(t, err)
	got, err := tooldesc.RenderDoc(tools, "# Tools")
	require.NoError(t, err)
	require.Equal(t, want, got)

	want, err = mcpgo.RenderServerDoc(s, "# Tools")
	require.NoError(t, err)
	got, err = tooldesc.RenderServerDoc(s, "# Tools")
	require.NoError(t, err)
	require.Equal(t, want, got)
}

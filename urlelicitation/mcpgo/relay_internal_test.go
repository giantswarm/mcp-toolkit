package mcpgo

import (
	"testing"
	"time"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
	"github.com/stretchr/testify/require"

	core "github.com/giantswarm/mcp-toolkit/internal/urlelicitation"
	"github.com/giantswarm/mcp-toolkit/urlelicitation"
)

const exampleURL = "https://a.example"

type plainSealer struct{}

func (plainSealer) Seal(_, _ string, payload []byte, _ time.Duration) (string, error) {
	return string(payload), nil
}

func (plainSealer) Open(_, _, sealed string) ([]byte, error) { return []byte(sealed), nil }

func TestElicitRefusesRelayKey(t *testing.T) {
	e, err := New[string](plainSealer{})
	require.NoError(t, err)
	capabilities := urlCapability
	ctx := server.WithRequestProtocolInfo(t.Context(), &server.RequestProtocolInfo{Modern: true, ProtocolVersion: "2026-07-28", ClientCapabilities: &capabilities})
	_, err = e.Elicit(ctx, mcp.CallToolRequest{}, "alice", urlelicitation.URLParams{Key: core.RelayKey, Message: "m", URL: exampleURL}, nil)
	require.ErrorContains(t, err, "reserved")
}

func TestFromInputRequired(t *testing.T) {
	called := server.NewInputRequestBuilder("called-state").Elicit("called_sign_in", mcp.ElicitationParams{
		Mode: mcp.ElicitationModeURL, Message: "Sign in to GitHub.", URL: "https://called.example/oauth/start",
	}).ToolResult()
	r, err := fromInputRequired(called)
	require.NoError(t, err)
	require.Equal(t, &core.Relayed{Key: "called_sign_in", Message: "Sign in to GitHub.", URL: "https://called.example/oauth/start", RequestState: "called-state"}, r)

	r, err = fromInputRequired(mcp.NewToolResultText("done"))
	require.NoError(t, err)
	require.Nil(t, r)

	for name, res := range map[string]*mcp.CallToolResult{
		"form mode":  server.NewInputRequestBuilder("").Elicit("k", mcp.ElicitationParams{Message: "name?"}).ToolResult(),
		"plain http": server.NewInputRequestBuilder("").Elicit("k", mcp.ElicitationParams{Mode: mcp.ElicitationModeURL, Message: "m", URL: "http://x.example"}).ToolResult(),
		"two inputs": server.NewInputRequestBuilder("").
			Elicit("a", mcp.ElicitationParams{Mode: mcp.ElicitationModeURL, Message: "m", URL: exampleURL}).
			Elicit("b", mcp.ElicitationParams{Mode: mcp.ElicitationModeURL, Message: "m", URL: "https://b.example"}).ToolResult(),
	} {
		t.Run(name, func(t *testing.T) {
			_, err := fromInputRequired(res)
			require.Error(t, err)
		})
	}
}

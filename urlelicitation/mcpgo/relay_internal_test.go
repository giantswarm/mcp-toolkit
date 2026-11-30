package mcpgo

import (
	"errors"
	"testing"
	"time"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
	"github.com/stretchr/testify/require"
)

// plainSealer keeps the payload in clear text and fails sealing with err.
type plainSealer struct{ err error }

func (s plainSealer) Seal(_ string, _ string, payload []byte, _ time.Duration) (string, error) {
	if s.err != nil {
		return "", s.err
	}
	return string(payload), nil
}

func (plainSealer) Open(_ string, _ string, sealed string) ([]byte, error) {
	return []byte(sealed), nil
}

const exampleURL = "https://a.example"

func modernURL(t *testing.T) *server.RequestProtocolInfo {
	capabilities := urlCapability
	return &server.RequestProtocolInfo{Modern: true, ProtocolVersion: "2026-07-28", ClientCapabilities: &capabilities}
}

func TestElicitRefusesRelayKey(t *testing.T) {
	e, err := New[string](plainSealer{})
	require.NoError(t, err)
	_, err = e.Elicit(server.WithRequestProtocolInfo(t.Context(), modernURL(t)), mcp.CallToolRequest{}, "alice",
		URLParams{Key: relayKey, Message: "m", URL: exampleURL}, nil)
	require.ErrorContains(t, err, "reserved")
}

func TestFromInputRequired(t *testing.T) {
	called := server.NewInputRequestBuilder("called-state").Elicit("called_sign_in", mcp.ElicitationParams{
		Mode: mcp.ElicitationModeURL, Message: "Sign in to GitHub.", URL: "https://called.example/oauth/start",
	}).ToolResult()
	r, err := fromInputRequired(called)
	require.NoError(t, err)
	require.Equal(t, &relayed{key: "called_sign_in", message: "Sign in to GitHub.", url: "https://called.example/oauth/start", requestState: "called-state"}, r)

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

func TestRelayRetryRefusesMalformedState(t *testing.T) {
	_, err := (&Result{Key: relayKey, Action: mcp.ElicitationResponseActionAccept, State: []byte(`{"t":""}`)}).relayRetry()
	require.ErrorIs(t, err, ErrInvalidRequestState)
}

func TestRelayPreservesSealingError(t *testing.T) {
	sealErr := errors.New("missing client ID")
	e, err := New[string](plainSealer{err: sealErr})
	require.NoError(t, err)
	res, err := e.relay(server.WithRequestProtocolInfo(t.Context(), modernURL(t)), mcp.CallToolRequest{}, "alice", "target",
		&relayed{key: "k", message: "m", url: exampleURL, requestState: "s"})
	require.ErrorIs(t, err, sealErr)
	require.Nil(t, res)
}

func TestRelayAnswersOnlyTheTargetOnce(t *testing.T) {
	r := &relay{retry: &relayRetry{target: "a", params: mcp.MultiRoundTripParams{RequestState: "s"}}}
	_, ok := r.answer("b")
	require.False(t, ok)
	params, ok := r.answer("a")
	require.True(t, ok)
	require.Equal(t, "s", params.RequestState)
	_, ok = r.answer("a")
	require.False(t, ok)

	r.record("a", &relayed{key: "first"})
	r.record("b", &relayed{key: "second"})
	require.Equal(t, "first", r.pending().relayed.key)
}

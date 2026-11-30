package gosdk_test

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"

	"github.com/giantswarm/mcp-toolkit/urlelicitation"
	"github.com/giantswarm/mcp-toolkit/urlelicitation/gosdk"
)

const (
	tool      = "start_agent"
	signInKey = "sign_in"
	signInURL = "https://github.example/login"
	calledURL = "https://called.example/sign-in"
)

var signIn = urlelicitation.URLParams{Key: signInKey, Message: "Sign in to GitHub.", URL: signInURL}

// plainSealer keeps the payload in clear text and fails sealing with err.
type plainSealer struct {
	err error
	ttl time.Duration
}

func (s *plainSealer) Seal(_, _ string, payload []byte, ttl time.Duration) (string, error) {
	s.ttl = ttl
	return string(payload), s.err
}

func (*plainSealer) Open(_, _, sealed string) ([]byte, error) { return []byte(sealed), nil }

func elicitor(t *testing.T, s urlelicitation.Sealer[string], opts ...gosdk.Option) *gosdk.Elicitor[string] {
	t.Helper()
	e, err := gosdk.New(s, opts...)
	require.NoError(t, err)
	return e
}

// modern is a 2026-07-28 request declaring capabilities in its _meta.
func modern(args string, capabilities map[string]any) *mcp.CallToolRequest {
	return &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{
		Name:      tool,
		Arguments: json.RawMessage(args),
		Meta: mcp.Meta{
			mcp.MetaKeyProtocolVersion:    "2026-07-28",
			mcp.MetaKeyClientCapabilities: capabilities,
		},
	}}
}

const (
	modeURL    = "url"
	accept     = "accept"
	relayKey   = "relayed_url"
	calledTool = "lookup"
)

var urlCapability = map[string]any{"elicitation": map[string]any{modeURL: map[string]any{}}}

func TestNew(t *testing.T) {
	_, err := gosdk.New[string](nil)
	require.Error(t, err)
	for name, opt := range map[string]gosdk.Option{
		"nil option": nil, "nil expired": gosdk.WithExpired(nil), "nil logger": gosdk.WithLogger(nil),
	} {
		t.Run(name, func(t *testing.T) {
			_, err := gosdk.New[string](&plainSealer{}, opt)
			require.Error(t, err)
		})
	}
	sealer := &plainSealer{}
	e := elicitor(t, sealer, gosdk.WithTTL(time.Minute), gosdk.WithLogger(slog.New(slog.DiscardHandler)))
	_, err = e.Elicit(t.Context(), modern(`{}`, urlCapability), "alice", signIn, nil)
	require.NoError(t, err)
	require.Equal(t, time.Minute, sealer.ttl)
}

func TestElicitModern(t *testing.T) {
	e := elicitor(t, &plainSealer{})
	req := modern(`{"agent":"a"}`, urlCapability)
	res, err := e.Elicit(t.Context(), req, "alice", signIn, []byte("resume"))
	require.NoError(t, err)
	require.NotEmpty(t, res.RequestState)
	params, ok := res.InputRequests[signInKey].(*mcp.ElicitParams)
	require.True(t, ok)
	require.Equal(t, &mcp.ElicitParams{Mode: modeURL, Message: signIn.Message, URL: signInURL}, params)

	req.Params.RequestState = res.RequestState
	req.Params.InputResponses = mcp.InputResponseMap{signInKey: &mcp.ElicitResult{Action: accept}}
	answer, err := e.Result(t.Context(), req, "alice")
	require.NoError(t, err)
	require.Equal(t, &gosdk.Result{Key: signInKey, Action: accept, State: []byte("resume")}, answer)

	req.Params.InputResponses = mcp.InputResponseMap{signInKey: (*mcp.ElicitResult)(nil)}
	_, err = e.Result(t.Context(), req, "alice")
	require.ErrorIs(t, err, urlelicitation.ErrInvalidResponse)
	wire, ok := errors.AsType[*jsonrpc.Error](err)
	require.True(t, ok)
	require.Equal(t, int64(jsonrpc.CodeInvalidParams), wire.Code)

	req.Params.InputResponses = nil
	answer, err = e.Result(t.Context(), req, "alice")
	require.NoError(t, err)
	require.Nil(t, answer)
}

func TestElicitRefuses(t *testing.T) {
	e := elicitor(t, &plainSealer{})
	for name, p := range map[string]urlelicitation.URLParams{
		"relay key":  {Key: relayKey, Message: "m", URL: signInURL},
		"plain http": {Key: "k", Message: "m", URL: "http://github.example"},
		"no message": {Key: "k", URL: signInURL},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := e.Elicit(t.Context(), modern(`{}`, urlCapability), "alice", p, nil)
			require.Error(t, err)
		})
	}
	sealErr := errors.New("missing client ID")
	_, err := elicitor(t, &plainSealer{err: sealErr}).Elicit(t.Context(), modern(`{}`, urlCapability), "alice", signIn, nil)
	require.ErrorIs(t, err, sealErr)
	_, err = e.Elicit(t.Context(), modern(`{`, urlCapability), "alice", signIn, nil)
	require.ErrorContains(t, err, "arguments")
}

func TestElicitWithoutURLCapability(t *testing.T) {
	res, err := elicitor(t, &plainSealer{}).Elicit(t.Context(), modern(`{}`, map[string]any{}), "alice", signIn, nil)
	require.NoError(t, err)
	require.True(t, res.IsError)
	require.Equal(t, "Sign in to GitHub. Open "+signInURL+" and then retry.", res.Content[0].(*mcp.TextContent).Text)
	link := res.Content[1].(*mcp.ResourceLink)
	require.Equal(t, signInURL, link.URI)
	require.Equal(t, []mcp.Role{"user"}, link.Annotations.Audience)

	res, err = elicitor(t, &plainSealer{}).Elicit(t.Context(), &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{Name: tool}}, "alice", signIn, nil)
	require.NoError(t, err)
	require.Len(t, res.Content, 1, "no resource_link without a protocol revision")
}

func TestRequestBinding(t *testing.T) {
	a, err := gosdk.RequestBinding(modern(`{"a":1,"b":"x"}`, nil))
	require.NoError(t, err)
	b, err := gosdk.RequestBinding(modern(`{ "b": "x", "a": 1 }`, nil))
	require.NoError(t, err)
	require.Equal(t, a, b)
	c, err := gosdk.RequestBinding(modern(`{"a":2,"b":"x"}`, nil))
	require.NoError(t, err)
	require.NotEqual(t, a, c)
	_, err = gosdk.RequestBinding(&mcp.CallToolRequest{})
	require.NoError(t, err)
}

func TestRelayHandlerNeedsAUserFunction(t *testing.T) {
	require.Panics(t, func() { gosdk.RelayHandler(elicitor(t, &plainSealer{}), nil) })
	require.NotPanics(t, func() { gosdk.RelayHandler[string](nil, nil) })
}

// asks is an input required result as a called server sends it.
func asks(state string, inputs mcp.InputRequestMap) *mcp.CallToolResult {
	raw, err := json.Marshal(map[string]any{"resultType": "input_required", "inputRequests": inputs, "requestState": state})
	if err != nil {
		panic(err)
	}
	return wire(string(raw))
}

// wire decodes a tools/call result from its JSON form.
func wire(raw string) *mcp.CallToolResult {
	var res mcp.CallToolResult
	if err := json.Unmarshal([]byte(raw), &res); err != nil {
		panic(err)
	}
	return &res
}

func TestRelayCallOutsideTheHandler(t *testing.T) {
	params := &mcp.CallToolParams{Name: calledTool, Arguments: map[string]any{"name": "go"}}
	call := func(_ context.Context, got *mcp.CallToolParams) (*mcp.CallToolResult, error) {
		require.Same(t, params, got)
		return asks("called-state", mcp.InputRequestMap{"k": &mcp.ElicitParams{Mode: modeURL, Message: "Sign in.", URL: calledURL}}), nil
	}
	_, err := gosdk.RelayCall(t.Context(), params, call)
	require.ErrorIs(t, err, urlelicitation.ErrURLInputRequired)
	require.EqualError(t, err, "URL input required: Sign in. Open "+calledURL+" and then retry")
	require.NoError(t, gosdk.PendingInput(t.Context()))

	for name, res := range map[string]*mcp.CallToolResult{
		"form":  asks("", mcp.InputRequestMap{"k": &mcp.ElicitParams{Message: "name?"}}),
		"roots": wire(`{"resultType":"input_required","inputRequests":{"k":{"method":"roots/list","params":{}}}}`),
		"two": asks("", mcp.InputRequestMap{
			"a": &mcp.ElicitParams{Mode: modeURL, Message: "m", URL: calledURL},
			"b": &mcp.ElicitParams{Mode: modeURL, Message: "m", URL: calledURL},
		}),
	} {
		t.Run(name, func(t *testing.T) {
			_, err := gosdk.RelayCall(t.Context(), params, func(context.Context, *mcp.CallToolParams) (*mcp.CallToolResult, error) {
				return res, nil
			})
			require.Error(t, err)
			require.NotErrorIs(t, err, urlelicitation.ErrURLInputRequired)
		})
	}

	res, err := gosdk.RelayCall(t.Context(), nil, func(_ context.Context, got *mcp.CallToolParams) (*mcp.CallToolResult, error) {
		require.NotNil(t, got)
		return &mcp.CallToolResult{}, nil
	})
	require.NoError(t, err)
	require.NotNil(t, res)
}

func TestRelayCallUnderTheHandlerKeepsParams(t *testing.T) {
	params := &mcp.CallToolParams{Name: calledTool, Meta: mcp.Meta{"trace": "t"}}
	var sent *mcp.CallToolParams
	handler := gosdk.RelayHandler(elicitor(t, &plainSealer{}), func(context.Context) (string, bool) { return "alice", true })(
		func(ctx context.Context, _ *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			_, err := gosdk.RelayCall(ctx, params, func(_ context.Context, got *mcp.CallToolParams) (*mcp.CallToolResult, error) {
				sent = got
				return &mcp.CallToolResult{}, nil
			})
			return &mcp.CallToolResult{}, err
		})
	_, err := handler(t.Context(), modern(`{}`, urlCapability))
	require.NoError(t, err)
	require.NotSame(t, params, sent)
	require.Equal(t, mcp.Meta{"trace": "t"}, params.Meta)
	require.Equal(t, "t", sent.Meta["trace"])
	require.Equal(t, urlCapability, sent.Meta[mcp.MetaKeyClientCapabilities])
}

func TestRelayHandlerRefusesStateWithoutElicitorOrCaller(t *testing.T) {
	for name, relay := range map[string]func(mcp.ToolHandler) mcp.ToolHandler{
		"disabled":  gosdk.RelayHandler[string](nil, nil),
		"no caller": gosdk.RelayHandler(elicitor(t, &plainSealer{}), func(context.Context) (string, bool) { return "", false }),
	} {
		t.Run(name, func(t *testing.T) {
			ran := 0
			handler := relay(func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				ran++
				return &mcp.CallToolResult{}, nil
			})
			req := modern(`{}`, urlCapability)
			req.Params.RequestState = "state"
			_, err := handler(t.Context(), req)
			require.ErrorIs(t, err, urlelicitation.ErrInvalidRequestState)
			wire, ok := errors.AsType[*jsonrpc.Error](err)
			require.True(t, ok)
			require.Equal(t, int64(jsonrpc.CodeInvalidParams), wire.Code)
			require.Zero(t, ran)

			_, err = handler(t.Context(), modern(`{}`, urlCapability))
			require.NoError(t, err)
			require.Equal(t, 1, ran)
		})
	}
}

func TestRelayHandlerRoundTrip(t *testing.T) {
	var sent []*mcp.CallToolParams
	call := func(_ context.Context, got *mcp.CallToolParams) (*mcp.CallToolResult, error) {
		sent = append(sent, got)
		if got.RequestState == "called-state" {
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "found"}}}, nil
		}
		return asks("called-state", mcp.InputRequestMap{"called": &mcp.ElicitParams{Mode: modeURL, Message: "Sign in.", URL: calledURL}}), nil
	}
	handler := gosdk.RelayHandler(elicitor(t, &plainSealer{}), func(context.Context) (string, bool) { return "alice", true })(
		func(ctx context.Context, _ *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return gosdk.RelayCall(ctx, &mcp.CallToolParams{Name: calledTool}, call)
		})

	req := modern(`{}`, urlCapability)
	first, err := handler(t.Context(), req)
	require.NoError(t, err)
	relayed, ok := first.InputRequests[relayKey].(*mcp.ElicitParams)
	require.True(t, ok)
	require.Equal(t, calledURL, relayed.URL)

	req.Params.RequestState = first.RequestState
	req.Params.InputResponses = mcp.InputResponseMap{relayKey: &mcp.ElicitResult{Action: accept}}
	res, err := handler(t.Context(), req)
	require.NoError(t, err)
	require.Equal(t, "found", res.Content[0].(*mcp.TextContent).Text)
	require.Len(t, sent, 2)
	answer, ok := sent[1].InputResponses["called"].(*mcp.ElicitResult)
	require.True(t, ok)
	require.Equal(t, accept, answer.Action)

	req.Params.InputResponses = mcp.InputResponseMap{relayKey: &mcp.ElicitResult{Action: "decline"}}
	res, err = handler(t.Context(), req)
	require.NoError(t, err)
	require.True(t, res.IsError)
	require.Len(t, sent, 2)
}

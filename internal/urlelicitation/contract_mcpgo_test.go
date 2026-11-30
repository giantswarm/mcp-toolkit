package urlelicitation_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	mcpclient "github.com/mark3labs/mcp-go/client"
	"github.com/mark3labs/mcp-go/client/transport"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
	"github.com/stretchr/testify/require"

	"github.com/giantswarm/mcp-toolkit/urlelicitation"
	"github.com/giantswarm/mcp-toolkit/urlelicitation/mcpgo"
)

type mcpgoSDK struct{}

func (mcpgoSDK) elicitor(t *testing.T, s setup) *mcpgo.Elicitor[user] {
	if s.disabled {
		return nil
	}
	var opts []mcpgo.Option
	if s.expired {
		opts = append(opts, mcpgo.WithExpired(func(err error) bool { return errors.Is(err, errLapsed) }))
	}
	e, err := mcpgo.New(s.sealer, opts...)
	require.NoError(t, err)
	return e
}

func (m mcpgoSDK) called(t *testing.T, log *calledLog) *mcpclient.Client {
	s := server.NewMCPServer("called", "test")
	s.AddTool(mcp.NewTool(calledTool, mcp.WithString(nameArg)), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		call := calledCall{requestState: req.Params.RequestState, declaredURL: mcpgo.SupportsURL(ctx)}
		if answer := server.ElicitationResponse(req.Params.InputResponses, calledKey); answer != nil {
			call.action = string(answer.Action)
		}
		log.add(call)
		text, toolError, asks := lookup(call, req.GetString(nameArg, ""))
		if asks {
			return server.NewInputRequestBuilder(calledState).Elicit(calledKey, mcp.ElicitationParams{
				Mode: mcp.ElicitationModeURL, Message: "Sign in to GitHub for the called server.", URL: calledSignIn,
			}).ToolResult(), nil
		}
		if toolError {
			return mcp.NewToolResultError(text), nil
		}
		return mcp.NewToolResultText(text), nil
	})
	srv := httptest.NewServer(server.NewStreamableHTTPServer(s))
	t.Cleanup(srv.Close)
	return m.connect(t, srv.URL+"/mcp", person{})
}

func (m mcpgoSDK) serve(t *testing.T, setup setup, log *calledLog) string {
	called := m.called(t, log)
	e := m.elicitor(t, setup)
	lookupName := func(ctx context.Context, name string) (*mcp.CallToolResult, error) {
		req := mcp.CallToolRequest{}
		req.Params.Name = calledTool
		req.Params.Arguments = map[string]any{nameArg: name}
		return mcpgo.RelayCall(ctx, req, called.CallTool)
	}
	s := server.NewMCPServer("relay", "test", server.WithToolHandlerMiddleware(mcpgo.RelayMiddleware(e, userFrom)))
	s.AddTool(mcp.NewTool(ownTool), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		who, _ := userFrom(ctx)
		answer, err := e.Result(ctx, req, who)
		if err != nil {
			return nil, err
		}
		if answer != nil {
			return mcp.NewToolResultText(ownToolText(string(answer.Action), answer.State)), nil
		}
		return e.Elicit(ctx, req, who, urlelicitation.URLParams{Key: signInKey, Message: signInMessage, URL: signInURL}, []byte(ownState))
	})
	s.AddTool(mcp.NewTool(relayTool, mcp.WithString(nameArg)), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		res, err := lookupName(ctx, req.GetString(nameArg, ""))
		if err != nil {
			return mcp.NewToolResultError("lookup: " + err.Error()), nil
		}
		return res, nil
	})
	s.AddTool(mcp.NewTool(bestEffort), func(ctx context.Context, _ mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		_, _ = lookupName(ctx, "x")
		pending := "none"
		if err := mcpgo.PendingInput(ctx); err != nil {
			pending = err.Error()
		}
		return mcp.NewToolResultText("pending: " + pending), nil
	})
	s.AddTool(mcp.NewTool(goErrorTool, mcp.WithString(errorArg)), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		res, err := lookupName(ctx, "go")
		if req.GetString(errorArg, "") == unrelatedArg {
			return nil, errors.New(unrelatedErr)
		}
		if err != nil {
			return nil, fmt.Errorf("lookup: %w", err)
		}
		return res, nil
	})
	h := server.NewStreamableHTTPServer(s)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if subject := r.Header.Get(userHeader); subject != "" {
			r = r.WithContext(context.WithValue(r.Context(), userKey{}, user{Issuer: issuer, Subject: subject}))
		}
		h.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/mcp"
}

func (mcpgoSDK) connect(t *testing.T, endpoint string, p person) *mcpclient.Client {
	tr, err := transport.NewStreamableHTTP(endpoint, transport.WithHTTPHeaders(map[string]string{userHeader: p.user}))
	require.NoError(t, err)
	opts := []mcpclient.ClientOption{mcpclient.WithManualInputRoundTrips(), mcpclient.WithDiscoverTimeout(-1)}
	if p.url {
		opts = append(opts, mcpclient.WithClientCapabilities(mcp.ClientCapabilities{Elicitation: &mcp.ElicitationCapability{URL: &struct{}{}}}))
	}
	c := mcpclient.NewClient(tr, opts...)
	require.NoError(t, c.Start(t.Context()))
	t.Cleanup(func() { _ = c.Close() })
	init := mcp.InitializeRequest{}
	init.Params.ProtocolVersion = mcp.LATEST_PROTOCOL_VERSION
	if p.legacy {
		init.Params.ProtocolVersion = mcp.LATEST_LEGACY_PROTOCOL_VERSION
	}
	init.Params.ClientInfo = mcp.Implementation{Name: "caller"}
	_, err = c.Initialize(t.Context(), init)
	require.NoError(t, err)
	return c
}

func (m mcpgoSDK) call(t *testing.T, endpoint string, p person, tool string, args map[string]any, a *answer) outcome {
	req := mcp.CallToolRequest{}
	req.Params.Name = tool
	req.Params.Arguments = args
	if a != nil {
		req.Params.RequestState = a.requestState
		req.Params.InputResponses = mcp.InputResponses{a.key: mcp.NewElicitationInputResponse(mcp.ElicitationResult{
			ElicitationResponse: mcp.ElicitationResponse{Action: mcp.ElicitationResponseAction(a.action)},
		})}
	}
	res, err := m.connect(t, endpoint, p).CallTool(t.Context(), req)
	if err != nil {
		o := outcome{err: err, invalidParams: errors.Is(err, mcp.ErrInvalidParams)}
		if required, ok := errors.AsType[mcp.URLElicitationRequiredError](err); ok {
			for _, e := range required.Elicitations {
				o.requiredURLs = append(o.requiredURLs, e.URL)
			}
		}
		return o
	}
	o := outcome{needsInput: res.NeedsInput(), requestState: res.RequestState, toolError: res.IsError}
	for key, in := range res.InputRequests {
		o.key = key
		if in.Elicitation != nil {
			o.url, o.message = in.Elicitation.URL, in.Elicitation.Message
		}
	}
	for _, c := range res.Content {
		if text, ok := mcp.AsTextContent(c); ok {
			o.text += text.Text
		}
		if link, ok := c.(mcp.ResourceLink); ok {
			o.links = append(o.links, link.URI)
		}
	}
	return o
}

package urlelicitation_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"

	"github.com/giantswarm/mcp-toolkit/urlelicitation"
	"github.com/giantswarm/mcp-toolkit/urlelicitation/gosdk"
)

// gosdkSDK serves 2026-07-28 callers statelessly and 2025-11-25 callers
// under legacyPath with sessions: a stateful StreamableHTTPHandler does not
// serve 2026-07-28, and a stateless one keeps no initialize capabilities.
type gosdkSDK struct{}

const (
	legacyPath  = "/legacy"
	testVersion = "test"
)

func (gosdkSDK) elicitor(t *testing.T, s setup) *gosdk.Elicitor[user] {
	if s.disabled {
		return nil
	}
	var opts []gosdk.Option
	if s.expired {
		opts = append(opts, gosdk.WithExpired(func(err error) bool { return errors.Is(err, errLapsed) }))
	}
	e, err := gosdk.New(s.sealer, opts...)
	require.NoError(t, err)
	return e
}

var objectSchema = map[string]any{"type": "object"}

func textResult(text string, isError bool) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}, IsError: isError}
}

func argument(req *mcp.CallToolRequest, name string) string {
	var args map[string]string
	_ = json.Unmarshal(req.Params.Arguments, &args)
	return args[name]
}

func (g gosdkSDK) called(t *testing.T, log *calledLog) *mcp.ClientSession {
	s := mcp.NewServer(&mcp.Implementation{Name: "called", Version: testVersion}, nil)
	s.AddTool(&mcp.Tool{Name: calledTool, InputSchema: objectSchema}, func(_ context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		call := calledCall{requestState: req.Params.RequestState, declaredURL: gosdk.SupportsURL(req)}
		if answer, ok := req.Params.InputResponses[calledKey].(*mcp.ElicitResult); ok {
			call.action = answer.Action
		}
		log.add(call)
		text, toolError, asks := lookup(call, argument(req, nameArg))
		if asks {
			return &mcp.CallToolResult{RequestState: calledState, InputRequests: mcp.InputRequestMap{calledKey: &mcp.ElicitParams{
				Mode: "url", Message: "Sign in to GitHub for the called server.", URL: calledSignIn,
			}}}, nil
		}
		return textResult(text, toolError), nil
	})
	srv := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s }, &mcp.StreamableHTTPOptions{Stateless: true}))
	t.Cleanup(srv.Close)
	return g.connect(t, srv.URL, person{})
}

func (g gosdkSDK) serve(t *testing.T, setup setup, log *calledLog) string {
	called := g.called(t, log)
	e := g.elicitor(t, setup)
	relay := gosdk.RelayHandler(e, userFrom)
	lookupName := func(ctx context.Context, name string) (*mcp.CallToolResult, error) {
		return gosdk.RelayCall(ctx, &mcp.CallToolParams{Name: calledTool, Arguments: map[string]any{nameArg: name}}, called.CallTool)
	}
	s := mcp.NewServer(&mcp.Implementation{Name: "relay", Version: testVersion}, nil)
	add := func(name string, h mcp.ToolHandler) {
		s.AddTool(&mcp.Tool{Name: name, InputSchema: objectSchema}, relay(h))
	}
	add(ownTool, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		who, _ := userFrom(ctx)
		answer, err := e.Result(ctx, req, who)
		if err != nil {
			return nil, err
		}
		if answer != nil {
			return textResult(ownToolText(answer.Action, answer.State), false), nil
		}
		return e.Elicit(ctx, req, who, urlelicitation.URLParams{Key: signInKey, Message: signInMessage, URL: signInURL}, []byte(ownState))
	})
	add(relayTool, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		res, err := lookupName(ctx, argument(req, nameArg))
		if err != nil {
			return textResult("lookup: "+err.Error(), true), nil
		}
		return res, nil
	})
	add(bestEffort, func(ctx context.Context, _ *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		_, _ = lookupName(ctx, "x")
		pending := "none"
		if err := gosdk.PendingInput(ctx); err != nil {
			pending = err.Error()
		}
		return textResult("pending: "+pending, false), nil
	})
	add(goErrorTool, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		res, err := lookupName(ctx, "go")
		if argument(req, errorArg) == unrelatedArg {
			return nil, errors.New(unrelatedErr)
		}
		if err != nil {
			return nil, fmt.Errorf("lookup: %w", err)
		}
		return res, nil
	})
	mux := http.NewServeMux()
	mux.Handle("/", mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s }, &mcp.StreamableHTTPOptions{Stateless: true}))
	mux.Handle(legacyPath, mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s }, nil))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if subject := r.Header.Get(userHeader); subject != "" {
			r = r.WithContext(context.WithValue(r.Context(), userKey{}, user{Issuer: issuer, Subject: subject}))
		}
		mux.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

// headerTransport names the person on every request.
type headerTransport struct{ user string }

func (h headerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set(userHeader, h.user)
	return http.DefaultTransport.RoundTrip(r)
}

func (gosdkSDK) connect(t *testing.T, endpoint string, p person) *mcp.ClientSession {
	opts := &mcp.ClientOptions{MultiRoundTrip: &mcp.MultiRoundTripOptions{Disabled: true}, Capabilities: &mcp.ClientCapabilities{}}
	if p.url {
		opts.Capabilities.Elicitation = &mcp.ElicitationCapabilities{URL: &mcp.URLElicitationCapabilities{}}
	}
	c := mcp.NewClient(&mcp.Implementation{Name: "caller", Version: testVersion}, opts)
	var sessionOpts *mcp.ClientSessionOptions
	if p.legacy {
		sessionOpts = &mcp.ClientSessionOptions{ProtocolVersion: "2025-11-25"}
		endpoint += legacyPath
	}
	session, err := c.Connect(t.Context(), &mcp.StreamableClientTransport{
		Endpoint: endpoint, HTTPClient: &http.Client{Transport: headerTransport{user: p.user}}, DisableStandaloneSSE: true,
	}, sessionOpts)
	require.NoError(t, err)
	t.Cleanup(func() { _ = session.Close() })
	return session
}

func (g gosdkSDK) call(t *testing.T, endpoint string, p person, tool string, args map[string]any, a *answer) outcome {
	params := &mcp.CallToolParams{Name: tool, Arguments: args}
	if a != nil {
		params.RequestState = a.requestState
		params.InputResponses = mcp.InputResponseMap{a.key: &mcp.ElicitResult{Action: a.action}}
	}
	res, err := g.connect(t, endpoint, p).CallTool(t.Context(), params)
	if err != nil {
		o := outcome{err: err}
		if wire, ok := errors.AsType[*jsonrpc.Error](err); ok {
			o.invalidParams = wire.Code == jsonrpc.CodeInvalidParams
			if wire.Code == mcp.CodeURLElicitationRequired {
				var data struct{ Elicitations []*mcp.ElicitParams }
				require.NoError(t, json.Unmarshal(wire.Data, &data))
				for _, e := range data.Elicitations {
					o.requiredURLs = append(o.requiredURLs, e.URL)
				}
			}
		}
		return o
	}
	o := outcome{needsInput: res.NeedsInput(), requestState: res.RequestState, toolError: res.IsError}
	for key, in := range res.InputRequests {
		o.key = key
		if e, ok := in.(*mcp.ElicitParams); ok {
			o.url, o.message = e.URL, e.Message
		}
	}
	for _, c := range res.Content {
		switch c := c.(type) {
		case *mcp.TextContent:
			o.text += c.Text
		case *mcp.ResourceLink:
			o.links = append(o.links, c.URI)
		}
	}
	return o
}

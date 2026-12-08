package mcpgo_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	mcpclient "github.com/mark3labs/mcp-go/client"
	"github.com/mark3labs/mcp-go/client/transport"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
	"github.com/stretchr/testify/require"

	"github.com/giantswarm/mcp-toolkit/urlelicitation"
	"github.com/giantswarm/mcp-toolkit/urlelicitation/mcpgo"
)

const (
	calledTool   = "lookup"
	calledKey    = "called_sign_in"
	calledState  = "called-state"
	calledSignIn = "https://called.example/sign-in"

	nameArg        = "name"
	relayTool      = "start"
	bestEffortTool = "best_effort"
	ownTool        = "own_sign_in"
	goErrorTool    = "go_error"
	errorArg       = "error"
)

// calledCall is one tools/call the called server served.
type calledCall struct {
	DeclaredURL  bool
	RequestState string
	Answer       mcp.ElicitationResponseAction
}

// calledServer asks for a third-party sign-in: an InputRequiredResult to a
// 2026-07-28 caller declaring URL mode elicitation, an auth_required tool
// error to any other. An accepted answer with its requestState runs the tool.
type calledServer struct {
	mu    sync.Mutex
	calls []calledCall
}

func (c *calledServer) Calls() []calledCall {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]calledCall(nil), c.calls...)
}

func (c *calledServer) start(t *testing.T) *mcpclient.Client {
	t.Helper()
	s := server.NewMCPServer("called", "test")
	s.AddTool(mcp.NewTool(calledTool, mcp.WithString(nameArg)), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		call := calledCall{RequestState: req.Params.RequestState, DeclaredURL: mcpgo.SupportsURL(ctx)}
		answer := server.ElicitationResponse(req.Params.InputResponses, calledKey)
		if answer != nil {
			call.Answer = answer.Action
		}
		c.mu.Lock()
		c.calls = append(c.calls, call)
		c.mu.Unlock()
		switch {
		case answer != nil && req.Params.RequestState == calledState && answer.Action == mcp.ElicitationResponseActionAccept:
			return mcp.NewToolResultText("found " + req.GetString(nameArg, "")), nil
		case answer != nil:
			return mcp.NewToolResultError("the sign-in was not accepted"), nil
		case call.DeclaredURL:
			return server.NewInputRequestBuilder(calledState).Elicit(calledKey, mcp.ElicitationParams{
				Mode: mcp.ElicitationModeURL, Message: "Sign in to GitHub for the called server.", URL: calledSignIn,
			}).ToolResult(), nil
		default:
			return mcp.NewToolResultError("auth_required: sign in at " + calledSignIn), nil
		}
	})
	srv := httptest.NewServer(server.NewStreamableHTTPServer(s))
	t.Cleanup(srv.Close)
	return caller{protocol: mcp.LATEST_PROTOCOL_VERSION}.connect(t, srv.URL+"/mcp")
}

type userKey struct{}

func userFrom(ctx context.Context) (user, bool) {
	u, ok := ctx.Value(userKey{}).(user)
	return u, ok
}

// relayServer serves relayTool, which looks the name up on the called
// server; bestEffortTool, which ignores a failed lookup; ownTool, which
// elicits a sign-in of its own; and goErrorTool, which answers with the Go
// error its error argument names. The caller is the person the X-User header
// names; without it there is no validated caller.
func relayServer(t *testing.T, called *mcpclient.Client, e *mcpgo.Elicitor[user]) string {
	t.Helper()
	lookup := func(ctx context.Context, name string) (*mcp.CallToolResult, error) {
		req := mcp.CallToolRequest{}
		req.Params.Name = calledTool
		req.Params.Arguments = map[string]any{nameArg: name}
		return mcpgo.RelayCall(ctx, req, called.CallTool)
	}
	s := server.NewMCPServer("relay", "test", server.WithToolHandlerMiddleware(mcpgo.RelayMiddleware(e, userFrom)))
	s.AddTool(mcp.NewTool(relayTool, mcp.WithString(nameArg)), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		res, err := lookup(ctx, req.GetString(nameArg, ""))
		if err != nil {
			return mcp.NewToolResultError("lookup: " + err.Error()), nil
		}
		return res, nil
	})
	s.AddTool(mcp.NewTool(bestEffortTool), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		_, _ = lookup(ctx, "x")
		pending := "none"
		if err := mcpgo.PendingInput(ctx); err != nil {
			pending = err.Error()
		}
		return mcp.NewToolResultText("pending: " + pending), nil
	})
	s.AddTool(mcp.NewTool(goErrorTool, mcp.WithString(errorArg)), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		switch req.GetString(errorArg, "") {
		case "unrelated":
			_, _ = lookup(ctx, "go")
			return nil, errors.New("backend unavailable")
		case "unrecorded":
			return nil, fmt.Errorf("cached: %w", urlelicitation.ErrURLElicitationRequired)
		}
		res, err := lookup(ctx, "go")
		if err != nil {
			return nil, fmt.Errorf("lookup: %w", err)
		}
		return res, nil
	})
	s.AddTool(mcp.NewTool(ownTool), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		who, _ := userFrom(ctx)
		answer, err := e.Result(ctx, req, who)
		if err != nil {
			return nil, err
		}
		if answer != nil {
			return mcp.NewToolResultText("own answer: " + string(answer.Action)), nil
		}
		return e.Elicit(ctx, req, who, signIn, nil)
	})
	h := server.NewStreamableHTTPServer(s)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if subject := r.Header.Get("X-User"); subject != "" {
			r = r.WithContext(context.WithValue(r.Context(), userKey{}, user{Issuer: issuer, Subject: subject}))
		}
		h.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/mcp"
}

type caller struct {
	user     string
	url      bool
	protocol string
}

func (c caller) connect(t *testing.T, endpoint string) *mcpclient.Client {
	t.Helper()
	tr, err := transport.NewStreamableHTTP(endpoint, transport.WithHTTPHeaders(map[string]string{"X-User": c.user}))
	require.NoError(t, err)
	opts := []mcpclient.ClientOption{mcpclient.WithManualInputRoundTrips(), mcpclient.WithDiscoverTimeout(-1)}
	if c.url {
		opts = append(opts, mcpclient.WithClientCapabilities(urlCap))
	}
	client := mcpclient.NewClient(tr, opts...)
	require.NoError(t, client.Start(t.Context()))
	t.Cleanup(func() { _ = client.Close() })
	init := mcp.InitializeRequest{}
	init.Params.ProtocolVersion = c.protocol
	init.Params.ClientInfo = mcp.Implementation{Name: "caller"}
	_, err = client.Initialize(t.Context(), init)
	require.NoError(t, err)
	return client
}

var (
	alicePerson = caller{user: aliceID, url: true, protocol: mcp.LATEST_PROTOCOL_VERSION}
	bobPerson   = caller{user: "bob", url: true, protocol: mcp.LATEST_PROTOCOL_VERSION}
)

func callTool(t *testing.T, c *mcpclient.Client, name string, args map[string]any, roundTrip mcp.MultiRoundTripParams) (*mcp.CallToolResult, error) {
	t.Helper()
	req := mcp.CallToolRequest{}
	req.Params.Name = name
	req.Params.Arguments = args
	req.Params.MultiRoundTripParams = roundTrip
	return c.CallTool(t.Context(), req)
}

// answerTo answers the only input request of res with action.
func answerTo(t *testing.T, res *mcp.CallToolResult, action mcp.ElicitationResponseAction) mcp.MultiRoundTripParams {
	t.Helper()
	require.True(t, res.NeedsInput())
	require.Len(t, res.InputRequests, 1)
	params := mcp.MultiRoundTripParams{RequestState: res.RequestState, InputResponses: mcp.InputResponses{}}
	for key := range res.InputRequests {
		params.InputResponses[key] = mcp.NewElicitationInputResponse(mcp.ElicitationResult{ElicitationResponse: mcp.ElicitationResponse{Action: action}})
	}
	return params
}

func textOf(res *mcp.CallToolResult) string {
	var out string
	for _, c := range res.Content {
		if t, ok := mcp.AsTextContent(c); ok {
			out += t.Text
		}
	}
	return out
}

var goArgs = map[string]any{nameArg: "go"}

func TestRelayRoundTrip(t *testing.T) {
	called := &calledServer{}
	endpoint := relayServer(t, called.start(t), elicitor(t, &fakeSealer{}))
	alice := alicePerson.connect(t, endpoint)

	res, err := callTool(t, alice, relayTool, goArgs, mcp.MultiRoundTripParams{})
	require.NoError(t, err)
	require.True(t, res.NeedsInput(), textOf(res))
	require.Len(t, res.InputRequests, 1)
	for _, in := range res.InputRequests {
		require.Equal(t, mcp.ElicitationModeURL, in.Elicitation.Mode)
		require.Equal(t, calledSignIn, in.Elicitation.URL)
		require.Equal(t, "Sign in to GitHub for the called server.", in.Elicitation.Message)
	}
	require.NotEmpty(t, res.RequestState)
	require.NotEqual(t, calledState, res.RequestState)
	accept := answerTo(t, res, mcp.ElicitationResponseActionAccept)

	t.Run("another user", func(t *testing.T) {
		_, err := callTool(t, bobPerson.connect(t, endpoint), relayTool, goArgs, accept)
		require.ErrorContains(t, err, "invalid requestState")
	})
	t.Run("different arguments", func(t *testing.T) {
		_, err := callTool(t, alice, relayTool, map[string]any{nameArg: "rust"}, accept)
		require.ErrorContains(t, err, "invalid requestState")
	})
	require.Len(t, called.Calls(), 1)

	res, err = callTool(t, alice, relayTool, goArgs, accept)
	require.NoError(t, err)
	require.False(t, res.IsError, textOf(res))
	require.Equal(t, "found go", textOf(res))

	calls := called.Calls()
	require.Len(t, calls, 2)
	require.True(t, calls[0].DeclaredURL)
	require.Empty(t, calls[0].RequestState)
	require.True(t, calls[1].DeclaredURL)
	require.Equal(t, calledState, calls[1].RequestState)
	require.Equal(t, mcp.ElicitationResponseActionAccept, calls[1].Answer)
}

func TestRelayNonAcceptRunsNothing(t *testing.T) {
	for _, action := range []mcp.ElicitationResponseAction{mcp.ElicitationResponseActionDecline, mcp.ElicitationResponseActionCancel} {
		t.Run(string(action), func(t *testing.T) {
			called := &calledServer{}
			alice := alicePerson.connect(t, relayServer(t, called.start(t), elicitor(t, &fakeSealer{})))
			res, err := callTool(t, alice, relayTool, goArgs, mcp.MultiRoundTripParams{})
			require.NoError(t, err)

			res, err = callTool(t, alice, relayTool, goArgs, answerTo(t, res, action))
			require.NoError(t, err)
			require.True(t, res.IsError)
			require.Equal(t, relayTool+" did not run: the URL mode elicitation a called server requested was answered with "+string(action)+".", textOf(res))
			require.Len(t, called.Calls(), 1)
		})
	}
}

func TestRelayRefusesRequestStateWithoutElicitorOrCaller(t *testing.T) {
	for name, tc := range map[string]struct {
		elicitor *mcpgo.Elicitor[user]
		person   caller
	}{
		"disabled":         {nil, alicePerson},
		"no caller":        {elicitor(t, &fakeSealer{}), caller{url: true, protocol: mcp.LATEST_PROTOCOL_VERSION}},
		"disabled, nobody": {nil, caller{url: true, protocol: mcp.LATEST_PROTOCOL_VERSION}},
	} {
		t.Run(name, func(t *testing.T) {
			called := &calledServer{}
			c := tc.person.connect(t, relayServer(t, called.start(t), tc.elicitor))

			_, err := callTool(t, c, relayTool, goArgs, mcp.MultiRoundTripParams{RequestState: "state"})
			require.ErrorContains(t, err, "invalid requestState")
			require.Empty(t, called.Calls())

			res, err := callTool(t, c, relayTool, goArgs, mcp.MultiRoundTripParams{})
			require.NoError(t, err)
			require.True(t, res.IsError)
			require.Contains(t, textOf(res), "auth_required: sign in at "+calledSignIn)
			calls := called.Calls()
			require.Len(t, calls, 1)
			require.False(t, calls[0].DeclaredURL)
		})
	}
}

func TestRelayLeavesCallersWithoutURLModeToTheCalledServer(t *testing.T) {
	called := &calledServer{}
	c := caller{user: aliceID, protocol: mcp.LATEST_PROTOCOL_VERSION}.connect(t, relayServer(t, called.start(t), elicitor(t, &fakeSealer{})))

	res, err := callTool(t, c, relayTool, goArgs, mcp.MultiRoundTripParams{})
	require.NoError(t, err)
	require.False(t, res.NeedsInput())
	require.Contains(t, textOf(res), "auth_required: sign in at "+calledSignIn)
	require.False(t, called.Calls()[0].DeclaredURL)
}

func TestRelayToLegacyCallerWithURLMode(t *testing.T) {
	called := &calledServer{}
	c := caller{user: aliceID, url: true, protocol: mcp.LATEST_LEGACY_PROTOCOL_VERSION}.connect(t, relayServer(t, called.start(t), elicitor(t, &fakeSealer{})))

	_, err := callTool(t, c, relayTool, goArgs, mcp.MultiRoundTripParams{})
	var required mcp.URLElicitationRequiredError
	require.ErrorAs(t, err, &required)
	require.Len(t, required.Elicitations, 1)
	require.Equal(t, calledSignIn, required.Elicitations[0].URL)
	require.True(t, called.Calls()[0].DeclaredURL)
}

func TestRelayRelaysAGoErrorWrappingErrURLElicitationRequired(t *testing.T) {
	called := &calledServer{}
	alice := alicePerson.connect(t, relayServer(t, called.start(t), elicitor(t, &fakeSealer{})))

	res, err := callTool(t, alice, goErrorTool, nil, mcp.MultiRoundTripParams{})
	require.NoError(t, err)
	require.True(t, res.NeedsInput(), textOf(res))
	for _, in := range res.InputRequests {
		require.Equal(t, calledSignIn, in.Elicitation.URL)
	}

	res, err = callTool(t, alice, goErrorTool, nil, answerTo(t, res, mcp.ElicitationResponseActionAccept))
	require.NoError(t, err)
	require.Equal(t, "found go", textOf(res))
	require.Len(t, called.Calls(), 2)
}

func TestRelayReturnsOtherGoErrorsAsIs(t *testing.T) {
	for name, want := range map[string]string{
		"unrelated":  "backend unavailable",
		"unrecorded": "cached: URL elicitation required",
	} {
		t.Run(name, func(t *testing.T) {
			called := &calledServer{}
			alice := alicePerson.connect(t, relayServer(t, called.start(t), elicitor(t, &fakeSealer{})))

			res, err := callTool(t, alice, goErrorTool, map[string]any{errorArg: name}, mcp.MultiRoundTripParams{})
			require.ErrorContains(t, err, want)
			require.Nil(t, res)
		})
	}
}

func TestRelayKeepsSuccessfulResults(t *testing.T) {
	called := &calledServer{}
	alice := alicePerson.connect(t, relayServer(t, called.start(t), elicitor(t, &fakeSealer{})))

	res, err := callTool(t, alice, bestEffortTool, nil, mcp.MultiRoundTripParams{})
	require.NoError(t, err)
	require.False(t, res.NeedsInput())
	require.False(t, res.IsError)
	require.Contains(t, textOf(res), "URL elicitation required; nothing was changed")
	require.NotContains(t, textOf(res), calledSignIn)
}

func TestRelayPassesOwnElicitationsThrough(t *testing.T) {
	called := &calledServer{}
	alice := alicePerson.connect(t, relayServer(t, called.start(t), elicitor(t, &fakeSealer{})))

	res, err := callTool(t, alice, ownTool, nil, mcp.MultiRoundTripParams{})
	require.NoError(t, err)
	require.Contains(t, res.InputRequests, signIn.Key)

	res, err = callTool(t, alice, ownTool, nil, answerTo(t, res, mcp.ElicitationResponseActionDecline))
	require.NoError(t, err)
	require.Equal(t, "own answer: decline", textOf(res))
	require.Empty(t, called.Calls())
}

// lockedBuffer is a log destination the server goroutines and the test share.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestRelayFailureIsLoggedAndFailsTheCall(t *testing.T) {
	logs := &lockedBuffer{}
	e := elicitor(t, &fakeSealer{sealError: errMissingClientID}, mcpgo.WithLogger(slog.New(slog.NewTextHandler(logs, nil))))
	called := &calledServer{}
	alice := alicePerson.connect(t, relayServer(t, called.start(t), e))

	res, err := callTool(t, alice, relayTool, goArgs, mcp.MultiRoundTripParams{})
	require.ErrorContains(t, err, errMissingClientID.Error())
	require.Nil(t, res)
	require.Contains(t, logs.String(), "URL elicitation relay failed")
	require.Contains(t, logs.String(), "tool="+relayTool)
}

func TestRelayCallOutsideTheMiddleware(t *testing.T) {
	req := mcp.CallToolRequest{}
	req.Params.Name = calledTool
	asks := func(ctx context.Context, got mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		require.Empty(t, got.Params.RequestState)
		return server.NewInputRequestBuilder(calledState).Elicit(calledKey, mcp.ElicitationParams{
			Mode: mcp.ElicitationModeURL, Message: "Sign in.", URL: calledSignIn,
		}).ToolResult(), nil
	}
	_, err := mcpgo.RelayCall(t.Context(), req, asks)
	require.ErrorIs(t, err, urlelicitation.ErrURLElicitationRequired)
	require.EqualError(t, err, "URL elicitation required: Sign in.")
	require.NotContains(t, err.Error(), calledSignIn)
	require.NoError(t, mcpgo.PendingInput(t.Context()))

	form := func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return server.NewInputRequestBuilder("").Elicit("k", mcp.ElicitationParams{Message: "name?"}).ToolResult(), nil
	}
	_, err = mcpgo.RelayCall(t.Context(), req, form)
	require.Error(t, err)
	require.NotErrorIs(t, err, urlelicitation.ErrURLElicitationRequired)
}

func TestRelayMiddlewareNeedsAUserFunction(t *testing.T) {
	require.Panics(t, func() { mcpgo.RelayMiddleware(elicitor(t, &fakeSealer{}), nil) })
	require.NotPanics(t, func() { mcpgo.RelayMiddleware[user](nil, nil) })
}

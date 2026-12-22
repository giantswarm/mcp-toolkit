package mcpgo_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	mcpclient "github.com/mark3labs/mcp-go/client"
	"github.com/mark3labs/mcp-go/client/transport"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
	"github.com/stretchr/testify/require"

	core "github.com/giantswarm/mcp-toolkit/internal/urlelicitation"
	"github.com/giantswarm/mcp-toolkit/urlelicitation/mcpgo"
)

// errConnect is a tool's error while the caller has not authorized the third
// party; askConnect turns it into the elicitation of its connect URL.
var errConnect = errors.New("authorization required")

func askConnect(err error) (string, string, bool) {
	if errors.Is(err, errConnect) {
		return signIn.Message, signIn.URL, true
	}
	return "", "", false
}

const connectTool = "read_source"

// connectHandler answers errConnect until the retry carries an accepted
// answer, and records that answer.
type connectHandler struct{ seen *mcpgo.Result }

func (h *connectHandler) handle(ctx context.Context, _ mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	answer, ok := mcpgo.ElicitationResultFromContext(ctx)
	if !ok {
		return nil, errConnect
	}
	h.seen = answer
	return mcp.NewToolResultText("read"), nil
}

func requiredMiddleware(t *testing.T, e *mcpgo.Elicitor[user]) server.ToolHandlerMiddleware {
	t.Helper()
	return mcpgo.URLElicitationRequiredMiddleware(e, signIn.Key, userFrom, askConnect)
}

func withUser(ctx context.Context, u user) context.Context {
	return context.WithValue(ctx, userKey{}, u)
}

func TestURLElicitationRequiredModernRoundTrip(t *testing.T) {
	h := &connectHandler{}
	handle := requiredMiddleware(t, elicitor(t, &fakeSealer{}))(h.handle)
	ctx := withUser(modern(t, urlCap), alice)
	req := call(connectTool, argsA)

	res, err := handle(ctx, req)
	require.NoError(t, err)
	require.True(t, res.NeedsInput())
	require.Equal(t, signIn.URL, res.InputRequests[signIn.Key].Elicitation.URL)

	res, err = handle(ctx, retry(req, res, signIn.Key, mcp.ElicitationResponseActionAccept))
	require.NoError(t, err)
	require.False(t, res.IsError)
	require.NotNil(t, h.seen)
	require.Equal(t, signIn.Key, h.seen.Key)
	require.Equal(t, mcp.ElicitationResponseActionAccept, h.seen.Action)
}

func TestURLElicitationRequiredNotAcceptedRunsNothing(t *testing.T) {
	for _, action := range []mcp.ElicitationResponseAction{mcp.ElicitationResponseActionDecline, mcp.ElicitationResponseActionCancel} {
		t.Run(string(action), func(t *testing.T) {
			ran := false
			sealer := &fakeSealer{}
			handle := requiredMiddleware(t, elicitor(t, sealer))(func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				ran = true
				return nil, errConnect
			})
			ctx := withUser(modern(t, urlCap), alice)
			req := call(connectTool, argsA)
			first, err := handle(ctx, req)
			require.NoError(t, err)
			ran = false

			for _, lapsed := range []bool{false, true} {
				sealer.lapsed = lapsed
				res, err := handle(ctx, retry(req, first, signIn.Key, action))
				require.NoError(t, err)
				require.True(t, res.IsError)
				require.Contains(t, textOf(res), "Do not retry unless the person asks to")
				require.False(t, ran, "lapsed: %v", lapsed)
			}
		})
	}
}

func TestURLElicitationRequiredWithoutURLModeLeavesTheURLOut(t *testing.T) {
	handle := requiredMiddleware(t, elicitor(t, &fakeSealer{}))((&connectHandler{}).handle)

	res, err := handle(withUser(modern(t, mcp.ClientCapabilities{}), alice), call(connectTool, argsA))
	require.NoError(t, err)
	require.True(t, res.IsError)
	require.NotContains(t, textOf(res), signIn.URL)
}

func TestURLElicitationRequiredKeepsTheURLOutOfAFailedElicitation(t *testing.T) {
	logs := &bytes.Buffer{}
	sealError := errors.New("cannot seal state for " + signIn.URL)
	e := elicitor(t, &fakeSealer{sealError: sealError}, mcpgo.WithLogger(slog.New(slog.NewTextHandler(logs, nil))))
	handle := requiredMiddleware(t, e)((&connectHandler{}).handle)

	res, err := handle(withUser(modern(t, urlCap), alice), call(connectTool, argsA))
	require.NoError(t, err)
	require.True(t, res.IsError)
	require.NotContains(t, textOf(res), signIn.URL)
	require.Contains(t, logs.String(), signIn.URL)
}

func TestURLElicitationRequiredPassesOtherAnswersThrough(t *testing.T) {
	other := errors.New("GitHub is down")
	for name, test := range map[string]struct {
		ctx  context.Context
		next server.ToolHandlerFunc
		want error
	}{
		"another error": {
			ctx:  withUser(modern(t, urlCap), alice),
			next: func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error) { return nil, other },
			want: other,
		},
		"no caller": {
			ctx:  modern(t, urlCap),
			next: func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error) { return nil, errConnect },
			want: errConnect,
		},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := requiredMiddleware(t, elicitor(t, &fakeSealer{}))(test.next)(test.ctx, call(connectTool, argsA))
			require.ErrorIs(t, err, test.want)
		})
	}
}

func TestURLElicitationRequiredRefusesAnotherCallersState(t *testing.T) {
	handle := requiredMiddleware(t, elicitor(t, &fakeSealer{}))((&connectHandler{}).handle)
	req := call(connectTool, argsA)
	first, err := handle(withUser(modern(t, urlCap), alice), req)
	require.NoError(t, err)

	_, err = handle(withUser(modern(t, urlCap), bob), retry(req, first, signIn.Key, mcp.ElicitationResponseActionAccept))
	require.Error(t, err)
}

func TestURLElicitationRequiredMiddlewareNeedsItsFunctions(t *testing.T) {
	e := elicitor(t, &fakeSealer{})
	require.Panics(t, func() { mcpgo.URLElicitationRequiredMiddleware(e, signIn.Key, nil, askConnect) })
	require.Panics(t, func() { mcpgo.URLElicitationRequiredMiddleware(e, signIn.Key, userFrom, nil) })
	require.Panics(t, func() { mcpgo.URLElicitationRequiredMiddleware(e, core.RelayKey, userFrom, askConnect) })
	require.NotPanics(t, func() { mcpgo.URLElicitationRequiredMiddleware[user](nil, "", nil, nil) })
}

func TestURLElicitationRequiredLeavesOtherAnswersToTheirHandler(t *testing.T) {
	e := elicitor(t, &fakeSealer{})
	params := signIn
	params.Key = "other-authorization"
	ctx := withUser(modern(t, urlCap), alice)
	req := call(connectTool, argsA)
	first, err := e.Elicit(ctx, req, alice, params, nil)
	require.NoError(t, err)
	for _, action := range []mcp.ElicitationResponseAction{mcp.ElicitationResponseActionAccept, mcp.ElicitationResponseActionDecline} {
		t.Run(string(action), func(t *testing.T) {
			handled := false
			handle := requiredMiddleware(t, e)(func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				handled = true
				_, ok := mcpgo.ElicitationResultFromContext(ctx)
				require.False(t, ok)
				answer, err := e.Result(ctx, req, alice)
				require.NoError(t, err)
				require.Equal(t, action, answer.Action)
				return mcp.NewToolResultText("handled"), nil
			})
			result, err := handle(ctx, retry(req, first, params.Key, action))
			require.NoError(t, err)
			require.False(t, result.IsError)
			require.True(t, handled)
		})
	}
}

// connectServer serves connectTool behind the middleware over streamable
// HTTP, the caller named by X-User, with opts.
func connectServer(t *testing.T, opts ...server.StreamableHTTPOption) string {
	t.Helper()
	e := elicitor(t, &fakeSealer{})
	s := server.NewMCPServer("connect", "1", server.WithToolHandlerMiddleware(mcpgo.URLElicitationRequiredMiddleware(e, signIn.Key, userFrom, askConnect)))
	s.AddTool(mcp.NewTool(connectTool), (&connectHandler{}).handle)
	h := server.NewStreamableHTTPServer(s, opts...)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if subject := r.Header.Get("X-User"); subject != "" {
			r = r.WithContext(withUser(r.Context(), user{Issuer: issuer, Subject: subject}))
		}
		h.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/mcp"
}

func TestURLElicitationRequiredModernHTTPRoundTrip(t *testing.T) {
	client := alicePerson.connect(t, connectServer(t, mcpgo.CallerBoundLegacySessionOptions(authorizationContextOf, time.Hour)...))
	first, err := callTool(t, client, connectTool, nil, mcp.MultiRoundTripParams{})
	require.NoError(t, err)
	require.Equal(t, signIn.URL, first.InputRequests[signIn.Key].Elicitation.URL)
	result, err := callTool(t, client, connectTool, nil, answerTo(t, first, mcp.ElicitationResponseActionAccept))
	require.NoError(t, err)
	require.False(t, result.NeedsInput())
	require.Equal(t, "read", textOf(result))
}

func authorizationContextOf(ctx context.Context) (string, bool) {
	u, ok := userFrom(ctx)
	if !ok {
		return "", false
	}
	return u.Issuer + " " + u.Subject, true
}

var legacyAlice = caller{user: aliceID, url: true, protocol: mcp.LATEST_LEGACY_PROTOCOL_VERSION}

func TestCallerBoundSessionsLetALegacyCallerSeeTheURL(t *testing.T) {
	t.Run("stateless server", func(t *testing.T) {
		c := legacyAlice.connect(t, connectServer(t, server.WithStateLess(true)))
		res, err := callTool(t, c, connectTool, nil, mcp.MultiRoundTripParams{})
		require.NoError(t, err)
		require.True(t, res.IsError, "a stateless server cannot see the capabilities declared at initialize")
		require.NotContains(t, textOf(res), signIn.URL)
	})
	t.Run("caller-bound sessions", func(t *testing.T) {
		c := legacyAlice.connect(t, connectServer(t, mcpgo.CallerBoundLegacySessionOptions(authorizationContextOf, time.Hour)...))
		_, err := callTool(t, c, connectTool, nil, mcp.MultiRoundTripParams{})
		var required mcp.URLElicitationRequiredError
		require.ErrorAs(t, err, &required)
		require.Len(t, required.Elicitations, 1)
		require.Equal(t, signIn.URL, required.Elicitations[0].URL)
	})
}

func TestCallerBoundSessionsRefuseAnotherCaller(t *testing.T) {
	endpoint := connectServer(t, mcpgo.CallerBoundLegacySessionOptions(authorizationContextOf, time.Hour)...)
	tr, err := transport.NewStreamableHTTP(endpoint, transport.WithHTTPHeaders(map[string]string{"X-User": aliceID}))
	require.NoError(t, err)
	c := mcpclient.NewClient(tr, mcpclient.WithClientCapabilities(urlCap), mcpclient.WithDiscoverTimeout(-1))
	require.NoError(t, c.Start(t.Context()))
	t.Cleanup(func() { _ = c.Close() })
	init := mcp.InitializeRequest{}
	init.Params.ProtocolVersion = mcp.LATEST_LEGACY_PROTOCOL_VERSION
	init.Params.ClientInfo = mcp.Implementation{Name: "caller"}
	_, err = c.Initialize(t.Context(), init)
	require.NoError(t, err)
	session := tr.GetSessionId()
	require.NotEmpty(t, session)

	post := func(subject string) int {
		body := `{"jsonrpc":"2.0","id":7,"method":"tools/list"}`
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, endpoint, strings.NewReader(body))
		require.NoError(t, err)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		req.Header.Set("Mcp-Session-Id", session)
		req.Header.Set("MCP-Protocol-Version", mcp.LATEST_LEGACY_PROTOCOL_VERSION)
		req.Header.Set("X-User", subject)
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		_ = resp.Body.Close()
		return resp.StatusCode
	}
	require.Equal(t, http.StatusOK, post(aliceID))
	require.Equal(t, http.StatusNotFound, post("bob"))
	require.Equal(t, http.StatusNotFound, post(""), "an anonymous caller cannot use a person's session")
}

func TestCallerBoundSessionsNeedAnOwner(t *testing.T) {
	require.Panics(t, func() { mcpgo.CallerBoundLegacySessionOptions(nil, time.Hour) })
	require.Panics(t, func() { mcpgo.CallerBoundLegacySessionOptions(authorizationContextOf, 0) })
}

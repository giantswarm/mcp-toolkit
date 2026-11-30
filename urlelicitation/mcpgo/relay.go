package mcpgo

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"

	"github.com/mark3labs/mcp-go/client"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

// relayKey is the inputRequests key a relayed elicitation is sent under.
const relayKey = "relayed_url"

// ErrURLInputRequired is a call made with [RelayCall] that the called server
// answered with a URL elicitation. The error text names the URL, so a caller
// that cannot answer elicitations can open it and retry.
var ErrURLInputRequired = errors.New("URL input required")

// RelayMiddleware relays URL elicitations from servers a tool calls with
// [RelayCall] to the tool's caller, and the caller's answers back. user
// returns the validated caller that requestState is sealed for, and false
// when there is none.
//
// A call carrying requestState is refused as invalid params when e is nil
// or user returns false; any other such call runs the tool as is. Otherwise:
//
//   - A retry that answers a relayed elicitation with decline or cancel does
//     not run the tool: the caller gets a tool error.
//   - A retry that accepts it sends the answer and the called server's
//     requestState with the tool's next [RelayCall] to the call that asked.
//   - When the caller declared URL mode elicitation or answers a relayed
//     one, RelayCall declares URL mode elicitation to the called server and
//     records the first URL elicitation it answers with. If the tool then
//     returns an error result, or a Go error wrapping [ErrURLInputRequired],
//     the caller gets that elicitation in its place. Any other Go error from
//     the tool is returned as is.
//
// Retries of the tool's own elicitations pass through to the tool. A tool
// with effects calls [PendingInput] before them, so that a retry does not repeat
// them. A nil user function with a non-nil e panics.
func RelayMiddleware[U any](e *Elicitor[U], user func(context.Context) (U, bool)) server.ToolHandlerMiddleware {
	if e != nil && user == nil {
		panic("urlelicitation: RelayMiddleware needs a user function")
	}
	return func(next server.ToolHandlerFunc) server.ToolHandlerFunc {
		return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			if e == nil {
				return refuseState(ctx, req, next, "URL elicitation is disabled")
			}
			who, ok := user(ctx)
			if !ok || isNil(who) {
				return refuseState(ctx, req, next, "no validated caller")
			}
			return e.serve(ctx, req, who, next)
		}
	}
}

func refuseState(ctx context.Context, req mcp.CallToolRequest, next server.ToolHandlerFunc, reason string) (*mcp.CallToolResult, error) {
	if req.Params.RequestState != "" {
		return nil, invalidParams(fmt.Errorf("%w: %s", ErrInvalidRequestState, reason))
	}
	return next(ctx, req)
}

func (e *Elicitor[U]) serve(ctx context.Context, req mcp.CallToolRequest, who U, next server.ToolHandlerFunc) (*mcp.CallToolResult, error) {
	answer, err := e.Result(ctx, req, who)
	if err != nil {
		return nil, err
	}
	var retry *relayRetry
	if answer != nil && answer.Key == relayKey {
		if retry, err = answer.relayRetry(); err != nil {
			return nil, err
		}
		if retry.action != mcp.ElicitationResponseActionAccept {
			return mcp.NewToolResultError(fmt.Sprintf("%s did not run: the URL interaction a called server requested was answered with %s.", req.Params.Name, retry.action)), nil
		}
	}
	if retry == nil && !SupportsURL(ctx) {
		return next(ctx, req)
	}
	r := &relay{retry: retry}
	res, err := next(context.WithValue(ctx, relayContextKey{}, r), req)
	p := r.pending()
	if p == nil || !needsRelay(res, err) {
		return res, err
	}
	relayed, err := e.relay(ctx, req, who, p.target, p.relayed)
	if err != nil && !errors.As(err, new(mcp.URLElicitationRequiredError)) {
		e.log.WarnContext(ctx, "URL elicitation relay failed", "tool", req.Params.Name, "error", err)
		return nil, err
	}
	return relayed, err
}

// needsRelay reports whether the tool gave up on a call that needs input: it
// returned an error result, or a Go error wrapping [ErrURLInputRequired].
func needsRelay(res *mcp.CallToolResult, err error) bool {
	if err != nil {
		return errors.Is(err, ErrURLInputRequired)
	}
	return res != nil && res.IsError
}

// RelayCall makes a tools/call to another server with call, such as an mcp-go
// client's CallTool. Under [RelayMiddleware] it declares URL mode elicitation
// to the called server, sends the caller's answer on the retry of the call
// that asked, and records a URL elicitation the called server answers with.
// A result that needs input is returned as an error wrapping
// [ErrURLInputRequired]; others are returned as call returns them.
func RelayCall(ctx context.Context, req mcp.CallToolRequest, call func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error)) (*mcp.CallToolResult, error) {
	r, _ := ctx.Value(relayContextKey{}).(*relay)
	var target string
	if r != nil {
		var err error
		if target, err = RequestBinding(req); err != nil {
			return nil, err
		}
		ctx = client.WithRequestClientCapabilities(ctx, urlCapability)
		if params, ok := r.answer(target); ok {
			req.Params.MultiRoundTripParams = params
		}
	}
	res, err := call(ctx, req)
	if err != nil || res == nil || !res.NeedsInput() {
		return res, err
	}
	relayed, err := fromInputRequired(res)
	if err != nil {
		return nil, err
	}
	if r != nil {
		r.record(target, relayed)
	}
	return nil, fmt.Errorf("%w: %s Open %s and then retry", ErrURLInputRequired, relayed.message, relayed.url)
}

// PendingInput returns an error wrapping [ErrURLInputRequired] when a call
// made with [RelayCall] on ctx recorded a URL elicitation for the caller, and nil
// otherwise. A tool calls it before effects, so the caller completes the URL
// interaction first.
func PendingInput(ctx context.Context) error {
	r, _ := ctx.Value(relayContextKey{}).(*relay)
	if r == nil {
		return nil
	}
	p := r.pending()
	if p == nil {
		return nil
	}
	return fmt.Errorf("%w; nothing was changed, complete the URL interaction before retrying: %s Open %s", ErrURLInputRequired, p.relayed.message, p.relayed.url)
}

// urlCapability is what RelayCall declares to the called server under
// RelayMiddleware.
var urlCapability = mcp.ClientCapabilities{Elicitation: &mcp.ElicitationCapability{URL: &struct{}{}}}

type relayContextKey struct{}

// relay records the first URL elicitation of one tool invocation and sends
// the caller's answer only to the call that asked, once.
type relay struct {
	mu       sync.Mutex
	retry    *relayRetry
	answered bool
	first    *pendingElicitation
}

type pendingElicitation struct {
	target  string
	relayed *relayed
}

func (r *relay) pending() *pendingElicitation {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.first
}

func (r *relay) answer(target string) (mcp.MultiRoundTripParams, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.retry == nil || r.answered || r.retry.target != target {
		return mcp.MultiRoundTripParams{}, false
	}
	r.answered = true
	return r.retry.params, true
}

func (r *relay) record(target string, e *relayed) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.first == nil {
		r.first = &pendingElicitation{target: target, relayed: e}
	}
}

// relayed is a URL elicitation a called server sent, and what that server
// needs back on the retry.
type relayed struct {
	key          string
	message      string
	url          string
	requestState string
}

// fromInputRequired reads the URL elicitation of a tools/call result that
// needs input. It returns an error for one that asks for anything but
// exactly one URL elicitation with an https URL.
func fromInputRequired(res *mcp.CallToolResult) (*relayed, error) {
	if len(res.InputRequests) != 1 {
		return nil, fmt.Errorf("urlelicitation: the called server asks for %d inputs, want one URL elicitation", len(res.InputRequests))
	}
	var key string
	var input mcp.InputRequest
	for k, in := range res.InputRequests {
		key, input = k, in
	}
	e := input.Elicitation
	if input.Method != mcp.MethodElicitationCreate || e == nil || e.Mode != mcp.ElicitationModeURL {
		return nil, fmt.Errorf("urlelicitation: the called server asks for %s, want a URL elicitation", input.Method)
	}
	if err := validateURL(e.URL); err != nil {
		return nil, err
	}
	return &relayed{key: key, message: e.Message, url: e.URL, requestState: res.RequestState}, nil
}

type relayState struct {
	Target       string `json:"t"`
	Key          string `json:"k"`
	RequestState string `json:"s,omitempty"`
}

// relay asks the tool's caller to open r's URL. target names the called
// server's call, so the retry goes back to it; the state carrying it and r's
// requestState is sealed for the caller and this request. Relay only
// third-party sign-ins: a called server's sign-in to itself is MCP
// authorization, not URL elicitation.
func (e *Elicitor[U]) relay(ctx context.Context, req mcp.CallToolRequest, who U, target string, r *relayed) (*mcp.CallToolResult, error) {
	state, err := json.Marshal(relayState{Target: target, Key: r.key, RequestState: r.requestState})
	if err != nil {
		return nil, fmt.Errorf("urlelicitation: relay state: %w", err)
	}
	return e.elicit(ctx, req, who, URLParams{Key: relayKey, Message: r.message, URL: r.url}, state)
}

// relayRetry is the caller's answer to a relayed elicitation, as the called
// server expects it on the retry.
type relayRetry struct {
	target string
	action mcp.ElicitationResponseAction
	params mcp.MultiRoundTripParams
}

// relayRetry turns the result of a relayed elicitation into the retry of the
// called server's call.
func (r *Result) relayRetry() (*relayRetry, error) {
	var state relayState
	if err := json.Unmarshal(r.State, &state); err != nil || state.Target == "" || state.Key == "" {
		return nil, invalidParams(fmt.Errorf("%w: relay state", ErrInvalidRequestState))
	}
	return &relayRetry{
		target: state.Target,
		action: r.Action,
		params: mcp.MultiRoundTripParams{
			InputResponses: mcp.InputResponses{state.Key: mcp.NewElicitationInputResponse(mcp.ElicitationResult{
				ElicitationResponse: mcp.ElicitationResponse{Action: r.Action},
			})},
			RequestState: state.RequestState,
		},
	}, nil
}

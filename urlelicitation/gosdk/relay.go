package gosdk

import (
	"context"
	"errors"
	"fmt"
	"maps"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	core "github.com/giantswarm/mcp-toolkit/internal/urlelicitation"
	"github.com/giantswarm/mcp-toolkit/urlelicitation"
)

// RelayHandler wraps tool handlers to relay URL elicitations from servers a
// tool calls with [RelayCall] to the tool's caller, and the caller's answers
// back. user returns the validated caller that requestState is sealed for,
// and false when there is none.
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
//     returns an error result, or a Go error wrapping
//     [urlelicitation.ErrURLElicitationRequired], the caller gets that elicitation
//     in its place. Any other Go error from the tool is returned as is.
//
// Retries of the tool's own elicitations pass through to the tool. A tool
// with effects calls [PendingInput] before them, so that a retry does not
// repeat them. A nil user function with a non-nil e panics.
func RelayHandler[U any](e *Elicitor[U], user func(context.Context) (U, bool)) func(mcp.ToolHandler) mcp.ToolHandler {
	if e != nil && user == nil {
		panic("urlelicitation: RelayHandler needs a user function")
	}
	return func(next mcp.ToolHandler) mcp.ToolHandler {
		return func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			if e == nil {
				return refuseState(ctx, req, next, "URL elicitation is disabled")
			}
			who, ok := user(ctx)
			if !ok || core.IsNil(who) {
				return refuseState(ctx, req, next, "no validated caller")
			}
			res, err := e.serve(ctx, req, who, next)
			return res, protocolError(err)
		}
	}
}

func refuseState(ctx context.Context, req *mcp.CallToolRequest, next mcp.ToolHandler, reason string) (*mcp.CallToolResult, error) {
	if req.Params != nil && req.Params.RequestState != "" {
		return nil, protocolError(core.RefusedState(reason))
	}
	return next(ctx, req)
}

func (e *Elicitor[U]) serve(ctx context.Context, req *mcp.CallToolRequest, who U, next mcp.ToolHandler) (*mcp.CallToolResult, error) {
	answer, err := e.result(req, who)
	if err != nil {
		return nil, err
	}
	s := core.Server[*mcp.CallToolResult]{
		Tool:        req.Params.Name,
		SupportsURL: SupportsURL(req),
		Next:        func(ctx context.Context) (*mcp.CallToolResult, error) { return next(ctx, req) },
		IsError:     func(res *mcp.CallToolResult) bool { return res != nil && res.IsError },
		ToolError:   toolError,
		Elicit: func(p urlelicitation.URLParams, state []byte) (*mcp.CallToolResult, error) {
			return e.elicit(req, who, p, state)
		},
		URLElicitationRequired: urlElicitationRequired,
	}
	if answer != nil {
		s.Answer = &core.Answer{Key: answer.Key, Action: answer.Action, State: answer.State}
	}
	return core.Serve(ctx, e.core, s)
}

func urlElicitationRequired(err error) bool {
	wire, ok := errors.AsType[*jsonrpc.Error](err)
	return ok && wire.Code == mcp.CodeURLElicitationRequired
}

// RelayCall makes a tools/call to another server with call, such as a
// ClientSession's CallTool. Under [RelayHandler] it declares URL mode
// elicitation to the called server in the request's _meta, sends the caller's
// answer on the retry of the call that asked, and records a URL elicitation
// the called server answers with. A result that needs input is returned as an
// error wrapping [urlelicitation.ErrURLElicitationRequired]; others are returned as
// call returns them. Under the relay, call gets a copy of params.
//
// The client must disable the SDK's own multi round-trip handling with
// ClientOptions.MultiRoundTrip, so that an input required result reaches
// RelayCall instead of the client's handlers.
func RelayCall(ctx context.Context, params *mcp.CallToolParams, call func(context.Context, *mcp.CallToolParams) (*mcp.CallToolResult, error)) (*mcp.CallToolResult, error) {
	if params == nil {
		params = &mcp.CallToolParams{}
	}
	return core.Call(ctx, core.Client[*mcp.CallToolResult]{
		Target: func() (string, error) { return core.Binding(params.Name, params.Arguments) },
		Call: func(ctx context.Context, relayed bool, retry *core.Retry) (*mcp.CallToolResult, error) {
			if !relayed {
				return call(ctx, params)
			}
			out := *params
			out.Meta = maps.Clone(params.Meta)
			if out.Meta == nil {
				out.Meta = mcp.Meta{}
			}
			out.Meta[mcp.MetaKeyClientCapabilities] = urlCapability()
			if retry != nil {
				out.InputResponses = mcp.InputResponseMap{retry.Key: &mcp.ElicitResult{Action: retry.Action}}
				out.RequestState = retry.RequestState
			}
			return call(ctx, &out)
		},
		Relayed: fromInputRequired,
	})
}

// PendingInput returns an error wrapping [urlelicitation.ErrURLElicitationRequired]
// when a call made with [RelayCall] on ctx recorded a URL elicitation for the
// caller, and nil otherwise. A tool calls it before effects, so the caller
// completes the URL mode elicitation first.
func PendingInput(ctx context.Context) error { return core.PendingInput(ctx) }

// urlCapability is the client capabilities RelayCall declares to the called
// server under RelayHandler, in their wire form.
func urlCapability() map[string]any {
	return map[string]any{"elicitation": map[string]any{modeURL: map[string]any{}}}
}

// fromInputRequired reads the URL elicitation of a tools/call result that
// needs input, and returns nil for a result that does not.
func fromInputRequired(res *mcp.CallToolResult) (*core.Relayed, error) {
	if res == nil || !res.NeedsInput() {
		return nil, nil
	}
	return core.ReadRelayed(res.InputRequests, func(in mcp.InputRequest) core.Input {
		e, ok := in.(*mcp.ElicitParams)
		if !ok || e == nil || e.Mode != modeURL {
			return core.Input{Kind: fmt.Sprintf("%T", in)}
		}
		return core.Input{Kind: "elicitation/create", URL: true, Message: e.Message, Link: e.URL}
	}, res.RequestState)
}

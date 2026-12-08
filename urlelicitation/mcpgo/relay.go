package mcpgo

import (
	"context"
	"errors"

	"github.com/mark3labs/mcp-go/client"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	core "github.com/giantswarm/mcp-toolkit/internal/urlelicitation"
	"github.com/giantswarm/mcp-toolkit/urlelicitation"
)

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
//     returns an error result, or a Go error wrapping
//     [urlelicitation.ErrURLElicitationRequired], the caller gets that elicitation
//     in its place. Any other Go error from the tool is returned as is.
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
			if !ok || core.IsNil(who) {
				return refuseState(ctx, req, next, "no validated caller")
			}
			res, err := e.serve(ctx, req, who, next)
			return res, protocolError(err)
		}
	}
}

func refuseState(ctx context.Context, req mcp.CallToolRequest, next server.ToolHandlerFunc, reason string) (*mcp.CallToolResult, error) {
	if req.Params.RequestState != "" {
		return nil, protocolError(core.RefusedState(reason))
	}
	return next(ctx, req)
}

func (e *Elicitor[U]) serve(ctx context.Context, req mcp.CallToolRequest, who U, next server.ToolHandlerFunc) (*mcp.CallToolResult, error) {
	answer, err := e.result(req, who)
	if err != nil {
		return nil, err
	}
	s := core.Server[*mcp.CallToolResult]{
		Tool:        req.Params.Name,
		SupportsURL: SupportsURL(ctx),
		Next:        func(ctx context.Context) (*mcp.CallToolResult, error) { return next(ctx, req) },
		IsError:     func(res *mcp.CallToolResult) bool { return res != nil && res.IsError },
		ToolError:   func(message string) *mcp.CallToolResult { return mcp.NewToolResultError(message) },
		Elicit: func(p urlelicitation.URLParams, state []byte) (*mcp.CallToolResult, error) {
			return e.elicit(ctx, req, who, p, state)
		},
		URLElicitationRequired: func(err error) bool { return errors.As(err, new(mcp.URLElicitationRequiredError)) },
	}
	if answer != nil {
		s.Answer = &core.Answer{Key: answer.Key, Action: string(answer.Action), State: answer.State}
	}
	return core.Serve(ctx, e.core, s)
}

// RelayCall makes a tools/call to another server with call, such as an mcp-go
// client's CallTool. Under [RelayMiddleware] it declares URL mode elicitation
// to the called server, sends the caller's answer on the retry of the call
// that asked, and records a URL elicitation the called server answers with.
// A result that needs input is returned as an error wrapping
// [urlelicitation.ErrURLElicitationRequired]; others are returned as call returns them.
func RelayCall(ctx context.Context, req mcp.CallToolRequest, call func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error)) (*mcp.CallToolResult, error) {
	return core.Call(ctx, core.Client[*mcp.CallToolResult]{
		Target: func() (string, error) { return RequestBinding(req) },
		Call: func(ctx context.Context, relayed bool, retry *core.Retry) (*mcp.CallToolResult, error) {
			if relayed {
				ctx = client.WithRequestClientCapabilities(ctx, urlCapability)
			}
			if retry != nil {
				req.Params.MultiRoundTripParams = mcp.MultiRoundTripParams{
					InputResponses: mcp.InputResponses{retry.Key: mcp.NewElicitationInputResponse(mcp.ElicitationResult{
						ElicitationResponse: mcp.ElicitationResponse{Action: mcp.ElicitationResponseAction(retry.Action)},
					})},
					RequestState: retry.RequestState,
				}
			}
			return call(ctx, req)
		},
		Relayed: fromInputRequired,
	})
}

// PendingInput returns an error wrapping [urlelicitation.ErrURLElicitationRequired]
// when a call made with [RelayCall] on ctx recorded a URL elicitation for the
// caller, and nil otherwise. A tool calls it before effects, so the caller
// completes the URL mode elicitation first.
func PendingInput(ctx context.Context) error { return core.PendingInput(ctx) }

// urlCapability is what RelayCall declares to the called server under
// RelayMiddleware.
var urlCapability = mcp.ClientCapabilities{Elicitation: &mcp.ElicitationCapability{URL: &struct{}{}}}

// fromInputRequired reads the URL elicitation of a tools/call result that
// needs input, and returns nil for a result that does not.
func fromInputRequired(res *mcp.CallToolResult) (*core.Relayed, error) {
	if res == nil || !res.NeedsInput() {
		return nil, nil
	}
	return core.ReadRelayed(res.InputRequests, func(in mcp.InputRequest) core.Input {
		e := in.Elicitation
		if in.Method != mcp.MethodElicitationCreate || e == nil || e.Mode != mcp.ElicitationModeURL {
			return core.Input{Kind: string(in.Method)}
		}
		return core.Input{Kind: string(in.Method), URL: true, Message: e.Message, Link: e.URL}
	}, res.RequestState)
}

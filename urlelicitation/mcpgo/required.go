package mcpgo

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	core "github.com/giantswarm/mcp-toolkit/internal/urlelicitation"
	"github.com/giantswarm/mcp-toolkit/urlelicitation"
)

// URLElicitationRequiredMiddleware asks a tool's caller to open a URL when the
// tool cannot go on without an out-of-band interaction, such as a
// third-party authorization the server holds for the caller. inputKey names
// the request in inputRequests and scopes the retry to this middleware.
// caller returns the validated caller and false when there is none.
// urlForError returns the message and URL for a recognized tool error.
//
// With a caller:
//
//   - A 2026-07-28 retry is read with [Elicitor.Result]: its error is
//     returned as is; decline or cancel does not run the tool and answers a
//     tool error; accept runs the tool with the answer in its context
//     ([ElicitationResultFromContext]). Other input keys pass through.
//     An accept whose state lapsed runs as a first call.
//   - When the tool returns an error that urlForError accepts, the caller gets
//     [Elicitor.Elicit]'s answer in its place: an InputRequiredResult from
//     2026-07-28, URLElicitationRequiredError (-32042) at 2025-11-25 with
//     URL mode declared, else a tool error without the URL. When Elicit
//     fails otherwise (a URL it refuses, a state it cannot seal), the caller
//     gets a tool error without the URL and the elicitor's logger the error,
//     whose text can carry the URL.
//
// Without a caller, or with a nil elicitor, the tool's answer passes through.
// A configured elicitor requires a caller, a URL mapper and a non-reserved key.
func URLElicitationRequiredMiddleware[U any](elicitor *Elicitor[U], inputKey string, caller func(context.Context) (U, bool), urlForError func(error) (message, url string, ok bool)) server.ToolHandlerMiddleware {
	if elicitor != nil && (caller == nil || urlForError == nil || inputKey == "" || inputKey == core.RelayKey) {
		panic("urlelicitation: URLElicitationRequiredMiddleware needs a caller, a URL mapper and a non-reserved input key")
	}
	return func(next server.ToolHandlerFunc) server.ToolHandlerFunc {
		return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			if elicitor == nil {
				return next(ctx, req)
			}
			who, ok := caller(ctx)
			if !ok || core.IsNil(who) {
				return next(ctx, req)
			}
			answer, err := elicitor.Result(ctx, req, who)
			if err != nil {
				return nil, err
			}
			if answer != nil && answer.Key == inputKey {
				if answer.Action != mcp.ElicitationResponseActionAccept {
					return mcp.NewToolResultError(notAccepted(answer.Action)), nil
				}
				ctx = context.WithValue(ctx, resultKey{}, answer)
			}
			res, err := next(ctx, req)
			if err == nil {
				return res, nil
			}
			message, url, ok := urlForError(err)
			if !ok {
				return res, err
			}
			answered, err := elicitor.Elicit(ctx, req, who, urlelicitation.URLParams{Key: inputKey, Message: message, URL: url}, nil)
			if err == nil {
				return answered, nil
			}
			if _, required := errors.AsType[mcp.URLElicitationRequiredError](err); required {
				return nil, err
			}
			elicitor.core.Logger().ErrorContext(ctx, "URL elicitation failed", slog.String("input_key", inputKey), slog.Any("error", err))
			return mcp.NewToolResultError(elicitFailed), nil
		}
	}
}

// elicitFailed is the tool error a caller gets when Elicit fails other than
// with URLElicitationRequiredError.
const elicitFailed = "The server could not ask you to open its page; try again later."

// notAccepted is the tool error a retry that declines or cancels answers.
func notAccepted(action mcp.ElicitationResponseAction) string {
	if action == mcp.ElicitationResponseActionDecline {
		return "You declined to open the link, so nothing was done. Do not retry unless the person asks to."
	}
	return "You cancelled opening the link, so nothing was done. Do not retry unless the person asks to."
}

type resultKey struct{}

// ElicitationResultFromContext returns the accepted answer of the 2026-07-28 retry
// [URLElicitationRequiredMiddleware] runs the tool for, and false on a first
// call. Accept means the person agreed to open the URL, not that the flow
// behind it completed: the tool checks its own store.
func ElicitationResultFromContext(ctx context.Context) (*Result, bool) {
	answer, ok := ctx.Value(resultKey{}).(*Result)
	return answer, ok && answer != nil
}

// CallerBoundLegacySessionOptions are the Streamable HTTP options of a server that asks
// with URL mode elicitation and also serves 2025-11-25 callers: a 2025-11-25
// caller declares URL mode at initialize, so its session is kept with the
// capabilities it declared, idle sessions are removed after idle, and each
// session is bound to the authorization context of the request that created
// it. A request of another authorization context on that session is answered
// 404, as for an unknown session (MCP 2025-11-25 Security Best Practices,
// Session Hijacking: bind session IDs to user-specific information).
//
// authorizationContextID reads the validated caller's authorization context
// from the request context, such as mcp-oauth's
// handler.AuthorizationContextID; a nil function panics, since it would leave
// the sessions unbound. Authenticate before the transport, so every request
// reaching it has one: a request without one is an anonymous caller, and
// anonymous callers share mcp-go's empty owner. idle must be positive. A
// 2026-07-28 request has no session and stands alone. Sessions live on the
// replica that created them, so more than one replica needs requests routed to
// the session's replica.
func CallerBoundLegacySessionOptions(authorizationContextID func(context.Context) (string, bool), idle time.Duration) []server.StreamableHTTPOption {
	if authorizationContextID == nil || idle <= 0 {
		panic("urlelicitation: CallerBoundLegacySessionOptions needs an authorization context function and a positive idle timeout")
	}
	return []server.StreamableHTTPOption{
		server.WithStateful(true),
		server.WithSessionOwner(func(r *http.Request) string {
			owner, _ := authorizationContextID(r.Context())
			return owner
		}),
		server.WithSessionIdleTTL(idle),
	}
}

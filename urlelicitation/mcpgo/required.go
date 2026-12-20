package mcpgo

import (
	"context"
	"net/http"
	"time"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	core "github.com/giantswarm/mcp-toolkit/internal/urlelicitation"
	"github.com/giantswarm/mcp-toolkit/urlelicitation"
)

// URLElicitationRequiredMiddleware asks a tool's caller to open a URL when the
// tool cannot go on without an out-of-band interaction, such as a
// third-party authorization the server holds for the caller. caller returns
// the validated caller and false when there is none; ask returns the URL
// mode elicitation a tool's Go error asks for, and false for any other
// error.
//
// With a caller:
//
//   - A 2026-07-28 retry is read with [Elicitor.Result]: its error is
//     returned as is; decline or cancel does not run the tool and answers a
//     tool error; accept runs the tool with the answer in its context
//     ([ResultFromContext]). A retry whose state lapsed runs as a first call.
//   - When the tool returns an error that ask accepts, the caller gets
//     [Elicitor.Elicit]'s answer in its place: an InputRequiredResult from
//     2026-07-28, URLElicitationRequiredError (-32042) at 2025-11-25 with
//     URL mode declared, else a tool error without the URL.
//
// Without a caller, or with a nil e, the tool's answer passes through. A nil
// caller or ask with a non-nil e panics.
func URLElicitationRequiredMiddleware[U any](e *Elicitor[U], caller func(context.Context) (U, bool), ask func(error) (urlelicitation.URLParams, bool)) server.ToolHandlerMiddleware {
	if e != nil && (caller == nil || ask == nil) {
		panic("urlelicitation: URLElicitationRequiredMiddleware needs a caller and an ask function")
	}
	return func(next server.ToolHandlerFunc) server.ToolHandlerFunc {
		return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			if e == nil {
				return next(ctx, req)
			}
			who, ok := caller(ctx)
			if !ok || core.IsNil(who) {
				return next(ctx, req)
			}
			answer, err := e.Result(ctx, req, who)
			if err != nil {
				return nil, err
			}
			if answer != nil {
				if answer.Action != mcp.ElicitationResponseActionAccept {
					return mcp.NewToolResultError(notAccepted(answer.Action)), nil
				}
				ctx = context.WithValue(ctx, resultKey{}, answer)
			}
			res, err := next(ctx, req)
			if err == nil {
				return res, nil
			}
			params, ok := ask(err)
			if !ok {
				return res, err
			}
			return e.Elicit(ctx, req, who, params, nil)
		}
	}
}

// notAccepted is the tool error a retry that declines or cancels answers.
func notAccepted(action mcp.ElicitationResponseAction) string {
	if action == mcp.ElicitationResponseActionDecline {
		return "You declined to open the link; call the tool again to be asked once more."
	}
	return "You canceled opening the link; call the tool again to be asked once more."
}

type resultKey struct{}

// ResultFromContext returns the accepted answer of the 2026-07-28 retry
// [URLElicitationRequiredMiddleware] runs the tool for, and false on a first
// call. Accept means the person agreed to open the URL, not that the flow
// behind it completed: the tool checks its own store.
func ResultFromContext(ctx context.Context) (*Result, bool) {
	answer, ok := ctx.Value(resultKey{}).(*Result)
	return answer, ok && answer != nil
}

// CallerBoundSessions are the streamable HTTP options of a server that asks
// with URL mode elicitation and also serves 2025-11-25 callers: a 2025-11-25
// caller declares URL mode at initialize, so its session is kept with the
// capabilities it declared, idle sessions are removed after idle, and each
// session is bound to owner, the validated caller of the request that
// created it. A request of another owner on that session is answered 404, as
// for an unknown session (MCP 2025-11-25 Security Best Practices, Session
// Hijacking: bind session IDs to user-specific information).
//
// owner returns a value the caller cannot choose, such as the issuer,
// subject and actor of its validated token; a nil owner panics, since it
// would leave the sessions unbound. A 2026-07-28 request has no
// session and stands alone. Sessions live on the replica that created them,
// so more than one replica needs requests routed to the session's replica.
func CallerBoundSessions(owner func(*http.Request) string, idle time.Duration) []server.StreamableHTTPOption {
	if owner == nil {
		panic("urlelicitation: CallerBoundSessions needs an owner function")
	}
	return []server.StreamableHTTPOption{
		server.WithStateful(true),
		server.WithSessionOwner(owner),
		server.WithSessionIdleTTL(idle),
	}
}

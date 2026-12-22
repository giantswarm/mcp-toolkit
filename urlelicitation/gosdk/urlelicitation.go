// Package gosdk asks a tool's caller to open a URL, such as a third-party
// sign-in, with MCP URL mode elicitation, and relays such a request from a
// server the tool called. It works with official Go SDK servers and clients.
//
// [Elicitor.Elicit] answers each caller the way its protocol revision
// defines:
//
//   - 2026-07-28 with elicitation.url declared: an input required result
//     with the elicitation and a sealed requestState.
//   - 2025-11-25 with elicitation.url declared: URLElicitationRequiredError
//     (-32042) with a random elicitationId. No completion notification is
//     sent (the specification makes it optional), so the caller retries when
//     the person says they are done, and the retry runs as a new call.
//   - Otherwise: a tool error with the message, without the URL: the
//     specification's Safe URL Handling rules apply only to the url field
//     of a URL mode elicitation, and a tool result reaches the model.
//
// [Elicitor.Result] reads a 2026-07-28 retry. requestState is sealed by a
// [urlelicitation.Sealer], bound to the validated caller, to the originating
// request (method, tool name and arguments) and to a TTL, so a caller cannot
// change it or present it for another person or request. Within the TTL the
// same person can present it again on the same request; a tool that must act
// at most once enforces that itself. The Sealer decides what of the caller it
// binds: mcp-oauth's requeststate.Sealer binds the issuer, subject, OAuth
// client and current actor:
//
//	elicitor, err := gosdk.New(sealer)
//	...
//	res, err := elicitor.Elicit(ctx, req, user, params, state)
//
// The SDK has no tool middleware, so a server that calls other MCP servers on
// its caller's behalf wraps each tool handler with [RelayHandler] and makes
// each outgoing call with [RelayCall]:
//
//	relay := gosdk.RelayHandler(elicitor, userOf)
//	server.AddTool(tool, relay(handler))
//	...
//	params := &mcp.CallToolParams{Name: "lookup", Arguments: args}
//	res, err := gosdk.RelayCall(ctx, params, downstream.CallTool)
//
// The package does not make the URL safe on its own. The server behind the
// URL binds its flow to the person the elicitation was issued to and checks
// that the person who opens the URL is that person. An accept answer means
// the person agreed to open the URL, not that they finished: the tool checks
// its own store and elicits again when the flow has not completed. URL mode
// elicitation supports sensitive out-of-band interactions, including
// third-party authorization, but must never authorize a person to the MCP
// server itself. Earlier protocol revisions and clients without URL mode
// support restart the tool as a new call without its continuation; handlers
// serving those clients must be able to restart from their arguments and
// server-side state.
package gosdk

import (
	"context"
	"crypto/rand"
	"errors"
	"log/slog"
	"maps"
	"slices"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	core "github.com/giantswarm/mcp-toolkit/internal/urlelicitation"
	"github.com/giantswarm/mcp-toolkit/urlelicitation"
)

const (
	protocol20260728 = "2026-07-28"
	modeURL          = "url"
)

// Elicitor asks callers, validated users of type U, to open URLs and reads
// their results.
type Elicitor[U any] struct {
	core *core.Elicitor[U]
}

// Option configures an [Elicitor].
type Option = core.Option

// WithTTL sets how long a caller has to answer. A nonpositive ttl keeps
// [urlelicitation.DefaultTTL].
func WithTTL(ttl time.Duration) Option { return core.WithTTL(ttl) }

// WithExpired tells which errors of the sealer's Open mean the state lapsed.
// A nil predicate is rejected by New.
//
// Deprecated: Return an error with an Expired() bool method from the
// sealer's Open instead, as [urlelicitation.Sealer] describes.
func WithExpired(expired func(error) bool) Option { return core.WithExpired(expired) }

// WithLogger sets the logger [RelayHandler] reports failed relays to. The
// default is [slog.Default]. A nil logger is rejected by New.
func WithLogger(log *slog.Logger) Option { return core.WithLogger(log) }

// New returns an Elicitor that seals with sealer.
func New[U any](sealer urlelicitation.Sealer[U], opts ...Option) (*Elicitor[U], error) {
	c, err := core.New(sealer, opts...)
	if err != nil {
		return nil, err
	}
	return &Elicitor[U]{core: c}, nil
}

// Elicit answers the call with p, carrying state back on a 2026-07-28 retry.
// See the package documentation for the answer per revision. A returned
// error is meant to be returned by the tool handler as is. The tool must
// authenticate who before calling Elicit; earlier revisions and callers
// without URL mode support do not invoke the sealer.
func (e *Elicitor[U]) Elicit(_ context.Context, req *mcp.CallToolRequest, who U, p urlelicitation.URLParams, state []byte) (*mcp.CallToolResult, error) {
	if err := core.ReservedKey(p); err != nil {
		return nil, err
	}
	return e.elicit(req, who, p, state)
}

func (e *Elicitor[U]) elicit(req *mcp.CallToolRequest, who U, p urlelicitation.URLParams, state []byte) (*mcp.CallToolResult, error) {
	if err := core.ValidateParams(p); err != nil {
		return nil, err
	}
	if !SupportsURL(req) {
		return fallback(p), nil
	}
	params := &mcp.ElicitParams{Mode: modeURL, Message: p.Message, URL: p.URL}
	if !modern(req) {
		params.ElicitationID = rand.Text()
		return nil, mcp.URLElicitationRequiredError([]*mcp.ElicitParams{params})
	}
	request, err := RequestBinding(req)
	if err != nil {
		return nil, err
	}
	sealed, err := e.core.Seal(who, request, p.Key, state)
	if err != nil {
		return nil, err
	}
	return &mcp.CallToolResult{InputRequests: mcp.InputRequestMap{p.Key: params}, RequestState: sealed}, nil
}

// Result is the caller's answer to an elicitation, from the specification's
// ElicitResult.
type Result struct {
	// Key is the inputRequests key the elicitation was sent under.
	Key string
	// Action is accept, decline or cancel. Accept means the person agreed to
	// open the URL, not that the flow behind it completed.
	Action string
	// State is what Elicit was given, nil in a decline or cancel whose state
	// lapsed.
	State []byte
}

// Result reads the answer from a 2026-07-28 retry of the call. It returns nil
// when the call is to be handled as a first call: no requestState (a first
// call, or a retry on an earlier revision), lapsed state (see
// [urlelicitation.Sealer]), or no input response under the key, which the
// specification answers by eliciting again. A decline or cancel is returned
// although its state lapsed: it can only stop the call. A returned error is
// meant to be returned by the tool handler as is; it is an invalid params
// error.
func (e *Elicitor[U]) Result(_ context.Context, req *mcp.CallToolRequest, who U) (*Result, error) {
	res, err := e.result(req, who)
	return res, protocolError(err)
}

func (e *Elicitor[U]) result(req *mcp.CallToolRequest, who U) (*Result, error) {
	if req.Params == nil || req.Params.RequestState == "" {
		return nil, nil
	}
	request, err := RequestBinding(req)
	if err != nil {
		return nil, err
	}
	opened, err := e.core.Open(who, request, req.Params.RequestState)
	if err != nil {
		return nil, err
	}
	if opened == nil {
		return refusal(req), nil
	}
	response, ok := req.Params.InputResponses[opened.Key]
	if !ok {
		return nil, nil
	}
	elicited, ok := response.(*mcp.ElicitResult)
	if !ok || elicited == nil {
		return nil, core.NotAnElicitationResult(opened.Key)
	}
	if err := core.CheckAction(elicited.Action); err != nil {
		return nil, err
	}
	return &Result{Key: opened.Key, Action: elicited.Action, State: opened.State}, nil
}

// refusal is the decline or cancel a retry with lapsed state answers, nil
// when it answers neither.
func refusal(req *mcp.CallToolRequest) *Result {
	for _, key := range slices.Sorted(maps.Keys(req.Params.InputResponses)) {
		if elicited, ok := req.Params.InputResponses[key].(*mcp.ElicitResult); ok && elicited != nil && core.Refuses(elicited.Action) {
			return &Result{Key: key, Action: elicited.Action}
		}
	}
	return nil
}

// SupportsURL reports whether the caller declared URL mode elicitation: in
// the request's _meta from 2026-07-28, at initialize before.
func SupportsURL(req *mcp.CallToolRequest) bool {
	var capabilities *mcp.ClientCapabilities
	if modern(req) {
		capabilities = req.ClientCapabilities()
	} else if req.Session != nil {
		if init := req.Session.InitializeParams(); init != nil {
			capabilities = init.Capabilities
		}
	}
	return capabilities != nil && capabilities.Elicitation != nil && capabilities.Elicitation.URL != nil
}

// modern reports a request on protocol revision 2026-07-28 or later.
func modern(req *mcp.CallToolRequest) bool {
	return req.ProtocolVersion() >= protocol20260728
}

func fallback(p urlelicitation.URLParams) *mcp.CallToolResult {
	return toolError(core.FallbackText(p))
}

func toolError(message string) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: message}}, IsError: true}
}

// RequestBinding returns an opaque identifier for a tools/call request,
// combining the method, tool name and a digest of its arguments. The
// arguments are decoded and encoded again, so key order and whitespace do not
// change the binding. Request IDs, input responses and requestState are
// excluded so retries bind alike. This local identifier does not authenticate
// the caller or protect state. Pass it as the request argument to
// [urlelicitation.Sealer] when sealing and opening state to prevent reuse
// with another tool or different arguments.
func RequestBinding(req *mcp.CallToolRequest) (string, error) {
	if req.Params == nil {
		return core.Binding("", nil)
	}
	return core.RawBinding(req.Params.Name, req.Params.Arguments)
}

// invalidParamsError reports err as -32602: the SDK keeps the code of a
// wrapped *jsonrpc.Error, and errors.Is still finds err.
type invalidParamsError struct{ err error }

func (e invalidParamsError) Error() string { return e.err.Error() }
func (e invalidParamsError) Unwrap() []error {
	return []error{e.err, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: e.err.Error()}}
}

// protocolError marks an error the caller caused as invalid params, and
// returns others as they are.
func protocolError(err error) error {
	if invalid, ok := errors.AsType[*core.InvalidParamsError](err); ok {
		return invalidParamsError{err: invalid.Err}
	}
	return err
}

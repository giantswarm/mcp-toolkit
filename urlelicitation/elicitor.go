package urlelicitation

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"reflect"
	"time"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

// Elicitor asks callers, validated users of type U, to open URLs and reads
// their results.
//
// Deprecated: Use Elicitor from
// github.com/giantswarm/mcp-toolkit/urlelicitation/mcpgo.
type Elicitor[U any] struct {
	sealer Sealer[U]
	config
}

type config struct {
	ttl     time.Duration
	expired func(error) bool
}

// Option configures an [Elicitor].
//
// Deprecated: Use Option from
// github.com/giantswarm/mcp-toolkit/urlelicitation/mcpgo.
type Option func(*config)

// WithTTL sets how long a caller has to answer. A nonpositive ttl keeps
// [DefaultTTL].
//
// Deprecated: Use WithTTL from
// github.com/giantswarm/mcp-toolkit/urlelicitation/mcpgo.
func WithTTL(ttl time.Duration) Option {
	return func(c *config) {
		if ttl > 0 {
			c.ttl = ttl
		}
	}
}

// WithExpired tells which [Sealer.Open] errors mean the state lapsed. A retry
// with lapsed state is read as a first call, so the tool elicits again;
// without this option it is rejected as [ErrInvalidRequestState].
// A nil predicate is rejected by New.
//
// Deprecated: Use WithExpired from
// github.com/giantswarm/mcp-toolkit/urlelicitation/mcpgo.
func WithExpired(expired func(error) bool) Option {
	return func(c *config) { c.expired = expired }
}

// New returns an Elicitor that seals with sealer.
//
// Deprecated: Use New from
// github.com/giantswarm/mcp-toolkit/urlelicitation/mcpgo.
func New[U any](sealer Sealer[U], opts ...Option) (*Elicitor[U], error) {
	if isNil(sealer) {
		return nil, errors.New("urlelicitation: a sealer is required")
	}
	never := func(error) bool { return false }
	e := &Elicitor[U]{sealer: sealer, config: config{ttl: DefaultTTL, expired: never}}
	for _, opt := range opts {
		if opt == nil {
			return nil, errors.New("urlelicitation: an option must not be nil")
		}
		opt(&e.config)
	}
	if e.expired == nil {
		return nil, errors.New("urlelicitation: the expired predicate must not be nil")
	}
	return e, nil
}

// sealedState is what requestState carries: the inputRequests key the
// result comes back under and the tool's own state.
type sealedState struct {
	Key   string `json:"k"`
	State []byte `json:"s,omitempty"`
}

// Elicit answers the call with p, carrying state back on a 2026-07-28 retry.
// See the mcpgo package documentation for the answer per revision. A returned
// error is meant to be returned by the tool handler as is. The tool must
// authenticate who before calling Elicit; earlier revisions and callers
// without URL mode support do not invoke the sealer.
//
// Deprecated: Use Elicitor.Elicit from
// github.com/giantswarm/mcp-toolkit/urlelicitation/mcpgo.
func (e *Elicitor[U]) Elicit(ctx context.Context, req mcp.CallToolRequest, who U, p URLParams, state []byte) (*mcp.CallToolResult, error) {
	if p.Key == RelayKey {
		return nil, fmt.Errorf("urlelicitation: the key %q is reserved for Relay", RelayKey)
	}
	return e.elicit(ctx, req, who, p, state)
}

func (e *Elicitor[U]) elicit(ctx context.Context, req mcp.CallToolRequest, who U, p URLParams, state []byte) (*mcp.CallToolResult, error) {
	if err := validParams(p); err != nil {
		return nil, err
	}
	if !SupportsURL(ctx) {
		return fallback(ctx, p), nil
	}
	params := mcp.ElicitationParams{Mode: mcp.ElicitationModeURL, Message: p.Message, URL: p.URL}
	if !server.IsModernRequest(ctx) {
		params.ElicitationID = rand.Text()
		return nil, mcp.URLElicitationRequiredError{Elicitations: []mcp.ElicitationParams{params}}
	}
	request, err := RequestBinding(req)
	if err != nil {
		return nil, err
	}
	payload, err := json.Marshal(sealedState{Key: p.Key, State: state})
	if err != nil {
		return nil, fmt.Errorf("urlelicitation: requestState: %w", err)
	}
	sealed, err := e.sealer.Seal(who, request, payload, e.ttl)
	if err != nil {
		return nil, fmt.Errorf("urlelicitation: seal requestState: %w", err)
	}
	return server.NewInputRequestBuilder(sealed).Elicit(p.Key, params).ToolResult(), nil
}

// Result is the caller's answer to an elicitation, from the specification's
// ElicitResult.
//
// Deprecated: Use Result from
// github.com/giantswarm/mcp-toolkit/urlelicitation/mcpgo.
type Result struct {
	// Key is the inputRequests key the elicitation was sent under.
	Key string
	// Action is accept, decline or cancel. Accept means the person agreed to
	// open the URL, not that the flow behind it completed.
	Action mcp.ElicitationResponseAction
	// State is what Elicit was given.
	State []byte
}

// Result reads the answer from a 2026-07-28 retry of the call. It returns nil
// when the call is to be handled as a first call: no requestState (a first
// call, or a retry on an earlier revision), lapsed state (see
// [WithExpired]), or no input response under the key, which the
// specification answers by eliciting again. A returned error is meant to be
// returned by the tool handler as is; it is an invalid params error.
//
// Deprecated: Use Elicitor.Result from
// github.com/giantswarm/mcp-toolkit/urlelicitation/mcpgo.
func (e *Elicitor[U]) Result(ctx context.Context, req mcp.CallToolRequest, who U) (*Result, error) {
	if req.Params.RequestState == "" {
		return nil, nil
	}
	request, err := RequestBinding(req)
	if err != nil {
		return nil, err
	}
	payload, err := e.sealer.Open(who, request, req.Params.RequestState)
	if err != nil {
		if e.expired(err) {
			return nil, nil
		}
		return nil, invalidParams(fmt.Errorf("%w: %w", ErrInvalidRequestState, err))
	}
	var state sealedState
	if err := json.Unmarshal(payload, &state); err != nil || state.Key == "" {
		return nil, invalidParams(ErrInvalidRequestState)
	}
	response, ok := req.Params.InputResponses[state.Key]
	if !ok {
		return nil, nil
	}
	if response.DecodeFor(mcp.MethodElicitationCreate) != nil || response.Elicitation == nil {
		return nil, invalidParams(fmt.Errorf("%w: %q is not an elicitation result", ErrInvalidResponse, state.Key))
	}
	switch action := response.Elicitation.Action; action {
	case mcp.ElicitationResponseActionAccept, mcp.ElicitationResponseActionDecline, mcp.ElicitationResponseActionCancel:
		return &Result{Key: state.Key, Action: action, State: state.State}, nil
	default:
		return nil, invalidParams(fmt.Errorf("%w: action %q", ErrInvalidResponse, action))
	}
}

// SupportsURL reports whether the caller declared URL mode elicitation: in
// the request from 2026-07-28, at initialize before.
//
// Deprecated: Use SupportsURL from
// github.com/giantswarm/mcp-toolkit/urlelicitation/mcpgo.
func SupportsURL(ctx context.Context) bool {
	var capabilities *mcp.ClientCapabilities
	if info := server.RequestProtocolInfoFromContext(ctx); info != nil && info.Modern {
		capabilities = info.ClientCapabilities
	} else if session, ok := server.ClientSessionFromContext(ctx).(server.SessionWithClientInfo); ok {
		declared := session.GetClientCapabilities()
		capabilities = &declared
	}
	return capabilities != nil && capabilities.Elicitation != nil && capabilities.Elicitation.URL != nil
}

func fallback(ctx context.Context, p URLParams) *mcp.CallToolResult {
	res := mcp.NewToolResultError(p.Message + " Open " + p.URL + " and then retry.")
	if server.RequestProtocolVersion(ctx) >= mcp.ProtocolVersion20250618 {
		link := mcp.NewResourceLink(p.URL, p.Key, p.Message, "")
		link.Annotations = &mcp.Annotations{Audience: []mcp.Role{mcp.RoleUser}}
		res.Content = append(res.Content, link)
	}
	return res
}

// RequestBinding returns an opaque identifier for a tools/call request,
// combining the method, tool name and a digest of its arguments.
// encoding/json orders map keys, so equal arguments bind alike. Request IDs,
// input responses and requestState are excluded so retries bind alike.
// This local identifier does not authenticate the caller or protect state.
// Pass it as the request argument to [Sealer] when sealing and opening state
// to prevent reuse with another tool or different arguments.
//
// Deprecated: Use RequestBinding from
// github.com/giantswarm/mcp-toolkit/urlelicitation/mcpgo.
func RequestBinding(req mcp.CallToolRequest) (string, error) {
	args, err := json.Marshal(req.Params.Arguments)
	if err != nil {
		return "", fmt.Errorf("urlelicitation: arguments: %w", err)
	}
	digest := sha256.Sum256(args)
	return string(mcp.MethodToolsCall) + "\x00" + req.Params.Name + "\x00" + hex.EncodeToString(digest[:]), nil
}

type invalidParamsError struct{ err error }

func (e invalidParamsError) Error() string { return e.err.Error() }
func (e invalidParamsError) Unwrap() error { return e.err }

func (e invalidParamsError) JSONRPCError() mcp.JSONRPCError {
	return mcp.JSONRPCError{
		JSONRPC: mcp.JSONRPC_VERSION,
		Error:   mcp.JSONRPCErrorDetails{Code: mcp.INVALID_PARAMS, Message: e.Error()},
	}
}

// invalidParams marks err for mcp-go to report as -32602 rather than an
// internal error.
func invalidParams(err error) error {
	return server.NewHandlerError(invalidParamsError{err: err})
}

// isNil reports a nil interface or an interface holding a nil pointer, map,
// slice, channel or func.
func isNil(v any) bool {
	if v == nil {
		return true
	}
	switch rv := reflect.ValueOf(v); rv.Kind() {
	case reflect.Pointer, reflect.Map, reflect.Slice, reflect.Chan, reflect.Func, reflect.Interface:
		return rv.IsNil()
	default:
		return false
	}
}

func validParams(p URLParams) error {
	if p.Key == "" || p.Message == "" {
		return errors.New("urlelicitation: an elicitation needs a key and a message")
	}
	return validateURL(p.URL)
}

// validateURL accepts an absolute https URL with a host and no user
// information.
func validateURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return fmt.Errorf("urlelicitation: %q is not an https URL with a host and no user information", raw)
	}
	return nil
}

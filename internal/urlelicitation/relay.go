package urlelicitation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"

	"github.com/giantswarm/mcp-toolkit/urlelicitation"
)

// Answer is the caller's answer to an elicitation, read from a retry.
type Answer struct {
	Key    string
	Action string
	State  []byte
}

// Relayed is a URL elicitation a called server sent, and what that server
// needs back on the retry.
type Relayed struct {
	Key          string
	Message      string
	URL          string
	RequestState string
}

// Retry is the caller's answer to a relayed elicitation, as the called
// server expects it on the retry of the call that asked.
type Retry struct {
	Target       string
	Key          string
	Action       string
	RequestState string
}

// Input is one input request of a called server's result, as an adapter
// reads it.
type Input struct {
	// Kind names the request in errors, such as its method.
	Kind string
	// URL is set for a URL mode elicitation.
	URL bool
	// Message and Link are the elicitation's message and URL.
	Message string
	Link    string
}

// ReadRelayed reads the only input request of a called server's result. It
// returns an error unless there is exactly one, a URL elicitation with a
// valid URL.
func ReadRelayed[I any](inputs map[string]I, read func(I) Input, requestState string) (*Relayed, error) {
	if len(inputs) != 1 {
		return nil, fmt.Errorf("urlelicitation: the called server asks for %d inputs, want one URL elicitation", len(inputs))
	}
	for key, raw := range inputs {
		in := read(raw)
		if !in.URL {
			return nil, fmt.Errorf("urlelicitation: the called server asks for %s, want a URL elicitation", in.Kind)
		}
		if err := ValidateURL(in.Link); err != nil {
			return nil, err
		}
		return &Relayed{Key: key, Message: in.Message, URL: in.Link, RequestState: requestState}, nil
	}
	panic("unreachable")
}

// relayState is what a relayed elicitation's requestState carries: the
// called server's call, the key it asked under and its requestState.
type relayState struct {
	Target       string `json:"t"`
	Key          string `json:"k"`
	RequestState string `json:"s,omitempty"`
}

// retryOf turns the answer to a relayed elicitation into the retry of the
// called server's call.
func retryOf(a *Answer) (*Retry, error) {
	var state relayState
	if err := json.Unmarshal(a.State, &state); err != nil || state.Target == "" || state.Key == "" {
		return nil, InvalidParams(fmt.Errorf("%w: relay state", urlelicitation.ErrInvalidRequestState))
	}
	return &Retry{Target: state.Target, Key: state.Key, Action: a.Action, RequestState: state.RequestState}, nil
}

// Server is what [Serve] needs from an adapter for one tool call.
type Server[R any] struct {
	// Tool is the called tool's name.
	Tool string
	// Answer is the caller's answer read from the call, or nil.
	Answer *Answer
	// SupportsURL reports whether the caller declared URL mode elicitation.
	SupportsURL bool
	// Next runs the tool.
	Next func(context.Context) (R, error)
	// IsError reports a tool error result.
	IsError func(R) bool
	// ToolError returns a tool error result with message.
	ToolError func(message string) R
	// Elicit asks the caller to open p's URL, carrying state.
	Elicit func(p urlelicitation.URLParams, state []byte) (R, error)
	// URLElicitationRequired reports the error Elicit answers a 2025-11-25
	// caller with.
	URLElicitationRequired func(error) bool
}

// Serve runs a tool under the relay for the validated caller. A retry
// answering a relayed elicitation with decline or cancel does not run the
// tool. When the caller declared URL mode elicitation or answers a relayed
// one, calls made with [Call] record the first URL elicitation; if the tool
// then fails with a tool error, or a Go error wrapping
// [urlelicitation.ErrURLInputRequired], the caller gets that elicitation in
// its place.
func Serve[U, R any](ctx context.Context, e *Elicitor[U], s Server[R]) (R, error) {
	var zero R
	var retry *Retry
	if s.Answer != nil && s.Answer.Key == RelayKey {
		var err error
		if retry, err = retryOf(s.Answer); err != nil {
			return zero, err
		}
		if retry.Action != ActionAccept {
			return s.ToolError(fmt.Sprintf("%s did not run: the URL interaction a called server requested was answered with %s.", s.Tool, retry.Action)), nil
		}
	}
	if retry == nil && !s.SupportsURL {
		return s.Next(ctx)
	}
	r := &relay{retry: retry}
	res, err := s.Next(context.WithValue(ctx, relayContextKey{}, r))
	p := r.pending()
	if p == nil || !needsRelay(err, err == nil && s.IsError(res)) {
		return res, err
	}
	state, err := json.Marshal(relayState{Target: p.target, Key: p.relayed.Key, RequestState: p.relayed.RequestState})
	if err != nil {
		return zero, fmt.Errorf("urlelicitation: relay state: %w", err)
	}
	relayed, err := s.Elicit(urlelicitation.URLParams{Key: RelayKey, Message: p.relayed.Message, URL: p.relayed.URL}, state)
	if err != nil && !s.URLElicitationRequired(err) {
		e.log.WarnContext(ctx, "URL elicitation relay failed", "tool", s.Tool, "error", err)
		return zero, err
	}
	return relayed, err
}

// needsRelay reports whether the tool gave up on a call that needs input: it
// returned a tool error result, or a Go error wrapping
// [urlelicitation.ErrURLInputRequired].
func needsRelay(err error, toolError bool) bool {
	if err != nil {
		return errors.Is(err, urlelicitation.ErrURLInputRequired)
	}
	return toolError
}

// Client is what [Call] needs from an adapter for one outgoing call.
type Client[R any] struct {
	// Target is the request binding of the outgoing call.
	Target func() (string, error)
	// Call makes the call. Under the relay, relayed is set and the call
	// declares URL mode elicitation; retry is the caller's answer to send,
	// or nil.
	Call func(ctx context.Context, relayed bool, retry *Retry) (R, error)
	// Relayed reads the URL elicitation of a result, and returns nil for a
	// result that does not need input.
	Relayed func(R) (*Relayed, error)
}

// Call makes an outgoing tools/call. Under [Serve] it sends the caller's
// answer on the retry of the call that asked, once, and records the first URL
// elicitation a called server answers with. A result that needs input is
// returned as an error wrapping [urlelicitation.ErrURLInputRequired].
func Call[R any](ctx context.Context, c Client[R]) (R, error) {
	var zero R
	r, _ := ctx.Value(relayContextKey{}).(*relay)
	var target string
	var retry *Retry
	if r != nil {
		var err error
		if target, err = c.Target(); err != nil {
			return zero, err
		}
		retry = r.answer(target)
	}
	res, err := c.Call(ctx, r != nil, retry)
	if err != nil {
		return res, err
	}
	relayed, err := c.Relayed(res)
	if err != nil {
		return zero, err
	}
	if relayed == nil {
		return res, nil
	}
	if r != nil {
		r.record(target, relayed)
	}
	return zero, fmt.Errorf("%w: %s Open %s and then retry", urlelicitation.ErrURLInputRequired, relayed.Message, relayed.URL)
}

// PendingInput returns an error wrapping [urlelicitation.ErrURLInputRequired]
// when a call made with [Call] on ctx recorded a URL elicitation for the
// caller, and nil otherwise.
func PendingInput(ctx context.Context) error {
	r, _ := ctx.Value(relayContextKey{}).(*relay)
	if r == nil {
		return nil
	}
	p := r.pending()
	if p == nil {
		return nil
	}
	return fmt.Errorf("%w; nothing was changed, complete the URL interaction before retrying: %s Open %s", urlelicitation.ErrURLInputRequired, p.relayed.Message, p.relayed.URL)
}

type relayContextKey struct{}

// relay records the first URL elicitation of one tool invocation and sends
// the caller's answer only to the call that asked, once.
type relay struct {
	mu       sync.Mutex
	retry    *Retry
	answered bool
	first    *pendingElicitation
}

type pendingElicitation struct {
	target  string
	relayed *Relayed
}

func (r *relay) pending() *pendingElicitation {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.first
}

func (r *relay) answer(target string) *Retry {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.retry == nil || r.answered || r.retry.Target != target {
		return nil
	}
	r.answered = true
	return r.retry
}

func (r *relay) record(target string, e *Relayed) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.first == nil {
		r.first = &pendingElicitation{target: target, relayed: e}
	}
}

// Package urlelicitation is the engine of URL mode elicitation and its relay
// shared by the urlelicitation/mcpgo and urlelicitation/gosdk packages:
// sealing requestState, request binding, URL validation and the decisions
// the relay makes. The public types and errors it uses are the root
// urlelicitation package's.
package urlelicitation

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"reflect"
	"time"

	"github.com/giantswarm/mcp-toolkit/urlelicitation"
)

// RelayKey is the inputRequests key a relayed elicitation is sent under.
const RelayKey = "relayed_url"

// The elicitation actions of the specification's ElicitResult.
const (
	ActionAccept  = "accept"
	ActionDecline = "decline"
	ActionCancel  = "cancel"
)

// MethodToolsCall is the method a request binding names.
const MethodToolsCall = "tools/call"

// Config is what the options set.
type Config struct {
	ttl     time.Duration
	expired func(error) bool
	log     *slog.Logger
}

// Option configures an Elicitor.
type Option func(*Config)

// WithTTL sets how long a caller has to answer. A nonpositive ttl keeps
// [urlelicitation.DefaultTTL].
func WithTTL(ttl time.Duration) Option {
	return func(c *Config) {
		if ttl > 0 {
			c.ttl = ttl
		}
	}
}

// WithExpired tells which Sealer.Open errors mean the state lapsed, in place
// of [reportsExpired].
func WithExpired(expired func(error) bool) Option {
	return func(c *Config) { c.expired = expired }
}

// WithLogger sets the logger failed relays are reported to.
func WithLogger(log *slog.Logger) Option {
	return func(c *Config) { c.log = log }
}

// Elicitor seals and opens requestState for validated users of type U.
type Elicitor[U any] struct {
	sealer urlelicitation.Sealer[U]
	Config
}

// New returns an Elicitor that seals with sealer.
func New[U any](sealer urlelicitation.Sealer[U], opts ...Option) (*Elicitor[U], error) {
	if IsNil(sealer) {
		return nil, errors.New("urlelicitation: a sealer is required")
	}
	e := &Elicitor[U]{sealer: sealer, Config: Config{ttl: urlelicitation.DefaultTTL, expired: reportsExpired, log: slog.Default()}}
	for _, opt := range opts {
		if opt == nil {
			return nil, errors.New("urlelicitation: an option must not be nil")
		}
		opt(&e.Config)
	}
	if e.expired == nil {
		return nil, errors.New("urlelicitation: the expired predicate must not be nil")
	}
	if e.log == nil {
		return nil, errors.New("urlelicitation: the logger must not be nil")
	}
	return e, nil
}

// Logger returns the logger failed relays are reported to.
func (e *Elicitor[U]) Logger() *slog.Logger { return e.log }

// sealedState is what requestState carries: the inputRequests key the
// result comes back under and the tool's own state.
type sealedState struct {
	Key   string `json:"k"`
	State []byte `json:"s,omitempty"`
}

// Seal seals key and state for who and the request binding.
func (e *Elicitor[U]) Seal(who U, binding, key string, state []byte) (string, error) {
	payload, err := json.Marshal(sealedState{Key: key, State: state})
	if err != nil {
		return "", fmt.Errorf("urlelicitation: requestState: %w", err)
	}
	sealed, err := e.sealer.Seal(who, binding, payload, e.ttl)
	if err != nil {
		return "", fmt.Errorf("urlelicitation: seal requestState: %w", err)
	}
	return sealed, nil
}

// Opened is what a requestState carried.
type Opened struct {
	Key   string
	State []byte
}

// Open opens requestState for who and the request binding. It returns nil
// for lapsed state, and an [InvalidParamsError] for state it cannot verify.
func (e *Elicitor[U]) Open(who U, binding, requestState string) (*Opened, error) {
	payload, err := e.sealer.Open(who, binding, requestState)
	if err != nil {
		if e.expired(err) {
			return nil, nil
		}
		return nil, InvalidParams(fmt.Errorf("%w: %w", urlelicitation.ErrInvalidRequestState, err))
	}
	var state sealedState
	if err := json.Unmarshal(payload, &state); err != nil || state.Key == "" {
		return nil, InvalidParams(urlelicitation.ErrInvalidRequestState)
	}
	return &Opened{Key: state.Key, State: state.State}, nil
}

// CheckAction returns an [InvalidParamsError] unless action is accept,
// decline or cancel.
func CheckAction(action string) error {
	switch action {
	case ActionAccept, ActionDecline, ActionCancel:
		return nil
	default:
		return InvalidParams(fmt.Errorf("%w: action %q", urlelicitation.ErrInvalidResponse, action))
	}
}

// Refuses reports whether action is decline or cancel. A refusal can only stop
// a call, so it counts without the state that authenticates the other answers.
func Refuses(action string) bool {
	return action == ActionDecline || action == ActionCancel
}

// NotAnElicitationResult is the error for an input response under key that
// is not an elicitation result.
func NotAnElicitationResult(key string) error {
	return InvalidParams(fmt.Errorf("%w: %q is not an elicitation result", urlelicitation.ErrInvalidResponse, key))
}

// RefusedState is the error for a call carrying requestState that cannot be
// opened for the reason given.
func RefusedState(reason string) error {
	return InvalidParams(fmt.Errorf("%w: %s", urlelicitation.ErrInvalidRequestState, reason))
}

// InvalidParamsError is an error the caller caused, reported as -32602.
type InvalidParamsError struct{ Err error }

func (e *InvalidParamsError) Error() string { return e.Err.Error() }
func (e *InvalidParamsError) Unwrap() error { return e.Err }

// InvalidParams marks err as an [InvalidParamsError].
func InvalidParams(err error) error { return &InvalidParamsError{Err: err} }

// ValidateParams checks that p has a key, a message and a valid URL.
func ValidateParams(p urlelicitation.URLParams) error {
	if p.Key == "" || p.Message == "" {
		return errors.New("urlelicitation: an elicitation needs a key and a message")
	}
	return ValidateURL(p.URL)
}

// ReservedKey is the error for a tool's own elicitation under [RelayKey].
func ReservedKey(p urlelicitation.URLParams) error {
	if p.Key == RelayKey {
		return fmt.Errorf("urlelicitation: the key %q is reserved for relayed elicitations", RelayKey)
	}
	return nil
}

// ValidateURL accepts an absolute https URL with a host and no user
// information.
func ValidateURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return fmt.Errorf("urlelicitation: %q is not an https URL with a host and no user information", raw)
	}
	return nil
}

// FallbackText is the tool error text for a caller without URL mode support.
// It leaves the URL out: the specification's Safe URL Handling rules for
// clients (full URL shown, domain highlighted, consent, opened where the
// model cannot read it) apply only to the url field of a URL mode
// elicitation, and a URL in a tool result reaches the model, which can
// rewrite it.
func FallbackText(p urlelicitation.URLParams) string {
	return p.Message + " Retry from an MCP client that supports URL mode elicitation."
}

// Binding returns an opaque identifier for a tools/call request, combining
// the method, tool name and a digest of its arguments. encoding/json orders
// map keys, so equal arguments bind alike.
func Binding(name string, args any) (string, error) {
	raw, err := json.Marshal(args)
	if err != nil {
		return "", fmt.Errorf("urlelicitation: arguments: %w", err)
	}
	digest := sha256.Sum256(raw)
	return MethodToolsCall + "\x00" + name + "\x00" + hex.EncodeToString(digest[:]), nil
}

// RawBinding is [Binding] for arguments still in their wire form. The
// arguments are decoded first, keeping number literals, so that key order
// and whitespace do not change the binding. Empty arguments bind like null.
func RawBinding(name string, raw json.RawMessage) (string, error) {
	var args any
	if len(bytes.TrimSpace(raw)) > 0 {
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.UseNumber()
		if err := dec.Decode(&args); err != nil {
			return "", fmt.Errorf("urlelicitation: arguments: %w", err)
		}
	}
	return Binding(name, args)
}

// IsNil reports a nil interface or an interface holding a nil pointer, map,
// slice, channel or func.
func IsNil(v any) bool {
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

// reportsExpired reads the Expired() bool method that urlelicitation.Sealer
// documents for Open errors.
func reportsExpired(err error) bool {
	var lapsed interface{ Expired() bool }
	return errors.As(err, &lapsed) && lapsed.Expired()
}

package urlelicitation_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const (
	issuer        = "https://dex.example"
	aliceID       = "alice"
	bobID         = "bob"
	ownTool       = "own_sign_in"
	relayTool     = "start"
	bestEffort    = "best_effort"
	goErrorTool   = "go_error"
	calledTool    = "lookup"
	calledKey     = "called_sign_in"
	calledState   = "called-state"
	calledSignIn  = "https://called.example/sign-in"
	signInKey     = "sign_in"
	signInURL     = "https://github.example/login/oauth/authorize?state=x"
	signInMessage = "Sign in to GitHub for workspace-manager."
	nameArg       = "name"
	errorArg      = "error"
	ownState      = "resume here"
	accept        = "accept"
	decline       = "decline"
	cancel        = "cancel"
	userHeader    = "X-User"
	unrelatedErr  = "backend unavailable"
	unrelatedArg  = "unrelated"
)

// errExpired is how a sealer reports authentic state past its expiry, as
// mcp-oauth's requeststate.ErrExpired does.
var errExpired error = expiredError{}

type expiredError struct{}

func (expiredError) Error() string { return "expired state" }
func (expiredError) Expired() bool { return true }

// user stands in for the validated user type, such as mcp-oauth's
// *providers.UserInfo.
type user struct{ Issuer, Subject string }

type userKey struct{}

func userFrom(ctx context.Context) (user, bool) {
	u, ok := ctx.Value(userKey{}).(user)
	return u, ok
}

// fakeSealer binds the state to the user and request in clear text.
type fakeSealer struct {
	mu     sync.Mutex
	lapsed bool
}

type sealed struct {
	User    user
	Request string
	Payload []byte
}

func (f *fakeSealer) Seal(u user, request string, payload []byte, _ time.Duration) (string, error) {
	raw, err := json.Marshal(sealed{u, request, payload})
	return base64.RawURLEncoding.EncodeToString(raw), err
}

func (f *fakeSealer) Open(u user, request, value string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.lapsed {
		return nil, errExpired
	}
	raw, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil {
		return nil, err
	}
	var s sealed
	if err := json.Unmarshal(raw, &s); err != nil {
		return nil, err
	}
	if s.User != u || s.Request != request {
		return nil, errors.New("not for this user and request")
	}
	return s.Payload, nil
}

func (f *fakeSealer) lapse() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lapsed = true
}

// person is who calls the relay server, and how.
type person struct {
	user   string
	url    bool
	legacy bool
}

var (
	alice     = person{user: aliceID, url: true}
	bob       = person{user: bobID, url: true}
	nobody    = person{url: true}
	plain     = person{user: aliceID}
	legacyURL = person{user: aliceID, url: true, legacy: true}
)

// answer is a retry of a call that needed input.
type answer struct {
	requestState string
	key          string
	action       string
}

// outcome is what a caller got, in SDK-neutral terms.
type outcome struct {
	needsInput   bool
	key          string
	url          string
	message      string
	requestState string

	toolError bool
	text      string
	links     []string

	err           error
	invalidParams bool
	requiredURLs  []string
}

func (o outcome) answer(action string) *answer {
	return &answer{requestState: o.requestState, key: o.key, action: action}
}

// calledCall is one tools/call the called server served.
type calledCall struct {
	declaredURL  bool
	requestState string
	action       string
}

type calledLog struct {
	mu    sync.Mutex
	calls []calledCall
}

func (c *calledLog) add(call calledCall) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls = append(c.calls, call)
}

func (c *calledLog) all() []calledCall {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]calledCall(nil), c.calls...)
}

// lookup is the called server's tool: an input required result to a
// 2026-07-28 caller declaring URL mode elicitation, an auth_required tool
// error to any other. An accepted answer with its requestState finds name.
func lookup(c calledCall, name string) (text string, toolError, asks bool) {
	switch {
	case c.action == accept && c.requestState == calledState:
		return "found " + name, false, false
	case c.action != "":
		return "the sign-in was not accepted", true, false
	case c.declaredURL:
		return "", false, true
	default:
		return "auth_required: sign in at " + calledSignIn, true, false
	}
}

type setup struct {
	disabled bool
	sealer   *fakeSealer
}

// sdk serves a relay server and a called server with one SDK and calls the
// relay server with that SDK's client. The relay server serves ownTool,
// which elicits a sign-in of its own; relayTool, which looks the name up on
// the called server; bestEffort, which ignores a failed lookup; and
// goErrorTool, which answers with a Go error. The caller is the person the
// X-User header names; without it there is no validated caller.
type sdk interface {
	serve(t *testing.T, s setup, called *calledLog) string
	call(t *testing.T, endpoint string, p person, tool string, args map[string]any, a *answer) outcome
}

func sdks() map[string]sdk {
	return map[string]sdk{"mcp-go": mcpgoSDK{}, "official Go SDK": gosdkSDK{}}
}

// ownToolText is what ownTool returns for an answer.
func ownToolText(action string, state []byte) string {
	return "own answer: " + action + " with " + string(state)
}

var goArgs = map[string]any{nameArg: "go"}

func TestContract(t *testing.T) {
	for name, s := range sdks() {
		t.Run(name, func(t *testing.T) {
			serve := func(t *testing.T, cfg setup) (string, *calledLog) {
				if cfg.sealer == nil {
					cfg.sealer = &fakeSealer{}
				}
				called := &calledLog{}
				return s.serve(t, cfg, called), called
			}

			t.Run("elicit and accept", func(t *testing.T) {
				endpoint, _ := serve(t, setup{})
				first := s.call(t, endpoint, alice, ownTool, nil, nil)
				require.True(t, first.needsInput, first.text)
				require.Equal(t, signInKey, first.key)
				require.Equal(t, signInURL, first.url)
				require.Equal(t, signInMessage, first.message)
				require.NotEmpty(t, first.requestState)

				res := s.call(t, endpoint, alice, ownTool, nil, first.answer(accept))
				require.NoError(t, res.err)
				require.Equal(t, ownToolText(accept, []byte(ownState)), res.text)
			})

			t.Run("decline and cancel reach the tool", func(t *testing.T) {
				endpoint, _ := serve(t, setup{})
				first := s.call(t, endpoint, alice, ownTool, nil, nil)
				for _, action := range []string{decline, cancel} {
					res := s.call(t, endpoint, alice, ownTool, nil, first.answer(action))
					require.Equal(t, ownToolText(action, []byte(ownState)), res.text)
				}
			})

			t.Run("wrong user", func(t *testing.T) {
				endpoint, _ := serve(t, setup{})
				first := s.call(t, endpoint, alice, ownTool, nil, nil)
				res := s.call(t, endpoint, bob, ownTool, nil, first.answer(accept))
				require.True(t, res.invalidParams, "%v", res.err)
				require.ErrorContains(t, res.err, "invalid requestState")
			})

			t.Run("tampered state", func(t *testing.T) {
				endpoint, _ := serve(t, setup{})
				first := s.call(t, endpoint, alice, ownTool, nil, nil)
				tampered := first.answer(accept)
				tampered.requestState = "x" + tampered.requestState
				res := s.call(t, endpoint, alice, ownTool, nil, tampered)
				require.True(t, res.invalidParams, "%v", res.err)
				require.ErrorContains(t, res.err, "invalid requestState")
			})

			t.Run("unknown action", func(t *testing.T) {
				endpoint, _ := serve(t, setup{})
				first := s.call(t, endpoint, alice, ownTool, nil, nil)
				res := s.call(t, endpoint, alice, ownTool, nil, first.answer("maybe"))
				require.True(t, res.invalidParams, "%v", res.err)
				require.ErrorContains(t, res.err, "invalid input response")
			})

			t.Run("expired state elicits again", func(t *testing.T) {
				sealer := &fakeSealer{}
				endpoint, _ := serve(t, setup{sealer: sealer})
				first := s.call(t, endpoint, alice, ownTool, nil, nil)
				sealer.lapse()
				res := s.call(t, endpoint, alice, ownTool, nil, first.answer(accept))
				require.NoError(t, res.err)
				require.True(t, res.needsInput)
			})

			t.Run("decline and cancel reach the tool after the state expired", func(t *testing.T) {
				sealer := &fakeSealer{}
				endpoint, _ := serve(t, setup{sealer: sealer})
				first := s.call(t, endpoint, alice, ownTool, nil, nil)
				sealer.lapse()
				for _, action := range []string{decline, cancel} {
					res := s.call(t, endpoint, alice, ownTool, nil, first.answer(action))
					require.NoError(t, res.err)
					require.Equal(t, ownToolText(action, nil), res.text)
				}
			})

			t.Run("disabled elicitor or no caller", func(t *testing.T) {
				for name, tc := range map[string]struct {
					setup  setup
					person person
				}{
					"disabled":  {setup{disabled: true}, alice},
					"no caller": {setup{}, nobody},
				} {
					t.Run(name, func(t *testing.T) {
						endpoint, called := serve(t, tc.setup)
						res := s.call(t, endpoint, tc.person, relayTool, goArgs, &answer{requestState: "state", key: "k", action: accept})
						require.True(t, res.invalidParams, "%v", res.err)
						require.ErrorContains(t, res.err, "invalid requestState")
						require.Empty(t, called.all())

						res = s.call(t, endpoint, tc.person, relayTool, goArgs, nil)
						require.NoError(t, res.err)
						require.True(t, res.toolError)
						require.Contains(t, res.text, "auth_required: sign in at "+calledSignIn)
						require.False(t, called.all()[0].declaredURL)
					})
				}
			})

			t.Run("caller without URL mode", func(t *testing.T) {
				endpoint, called := serve(t, setup{})
				res := s.call(t, endpoint, plain, ownTool, nil, nil)
				require.NoError(t, res.err)
				require.False(t, res.needsInput)
				require.True(t, res.toolError)
				require.Equal(t, signInMessage+" Retry from an MCP client that supports URL mode elicitation.", res.text)
				require.NotContains(t, res.text, signInURL, "the URL does not reach the model")
				require.Empty(t, res.links)

				res = s.call(t, endpoint, plain, relayTool, goArgs, nil)
				require.False(t, res.needsInput)
				require.Contains(t, res.text, "auth_required: sign in at "+calledSignIn)
				require.False(t, called.all()[0].declaredURL)
			})

			t.Run("2025-11-25 caller", func(t *testing.T) {
				endpoint, called := serve(t, setup{})
				res := s.call(t, endpoint, legacyURL, ownTool, nil, nil)
				require.Equal(t, []string{signInURL}, res.requiredURLs, "%v", res.err)

				res = s.call(t, endpoint, legacyURL, relayTool, goArgs, nil)
				require.Equal(t, []string{calledSignIn}, res.requiredURLs, "%v", res.err)
				require.True(t, called.all()[0].declaredURL)
			})

			t.Run("relay through a called server", func(t *testing.T) {
				endpoint, called := serve(t, setup{})
				first := s.call(t, endpoint, alice, relayTool, goArgs, nil)
				require.NoError(t, first.err)
				require.True(t, first.needsInput, first.text)
				require.Equal(t, calledSignIn, first.url)
				require.Equal(t, "Sign in to GitHub for the called server.", first.message)
				require.NotEqual(t, calledState, first.requestState)

				res := s.call(t, endpoint, bob, relayTool, goArgs, first.answer(accept))
				require.True(t, res.invalidParams, "%v", res.err)
				res = s.call(t, endpoint, alice, relayTool, map[string]any{nameArg: "rust"}, first.answer(accept))
				require.True(t, res.invalidParams, "%v", res.err)
				require.Len(t, called.all(), 1)

				res = s.call(t, endpoint, alice, relayTool, goArgs, first.answer(accept))
				require.NoError(t, res.err)
				require.False(t, res.toolError, res.text)
				require.Equal(t, "found go", res.text)

				calls := called.all()
				require.Len(t, calls, 2)
				require.True(t, calls[0].declaredURL)
				require.Empty(t, calls[0].requestState)
				require.Equal(t, calledCall{declaredURL: true, requestState: calledState, action: accept}, calls[1])
			})

			t.Run("relayed decline and cancel run nothing", func(t *testing.T) {
				for _, action := range []string{decline, cancel} {
					endpoint, called := serve(t, setup{})
					first := s.call(t, endpoint, alice, relayTool, goArgs, nil)
					res := s.call(t, endpoint, alice, relayTool, goArgs, first.answer(action))
					require.NoError(t, res.err)
					require.True(t, res.toolError)
					require.Equal(t, relayTool+" did not run: the URL mode elicitation a called server requested was answered with "+action+".", res.text)
					require.Len(t, called.all(), 1)
				}
			})

			t.Run("relayed decline and cancel run nothing after the state expired", func(t *testing.T) {
				for _, action := range []string{decline, cancel} {
					sealer := &fakeSealer{}
					endpoint, called := serve(t, setup{sealer: sealer})
					first := s.call(t, endpoint, alice, relayTool, goArgs, nil)
					sealer.lapse()
					res := s.call(t, endpoint, alice, relayTool, goArgs, first.answer(action))
					require.NoError(t, res.err)
					require.True(t, res.toolError)
					require.Equal(t, relayTool+" did not run: the URL mode elicitation a called server requested was answered with "+action+".", res.text)
					require.Len(t, called.all(), 1)
				}
			})

			t.Run("Go error wrapping ErrURLElicitationRequired is relayed", func(t *testing.T) {
				endpoint, called := serve(t, setup{})
				first := s.call(t, endpoint, alice, goErrorTool, nil, nil)
				require.NoError(t, first.err)
				require.True(t, first.needsInput, first.text)
				require.Equal(t, calledSignIn, first.url)

				res := s.call(t, endpoint, alice, goErrorTool, nil, first.answer(accept))
				require.NoError(t, res.err)
				require.Equal(t, "found go", res.text)
				require.Len(t, called.all(), 2)
			})

			t.Run("unrelated Go error is unchanged", func(t *testing.T) {
				endpoint, _ := serve(t, setup{})
				res := s.call(t, endpoint, alice, goErrorTool, map[string]any{errorArg: unrelatedArg}, nil)
				require.ErrorContains(t, res.err, unrelatedErr)
				require.False(t, res.needsInput)
			})

			t.Run("successful result is kept", func(t *testing.T) {
				endpoint, _ := serve(t, setup{})
				res := s.call(t, endpoint, alice, bestEffort, nil, nil)
				require.NoError(t, res.err)
				require.False(t, res.needsInput)
				require.False(t, res.toolError)
				require.Contains(t, res.text, "URL elicitation required; nothing was changed")
				require.NotContains(t, res.text, calledSignIn, "the URL does not reach the model")
			})
		})
	}
}

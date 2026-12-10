package urlelicitation

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/giantswarm/mcp-toolkit/urlelicitation"
)

var errLapsed = errors.New("lapsed")

// plainSealer keeps the payload in clear text, bound to the user and request.
type plainSealer struct {
	sealErr, openErr error
	ttl              time.Duration
}

type plainSealed struct {
	User, Request string
	Payload       []byte
}

func (s *plainSealer) Seal(user, request string, payload []byte, ttl time.Duration) (string, error) {
	if s.sealErr != nil {
		return "", s.sealErr
	}
	s.ttl = ttl
	raw, err := json.Marshal(plainSealed{user, request, payload})
	return string(raw), err
}

func (s *plainSealer) Open(user, request, sealed string) ([]byte, error) {
	if s.openErr != nil {
		return nil, s.openErr
	}
	var p plainSealed
	if err := json.Unmarshal([]byte(sealed), &p); err != nil {
		return nil, err
	}
	if p.User != user || p.Request != request {
		return nil, errors.New("not for this user and request")
	}
	return p.Payload, nil
}

const (
	exampleURL    = "https://a.example/sign-in"
	signInMessage = "Sign in."
	asksText      = "asks"
)

func elicitor(t *testing.T, s urlelicitation.Sealer[string], opts ...Option) *Elicitor[string] {
	t.Helper()
	e, err := New(s, opts...)
	require.NoError(t, err)
	return e
}

func requireInvalid(t *testing.T, err, sentinel error) {
	t.Helper()
	require.ErrorIs(t, err, sentinel)
	var invalid *InvalidParamsError
	require.ErrorAs(t, err, &invalid)
}

func TestNew(t *testing.T) {
	_, err := New[string](nil)
	require.Error(t, err)
	_, err = New[string]((*plainSealer)(nil))
	require.Error(t, err)
	for name, opt := range map[string]Option{"nil option": nil, "nil expired": WithExpired(nil), "nil logger": WithLogger(nil)} {
		t.Run(name, func(t *testing.T) {
			_, err := New[string](&plainSealer{}, opt)
			require.Error(t, err)
		})
	}
	log := slog.New(slog.DiscardHandler)
	require.Same(t, log, elicitor(t, &plainSealer{}, WithLogger(log)).Logger())
}

func TestSealOpen(t *testing.T) {
	for name, tc := range map[string]struct {
		opts []Option
		want time.Duration
	}{
		"default":     {nil, urlelicitation.DefaultTTL},
		"set":         {[]Option{WithTTL(time.Minute)}, time.Minute},
		"nonpositive": {[]Option{WithTTL(0)}, urlelicitation.DefaultTTL},
	} {
		t.Run(name, func(t *testing.T) {
			s := &plainSealer{}
			e := elicitor(t, s, tc.opts...)
			sealed, err := e.Seal("alice", "b", "k", []byte("state"))
			require.NoError(t, err)
			require.Equal(t, tc.want, s.ttl)
			opened, err := e.Open("alice", "b", sealed)
			require.NoError(t, err)
			require.Equal(t, &Opened{Key: "k", State: []byte("state")}, opened)
		})
	}
}

func TestSealError(t *testing.T) {
	sealErr := errors.New("missing client ID")
	_, err := elicitor(t, &plainSealer{sealErr: sealErr}).Seal("alice", "b", "k", nil)
	require.ErrorIs(t, err, sealErr)
}

func TestOpenRejects(t *testing.T) {
	s := &plainSealer{}
	e := elicitor(t, s)
	sealed, err := e.Seal("alice", "b", "k", nil)
	require.NoError(t, err)

	_, err = e.Open("bob", "b", sealed)
	requireInvalid(t, err, urlelicitation.ErrInvalidRequestState)
	_, err = e.Open("alice", "other", sealed)
	requireInvalid(t, err, urlelicitation.ErrInvalidRequestState)

	noKey, err := json.Marshal(plainSealed{"alice", "b", []byte(`{}`)})
	require.NoError(t, err)
	_, err = e.Open("alice", "b", string(noKey))
	requireInvalid(t, err, urlelicitation.ErrInvalidRequestState)

	s.openErr = errLapsed
	_, err = e.Open("alice", "b", sealed)
	requireInvalid(t, err, errLapsed)

	opened, err := elicitor(t, s, WithExpired(func(err error) bool { return errors.Is(err, errLapsed) })).Open("alice", "b", sealed)
	require.NoError(t, err)
	require.Nil(t, opened)
}

type expiryError bool

func (e expiryError) Error() string { return "expiry" }
func (e expiryError) Expired() bool { return bool(e) }

func TestOpenLapsesByDefaultOnExpired(t *testing.T) {
	s := &plainSealer{}
	e := elicitor(t, s)
	sealed, err := e.Seal("alice", "b", "k", nil)
	require.NoError(t, err)

	s.openErr = fmt.Errorf("open: %w", expiryError(true))
	opened, err := e.Open("alice", "b", sealed)
	require.NoError(t, err)
	require.Nil(t, opened)

	s.openErr = expiryError(false)
	_, err = e.Open("alice", "b", sealed)
	requireInvalid(t, err, expiryError(false))
}

func TestCheckAction(t *testing.T) {
	for _, action := range []string{ActionAccept, ActionDecline, ActionCancel} {
		require.NoError(t, CheckAction(action))
	}
	requireInvalid(t, CheckAction("maybe"), urlelicitation.ErrInvalidResponse)
	requireInvalid(t, NotAnElicitationResult("k"), urlelicitation.ErrInvalidResponse)
	requireInvalid(t, RefusedState("no validated caller"), urlelicitation.ErrInvalidRequestState)
	require.Equal(t, urlelicitation.ErrInvalidResponse.Error()+`: action "maybe"`, CheckAction("maybe").Error())
}

func TestValidateParams(t *testing.T) {
	require.NoError(t, ValidateParams(urlelicitation.URLParams{Key: "k", Message: "m", URL: exampleURL}))
	require.Error(t, ValidateParams(urlelicitation.URLParams{Message: "m", URL: exampleURL}))
	require.Error(t, ValidateParams(urlelicitation.URLParams{Key: "k", URL: exampleURL}))
	for _, raw := range []string{"http://a.example", "https://u:p@a.example/", "/relative", "javascript:alert(1)", "https://", ":"} {
		require.Error(t, ValidateURL(raw), raw)
	}
	require.Error(t, ReservedKey(urlelicitation.URLParams{Key: RelayKey}))
	require.NoError(t, ReservedKey(urlelicitation.URLParams{Key: "k"}))
	require.Equal(t, "Sign in. Retry from an MCP client that supports URL mode elicitation.", FallbackText(urlelicitation.URLParams{Message: signInMessage, URL: exampleURL}))
}

func TestBinding(t *testing.T) {
	bind := func(name string, args any) string {
		b, err := Binding(name, args)
		require.NoError(t, err)
		return b
	}
	raw := func(name, args string) string {
		b, err := RawBinding(name, json.RawMessage(args))
		require.NoError(t, err)
		return b
	}
	require.Equal(t, bind("t", map[string]any{"a": 1, "b": "x"}), bind("t", map[string]any{"b": "x", "a": 1}))
	require.NotEqual(t, bind("t", map[string]any{"a": 1}), bind("t", map[string]any{"a": 2}))
	require.NotEqual(t, bind("t", nil), bind("u", nil))
	require.Equal(t, raw("t", `{"b":"x","a":1}`), raw("t", ` { "a": 1, "b": "x" } `))
	require.Equal(t, bind("t", map[string]any{"a": 1, "b": "x"}), raw("t", `{"b":"x","a":1}`))
	require.NotEqual(t, raw("t", `{"a":12345678901234567890}`), raw("t", `{"a":12345678901234567891}`))
	require.Equal(t, bind("t", nil), raw("t", ""))
	_, err := RawBinding("t", json.RawMessage(`{`))
	require.Error(t, err)
	_, err = Binding("t", func() {})
	require.Error(t, err)
}

func TestIsNil(t *testing.T) {
	var s *plainSealer
	require.True(t, IsNil(nil))
	require.True(t, IsNil(s))
	require.True(t, IsNil(map[string]int(nil)))
	require.False(t, IsNil(""))
	require.False(t, IsNil(&plainSealer{}))
}

type input struct {
	method  string
	url     bool
	message string
	link    string
}

func readInput(in input) Input {
	return Input{Kind: in.method, URL: in.url, Message: in.message, Link: in.link}
}

func TestReadRelayed(t *testing.T) {
	r, err := ReadRelayed(map[string]input{"k": {"elicitation/create", true, signInMessage, exampleURL}}, readInput, "s")
	require.NoError(t, err)
	require.Equal(t, &Relayed{Key: "k", Message: signInMessage, URL: exampleURL, RequestState: "s"}, r)

	for name, inputs := range map[string]map[string]input{
		"none":       {},
		"two":        {"a": {url: true, link: exampleURL}, "b": {url: true, link: exampleURL}},
		"form":       {"k": {method: "elicitation/create"}},
		"plain http": {"k": {url: true, link: "http://a.example"}},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := ReadRelayed(inputs, readInput, "")
			require.Error(t, err)
		})
	}
}

// fake is a tool result: text, and whether it is a tool error.
type fake struct {
	text    string
	isError bool
	state   []byte
}

var errLegacy = errors.New("URL elicitation required")

func fakeServer(answer *Answer, supportsURL bool, next func(context.Context) (*fake, error), elicitErr error) Server[*fake] {
	return Server[*fake]{
		Tool:        "tool",
		Answer:      answer,
		SupportsURL: supportsURL,
		Next:        next,
		IsError:     func(f *fake) bool { return f != nil && f.isError },
		ToolError:   func(message string) *fake { return &fake{text: message, isError: true} },
		Elicit: func(p urlelicitation.URLParams, state []byte) (*fake, error) {
			if elicitErr != nil {
				return nil, elicitErr
			}
			return &fake{text: p.Key + " " + p.URL, state: state}, nil
		},
		URLElicitationRequired: func(err error) bool { return errors.Is(err, errLegacy) },
	}
}

// asking calls a called server that asks for a sign-in unless the retry
// accepts, then returns what the tool makes of it.
func asking(retries *[]*Retry, then func(*fake, error) (*fake, error)) func(context.Context) (*fake, error) {
	return func(ctx context.Context) (*fake, error) {
		res, err := Call(ctx, Client[*fake]{
			Target: func() (string, error) { return "target", nil },
			Call: func(_ context.Context, relayed bool, retry *Retry) (*fake, error) {
				*retries = append(*retries, retry)
				if retry != nil && retry.Action == ActionAccept {
					return &fake{text: "found"}, nil
				}
				return &fake{text: asksText}, nil
			},
			Relayed: func(f *fake) (*Relayed, error) {
				if f.text != asksText {
					return nil, nil
				}
				return &Relayed{Key: "called", Message: signInMessage, URL: exampleURL, RequestState: "called-state"}, nil
			},
		})
		return then(res, err)
	}
}

func toolError(res *fake, err error) (*fake, error) {
	if err != nil {
		return &fake{text: err.Error(), isError: true}, nil
	}
	return res, nil
}

func TestServeRoundTrip(t *testing.T) {
	e := elicitor(t, &plainSealer{})
	var retries []*Retry
	res, err := Serve(t.Context(), e, fakeServer(nil, true, asking(&retries, toolError), nil))
	require.NoError(t, err)
	require.Equal(t, RelayKey+" "+exampleURL, res.text)
	require.Equal(t, []*Retry{nil}, retries)

	answer := &Answer{Key: RelayKey, Action: ActionAccept, State: res.state}
	res, err = Serve(t.Context(), e, fakeServer(answer, false, asking(&retries, toolError), nil))
	require.NoError(t, err)
	require.Equal(t, "found", res.text)
	require.Equal(t, &Retry{Target: "target", Key: "called", Action: ActionAccept, RequestState: "called-state"}, retries[1])

	for _, action := range []string{ActionDecline, ActionCancel} {
		res, err = Serve(t.Context(), e, fakeServer(&Answer{Key: RelayKey, Action: action, State: answer.State}, true, nil, nil))
		require.NoError(t, err)
		require.True(t, res.isError)
		require.Equal(t, "tool did not run: the URL mode elicitation a called server requested was answered with "+action+".", res.text)
	}
}

func TestServeRefusesMalformedRelayState(t *testing.T) {
	_, err := Serve(t.Context(), elicitor(t, &plainSealer{}), fakeServer(&Answer{Key: RelayKey, Action: ActionAccept, State: []byte(`{"t":""}`)}, true, nil, nil))
	requireInvalid(t, err, urlelicitation.ErrInvalidRequestState)
}

func TestServeWithoutURLSupportRunsTheToolAsIs(t *testing.T) {
	var retries []*Retry
	res, err := Serve(t.Context(), elicitor(t, &plainSealer{}), fakeServer(nil, false, asking(&retries, toolError), nil))
	require.NoError(t, err)
	require.True(t, res.isError)
	require.Equal(t, "URL elicitation required: Sign in.", res.text)
	require.NotContains(t, res.text, exampleURL)
}

func TestServeOwnAnswerPassesThrough(t *testing.T) {
	ran := false
	_, err := Serve(t.Context(), elicitor(t, &plainSealer{}), fakeServer(&Answer{Key: "own", Action: ActionDecline}, false, func(context.Context) (*fake, error) {
		ran = true
		return &fake{}, nil
	}, nil))
	require.NoError(t, err)
	require.True(t, ran)
}

func TestServeGoErrors(t *testing.T) {
	e := elicitor(t, &plainSealer{})
	var retries []*Retry
	wrap := func(_ *fake, err error) (*fake, error) { return nil, errors.Join(errors.New("lookup"), err) }
	res, err := Serve(t.Context(), e, fakeServer(nil, true, asking(&retries, wrap), nil))
	require.NoError(t, err)
	require.Equal(t, RelayKey+" "+exampleURL, res.text)

	unrelated := errors.New("backend unavailable")
	_, err = Serve(t.Context(), e, fakeServer(nil, true, asking(&retries, func(*fake, error) (*fake, error) { return nil, unrelated }), nil))
	require.ErrorIs(t, err, unrelated)

	unrecorded := func(context.Context) (*fake, error) { return nil, urlelicitation.ErrURLElicitationRequired }
	_, err = Serve(t.Context(), e, fakeServer(nil, true, unrecorded, nil))
	require.ErrorIs(t, err, urlelicitation.ErrURLElicitationRequired)

	kept := func(*fake, error) (*fake, error) { return &fake{text: "partial"}, nil }
	res, err = Serve(t.Context(), e, fakeServer(nil, true, asking(&retries, kept), nil))
	require.NoError(t, err)
	require.Equal(t, "partial", res.text)
}

func TestServeElicitErrors(t *testing.T) {
	var logs bytes.Buffer
	e := elicitor(t, &plainSealer{}, WithLogger(slog.New(slog.NewTextHandler(&logs, nil))))
	var retries []*Retry
	sealErr := errors.New("missing client ID")
	_, err := Serve(t.Context(), e, fakeServer(nil, true, asking(&retries, toolError), sealErr))
	require.ErrorIs(t, err, sealErr)
	require.Contains(t, logs.String(), "URL elicitation relay failed")
	require.Contains(t, logs.String(), "tool=tool")

	logs.Reset()
	_, err = Serve(t.Context(), e, fakeServer(nil, true, asking(&retries, toolError), errLegacy))
	require.ErrorIs(t, err, errLegacy)
	require.Empty(t, logs.String())
}

func TestCallOutsideServe(t *testing.T) {
	c := Client[*fake]{
		Target: func() (string, error) { t.Fatal("no target outside Serve"); return "", nil },
		Call: func(_ context.Context, relayed bool, retry *Retry) (*fake, error) {
			require.False(t, relayed)
			require.Nil(t, retry)
			return &fake{text: asksText}, nil
		},
		Relayed: func(*fake) (*Relayed, error) { return &Relayed{Message: signInMessage, URL: exampleURL}, nil },
	}
	_, err := Call(t.Context(), c)
	require.ErrorIs(t, err, urlelicitation.ErrURLElicitationRequired)
	require.EqualError(t, err, "URL elicitation required: Sign in.")
	require.NoError(t, PendingInput(t.Context()))

	readErr := errors.New("form mode")
	c.Relayed = func(*fake) (*Relayed, error) { return nil, readErr }
	_, err = Call(t.Context(), c)
	require.ErrorIs(t, err, readErr)

	callErr := errors.New("transport")
	c.Call = func(context.Context, bool, *Retry) (*fake, error) { return nil, callErr }
	_, err = Call(t.Context(), c)
	require.ErrorIs(t, err, callErr)
}

func TestCallTargetError(t *testing.T) {
	targetErr := errors.New("arguments")
	ctx := context.WithValue(t.Context(), relayContextKey{}, &relay{})
	_, err := Call(ctx, Client[*fake]{Target: func() (string, error) { return "", targetErr }})
	require.ErrorIs(t, err, targetErr)
}

func TestPendingInput(t *testing.T) {
	r := &relay{}
	ctx := context.WithValue(t.Context(), relayContextKey{}, r)
	require.NoError(t, PendingInput(ctx))
	r.record("a", &Relayed{Key: "first", Message: signInMessage, URL: exampleURL})
	r.record("b", &Relayed{Key: "second"})
	require.Equal(t, "first", r.pending().relayed.Key)
	err := PendingInput(ctx)
	require.ErrorIs(t, err, urlelicitation.ErrURLElicitationRequired)
	require.EqualError(t, err, "URL elicitation required; nothing was changed, complete the URL mode elicitation before retrying: "+signInMessage)
}

func TestRelayAnswersOnlyTheTargetOnce(t *testing.T) {
	r := &relay{retry: &Retry{Target: "a", RequestState: "s"}}
	require.Nil(t, r.answer("b"))
	require.Equal(t, "s", r.answer("a").RequestState)
	require.Nil(t, r.answer("a"))
}

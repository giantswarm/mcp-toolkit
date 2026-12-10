// Package urlelicitation holds the SDK-neutral names of MCP URL mode
// elicitation: the [Sealer] that binds requestState to a validated caller
// and request, the [URLParams] of one URL, [DefaultTTL] and the errors both
// SDK packages return. The SDK packages ask a tool's caller to open a URL,
// such as a third-party sign-in, and relay such a request from a server the
// tool called:
//
//   - github.com/giantswarm/mcp-toolkit/urlelicitation/mcpgo for mcp-go.
//   - github.com/giantswarm/mcp-toolkit/urlelicitation/gosdk for the
//     official Go SDK.
//
// Both use the values declared here, so errors.Is matches an error from
// either against the same variable.
package urlelicitation

import (
	"errors"
	"time"
)

// Sealer seals state for a validated user of type U and an originating
// request, and opens it again for the same user and request. mcp-oauth's
// requeststate.Sealer implements Sealer[*providers.UserInfo] and binds the
// issuer, subject, OAuth client and current actor.
//
// Open reports authentic state past its expiry with an error that has an
// Expired() bool method returning true, the way net.Error reports Timeout().
// The SDK packages then elicit again instead of rejecting the call.
// mcp-oauth's requeststate.ErrExpired does this from v1.32.0.
type Sealer[U any] interface {
	Seal(user U, request string, payload []byte, ttl time.Duration) (string, error)
	Open(user U, request, sealed string) ([]byte, error)
}

// URLParams is one URL the caller is asked to open: the specification's
// ElicitRequestURLParams and the inputRequests key it is sent under.
type URLParams struct {
	// Key names the request in inputRequests.
	Key string
	// Message tells the person why the interaction is needed, naming the
	// server that asks.
	Message string
	// URL is the https URL to open. It must not be pre-authenticated.
	URL string
}

var (
	// ErrInvalidRequestState is a requestState that fails verification: not
	// sealed by this server, changed, or issued to another person or request.
	ErrInvalidRequestState = errors.New("urlelicitation: invalid requestState")
	// ErrInvalidResponse is an input response that is not an elicitation
	// result with a known action.
	ErrInvalidResponse = errors.New("urlelicitation: invalid input response")
	// ErrURLElicitationRequired is a call made through the relay that the
	// called server answered with a URL mode elicitation. The error text
	// carries the message and leaves the URL out, as the fallback of Elicit
	// does.
	ErrURLElicitationRequired = errors.New("URL elicitation required")

	// ErrURLInputRequired is ErrURLElicitationRequired.
	//
	// Deprecated: Use ErrURLElicitationRequired.
	ErrURLInputRequired = ErrURLElicitationRequired
)

// DefaultTTL is how long a caller has to answer.
const DefaultTTL = 15 * time.Minute

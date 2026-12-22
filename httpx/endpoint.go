package httpx

import (
	"errors"
	"net/url"
	"regexp"
)

// The reasons ValidateEndpointURL refuses a URL. None of them repeats the URL,
// which may carry a credential.
var (
	ErrInvalidEndpointURL      = errors.New("requires an absolute http or https URL")
	ErrCredentialInEndpointURL = errors.New("must not carry a credential: no user information, fragment or query parameter named like one")
)

const redacted = "REDACTED"

// credentialParameter matches a query parameter name that suggests a
// credential. It is broad on purpose: a refused harmless name can be renamed,
// an accepted credential is stored in the clear.
var credentialParameter = regexp.MustCompile(`(?i)(key|token|secret|password|passwd|auth|sig|credential)`)

// ValidateEndpointURL checks the URL of an endpoint a person configures and a
// server stores and calls. It accepts an absolute http or https URL without a
// credential in it: user information, a fragment, or a query parameter named
// like a credential. A query that does not parse is refused because it cannot
// be checked. The errors never contain the URL.
//
// It does not judge where the URL points. Callers that must keep requests off
// private addresses need their own check at connection time.
func ValidateEndpointURL(raw string) error {
	parsed, err := url.Parse(raw)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Hostname() == "" {
		return ErrInvalidEndpointURL
	}
	if parsed.User != nil || parsed.Fragment != "" {
		return ErrCredentialInEndpointURL
	}
	query, err := url.ParseQuery(parsed.RawQuery)
	if err != nil {
		return ErrCredentialInEndpointURL
	}
	for name := range query {
		if credentialParameter.MatchString(name) {
			return ErrCredentialInEndpointURL
		}
	}
	return nil
}

// RedactEndpointURL returns raw without what ValidateEndpointURL refuses as a
// credential, for showing a URL another writer stored. A URL without one is
// returned unchanged, and one that does not parse as "".
func RedactEndpointURL(raw string) string {
	parsed, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	changed := false
	if parsed.User != nil {
		parsed.User, changed = url.User(redacted), true
	}
	if parsed.Fragment != "" {
		parsed.Fragment, parsed.RawFragment, changed = "", "", true
	}
	query, err := url.ParseQuery(parsed.RawQuery)
	if err != nil {
		parsed.RawQuery = redacted
		return parsed.String()
	}
	credential := false
	for name := range query {
		if credentialParameter.MatchString(name) {
			query.Set(name, redacted)
			credential = true
		}
	}
	if credential {
		parsed.RawQuery = query.Encode()
	}
	if !changed && !credential {
		return raw
	}
	return parsed.String()
}

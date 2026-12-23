// Package problem defines the RFC 9457 problems that servers share, so the
// same failure has the same code and status on each of them. A failure its
// HTTP status describes has the type "about:blank"; the others have a type
// of their own. docs/problems.md documents them all.
//
// A server maps its own errors to a [Type], declares a Type of its own for a
// failure only it has, and answers MCP tool errors with the same Code. With
// the openapi module, convert the type:
//
//	openapi.ProblemType(problem.GrantRequired).New(detail)
package problem

import (
	"net/http"

	"github.com/giantswarm/mcp-toolkit/httpx"
)

// Type is a problem's stable identity. Its fields are those of
// openapi.ProblemType, in the same order, which keeps the two convertible.
type Type struct {
	// URI identifies the type and resolves to its documentation, or is
	// "about:blank" when the status says it all (RFC 9457 Section 4.2.1).
	URI string
	// Title is the same for every occurrence (RFC 9457 Section 3.1.3).
	Title string
	// Status is the HTTP status.
	Status int
	// Code is the short name clients switch on, sent as the member "code".
	Code string
}

// New is an occurrence of the type for [httpx.WriteProblem]. Detail must be
// safe to disclose to the caller. Add further members to Extensions.
func (t Type) New(detail string) httpx.Problem {
	return httpx.Problem{
		Type:       t.URI,
		Title:      t.Title,
		Status:     t.Status,
		Detail:     detail,
		Extensions: map[string]any{"code": t.Code},
	}
}

const docs = "https://github.com/giantswarm/mcp-toolkit/blob/main/docs/problems.md#"

// Problems their HTTP status does not describe.
var (
	// GrantRequired is a request that needs the person's grant of a provider
	// App, named in the member "apps".
	GrantRequired = Type{docs + "grant_required", "Provider App grant required", http.StatusForbidden, "grant_required"}
	// AuthRequired is a request that needs the person to sign in to another
	// server first.
	AuthRequired = Type{docs + "auth_required", "Sign-in to another server required", http.StatusForbidden, "auth_required"}
	// GitOpsOwned is a live write to an object that is applied from Git.
	GitOpsOwned = Type{docs + "gitops_owned", "Applied from Git", http.StatusConflict, "gitops_owned"}
	// AlreadyExists is a create of an object whose name is taken. Reading the
	// object again, as for a Conflict, does not help.
	AlreadyExists = Type{docs + "already_exists", "Already exists", http.StatusConflict, "already_exists"}
)

// Problems their HTTP status describes. The code is for MCP tool errors,
// which have no status.
var (
	// InvalidRequest is a request the caller must correct.
	InvalidRequest = blank(http.StatusBadRequest, "invalid_request")
	// InvalidToken is the caller's own access token being rejected (RFC 6750
	// Section 3.1). The response needs a WWW-Authenticate challenge (RFC 9110
	// Section 15.5.2), which mcp-oauth's ValidateToken adds. A credential of
	// the server or of a third party being rejected is not an InvalidToken: a
	// new access token does not fix it.
	InvalidToken = blank(http.StatusUnauthorized, "invalid_token")
	// Forbidden is a caller whose permissions do not allow the request.
	Forbidden = blank(http.StatusForbidden, "forbidden")
	// NotFound is an object that does not exist or that the caller may not
	// know about.
	NotFound = blank(http.StatusNotFound, "not_found")
	// Conflict is a request the current state does not allow.
	Conflict = blank(http.StatusConflict, "conflict")
	// RequestTooLarge is a request body over the server's limit.
	RequestTooLarge = blank(http.StatusRequestEntityTooLarge, "request_too_large")
	// Unsupported is an operation this installation does not offer.
	Unsupported = blank(http.StatusNotImplemented, "unsupported")
	// BackendError is a failure of a service behind the server.
	BackendError = blank(http.StatusBadGateway, "backend_error")
	// Unavailable is a temporary failure: the same request can succeed later.
	Unavailable = blank(http.StatusServiceUnavailable, "unavailable")
)

func blank(status int, code string) Type {
	return Type{"about:blank", http.StatusText(status), status, code}
}

# Problem types

The [`problem`](../problem) package defines the errors that servers share. A REST error is an [RFC 9457](https://www.rfc-editor.org/rfc/rfc9457) problem (`application/problem+json`): `type` is a section of this page and `code` repeats its name. An MCP tool error is a tool result with `isError`, whose text starts with `<code>: `.

```json
{
  "type": "https://github.com/giantswarm/mcp-toolkit/blob/main/docs/problems.md#grant_required",
  "title": "Provider App grant required",
  "status": 403,
  "detail": "Grant the GitHub App, then call again.",
  "code": "grant_required",
  "apps": ["github"]
}
```

A 401 tells the client to get a new access token, so it is only for the caller's own token. A missing or rejected third-party authorization is a 403, and a rejected credential of the server itself is a 502.

A server documents the types only it has, with a `type` URI of its own.

## invalid_request

400. The request is wrong. Correct it before repeating it.

## invalid_token

401. The caller's own access token was rejected ([RFC 6750](https://www.rfc-editor.org/rfc/rfc6750#section-3.1)). Get a new one, as the `WWW-Authenticate` challenge describes.

## forbidden

403. The caller's permissions do not allow the request, or the request must come from the person and not from an agent acting for them. A new access token does not change it.

## grant_required

403. The request needs the person's grant of a provider App, such as a GitHub App, and it is missing or no longer valid. `apps` names the Apps.

## auth_required

403. The request needs the person to sign in to another server first. `detail` names it.

## not_found

404. The object does not exist, or the caller may not know that it does.

## conflict

409. The current state does not allow the request. Read the object again, then decide.

## gitops_owned

409. The object is applied from Git, so a live write would be undone. Change it in Git.

## request_too_large

413. The request body is over the server's limit.

## unsupported

501. This installation does not offer the operation.

## backend_error

502. A service behind the server failed. The server's log has the details.

## unavailable

503. The server or a service behind it is not ready. Repeat the request later.

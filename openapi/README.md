# REST APIs from Go types

`github.com/giantswarm/mcp-toolkit/openapi` is an independent Go module, so
servers without a REST API do not acquire huma. A server registers each
operation with huma, using the operation's Go input and output types; the
OpenAPI 3.1 document, request validation and errors follow from those types.

```go
mux := http.NewServeMux()
api := openapi.New(mux, "model-manager", "v1")
huma.Register(api, huma.Operation{
	OperationID: "listModels",
	Method:      http.MethodGet,
	Path:        "/v1/models",
}, listModels)
```

`New` configures huma the same way for every server:

- No documentation UI. Huma's default UI loads scripts from a CDN.
- No document or schema routes. The document is committed to the repository
  instead, and a server that publishes it serves those bytes itself.
- Nothing added to response bodies or headers. Huma's default adds a `$schema`
  member and a `Link` header pointing at the schema routes.
- Errors are huma's RFC 9457 problem details (`application/problem+json`),
  the same format `httpx.WriteProblem` writes for routes outside the API. A
  body that does not match its schema, including an unknown member, is refused
  with 422; a body that is not valid JSON with 400. The error details name the
  location and the problem but never repeat the request's values, which huma
  would otherwise copy in (the whole request object for a missing or
  unexpected property).

## Coded problems and service extensions

Use `ProblemType` to define a stable `type` URI, `title`, HTTP status and
`code`, and call its `New` method for each occurrence. The URI is the primary
identifier under [RFC 9457](https://www.rfc-editor.org/rfc/rfc9457.html);
`code` is a convenience extension. Publish the type's meaning, title, status
and extensions at that URI. Prefer an absolute HTTPS URI under the server
owner's control. Keep `title` stable; put occurrence-specific information in
`detail` and structured extension fields.

Embed `openapi.Problem` in the server's own error struct to add typed fields:

```go
type Problem struct {
	openapi.Problem
	Apps         []string `json:"apps,omitempty"`
	PullRequests []string `json:"pullRequests,omitempty"`
}

var conflict = openapi.ProblemType{
	URI:    "https://example.com/problems/conflict",
	Title:  "Resource conflict",
	Status: http.StatusConflict,
	Code:   "conflict",
}

problem := &Problem{
	Problem:      *conflict.New("The resource already exists."),
	PullRequests: []string{"https://example.com/pulls/42"},
}
```

The embedded huma error model supplies `Error`, `GetStatus` and
`ContentType`; huma writes the problem's status as the actual HTTP status
and negotiates the problem media type. Typed fields stay at the top level
of the JSON object and appear in the generated OpenAPI schema. No custom
JSON marshaler is needed.

Install the service's classifier **once at startup, before registering any
operations or serving requests**:

```go
openapi.SetErrorFactory(func(ctx context.Context, refused *huma.ErrorModel) *Problem {
	return classify(ctx, refused)
})
api := openapi.New(mux, "my-server", "v1")
```

`classify` is the server's mapping from huma errors to its own problem
types. It receives the request context, status, message and validation
details. Return the same concrete problem type on every path, including
when status is zero: huma calls the factory at registration to discover the
error schema. Use the same type for errors returned from handlers, so huma
refusals and handler errors agree with the document. Build these with
`ProblemType.New`; calling huma's error constructors inside the classifier
would recurse into the factory.

`SetErrorFactory` replaces huma's **process-wide** `NewError` and
`NewErrorWithContext` hooks. Every huma API in the process must share the
same error type. It does not run on package import or when calling `Config`
or `New`. Calls without a request use `context.Background`; the classifier
must be safe to call concurrently.

`ProblemType.New` copies validation details without their `Value` fields.
The factory does the same before calling the classifier, and sanitizes its
result again. The response transformer in `Config` also covers directly
returned errors embedding `Problem`, including typed service extensions.
Location and message remain; the original detail objects are untouched.
Arbitrary custom error types that do not embed `Problem` must provide their
own value removal. This is not a general message redactor: the classifier
must keep `detail`, error messages and service extensions safe to disclose,
especially for internal errors.

## Routes and committed documents

Routes that are not huma operations stay on the same mux and are not in the
document. Redirects and pages can still be operations: return a
`*huma.StreamResponse` and write through `humago.Unwrap`, and declare their
responses in `huma.Operation.Responses`.

Keep the committed document current in a test:

```go
func TestOpenAPIDocumentIsCurrent(t *testing.T) {
	openapitest.AssertDocument(t, newAPI(), "../../api/openapi.yaml")
}
```

Run it with `OPENAPI_UPDATE=1` to rewrite the file.

Parameters in an embedded struct are read only when the embedded type is
exported. Huma skips an unexported embedded type without an error: its fields
stay empty and the request reaches the handler without them.

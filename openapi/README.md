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

# URL elicitation

The `urlelicitation/mcpgo` package implements MCP URL mode elicitation for mcp-go tools. It supports sensitive out-of-band interactions such as third-party authorization, API key collection and payment flows. Authorization to the MCP server itself belongs to MCP authorization, not elicitation.

The `urlelicitation` package at the module root is deprecated and will be removed in a later release. Replace the import path `github.com/giantswarm/mcp-toolkit/urlelicitation` with `github.com/giantswarm/mcp-toolkit/urlelicitation/mcpgo`. `Elicit`, `Result`, `New` and its options, `RequestBinding` and `SupportsURL` keep their behaviour. `FromInputRequired`, `Relayed`, `Elicitor.Relay`, `Result.Retry` and `RelayKey` are no longer exported: use `RelayMiddleware` and `RelayCall` instead.

For MCP 2026-07-28 clients declaring URL mode support, `Elicit` returns an `InputRequiredResult` with sealed `requestState`. `Result` verifies that state before reading the response. An `accept` action means consent to open the URL; the tool must verify that the external interaction completed.

## Relaying elicitations from called servers

A server whose tools call other MCP servers on the caller's behalf can pass those servers' URL elicitations on to its caller. The server supplies two things:

- an `Elicitor`, or nil when no requestState key is configured;
- a function that returns the validated caller from the request context, and false when there is none. With mcp-oauth this is `handler.UserInfoFromContext`.

```go
elicitor, err := mcpgo.New(sealer,
    mcpgo.WithExpired(func(err error) bool { return errors.Is(err, requeststate.ErrExpired) }),
    mcpgo.WithLogger(log),
)
...
s := server.NewMCPServer("name", "version",
    server.WithToolHandlerMiddleware(mcpgo.RelayMiddleware(elicitor, handler.UserInfoFromContext)),
)
```

The middleware can also wrap single tool handlers: `mcpgo.RelayMiddleware(elicitor, userOf)(handler)`.

Each call to another server goes through `RelayCall`, with the mcp-go client's `CallTool` or any function of the same shape:

```go
res, err := mcpgo.RelayCall(ctx, req, downstream.CallTool)
if err != nil {
    return nil, fmt.Errorf("look up the repository: %w", err)
}
```

The client must use `client.WithManualInputRoundTrips()`, so that an `InputRequiredResult` reaches `RelayCall` instead of the client's own handlers.

The middleware does the rest:

- With a nil `Elicitor`, or without a validated caller, a call carrying `requestState` is refused as invalid params, and any other call runs the tool as is.
- When the caller declared URL mode elicitation, `RelayCall` declares it to the called server and records the first URL elicitation the called server answers with. When the tool then returns an error result, or a Go error wrapping `ErrURLInputRequired`, the caller gets that elicitation in its place, sealed for the caller and the request. Any other Go error from the tool is returned as is.
- When the caller did not declare URL mode elicitation, `RelayCall` declares nothing, and the called server answers the way it answers any client without URL mode support.
- A retry that declines or cancels runs nothing: the caller gets a tool error saying the tool did not run.
- A retry that accepts runs the tool again. The next `RelayCall` to the call that asked sends the answer and the called server's own `requestState`, once.
- A tool's own elicitations, made with `Elicit`, pass through to the tool.
- A relay that fails is logged as a warning and fails the call. A `URLElicitationRequiredError` for a 2025-11-25 caller is not a failure.

A tool returns an error result, or the error from `RelayCall`, after a call that needs input, so the middleware relays it. A tool that returns a successful result despite such a call keeps that result. A tool with effects calls `PendingInput` before them: it returns an error wrapping `ErrURLInputRequired` while an elicitation awaits the caller, so a retry does not repeat effects that already ran.

## Sealing errors

For MCP 2026-07-28 callers declaring URL mode support, every `Sealer.Seal` error fails the call. With mcp-oauth's sealer, a missing user, issuer or subject returns `requeststate.ErrIncompleteIdentity`; a missing OAuth client ID returns `requeststate.ErrMissingClientID`. Either prevents the sealer from satisfying its binding requirements. A missing client ID does not by itself mean that the user is unauthenticated.

The tool must obtain the user from validated authentication context before calling `Elicit`, regardless of protocol revision or capabilities. MCP permits an omitted `requestState`; requiring a sealed continuation on the modern URL mode path is this package's policy. `New` rejects nil sealers, nil options, a nil expired predicate and a nil logger. `Result` never answers a `Sealer.Open` error other than an expired one as a first call; a retry whose state cannot be verified is an invalid-params error.

## Upgrading from v0.10 or v0.11

`WithSealErrorFallback`, available in v0.10.0 and v0.11.0, was removed in v0.12.0. Remove it from the options passed to `New`.

Modern URL mode calls propagate sealing errors even when application state is empty. Callers that relied on a plain URL after `ErrMissingClientID` must supply validated client identity before requesting a sealed continuation. Do not infer that client ID from an access token's resource audience.

## Earlier revisions and capabilities

Clients using MCP 2025-11-25 with URL mode support receive `URLElicitationRequiredError`. Clients without URL mode support receive the tool error containing the URL, with a `resource_link` from MCP 2025-06-18. These paths do not call the sealer or preserve application state. Tools serving them must authenticate the caller themselves and be able to restart from their arguments and server-side state.

## URL safety

URLs must use HTTPS without user information. This validation does not establish that a URL is safe: the application must exclude credentials, personal information and pre-authenticated access URLs. The web flow must verify that the person completing the interaction is the person who initiated it. Never treat an elicitation response as proof of authentication or completion. Relay only third-party interactions: a called server's sign-in to itself is MCP authorization, not URL elicitation.

See the [MCP elicitation specification](https://modelcontextprotocol.io/specification/2026-07-28/client/elicitation) and [multi round-trip requests](https://modelcontextprotocol.io/specification/2026-07-28/basic/patterns/mrtr).

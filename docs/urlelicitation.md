# URL elicitation

URL mode elicitation asks the person behind an MCP client to open a URL, for sensitive out-of-band interactions such as third-party authorization, API key collection and payment flows. Authorization to the MCP server itself belongs to MCP authorization, not elicitation.

| Package | Holds |
|---|---|
| `urlelicitation` | `Sealer`, `URLParams`, `DefaultTTL`, `ErrInvalidRequestState`, `ErrInvalidResponse`, `ErrURLElicitationRequired` |
| `urlelicitation/mcpgo` | The elicitor and the relay for mcp-go |
| `urlelicitation/gosdk` | The elicitor and the relay for the official Go SDK |

Both SDK packages return the error values of `urlelicitation`, so `errors.Is` works the same with either SDK.

## How a tool elicits

A tool calls `Result` first. When it returns an answer, the tool acts on it. When it returns nil, the tool calls `Elicit`, which answers each caller the way its protocol revision defines:

| Caller | Answer |
|---|---|
| 2026-07-28, declares `elicitation.url` | An input required result with the elicitation and a sealed `requestState` |
| 2025-11-25, declares `elicitation.url` | `URLElicitationRequiredError` (-32042) with a random `elicitationId` |
| No URL mode support | A tool error with the message, asking for a client with URL mode support, without the URL |

A caller without URL mode support never sees the URL. The specification's [Safe URL Handling](https://modelcontextprotocol.io/specification/2026-07-28/client/elicitation#safe-url-handling) rules for clients (show the full URL, highlight its domain, ask for consent, open it where the model cannot read it) apply only to the `url` field of a URL mode elicitation. A URL in a tool result reaches the model, which can rewrite it, and nothing checks it on the way to the person. The tool error asks for a client with URL mode support instead. The errors of `RelayCall` and `PendingInput` leave the URL out for the same reason: a tool may return their text in its result.

On a 2026-07-28 retry, `Result` verifies the sealed state before reading the response. It returns nil, so the tool elicits again, when the call has no `requestState`, when the state lapsed (see [Sealing](#sealing)), or when the retry has no response under the key. A decline or cancel is returned even when the state lapsed, without `State`: it can only stop the call, and the flow behind the URL may have completed since. Any other state it cannot verify is an invalid params error. An `accept` action means the person agreed to open the URL, not that they finished: the tool checks its own store and elicits again when the flow has not completed.

The 2025-11-25 path sends no completion notification (the specification makes it optional), so the caller retries when the person says they are done, and the retry runs as a new call. This path and the fallback do not call the sealer and keep no application state. Tools serving those callers must authenticate the caller themselves and be able to restart from their arguments and server-side state.

## Sealing

The `Sealer` binds `requestState` to the validated caller, to the request (method, tool name and arguments) and to a TTL, `DefaultTTL` unless `WithTTL` sets another. A caller cannot change the state or present it for another person or request. Within the TTL the same person can present it again on the same request; a tool that must act at most once enforces that itself. mcp-oauth's `requeststate.Sealer` implements `Sealer[*providers.UserInfo]` and binds the issuer, subject, OAuth client and current actor.

The specification asks servers to reject state presented after its TTL lapses. `Sealer.Open` reports authentic state past its expiry with an error whose `Expired() bool` method returns true, the way `net.Error` reports `Timeout()`, and `Result` then returns nil so the tool elicits again. mcp-oauth's `requeststate.ErrExpired` does this from v1.32.0; with an earlier mcp-oauth, lapsed state is an invalid params error. Any other `Open` error is an invalid params error. `WithExpired` is deprecated: it replaces this check with a predicate.

For 2026-07-28 callers declaring URL mode support, every `Sealer.Seal` error fails the call. With mcp-oauth's sealer, a missing user, issuer or subject returns `requeststate.ErrIncompleteIdentity`; a missing OAuth client ID returns `requeststate.ErrMissingClientID`. A missing client ID does not by itself mean that the user is unauthenticated. Do not infer the client ID from an access token's resource audience.

The tool must obtain the user from validated authentication context before calling `Elicit`, whatever the protocol revision or capabilities. MCP permits an omitted `requestState`; requiring a sealed continuation on the 2026-07-28 URL mode path is this package's policy. `New` rejects nil sealers, nil options, a nil expired predicate and a nil logger.

## Relaying elicitations from called servers

A server whose tools call other MCP servers on the caller's behalf can pass those servers' URL elicitations on to its caller. The server wraps its tools with the relay and makes each outgoing call with `RelayCall`. The relay needs:

- an `Elicitor`, or nil when no requestState key is configured;
- a function that returns the validated caller from the request context, and false when there is none. With mcp-oauth this is `handler.UserInfoFromContext`.

The relay then works the same with both SDKs:

- With a nil `Elicitor`, or without a validated caller, a call carrying `requestState` is refused as invalid params, and any other call runs the tool as is.
- When the caller declared URL mode elicitation, `RelayCall` declares it to the called server and records the first URL elicitation the called server answers with. When the tool then returns an error result, or a Go error wrapping `ErrURLElicitationRequired`, the caller gets that elicitation in its place, sealed for the caller and the request. Any other Go error from the tool is returned as is.
- When the caller did not declare URL mode elicitation, `RelayCall` declares nothing, and the called server answers the way it answers any client without URL mode support.
- A retry that declines or cancels runs nothing: the caller gets a tool error saying the tool did not run.
- A retry that accepts runs the tool again. The next `RelayCall` to the call that asked sends the answer and the called server's own `requestState`, once.
- A tool's own elicitations, made with `Elicit`, pass through to the tool.
- A relay that fails is logged as a warning and fails the call. A `URLElicitationRequiredError` for a 2025-11-25 caller is not a failure.

`RelayCall` returns a result that needs input as an error wrapping `ErrURLElicitationRequired`, whose text carries the called server's message without its URL. A tool returns an error result, or that error, after a call that needs input, so the relay passes the elicitation on. A tool that returns a successful result despite such a call keeps that result. A tool with effects calls `PendingInput` before them: it returns an error wrapping `ErrURLElicitationRequired` while an elicitation awaits the caller, so a retry does not repeat effects that already ran.

The relay passes on only URL elicitations that called servers send as 2026-07-28 input required results.

## Wiring with mcp-go

```go
elicitor, err := mcpgo.New(sealer,
    mcpgo.WithLogger(log),
)
...
s := server.NewMCPServer("name", "version",
    server.WithToolHandlerMiddleware(mcpgo.RelayMiddleware(elicitor, handler.UserInfoFromContext)),
)
```

The middleware can also wrap single tool handlers: `mcpgo.RelayMiddleware(elicitor, userOf)(handler)`. A tool elicits with `elicitor.Elicit(ctx, req, user, params, state)` and reads the answer with `elicitor.Result(ctx, req, user)`. `mcpgo.SupportsURL(ctx)` reports whether the caller declared URL mode elicitation.

A tool that needs third-party authorization reports the missing grant before doing work with side effects. `mcpgo.URLElicitationRequiredMiddleware` elicits the URL for that error. The input key identifies the elicitation across retries, including when a tool also relays elicitations. Decline or cancel returns a tool error. Accept lets the tool read the response with `mcpgo.ElicitationResultFromContext(ctx)` and check its grant store.

```go
s := server.NewMCPServer("name", "version",
    server.WithToolHandlerMiddleware(mcpgo.URLElicitationRequiredMiddleware(elicitor, "github-connect", handler.UserInfoFromContext,
        func(err error) (string, string, bool) {
            required, ok := errors.AsType[*thirdparty.AuthorizationRequiredError](err)
            if !ok {
                return "", "", false
            }
            return "Authorize GitHub.", required.ConnectURL, true
        })),
)
h := server.NewStreamableHTTPServer(s, mcpgo.CallerBoundLegacySessionOptions(handler.AuthorizationContextID, time.Hour)...)
```

A 2025-11-25 caller declares URL mode at initialization. `mcpgo.CallerBoundLegacySessionOptions(authorizationContextID, idle)` keeps legacy sessions and their capabilities with a positive idle timeout, each bound to the authorization context that created it. `authorizationContextID` reads the validated caller's authorization context from the request context; with mcp-oauth that is `handler.AuthorizationContextID`. Authenticate requests before handing them to the Streamable HTTP handler, so every request has one. Another user presenting a session ID receives HTTP 404. Route legacy sessions to the replica that created them. MCP 2026-07-28 requests carry their own capabilities and need no session affinity.

Each call to another server goes through `RelayCall`, with the mcp-go client's `CallTool` or any function of the same shape:

```go
res, err := mcpgo.RelayCall(ctx, req, downstream.CallTool)
if err != nil {
    return nil, fmt.Errorf("look up the repository: %w", err)
}
```

The client must use `client.WithManualInputRoundTrips()`, so that an input required result reaches `RelayCall` instead of the client's own handlers.

## Wiring with the official Go SDK

The SDK has no tool middleware, so the relay wraps each tool handler before `AddTool`, the same way `toolpolicy/gosdk.New` does:

```go
elicitor, err := gosdk.New(sealer,
    gosdk.WithLogger(log),
)
...
relay := gosdk.RelayHandler(elicitor, handler.UserInfoFromContext)
server.AddTool(tool, relay(handler))
```

`RelayHandler` wraps `mcp.ToolHandler`, the handler `Server.AddTool` takes. Tools added with the typed `mcp.AddTool` cannot be wrapped. In a typed handler, the SDK turns any error that is not a `*jsonrpc.Error` into a tool error result, so an invalid `requestState` from `Result` reaches the caller as a tool error instead of -32602.

A tool elicits with `elicitor.Elicit(ctx, req, user, params, state)` and reads the answer with `elicitor.Result(ctx, req, user)`. `gosdk.SupportsURL(req)` reports whether the caller declared URL mode elicitation: in the request's `_meta` from 2026-07-28, in the initialize request before.

The SDK serves 2026-07-28 over streamable HTTP only with `StreamableHTTPOptions.Stateless` set. A stateful handler serves 2025-11-25 and earlier.

Each call to another server goes through `RelayCall`, with a `ClientSession`'s `CallTool` or any function of the same shape:

```go
res, err := gosdk.RelayCall(ctx, &mcp.CallToolParams{Name: "lookup", Arguments: args}, downstream.CallTool)
if err != nil {
    return nil, fmt.Errorf("look up the repository: %w", err)
}
```

Under the relay, `RelayCall` declares URL mode elicitation in the request's `_meta`, in place of the capabilities the session would add, on a copy of the params it is given. The client must set `ClientOptions.MultiRoundTrip` to `&mcp.MultiRoundTripOptions{Disabled: true}`, so that an input required result reaches `RelayCall` instead of the client's own handlers.

## URL safety

URLs must use HTTPS without user information. This validation does not establish that a URL is safe: the application must exclude credentials, personal information and pre-authenticated access URLs. The web flow must verify that the person completing the interaction is the person who initiated it. Never treat an elicitation response as proof of authentication or completion. Relay only third-party interactions: a called server's sign-in to itself is MCP authorization, not URL elicitation.

## Migrating from the root package

v0.16.0 removed the mcp-go identifiers of the root `urlelicitation` package. To upgrade from v0.15.0 or earlier, move them as below; the SDK-neutral names stay in the root package.

| Root `urlelicitation` | Replacement |
|---|---|
| `Sealer`, `URLParams`, `DefaultTTL`, `ErrInvalidRequestState`, `ErrInvalidResponse` | Unchanged, stay in `urlelicitation` |
| `Elicitor`, `New`, `Option`, `WithTTL`, `WithExpired`, `Result`, `RequestBinding`, `SupportsURL` | `urlelicitation/mcpgo`, same names and behaviour |
| `FromInputRequired`, `Relayed`, `Elicitor.Relay`, `Result.Retry`, `Retry`, `RelayKey` | `RelayMiddleware` and `RelayCall` in `urlelicitation/mcpgo` |

`WithSealErrorFallback`, available in v0.10.0 and v0.11.0, was removed in v0.12.0. Remove it from the options passed to `New`. Modern URL mode calls propagate sealing errors even when application state is empty, so callers that relied on a plain URL after `ErrMissingClientID` must supply validated client identity before requesting a sealed continuation.

See the [MCP elicitation specification](https://modelcontextprotocol.io/specification/2026-07-28/client/elicitation) and [multi round-trip requests](https://modelcontextprotocol.io/specification/2026-07-28/basic/patterns/mrtr).

# Kubernetes clients

`github.com/giantswarm/mcp-toolkit/k8s` is an independent Go module. It uses
client-go's `rest.AnonymousClientConfig` to retain endpoint, trust, proxy,
dial, throttling and timeout settings while removing base credentials.
Root toolkit consumers do not acquire client-go dependencies.

`LoadRESTConfig` loads a kubeconfig or selects in-cluster credentials. An
explicit kubeconfig path or context prevents fallback to in-cluster
credentials. Applications set their user agent and rate limits on the
resulting config.

`NewClients` builds instrumented typed, dynamic and discovery clients using
the identity, transport and rate-limit settings in a REST config. Use it with
a trusted config when the application explicitly selects its own identity.
Use `NewUserClients` for operations that must run as the caller.

`NewUserClients` accepts a base REST configuration and an optional transport
wrapper. The wrapper must be credential-free. An opaque base transport or
wrapper may contain credentials, so client-go drops those; pass the approved
wrapper explicitly.

The typed, dynamic and discovery clients use OpenTelemetry HTTP client
instrumentation around the supplied wrapper. Remove any existing
`otelhttp` wrapper when adopting this factory to avoid duplicate spans and
metrics. Pass the tool call's context to Kubernetes to retain trace parentage.
For discovery, use client-go's
`discovery.ToDiscoveryInterfaceWithContext` and the context-aware methods.
Spans use the parent span's provider when available, or the global tracer
provider. The `http.client.request.duration` histogram uses the global meter
provider. The configured propagator controls which headers are sent to the
Kubernetes API. Applications configure telemetry recording, export and logs.

`ForToken` requires a nonempty caller token for typed, dynamic and discovery
clients. Its bounded cache hashes token keys and evicts entries at token expiry.
Expiry parsing controls caching only. Expired tokens still reach Kubernetes
unchanged, where authentication is enforced.

`DiscoverResourceVersion` finds the version serving a group and resource,
checking the preferred version first. It uses context-aware client-go
discovery and distinguishes a missing resource from failed version lookups.

`Clients.Authorizer` returns an upstream `authorizer.Authorizer`
(`k8s.io/apiserver/pkg/authorization/authorizer`) that decides for the
identity the clients authenticate as, through a SelfSubjectAccessReview: the
caller, for clients from `ForToken`. It refuses attributes that name a user,
does not send field or label selectors (the decision is for the broader
request), times each review out after 5 seconds and caches nothing.
`ReviewDecision` maps a review status to a decision as the API server maps a
webhook authorizer's answer.

Decisions follow the API server: only Allow passes. Deny and NoOpinion refuse.
An evaluation error beside Allow is logged and does not refuse.

- `RequireAllowed` passes when every decision is Allow. Refusals are joined
  Forbidden errors (`apierrors.IsForbidden` holds); a failed review is returned
  as a failure, not a refusal.
- `AuthorizedNamespaces` decides once cluster-wide, then once per namespace
  with bounded concurrency, and returns a `NamespaceScope`. Use it to filter
  what the application lists with its own client.

Functions accept `authorizer.UnconditionalAuthorizer`, so any upstream
authorizer works. `k8s/organization` resolves an Agent Platform
organization's namespace for a caller; see
[Agent Platform organizations](../docs/kubernetes.md#agent-platform-organizations).
`DisplayName` and `Tags` read the name people see for an object and the words
UIs filter and group it by, from the `ui.giantswarm.io/display-name` and
`ui.giantswarm.io/tags` annotations the developer portal and muster share.
`SetDisplayName` and `SetTags` take a pointer: nil keeps the annotation, a
blank name or an empty list removes it. `SetTags` and `ValidateTags` refuse a
tag that does not match `TagPattern`, is longer than `MaxTagLength` or
repeats, and more than `MaxTags` tags unless none is new to the object: a list
set past the limit in git can be sent back or shortened. `Tags` reads
leniently and drops malformed entries.
`ReviewAccess` is deprecated and removed in the next minor
release.

`ETag` and `CheckETag` refuse stale writes with an opaque etag, as
[AIP-154](https://google.aip.dev/154) describes; see
[Tool names, arguments and results](../docs/conventions.md#stale-writes-and-etag).

- `ETag` returns the etag a get or list tool returns with an object: `W/`
  followed by an opaque value built from the object's uid and generation and
  from the values the manager gives it. It changes when the spec or one of
  those values changes or the object is deleted and created again, not when
  only the status or `resourceVersion` changes, so controllers cause no false
  conflicts. A manager gives it every value it serves and lets callers change
  that the generation does not track, such as `DisplayName` and `Tags`:
  metadata changes do not raise a custom resource's generation. Without
  values it is built from the uid and generation alone.
- `CheckETagValue` checks the `etag` argument of an update tool against the
  etag of the object the manager just read, built as its get answers it.
  `CheckETag` does the same with `ETag(object)`. An empty etag passes, as does the current one. Any
  other value is a Conflict error (`apierrors.IsConflict` holds) for the
  group-resource and name the manager gives, telling the caller to read the
  object again.

Neither function writes. After the check, the manager writes the object of the
same read with that read's `resourceVersion`, so a write another writer made in
between still gets the API server's own conflict.

Run checks independently with `GOWORK=off go test -race ./...`. The tests in
`envtest_test.go` skip unless `KUBEBUILDER_ASSETS` is set, and always with
`-short`. `make test-envtest` at the repository root downloads the envtest
binaries and runs them against a real kube-apiserver with RBAC. CI runs that
target in `.github/workflows/k8s-envtest.yaml`. Source releases use
`k8s/vX.Y.Z` tags through devctl's generated nested-module workflow.

## Acting as a person

An application that keeps a person's identity, not their token, acts as the
person through
[constrained impersonation](https://kubernetes.io/docs/reference/access-authn-authz/user-impersonation/)
(`ConstrainedImpersonation`, beta and on by default from Kubernetes 1.36).
The API server applies the person's RBAC and admission, and its audit log
records the person as `impersonatedUser`.

- `UserFromClaims` returns the `user.Info` a Kubernetes API server's JWT
  authenticator gives a token with these verified claims, under
  `apiserverv1.ClaimMappings`: the claim and prefix of the username and of
  the groups, as in a structured authentication issuer's `claimMappings`
  (`apiserver.config.k8s.io/v1`), with `system:authenticated` added.
  `ValidateClaimMappings` refuses expressions, `uid` and `extra`, which it does
  not apply, so a mapping cannot silently differ from the API server's. A
  username claim of `email` needs `email_verified` true. Claims that map to a
  user or group starting with `system:` return `ErrReservedIdentity`:
  impersonation RBAC cannot exclude `system:masters` by name.
- `ImpersonatedConfig` copies a REST config that keeps the application's own
  credentials and impersonates the user. It does not send
  `system:authenticated`, which the API server adds itself.
- `SubjectAuthorizer` decides for the user through a SubjectAccessReview the
  application creates (`create` on `subjectaccessreviews`), for a check before
  the write.

The application needs `impersonate:user-info` on `users` and `groups`
(`authentication.k8s.io`), and `impersonate-on:user-info:<verb>` on what it may
do as a person, bound in the namespaces it may do it in. Without that rule an
impersonated request is refused, whatever the person may do.

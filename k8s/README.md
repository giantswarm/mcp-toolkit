# Kubernetes caller clients

`github.com/giantswarm/mcp-toolkit/k8s` is an independent Go module. It uses
client-go's `rest.AnonymousClientConfig` to retain endpoint, trust, proxy,
dial, throttling and timeout settings while removing base credentials.
Root toolkit consumers do not acquire client-go dependencies.

`NewUserClients` accepts a base REST configuration and an optional transport
wrapper. The wrapper must be credential-free, such as a diagnostic or tracing
wrapper. An opaque base transport or wrapper may contain credentials, so
client-go drops those; pass the approved wrapper explicitly.

`ForToken` requires a nonempty caller token for typed, dynamic and discovery
clients. Its bounded cache hashes token keys and evicts entries at token expiry.
Expiry parsing controls caching only. Expired tokens still reach Kubernetes
unchanged, where authentication is enforced. Application clients are selected
explicitly by the consumer and are outside this module.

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
authorizer works.

`k8s/organization` resolves the namespace of an Agent Platform organization,
named by its Organization (`security.giantswarm.io/v1alpha1`) and whether the
call goes to its public namespace (`Owner`). `Resolver` reads the
Organization and the namespace with the manager's own clients. `Resolve`
admits the caller if it may list the manager's `Member` resource in that
namespace or update the Organization, asked through the caller's authorizer.
The namespace must carry the Organization's name and UID labels, and the
public label exactly on the public namespace (`KeptFor`), and must not be one
of `Reserved`. Errors wrap `ErrInvalid`, `ErrNotFound` (also for an
organization the caller is not admitted to), `ErrConflict` and
`ErrUnavailable`. `ReviewAccess` is deprecated and removed in the next minor
release.

Run checks independently with `GOWORK=off go test -race ./...`. The tests in
`envtest_test.go` skip unless `KUBEBUILDER_ASSETS` is set, and always with
`-short`. `make test-envtest` at the repository root downloads the envtest
binaries and runs them against a real kube-apiserver with RBAC. CI runs that
target in `.github/workflows/k8s-envtest.yaml`. Source releases use
`k8s/vX.Y.Z` tags through devctl's generated nested-module workflow.

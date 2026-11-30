# Developing on mcp-toolkit

The repository holds several Go modules: the root module and the nested
modules `k8s`, `openapi` and `conformance`, each with its own `go.mod`. Go
commands only see the module of the directory they run in, so run them once
per module.

## Tests

From the repository root:

```sh
make test   # go test with the race detector when a C toolchain is present
make vet
make lint   # goimports check and golangci-lint
```

These targets cover the root module only. For a nested module, run the Go
commands in its directory:

```sh
for module in k8s openapi conformance; do
  (cd "$module" && go test ./... && go vet ./...)
done
```

CI runs `go mod tidy`, `go test -short -race ./...` and `go vet ./...` in
every nested module, and fails when `go mod tidy` changes `go.mod` or
`go.sum`.

## Kubernetes tests against a real API server

The envtest tests in `k8s` skip unless `KUBEBUILDER_ASSETS` is set. This
target downloads a kube-apiserver and etcd that match the module's
controller-runtime and `k8s.io/api` versions with `setup-envtest`, then runs
them:

```sh
make test-envtest
```

## MCP conformance

`make conformance URL=…` runs the MCP conformance runner against a server.
It needs Node.js (the version in `conformance/.nvmrc`). CI runs it against
the two fixture servers in `conformance/cmd`, one per SDK. See
[MCP conformance](./conformance.md).

## Imports and pre-commit

Group imports with `goimports -local github.com/giantswarm/mcp-toolkit`.
If `pre-commit` is installed, run `pre-commit run --files <changed files>`
before committing.

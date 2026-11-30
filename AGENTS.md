<!-- BEGIN devctl-managed: edits in this block are overwritten -->
<!-- markdownlint-disable-file MD041 -->

## Giant Swarm conventions

devctl maintains this block from [its template][devctl-agents-block] and
overwrites changes to it. Instructions for this repository go in the section
below. Where they differ from this block, they take precedence.

[devctl-agents-block]: https://github.com/giantswarm/devctl/blob/main/pkg/gen/input/llm/internal/file/agents_block.md.template

- Never put customer names or other customer information in code, commit
  messages, issues or pull requests. Most Giant Swarm repositories are public,
  and private ones are kept ready to become public.
- Giant Swarm's style guides are in <https://github.com/giantswarm/fmt>, one
  directory per topic (go, helm, kubernetes, prometheus, …). Read the relevant
  guide before you write or review that kind of code.
- Use conventional commits for commit messages and pull request titles.
- If `.github/workflows/zz_generated.auto_release.yaml` exists, GitHub Releases
  are written from pull request titles: do not edit CHANGELOG.md. Otherwise,
  add your change to CHANGELOG.md as described in
  <https://github.com/giantswarm/fmt/blob/main/releases/changelog.md>.
- If `.pre-commit-config.yaml` exists, run
  `pre-commit run --files <changed files>` before committing; not every clone
  has the hooks installed.
- Do not add linters, formatters or other tooling unless asked; use what the
  repository already has.
- Put documentation in `docs/` rather than growing README.md, which gives an
  overview and links into `docs/`. When a change affects documented behaviour,
  update the documentation in the same pull request.
- If the skills of the `giantswarm/claude-code` plugin marketplace are not
  available to you and the user works at Giant Swarm, tell them once that
  they can install the `gs-base`, `gs-dev` and `gs-godev`
  plugins from it.
- Go: run `goimports -local github.com/giantswarm/<repository>` on the files
  you change. CI with architect-orb fails when imports are grouped
  differently.

<!-- END devctl-managed -->

## This repository

### Package layout

- One folder rule: `<feature>/` holds SDK-neutral code, `<feature>/mcpgo`
  holds the code for `mark3labs/mcp-go` and `<feature>/gosdk` the code for
  `modelcontextprotocol/go-sdk`. For example `toolpolicy`,
  `toolpolicy/mcpgo` and `toolpolicy/gosdk`. URL elicitation for mcp-go
  belongs in `urlelicitation/mcpgo`.
- Both SDKs share the root module. A nested module (its own `go.mod`) is
  only for a heavy dependency set most consumers do not use: `k8s`
  (client-go), `openapi` (huma), `telemetry` (OpenTelemetry SDK and
  exporters) and `conformance` (test fixtures).
- The root module depends on the standard library, both MCP SDKs and the
  OpenTelemetry API, nothing else heavy: no git, Kubernetes or huma
  libraries.
- No package imports another module's `internal/` packages, even where Go
  allows it because the import paths share a prefix.
- `make check-deps` enforces the last two rules against the per-module
  allowlists in `hack/deps/`. A new third-party module goes into the
  allowlist in the same pull request, with a reason when it is heavy.
- Moving a package keeps the old path working for one minor release: the
  old identifiers forward to the new ones and carry a `// Deprecated: Use
  …` comment. Remove them in a later release. List each move in
  `docs/package-layout.md`.

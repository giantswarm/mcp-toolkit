# MCP conformance

`conformance/run.sh` runs the [MCP conformance runner](https://github.com/modelcontextprotocol/conformance) against an MCP endpoint, for both specification revisions a server can be asked to speak: 2025-11-25, with its initialize handshake, and 2026-07-28, stateless.

```sh
make conformance URL=http://127.0.0.1:8080/mcp
```

## What it checks

Most of the runner's server scenarios call tools, resources and prompts that only its own test server provides, so they fail on any other server. The SDKs run those against their own test servers in their CI. `run.sh` runs the scenarios that hold for any server, listed per revision in `conformance/scenarios/`:

| Scenario | Checks |
|---|---|
| `server-initialize`, `server-stateless` | The lifecycle of the revision, version negotiation and the errors for an unsupported version |
| `server-session-lifecycle`, `ping` | 2025-11-25 sessions and ping |
| `tools-list` | Tool names and every message the server sends, against the specification's JSON schema |
| `server-sse-multiple-streams` | Concurrent requests on one endpoint |
| `dns-rebinding-protection` | A foreign `Host` or `Origin` is refused, as `httpx.ProtectOrigin` does |
| `http-header-validation` | The 2026-07-28 `Mcp-Method` and `Mcp-Name` headers are checked against the body |

## A deployed server

The runner sends no credentials. For a protected server, set `CONFORMANCE_TOKEN` to an access token for it: `run.sh` then starts `tokenproxy` on `127.0.0.1:38590`, which adds the token to every request. The token is read from the environment only, so it appears in no command line, log or result.

```sh
CONFORMANCE_TOKEN=$(…) make conformance URL=https://mcp.example.com/mcp
```

The proxy turns its own loopback `Host` and `Origin` into the server's, and passes any other value through, so the DNS rebinding checks still reach the server. Results are written to `conformance/results/`, one directory per revision and scenario.

## Known failures

The runner reads one expected-failures file. `run.sh` builds it from `conformance/baselines/untestable.yml`, the checks no server can pass without the runner's own diagnostic tools, and the server's own file named by `CONFORMANCE_BASELINE`:

```yaml
server:
  # Why the server fails it, and what fixes it.
  - server-session-lifecycle:server-session-terminated-returns-404
```

Name a single check as `<scenario>:<check-id>`, not the whole scenario, so the scenario's other checks still count. A warning, which marks a SHOULD the server does not meet, fails the run like a failure. An entry that starts passing fails the run too, so the file stays current. `baselines/fixture-mcpgo.yml` and `baselines/fixture-gosdk.yml` hold what the two SDKs fail today.

## In CI

The `MCP conformance` workflow runs the scenarios against `conformance/cmd/fixture-mcpgo` and `conformance/cmd/fixture-gosdk`: a server per SDK wired with the toolkit's policy middleware, icon and `httpx.ProtectOrigin`. A server repository can run `run.sh` the same way against its own binary, with its own baseline.

## The runner version

`conformance/package.json` pins `@modelcontextprotocol/conformance` exactly, and the lockfile pins its dependencies by hash. The stable 0.1 line knows only 2025-11-25; the 2026-07-28 requirement set exists from the 0.2.0 prereleases on, so the pin is a prerelease until 0.2.0 is out.

# Conventions

Shared shapes that consumer MCP servers should follow even when no toolkit code enforces them. Lives here, not in the README, so it can grow without bloating the repo landing page.

## Paginated tool results

Tools that return paginated lists return JSON of the shape:

```json
{
  "items": [/* ... */],
  "nextCursor": "..."
}
```

- The cursor field is camelCase (`nextCursor`) to match `mcp.PaginatedResult.NextCursor` at the protocol layer. Paginated tool *results* and paginated *list methods* (`tools/list`, `resources/list`, …) share semantics.
- Use `mcp.Cursor` from `github.com/mark3labs/mcp-go/mcp` (an alias for `string`) as the cursor type in your Go structs.
- `nextCursor` is **omitted** (or empty string) when there are no more pages.

```go
import "github.com/mark3labs/mcp-go/mcp"

type ListPodsResult struct {
    Items      []Pod      `json:"items"`
    NextCursor mcp.Cursor `json:"nextCursor,omitempty"`
}
```

### Cursor contents are tool-private

Encode whatever resume state your upstream needs:

- Pass through an opaque continue token verbatim (Kubernetes `Continue`, GitHub `after`, Stripe `starting_after`).
- Base64-JSON a small struct for offset-style or composite state.
- Whatever else your upstream requires.

The LLM treats cursors as opaque — it passes them back unchanged. The toolkit deliberately does **not** ship a cursor codec because there is no single right encoding for every upstream.

### Limit is a separate tool argument

```json
{ "name": "list_pods", "arguments": { "namespace": "x", "limit": 50, "cursor": "..." } }
```

- Limit is a regular tool parameter (`limit int`), not part of the cursor.
- Same cursor + different limit is a valid request — useful when the LLM wants to ask for a smaller page on the next call.
- Industry-universal: GitHub, Stripe, AWS `MaxResults`, gRPC `page_size`, Kubernetes `Limit`, Google APIs all separate them.

### Why no `hasMore` / `total` fields

- `nextCursor != ""` already says "more available". A separate `hasMore` invites drift between the two fields.
- `total` is rarely available cheaply (usually requires a second round-trip), and the LLM can infer "many" from the presence of `nextCursor`.

If a specific tool genuinely needs them (e.g. UI rendering downstream), add them to that tool's response — but don't add them to the convention.

## Tool names, arguments and results

Hold a server's tools to these rules in a test, here with `github.com/giantswarm/mcp-toolkit/tooldesc` and `github.com/giantswarm/mcp-toolkit/tooldesc/mcpgo` imported as `tooldescmcpgo`:

```go
func TestToolConventions(t *testing.T) {
    require.NoError(t, tooldescmcpgo.CheckServerConventions(newServer(), tooldesc.Conventions{}))
}
```

`tooldesc/gosdk.CheckConventions` does the same for official SDK tools. Each reported line says `spec:` when it breaks the MCP specification, and `convention:` when it breaks only the rules of this toolkit.

### What the MCP specification asks

From [the 2026-07-28 tools page](https://modelcontextprotocol.io/specification/2026-07-28/server/tools):

- A tool name is 1 to 128 characters of `A-Z`, `a-z`, `0-9`, `_`, `-` and `.`, and is unique within the server. Both SDKs keep names unique by replacing a tool registered twice. The official SDK only logs a name that breaks the other rules and mcp-go accepts it, so the check reports it.
- The input schema is a JSON Schema object, never `null`.
- When a tool declares an output schema, its `structuredContent` conforms to it. A text block with the same JSON is recommended for clients that read only text.

### What the toolkit adds

| Rule | Example | Why |
|---|---|---|
| Tool names are snake_case, verb first | `list_pods`, `create_workspace` | One style across servers; muster prefixes them with the server, as in `x_kubernetes_list_pods` |
| Argument names are camelCase, nested properties too | `dryRun`, `namespace`, `labelSelector` | Matches the protocol's own fields (`nextCursor`) and the Kubernetes objects tools pass through |
| Pages take `limit` (integer) and `cursor` (string) arguments and answer with `nextCursor` | see [Paginated tool results](#paginated-tool-results) | `page`, `pageSize`, `pageToken`, `perPage`, `offset`, `maxResults` and `continue` are reported |
| All four annotations are set on purpose: `readOnlyHint`, `destructiveHint`, `idempotentHint`, `openWorldHint` | a read-only tool sets `destructiveHint: false` | Clients use them to decide whether to ask the person before a call |
| Every tool declares an output schema and returns `structuredContent` | `mcp.WithOutputSchema[ListPodsResult]()` | Agents and the portal read fields instead of parsing text |

The check reports a hint that is missing on the wire and a tool that is both read-only and destructive. It cannot tell a value set on purpose from a default: mcp-go's `NewTool` fills all four hints, `destructiveHint: true` among them, so set them with `mcp.WithToolAnnotation` and review the kind column of `docs/tools.md`.

The check sees that an output schema is declared, not what a handler returns. Both SDKs validate the answer against it: with mcp-go, build the server with `server.WithOutputSchemaValidation()`; the official SDK validates the output of tools added with its typed `mcp.AddTool`.

### Stale writes and `etag`

An object that a get or list tool returns carries `etag`, an opaque string. A tool that updates an existing object takes an optional `etag` argument with the value the caller read, and refuses a stale one as a conflict: the object changed since the caller read it, so the caller reads it again and makes the change on what it holds now. Without `etag` the update is not checked. This follows [AIP-154](https://google.aip.dev/154); callers carry the string and need to know nothing about Kubernetes.

Tools do not use `generation`, `resourceVersion`, `expectedGeneration` or `ifMatch` for this. A recreated object starts again at generation 1, and `resourceVersion` moves on every status update, so controllers would cause false conflicts. Servers that use these names today move to `etag` with the steps of [Renaming an existing tool or argument](#renaming-an-existing-tool-or-argument); `CheckServerConventions` does not report them yet, during that overlap.

For Kubernetes objects, `k8s.ETag` and `k8s.CheckETagValue` in `github.com/giantswarm/mcp-toolkit/k8s` build and check the etag; see [its README](../k8s/README.md). The generation tracks the spec only, so a tool that lets callers change metadata, such as the display name and tags, passes those values to `k8s.ETag`, from one function that both its reads and its check use.

### Display name and tags

The name people see for an object in place of its `name` is `displayName`, the standard field of [AIP-148](https://google.aip.dev/148); the words a UI filters and groups by are `tags`. Neither is `title` or `labels`: labels are Kubernetes' own, for selectors. On an update, an omitted `displayName` or `tags` keeps the stored value; `""` or `[]` removes it, and so does `null` in a JSON Merge Patch body. `k8s.SetDisplayName` and `k8s.SetTags` store them in the annotations the developer portal and muster share, and check the tags.

### Names an upstream provider owns

A tool a server passes through from another provider keeps that provider's names, so clients that know the upstream tool still find it. List it in `Conventions.UpstreamNames`: its tool and argument names are skipped, but the specification's name rules, the annotations and the output schema still apply. When the upstream tool lacks annotations, add true ones where the server registers it.

### Renaming an existing tool or argument

A rename breaks every saved prompt, skill, muster workflow and client that uses the old name, without an error until the call fails. Before renaming:

1. List the users of the old name: muster workflows, skills and prompts in the plugin marketplaces, agent definitions and the portal. A code search for the quoted name across the organisation finds most of them.
2. Register the new name, and keep the old one as an alias that calls the same handler, with a summary that names its replacement: "Renamed to list_pods; this name will be removed."
3. Ship both for at least one release, update the users found in step 1, and remove the old name only once they are all migrated. Name the removal in the release notes.

For an argument, accept both names for the same release, prefer the new one when both are sent, and keep the old one out of the schema's `required` list.

## Tool descriptions

A model behind muster picks its tool from a **summary**: `filter_tools` and `list_tools` answer with each description's first line, cut to 120 runes. The full description arrives with `describe_tool`, only after the pick, and an MCP client without muster loads every description on every request. So each sentence costs tokens on every listing, and the summary line decides whether the tool gets chosen at all. Build descriptions with `Describe` from [`tooldesc/mcpgo`](../tooldesc/mcpgo) or [`tooldesc/gosdk`](../tooldesc/gosdk) and hold them to a budget in a test with `CheckServer` or `Check` (giantswarm/giantswarm#38592). The examples import `tooldesc` for the budgets and `tooldesc/mcpgo` as `tooldescmcpgo`.

```go
mcp.NewTool("update_repository",
    tooldescmcpgo.Describe(
        "Change a declared repository's team-file entry. Pass the whole entry, not a patch: omitted fields are removed.",
        "Lifecycle: set_lifecycle. Owner: transfer_repository. The team reviews the pull request.",
    ),
    …
)
```

```go
func TestToolDescriptions(t *testing.T) {
    require.NoError(t, tooldescmcpgo.CheckServer(newServer(), tooldesc.DefaultBudget))
}
```

Keep the text in review, too: a generated `docs/tools.md` shows every description and input schema exactly as a model reads them, and a test keeps it current. `RenderServerDoc` (mcp-go) or `RenderDoc` (either SDK) writes the page, each description in a fenced text block so GitHub interprets none of it, and the schemas as the tool sends them; `tooldesctest.AssertDocFile` compares it with the file and writes it under `TOOLS_DOC_UPDATE=1`.

```go
func TestToolsDocIsCurrent(t *testing.T) {
    page, err := tooldescmcpgo.RenderServerDoc(newServer(), "# The tools\n\nGenerated from the registered tools.")
    require.NoError(t, err)
    tooldesctest.AssertDocFile(t, "../../docs/tools.md", page)
}
```

### The summary line

It stands on its own, at most 120 runes on one line:

- **What the tool does**, verb first: "List pods in a namespace", not "This tool lists…".
- **The sibling to use instead**, when one is close: "For an existing repository: adopt_repository."
- Or **the one thing the person must do**: "Deleting wipes code and issues; the person must type the name."

No shared opening across tools (`WRITES (as you, …)`, `Read-only.`): it fills the summary of every tool with the same words, so the summaries stop telling the tools apart. `Check` catches an opening shared across the first 40 runes (`Budget.Prefix`, ignoring case and leading space); a short one like `Read-only.` is left to review, since a check for it would also flag tools that just start with the same verb. Say read, write and destructive with the annotations instead — `readOnlyHint`, `destructiveHint`, `idempotentHint` — and set all three on purpose: a tool that sets only `readOnlyHint: true` is reported `destructiveHint: true` by mcp-go's defaults.

### What the details keep

Ask of every sentence where it would otherwise live:

| The sentence… | Goes |
|---|---|
| helps pick this tool, or another one instead | in the summary |
| prevents a mistake a capable model would make before any answer could correct it — irreversible, or reaching a person or system first | in the details or the parameter's description, one short clause |
| would be said anyway by the tool's error, refusal or dry run, before harm | into that error or refusal |
| explains the fields of the answer | into the answer: self-explanatory fields, a `pendingReason`, a `warning` |
| is about how the service works inside | into the README or docs |
| repeats the schema (enums, `required`, defaults, bounds) | nowhere |

Examples of details worth keeping: "pass the whole entry, not a patch: omitted fields are removed"; "confirm is the name the person typed: ask them, never fill it in"; "changes live settings: dry-run and show the person first"; "call again while pending is set".

### When an agent gets a tool wrong

Fix the tool's answer or refusal first: it costs tokens only when it is relevant, the description costs them on every listing. Extend the description only for a mistake no answer can correct — the wrong tool picked, or an irreversible call.

When a description does gain a sentence for such a mistake, add a test that asserts the fact it states — a short phrase, not the whole sentence — with the mistake in the failure message:

```go
func TestListKeepsItsOrderingFacts(t *testing.T) {
    d := toolByName(t, "list").Description
    for fact, why := range map[string]string{
        "alphabetical prefix": "a limited list of any other type is not the newest or the worst",
        "exact values":        "nothing selects by age: filter is equality-only",
    } {
        assert.Contains(t, d, fact, "list's description lost a fact from #559: %s", why)
    }
}
```

The description can then be reworded freely, and the fact still cannot be shortened away unnoticed. Keep these tests to the sentences that fixed an observed mistake; most description text needs none.

### Before you shorten a description

Find out why each sentence is there before you cut it. Pull requests are squash-merged, so the commit carries only the title: `git log -S'<sentence>'` names the commit, its `(#N)` the pull request, and the pull request's description the reason. A sentence added to fix what agents did wrong is a guardrail: keep its fact, in fewer words, and give it a test as above if it has none. A sentence that came with a feature and only describes it can usually go, or move into the answer.

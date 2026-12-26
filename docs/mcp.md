# MCP Gateway — letting an agent drive mad-dash

> Built on the official [Go SDK](https://github.com/modelcontextprotocol/go-sdk).
> It speaks every version of the protocol from `2025-03-26` to `2026-07-28`, with
> and without the `initialize` handshake, and keeps no session: any replica can
> answer the next request. "✔ Connected" alone does not prove that tools
> registered, so verify with an actual tool call.
>
> This is the channel for **external** agents: Claude Code, an IDE, a script. The
> chat dock inside the studio is a different thing.

An MCP client connected here can explore a database, write and validate widget
specs, assemble a dashboard, publish it and hand back a shareable link — the same
operations a human performs in the studio, through the same services, with the
same permissions.

## 1. Mint a token

Settings › **MCP**, as an organization admin.

A token is **bound to one organization**, so the client never has to say which
one it means. It also runs **as the person who created it**: the same access
grants, the same role. A token can never do something its owner could not, and it
stops working the moment that person leaves the organization or their account is
deactivated.

The secret is shown **exactly once**. The server keeps only its SHA-256, so a
lost token is re-minted, never recovered.

### The allowlist

Every token carries the list of tools it may call. It starts at the safe set —
everything that cannot destroy work. `delete_widget`, `delete_dashboard` and
`delete_dataset` are unticked until you tick them, and a token that reaches for
one it was not granted gets a plain refusal:

```json
{ "error": { "code": "auth.forbidden",
             "details": { "tool": "delete_widget", "reason": "tool_not_allowed" } } }
```

Deletes also require an explicit `confirm: true` argument on top of the
allowlist. Two locks, because an agent that misunderstands is not rare. What it
deletes goes to the trash, where a person can bring it back.

The agent only sees the tools that both the token and the role of its owner allow.

## 2. Connect the client

The settings screen prints both forms with the real endpoint filled in.

```bash
claude mcp add --transport http mad-dash https://your-host/mcp/v1 \
  --header "Authorization: Bearer mdmcp_…"
```

Or in `.mcp.json`:

```json
{
  "mcpServers": {
    "mad-dash": {
      "type": "http",
      "url": "https://your-host/mcp/v1",
      "headers": { "Authorization": "Bearer mdmcp_…" }
    }
  }
}
```

Set `MD_MCP_URL` when the API is served from a different origin than the studio
SPA; it defaults to `APP_URL`. (`MD_STUDIO_URL` is deliberately **not** used here
— that one is where a human clicks.)

## 3. What the agent can do

37 tools. Roles are enforced per tool, so a `viewer` token reads and a token
whose owner is an `editor` can build and publish.

| Group | Tools |
|---|---|
| Orientation | `whoami`, `search`, `get_glossary` |
| Connections | `list_data_sources`, `get_data_source_schema`, `run_sql`, `test_data_source` |
| Semantic models | `list_datasets`, `get_dataset`, `create_dataset`, `update_dataset`, `delete_dataset`, `get_dataset_usage` |
| Widgets | `list_widgets`, `get_widget`, `preview_widget`, `create_widget`, `update_widget`, `render_widget`, `delete_widget` |
| History | `list_versions`, `restore_version` |
| Dashboards | `list_dashboards`, `get_dashboard`, `create_dashboard`, `update_dashboard`, `publish_dashboard`, `list_dashboard_versions`, `rollback_dashboard`, `delete_dashboard` |
| Sharing | `share_dashboard`, `revoke_public_link`, `create_embed_token` |
| Content as files | `read_content_files`, `plan_content_files`, `apply_content_files`, `propose_content_changes` (administrators only, see [Content as code](content-as-code.md)) |

Three of these carry most of the weight:

- **`preview_widget`** is also for a `viewer`, over a model and never in SQL. It builds a spec **without saving it** and returns either the
  rendered block or the exact validation error. It is how an agent converges on a
  correct spec instead of persisting a broken one.
- **`render_widget`** takes a `reading` for a table, to sort it, filter it or turn its pages
  over all its rows. The files with every row are only for people, in the studio.
- **`share_dashboard`** publishes if needed and returns the `/p/{token}` URL —
  "send me a test link" in one call.

Creating or editing a **database connection is deliberately absent**: credentials
do not travel through an agent. Set connections up once in the UI.

### Resources

Listed for the client, so the model does not have to guess:

- `mad-dash://reference/widget-spec` — kinds, per-type `map`, the visualization
  catalog, the `display.style` keys. A test fails if a visualization is added and
  left undocumented.
- `mad-dash://reference/dashboard-layout` — `{tabs, items}`, geometry, caps, text
  cards, per-card style, filters.
- `mad-dash://reference/errors` — the stable error catalog and what to do about
  each code.

### Prompt

`build_dashboard` — a guided run: explore → `run_sql` → preview until valid →
create → lay out → publish. It shares only when the brief asks for a link.

> **Dev note.** `share_dashboard` builds its URL from `MD_STUDIO_URL` (falling
> back to `APP_URL`), which is where a HUMAN opens the page. Under `dev.sh` the
> studio runs on `:8300` while `APP_URL` is `:8000`, so set
> `MD_STUDIO_URL=http://localhost:8300` in `backend/.env` or the links the agent
> hands you will not open.

## 4. Audit

Every call is recorded against the token that made it: tool, outcome, duration,
error code and a redacted argument summary. Read it in Settings › MCP under
**Log**. Secrets are stripped and large documents collapse to their size — the
question it answers is "which widget did it touch", not "replay the session".

Revoking keeps the rows: "which token did this" has to survive the revocation.
They are forgotten after 90 days, or after `MD_MCP_LOG_RETENTION_DAYS`:
`mad-dash:prune-agent-calls` runs every day, and takes `--days` and `--dry-run`.

Only administrators and the person who created the token read its log. What an
agent looked for can name content that others may not see.

What an agent reads does not count as a visit to a dashboard. Its queries do
count in the history and in the limits of the person.

## Security model

- The token is the credential **and** the tenant. There is no `X-Organization`
  header to spoof.
- Every failure to authenticate is the same undifferentiated 401 — unknown,
  revoked and expired are indistinguishable, so the endpoint is not an oracle for
  probing token validity.
- Each tool calls the handler of the HTTP API, as the person: a restricted data
  source is **absent**, not forbidden, so a by-ulid probe returns the ordinary
  `resource.not_found`.
- `run_sql` goes through the same guard as every other query path — one read-only
  statement, no DML, no DDL. Prompt injection cannot turn it into a write channel.
- Rate limited by token (`md-mcp`, 300/min) — a runaway-loop backstop, not a
  pacing mechanism.

## Related docs

[Architecture](architecture.md) · [Embedding](embedding.md) ·
[Semantic layer](semantic-layer.md) ·
[History and glossary](history-and-glossary.md) · [API error codes](api-errors.md)

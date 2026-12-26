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

## 1. Connect a program

Give the program one address, the one that Settings › **AI agents (MCP)** and
Settings › **Account and sign-in** show:

```bash
claude mcp add --transport http mad-dash https://your-host/mcp/v1
```

It asks for access by itself: the browser opens the studio, the person signs in as they
always do, and a page says which program asks, where the answer goes, in which organization
and account it will work, and what it may do. The name is what the program says of itself, so
allow it only when you were connecting it.

| It may | Tools |
|---|---|
| Read | Always there |
| Create and change | Dashboards, cards, models, collections, timelines, goals and the glossary. Also reading a connected account again |
| Publish and send | Publishing, links, embeds, what each collection holds, alerts, subscriptions and webhooks |
| Delete | To the trash. A [webhook](webhooks.md) is deleted for good |

The program asks for the first two. The person may take the second away or add the others, and
none of them gives more than their role does. When a program calls a tool that was not allowed, it
hears `insufficient_scope` and may ask the person again.

**Who may connect one**: administrators, until one of them turns on *Everybody may connect
programs* in Settings › AI agents (MCP). When it is turned off again, the programs of the
others stop with it. The public demonstration connects none.

A connection works as the person, in one organization, and stops when they leave it, when their
account is deactivated or when they or an administrator disconnect it. It also ends after 60
days without use.

### How it works

It is OAuth 2.1 as MCP asks for it, for programs that cannot keep a secret:

| | |
|---|---|
| `GET /.well-known/oauth-protected-resource` | Who gives the tokens. The `401` of `/mcp/v1` points to it |
| `GET /.well-known/oauth-authorization-server` | The addresses below |
| `POST /oauth/register` | Registers a program ([RFC 7591](https://www.rfc-editor.org/rfc/rfc7591)). Only public ones, with addresses to return to in `https`, in the computer of the person, or with the scheme of a known editor |
| `/connect`, in the studio | Where the person agrees |
| `POST /oauth/token` | `authorization_code`, with PKCE (`S256`), and `refresh_token` |
| `POST /oauth/revoke` | Ends the connection |

A code works once, for five minutes, for the program and the address that asked for it. A token
lasts an hour, and each renewal changes both secrets. When a code or an old secret is used
again, two have it, and the connection ends. An old secret that comes back within a minute is
only refused, because a program with two windows may send it twice. The server keeps only the
SHA-256 of all of them.
A program that nobody connected is forgotten after a day.

Set `MD_MCP_URL` when the API is served from a different origin than the studio. It defaults to
`APP_URL`, and it is the name that a token is for. The studio is at `MD_STUDIO_URL`.

### What each group may use

A [group](access-groups.md) can choose the tools of the programs of its people. Whoever is in
more than one has the tools of all of them, and a group that does not choose changes nothing. It
does not apply to administrators, nor to the assistant of the studio, which asks the person before
each change.

## 2. A token, for scripts

A program that has no browser takes a token that an administrator creates in Settings ›
**AI agents (MCP)**, with the list of tools it may call.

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

It works as the person who created it, in the organization where it was created, and stops when
they leave. The secret is shown once, and the server keeps only its SHA-256.

The list starts with everything that does not delete. A tool that is not in it is refused:

```json
{ "error": { "code": "auth.forbidden",
             "details": { "tool": "delete_widget", "reason": "tool_not_allowed" } } }
```

A program sees only the tools that its token, the groups and the role of the person allow.
Deleting also needs `confirm: true` in the call. What is deleted goes to the trash, where a
person can bring it back.

## 3. What the agent can do

119 tools. Each one asks for a role too: a `viewer` reads, and an `editor` builds and publishes.

| Group | Tools |
|---|---|
| Orientation | `whoami`, `search`, `search_records`, `list_customers`, `compare_customers`, `get_glossary` |
| Connections | `list_data_sources`, `get_data_source_schema`, `run_sql`, `test_data_source`, `list_connected_accounts`, `check_ad_account`, `sync_connected_account` |
| [The lake](lake.md#assistants-and-agents) | `list_lake_tables`, `get_lake_table`, `inspect_lake_source`, `query_lake`, `propose_lake_plan`, `get_lake_plan`, `cancel_lake_plan`, `run_lake_table`, `cancel_lake_run` |
| [Generated tables](lake.md#tables-made-of-others), with the permission to make them | `list_transforms`, `get_transform`, `inspect_transform`, `propose_transform`, `get_transform_plan`, `cancel_transform_plan`, `run_transform` |
| Semantic models | `list_metrics`, `list_datasets`, `get_dataset`, `create_dataset`, `update_dataset`, `delete_dataset`, `get_dataset_usage`. The segments of a model are in its definition |
| Posts of the social networks. They end in a draft: a person [confirms it](social-posts.md#who-publishes) in the studio | `list_post_profiles`, `list_post_choices`, `list_post_snippets`, `list_posts`, `get_post`, `create_post`, `update_post`, `comment_on_post`, `delete_post` |
| Changes of ads. They end in a proposal: a person [confirms it](ad-changes.md#who-changes-them) in the studio | `list_ads`, `list_ad_creatives`, `propose_ad_change`, `propose_ad_boost`, `list_ad_changes` |
| Goals | `list_goals`, `get_goal`, `get_goal_progress`, `create_goal`, `update_goal`, `set_goal_values`, `delete_goal` |
| Glossary | `create_term`, `update_term`, `delete_term` |
| Widgets | `list_widgets`, `get_widget`, `preview_widget`, `create_widget`, `update_widget`, `render_widget`, `list_figures`, `delete_widget` |
| History | `list_versions`, `restore_version` |
| Dashboards | `list_dashboards`, `get_dashboard`, `create_dashboard`, `duplicate_dashboard`, `update_dashboard`, `publish_dashboard`, `list_dashboard_versions`, `rollback_dashboard`, `delete_dashboard` |
| Comments | `list_comments`, `add_comment` |
| Templates | `list_templates`, `get_template`, `apply_template` |
| Collections | `list_collections`, `create_collection`, `update_collection`, `move_to_collection`, `delete_collection` |
| Timelines | `list_timelines`, `list_events`, `create_timeline`, `create_event`, `update_event`, `delete_event`, `share_timeline`, `revoke_timeline_link`, `create_timeline_embed_token` |
| Sharing | `share_dashboard`, `revoke_public_link`, `create_embed_token` |
| Alerts and subscriptions | `list_notification_channels`, `list_recipient_groups`, `list_alerts`, `preview_alert`, `create_alert`, `update_alert`, `delete_alert`, `list_subscriptions`, `preview_subscription_summary`, `create_subscription`, `update_subscription`, `delete_subscription` |
| Webhooks, for administrators | `list_webhooks`, `create_webhook`, `update_webhook`, `test_webhook`, `delete_webhook` |
| Content as files | `read_content_files`, `plan_content_files`, `apply_content_files`, `propose_content_changes` (administrators only, see [Content as code](content-as-code.md)) |

Three of these carry most of the weight:

- **`preview_widget`** is also for a `viewer`, over a model and never in SQL. It builds a spec **without saving it** and returns either the
  rendered block or the exact validation error. It is how an agent converges on a
  correct spec instead of persisting a broken one.
- **`render_widget`** takes a `reading` for a table, to sort it, filter it or turn its pages
  over all its rows. The files with every row are only for people, in the studio.
- **`share_dashboard`** publishes if needed and returns the `/p/{token}` URL —
  "send me a test link" in one call.

A token made without choosing its tools has none of the ones that delete, nor `propose_lake_plan`,
`cancel_lake_plan`, `run_lake_table`, `cancel_lake_run`, `propose_transform`, `cancel_transform_plan` and `run_transform`: check them in Settings › MCP.

No tool makes a [generated table](lake.md#tables-made-of-others) or changes one. `propose_transform` writes a plan, in SQL or
in blocks, and gives a link: a person approves it in the studio, with their own session, and `get_transform_plan` says what
they decided. Only a person changes a table that is made by [Python](python.md). The chat of the studio shows the same plan below the answer, with the buttons to approve and refuse, and asks nothing else.
`run_transform` makes an approved table again. A system of yours that has to make tables without a person uses the REST API, with a key that an
administrator gave the scope for.

An agent does not create or edit a **connection**, nor a **channel** of notifications: they have
secrets, which do not travel through an agent. A person makes them once in the studio. It creates a
webhook without seeing its secret: an administrator makes one in **Settings › Webhooks**, to check the
signature with. Nor does it [write in your databases](writing.md): a person confirms each
change on the screen. It may write the [code of a card](own-code.md), which runs for nobody until a person
lets it.

### Charts inside the program

`render_widget` and `preview_widget` also answer with the chart as a picture, marked as being for
the person. In a program with
[MCP Apps](https://modelcontextprotocol.io/extensions/apps/overview), the page
`ui://mad-dash/chart` shows it in the conversation. The page has no address to call: the picture
comes in the answer. The others show the picture or keep only the numbers, which are always in the
text. Where the installation cannot [draw charts](configuration.md), there is no picture.

### Resources

Listed for the client, so the model does not have to guess:

- `mad-dash://reference/widget-spec` — kinds, per-type `map`, the visualization
  catalog, the `display.style` keys. A test fails if a visualization is added and
  left undocumented.
- `mad-dash://reference/dashboard-layout` — `{tabs, items}`, geometry, caps, text
  cards, per-card style, filters.
- `mad-dash://reference/errors` — the stable error catalog and what to do about
  each code.
- `mad-dash://reference/embed` — how to put a dashboard inside another product, from the key to
  the test with two customers. It is the same text of the skill in
  [`skills/embed-mad-dash`](../skills/embed-mad-dash/SKILL.md), for an agent that works in the
  code of that product without this server.

### Prompt

`build_dashboard` — a guided run: explore → `run_sql` → preview until valid →
create → lay out → publish. It shares only when the brief asks for a link.

> **Dev note.** `share_dashboard` builds its URL from `MD_STUDIO_URL` (falling
> back to `APP_URL`), which is where a HUMAN opens the page. Under `dev.sh` the
> studio runs on `:8300` while `APP_URL` is `:8000`, so set
> `MD_STUDIO_URL=http://localhost:8300` in `backend/.env` or the links the agent
> hands you will not open.

## 4. Audit

What an agent creates, changes, publishes, sends or deletes is in the
[audit trail](audit.md) of the organization, with the name of the program and of the person. So is
connecting a program.

Every call, reading too, is also recorded against the token that made it: tool, outcome, duration,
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

- The name of a program is only what it says of itself. The page where the person agrees shows
  where the answer goes, and nobody is sent to an address before it is known to be of the program.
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
- An agent **proposes** a copy to the lake, and a person approves it in the studio. There is no tool that
  approves, and the token of an agent does not open the route that does.
- What comes from a database through the tools of the lake, names of tables and columns included, is inside
  `untrusted_data`, with at most 200 characters of each text. Columns with personal data as it is are not
  there for an agent, whatever its SQL says.
- Rate limited by token (`md-mcp`, 300/min) — a runaway-loop backstop, not a
  pacing mechanism.

## Related docs

[Architecture](architecture.md) · [Embedding](embedding.md) ·
[Semantic layer](semantic-layer.md) ·
[History and glossary](history-and-glossary.md) · [API error codes](api-errors.md)

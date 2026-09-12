# The Studio assistant

A chat dock inside the studio that **builds things through the same services
the REST API uses**: connectors, semantic models, widgets, dashboards. It is not
a text-to-SQL box — it drives the product, and everything it produces is an
ordinary object you can open and edit afterwards.

There are three separate AI surfaces in mad-dash and they share nothing but a
config block. Do not confuse them:

| Surface | Who talks to it | Whose key pays | Can write? |
|---|---|---|---|
| **Studio assistant** (this page) | your signed-in editors and admins | the **user's** own (BYOK) | yes, 23 tools |
| [Embedded assistant](embedding.md#the-embedded-assistant) | *your customers*, inside one embedded dashboard or public link | the **organization's** | no — four read-only tools |
| [Insight digests](notifications.md#insight-digests-mode-insight) | nobody; it writes an email | the **organization's** | no — narrates a deterministic detector |

The [MCP Gateway](mcp.md) is a fourth thing again: it lets an *external* agent
(Claude Code, an IDE) drive mad-dash over MCP, with its own token and allowlist.

## Bring your own key

Nothing about the studio assistant lives in env, and no key ever does. Each user
pastes their own key in the dock's **Configurações de IA** dialog; it is encrypted
with `APP_KEY` (`UserLlmKey`, `ByokKeyService`) and only its last four characters are sent
back for display. The key belongs to the *user*, not to an organization, so it
follows them across workspaces — which is why `/api/v1/me/llm-keys` is the one
route group with no `org` middleware.

Two providers ship: `openrouter` and `minimax`. The model list is always fetched
from the server (`GET /me/llm-keys/{provider}/models`), never hardcoded in the
frontend — OpenRouter's own catalog for the first, a curated list in
`config/mad-dash.php` for the second, because MiniMax has no trustworthy
`GET /models`. The instance-wide defaults a user gets before choosing are
`MD_AI_PROVIDER` and `MD_AI_MODEL`; the loop budget is `MD_AI_MAX_STEPS` and
`MD_AI_TIMEOUT`. All four are documented in
[self-hosting.md § AI assistants](self-hosting.md#ai-assistants).

With no key configured the composer is disabled and the dock offers a link to
the settings dialog. The feature is simply absent, not broken.

## Who may use it

`editor` or above (`routes/api/ai.php`: `auth:sanctum` + `org` +
`org.role:editor`). A viewer would only ever get refusals from a chat that can
write, so the whole surface is gated rather than the individual tools. Model
calls are throttled per user on the `md-ai` bucket.

Tenancy is implicit and total: the agent runs inside the synchronous chat
request, where the `org` middleware has already primed `TenantContext`, so every
tool query is confined by the `BelongsToOrganization` global scope. There is no
tool that takes an organization id.

## What it can do

23 tools, grouped by the object graph — list / get / create / update / delete for
data sources, datasets (semantic models), widgets and dashboards, plus three
dry-run tools:

- `get_data_source_schema` — the real tables and columns, so it never invents one;
- `probe_dataset_sql` — runs a draft `SELECT` through the guard and returns the
  result columns, which are exactly the fields a SQL-mode dataset should declare;
- `preview_widget` — renders a spec without saving it.

The prompt makes those three mandatory before writing: discover, dry-run, then
persist. Errors are fed back verbatim — a tool result of the shape
`{"error":{"code":…,"details":…}}` is the API's real validation feedback, and the
agent is told to read `details` and retry rather than guess (twice, then stop and
explain).

**Deletes always pause for a human.** Every delete tool implements `Approvable`
and returns `Approval::required(...)`, so the dock renders an approval card and
nothing is destroyed without a click. And it is the same delete the HTTP route
performs — soft, recoverable from the Lixeira, and pruning the widget from every
dashboard draft that referenced it.

Two hard limits come from the product, not the prompt: the agent writes through
`WidgetWriter` / `DatasetWriter` / `DashboardService`, so a spec it invents faces
the same validator a human's does; and it can only ever author read-only SQL,
because `SqlGuard` runs on the way out regardless of what the model intended.

## Capability limits and MVP acceptance

The assistant cannot fulfill arbitrary requests. Its 23 registered tools cover
connectors, semantic models, widgets and dashboard documents. Features elsewhere
in the product do not automatically become agent capabilities: the Studio tool
registry has no dedicated operations for spreadsheet uploads, alert scheduling,
access-group administration or solution-package installation.

Results depend on the configured model and the available schema and data. The
default turn budget is 16 tool-call rounds and 120 seconds, so large requests may
need several turns. Schema discovery and previews are prompt instructions;
validators enforce supported specifications and read-only SQL, but do not prove
that the chosen business definition is correct. For example, summing an amount
column does not establish whether the result represents billed revenue, cash
received or net revenue after refunds.

Tool and endpoint tests establish implementation behavior, not a measured success
rate for a live model following natural-language requests. Before presenting the
assistant as a reliable MVP authoring path, evaluate the chosen model on repeatable
customer tasks: creating a sales dashboard, changing an existing chart without
losing settings, handling ambiguous metrics, recovering from invalid queries and
respecting access restrictions. Reconcile the resulting figures with the source
and record completion, corrections, latency and cost. No universal authoring
guarantee or live-model benchmark result is asserted here.

The embedded assistant remains read-only; it cannot build customer dashboards.

## Where you are is part of the question

The dock sends a small **context** object with every turn — the current route
plus the ulid of the dashboard, dataset or widget on screen — so "adiciona esse
gráfico ao dashboard" resolves without a round of questions. The wire payload
carries **ulids only, never names**: the server resolves them to display names
with org-scoped queries, so a client cannot assert what an ulid *is*. An ulid
from another organization resolves to nothing and the turn continues with the
bare identifier.

The dock is mounted globally in the studio layout, so the conversation survives
navigation; the transcript lives in the store rather than in component state, so
closing and reopening restores it. Conversations are persisted server-side
(`GET /api/v1/ai/conversations`) and each browser tab remembers which thread it
was on.

## Streaming and cache invalidation

`POST /api/v1/ai/chat` streams over SSE in the Vercel data protocol. Tool
activity is rendered as it happens (`ToolActivityChip`), and each tool result
invalidates the matching TanStack Query caches by the resource substring in the
tool name — which is why the tool names (`create_widget`,
`get_data_source_schema`, …) are a wire contract and not free-form labels.

## Safety rules the prompt carries

Belt-and-braces on top of the service-level guarantees, because a model that is
told the rule behaves better than one that only hits the wall:

- never echo a password or an SSH key — tool results report only whether a
  secret is stored (`hasPassword`, `hasSshKey`);
- read-only SQL only; a request to modify the customer's data is refused with an
  explanation, not attempted;
- an `auth.forbidden` (admin-only action) is reported, never retried;
- answers are in the user's language — pt-BR by default, mirroring the user
  otherwise — while identifiers, field names and SQL stay verbatim.

## Related docs

[Embedding & the embedded assistant](embedding.md) ·
[Insight digests](notifications.md#insight-digests-mode-insight) ·
[MCP Gateway](mcp.md) · [Semantic layer](semantic-layer.md) ·
[Configuration](self-hosting.md#ai-assistants)

# Architecture

mad-dash is a two-app monorepo: an API in Go (`backend/`) and a React SPA (`frontend/`).

## Core principle: the client never sees SQL

A widget is a **saved spec** on the server (`model` query spec, raw `sql`, or `pivot` zones).
Rendering always happens server-side: the API compiles/validates the SQL, executes it against
the external data source through a guarded transport, and returns a **declarative block** (`bar`, `line`,
`table`, `pivot`, …) that the frontend just draws. The embed and public-link channels are
safe for the same reason: their viewers receive exactly the same blocks — never queries,
credentials or schemas.

## The backend

A request goes through three layers:

1. `handlers/` read what came in and answer. They hold no rules.
2. The packages of the product, such as `boards/`, `prepared/` or `deliveries/`, decide.
   Rows that belong to an organization only pass through `tenant/`, which takes it from the
   request, and the databases of the customers only through `sources/`, which applies the
   limits, the guards and the history.
3. `engine/` is plain Go, without the framework or the application: the SQL of each
   database, the semantic layer, the connections, and the blocks that become charts.

What each package is for is in [`backend/AGENTS.md`](../backend/AGENTS.md). An agent
calls the same handlers as a person, so it can do no more than the person who asked.

## Versioning

Dashboards have a live **draft** and immutable `dashboard_versions` snapshots. Publishing
freezes layout, filters, widget specs and dataset definitions (so published numbers cannot
change under a viewer); credentials and data are never frozen. Content-hash dedup prevents
no-op versions. Rollback creates a new version — history is append-only.

## Frontend entries

Three Vite entries, built together:

- `index.html` → Studio SPA (react-router, TanStack Query, zustand)
- `embed.html` → embeddable dashboard viewer (postMessage handshake, token in memory only)
- `public.html` → the anonymous `/p/{token}` page, served from our own origin

`src/shared/` (blocks renderer, responsive layout resolver, bridge, export) is importable
by all three and is kept free of Tailwind and studio imports — enforced by
`scripts/check-shared-css.mjs` in CI. `src/shared/layout/responsive.ts` in particular is
the one place the three entries agree on where a card lands at a given width.

## Filters and parameters

Parameter precedence is resolved server-side, last one wins: widget param defaults →
dashboard filter defaults (via per-widget bindings in the layout: bind to a field, a
param, or ignore) → request `?params` (declared keys only) → **embed locked params**,
which nothing can override — that is the row-level-security primitive.

## The rest of the docs

The [README](../README.md#how-it-works) carries the full index with a line on each; the
short version, roughly in the order you would read them:

**Running it** — [Self-hosting](self-hosting.md) · [Configuration](configuration.md) ·
[Caching](caching.md) · [Connectors](connectors.md) · [Connected accounts](connected-accounts.md) · [A Google spreadsheet as a table](connected-accounts.md#use-a-google-spreadsheet-as-a-table)

**Modelling** — [Semantic layer](semantic-layer.md) · [Models as code](models-as-code.md)
· [Table metadata](table-metadata.md)

**Using it** — [Browse & X-ray](browse-and-xray.md) · [Explore](explore.md) ·
[Onboarding, empty states & keyboard](onboarding.md) ·
[Documents](documents.md) · [Comments](comments.md) ·
[Organizing & trusting content](governance.md) · [Timelines](timelines.md) ·
[Lineage](lineage.md)

**Getting data out** — [Embedding](embedding.md) · [Embedding in Next.js](nextjs-embed.md) · [Dashboard cards](dashboard-cards.md) · [Public links](public-links.md) · [Brand and themes](brand-and-themes.md) · [Customers](customers.md) · [Templates](templates.md) · [Notifications](notifications.md) · [Tables in a spreadsheet or in BigQuery](sending-tables.md)

**Agents** — [Studio assistant](assistant.md) · [MCP Gateway](mcp.md)

**Reference** — [SAML & SCIM](sso-saml-scim.md) · [API error codes](api-errors.md)

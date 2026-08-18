# Architecture

mad-dash is a two-app monorepo: a Laravel API (`backend/`) and a React SPA (`frontend/`).

## Core principle: the client never sees SQL

A widget is a **saved spec** on the server (`model` query spec, raw `sql`, or `pivot` zones).
Rendering always happens server-side: the API compiles/validates the SQL, executes it against
the external data source through a guarded transport (raw PDO for the server engines, HTTP
for ClickHouse, BigQuery and Snowflake), and returns a **declarative block** (`bar`, `line`,
`table`, `pivot`, …) that the frontend just draws. The embed and public-link channels are
safe for the same reason: their viewers receive exactly the same blocks — never queries,
credentials or schemas.

## Backend layers

```
Controller (thin, envelope via ApiController)
  └─ Service
      ├─ DatabaseManager/   transports (direct PDO / SSH tunnel), introspection, guards,
      │                     audit (every execution → query_runs)
      ├─ Query/             SqlGuard (SELECT-only), NamedParamBinder, ResultLimiter/Normalizer,
      │                     QueryCache (result cache keyed by spec + params + dataset version)
      ├─ Semantic/          dataset compiler: expressions (Pratt parser) → SQL per dialect,
      │                     on headless per-engine connections that cannot execute
      ├─ Widgets/           spec validation, renderer, block builder, pivot planner/builder,
      │                     display matrix, driver-error translation
      ├─ Dashboards/        publish/versions (immutable snapshots), layout sanitizing,
      │                     spec source resolution (viewer→published, editor→draft, embed→pinned)
      ├─ Embed/             scoped JWT tokens (sub prefix "embed:") + snapshot scope guard
      ├─ Notifications/     schedule windows, alert evaluation, the deterministic anomaly
      │                     detector, block→table/metrics reductions, and channel delivery
      │                     (email / Slack Block Kit / signed webhook) with retry, backoff
      │                     and per-channel isolation
      ├─ Materialization/   scheduled dataset copies and pre-aggregations in a managed
      │                     per-organization SQLite store, plus the routers that decide
      │                     whether a query may be answered from one
      └─ …                  Access, Browse, Caching, Governance, Lineage, Metadata,
                            Observability, Onboarding, Timelines, Trash, Uploads, Usage —
                            each a plain service namespace with the same shape
  └─ Model (tenancy via BelongsToOrganization global scope; public ids are ULIDs)
```

`app/Ai/` and `app/Mcp/` sit beside `app/Services/` rather than inside it: an agent and
its tools are a different kind of object — a tool *calls* a service, and gets exactly
the same validation a controller would.

External databases are reached through raw PDO objects behind a `DbTransport` interface —
never by injecting runtime entries into Laravel's connection config.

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

**Running it** — [Self-hosting](self-hosting.md) (install, the env reference, caching &
materialization, production deployment, observability) · [Connectors](connectors.md)

**Modelling** — [Semantic layer](semantic-layer.md) · [Models as code](models-as-code.md)
· [Table metadata](table-metadata.md)

**Using it** — [Browse & X-ray](browse-and-xray.md) · [Explore](explore.md) ·
[Onboarding, empty states & keyboard](onboarding.md) ·
[Organizing & trusting content](governance.md) · [Timelines](timelines.md) ·
[Lineage](lineage.md)

**Getting data out** — [Embedding](embedding.md) · [Notifications](notifications.md)

**Agents** — [Studio assistant](assistant.md) · [MCP Gateway](mcp.md)

**Reference** — [SAML & SCIM](sso-saml-scim.md) · [API error codes](api-errors.md)

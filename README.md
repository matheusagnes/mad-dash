# mad-dash

**A minimalist, open-source alternative to Metabase.** Connect your databases, model
your data once, and build dashboards your whole team — or your customers — can see.
With SQL or without it.

For a checkable first dashboard, use the [sales example](examples/sales-dashboard/README.md): a fictional CSV, field mapping and expected totals for the Sales kit.

![Dashboard](docs/screenshots/dashboard.png)

> **Status: beta.** The core is covered end to end by ~3,500 automated tests and the
> demo runs out of the box, but the project is young: expect rough edges, and pin a
> version before putting it in front of customers. Multi-user organizations work;
> billing and quotas are not enforced yet.

## In 60 seconds

- **A widget is a saved spec, not a query.** The server compiles it per engine, runs it
  through a fail-closed read-only guard and returns declarative *blocks*. **The client
  never sees SQL** — which is exactly why the same dashboard is safe to drop into
  someone else's product.
- **Model once, agree everywhere.** Name `revenue` in a semantic model and every widget,
  pivot, exploration and alert means the same thing by it — including across a to-many
  join, which does not double count.
- **Three channels, one renderer.** The studio, an embedded iframe with row-level
  security, and an anonymous public link draw the same blocks through the same
  responsive layout resolver. A dashboard authored on a desktop grid reflows to a phone
  by itself, identically in all three.
- **Boring to run.** One program is the whole dependency list: it serves the studio and
  the API, works on the queue and runs the schedule.

## Features

Everything below is implemented and covered by tests — not a roadmap in disguise.

### Connect

- **Nineteen engines** — MySQL/MariaDB, PostgreSQL, SQLite, SQL Server, ClickHouse,
  **BigQuery**, **Snowflake**, **Oracle**, **Firebird**, **Redshift**, **Trino**, **Athena**,
  **Databricks**, **Spark**, **MongoDB**, **MotherDuck**, **Druid**, **Vertica** and **SAP ASE** (Sybase). All but the clouds and SQLite also
  connect through an **SSH tunnel**; SQLite is a local file, and BigQuery, Snowflake, Athena,
  Databricks and MotherDuck are services that need none.
- **Read-only by design.** Every session is hardened as far as the engine allows
  (`READ ONLY` transactions on MySQL, PostgreSQL, Redshift, Oracle and Firebird, `readonly=1` plus per-request
  budgets on ClickHouse, `PRAGMA query_only` on SQLite, statement timeouts everywhere),
  every statement passes a fail-closed SQL guard, and every execution lands in an audit
  log. The five clouds, Trino, Spark and Druid have no server-side read-only mode, so there the guard runs on
  *every* statement — including the ones mad-dash generates — and the setup guide walks
  through the read-only role that backs it up.
- **BigQuery costs are capped, not monitored.** Every job carries a
  `maximumBytesBilled` ceiling, so a query whose own estimate exceeds it is refused
  before it runs and nothing is billed; a free **dry run** prices a query first.
- **Spreadsheet imports** — review a CSV or a selected XLSX worksheet, validate all
  rows and choose column types before loading an ordinary queryable table. Update the
  same table from import history, with a reviewed replacement and query-cache refresh.
  [Import guide →](docs/spreadsheet-imports.md)

### Model

- **Semantic layer** — datasets from tables and joins, **calculated fields** in a safe
  expression language (the grammar cannot express a subquery, a comment or a second
  statement), and **metrics** named once (`revenue` = `sum(amount)` filtered to paid
  orders) so every widget agrees on what "revenue" means.
- **Readable model definitions** — readers can search fields and metrics, inspect
  calculation conditions and follow report dependencies without opening an editor.
  Editors can update metric conditions, including lists and ranges, using the same
  operators accepted by the query compiler.
- **Fan-out-safe joins** — declare a join's **cardinality** and a table's **key** (both
  suggested from introspection) and a to-many join stops double counting: the compiler
  aggregates over deduplicated rows instead of inflating your sums. Declared to-many
  with no key is refused loudly; an undeclared join is flagged, never silently trusted.
- **Date buckets in your timezone** — set the organization's IANA zone and day/week/month
  buckets are computed there rather than in UTC, in the dialect of every engine that has
  tzdata (all of them but SQLite, which
  has none and documents the no-op). The zone is part of the SQL fingerprint and of the
  cache key, so changing it can never serve back the old zone's buckets.
  [Reference →](docs/semantic-layer.md)
- **Segments, owners and history** — define "active customer" once and use it in questions,
  metrics and widgets, with a warning of what changes when it does. Every saving of a model
  or a widget is a version with its author, and going back is one click. A glossary tells
  the assistant what your words mean. [Reference →](docs/history-and-glossary.md)
- **Models as code** — export the whole semantic layer as **YAML you can read and
  edit**, commit it, review the change in a pull request, apply it elsewhere.
  `mad-dash:export` is deterministic (exporting twice with nothing changed produces
  byte-identical files, so a diff means what it says), `mad-dash:import` gives a real
  dry-run diff — created / updated / unchanged / conflicting, naming the fields and
  metrics that moved — and applies in a single transaction, and `mad-dash:validate`
  fails a pull request that breaks an expression or points a metric at a field that does
  not exist, **on a bare runner with no database and no credentials** (there is a test
  that proves it runs zero queries). Files carry slugs, never ULIDs. [Reference →](docs/models-as-code.md)
- **Content as code** — dashboards, cards, themes, timelines and the rest as files too, with a
  plan before anything changes. Connect a git repository to bring in a branch and to propose
  changes in others, or use the command line in a pipeline. [Reference →](docs/content-as-code.md)
- **Portable solution packages** — export a dashboard with its models, analyses,
  filter sources and drill destinations, then map connections in another customer
  workspace. Review the diff before applying; repeat imports update the installation
  without duplicating content, and local edits produce conflicts. Imports use ordinary
  writers and leave dashboards as drafts. [Reference →](docs/solution-packages.md)
- **Customers** — keep each client, branch or project apart: its connections and dashboards,
  the team that works for it, its own people, its logo and color. Whoever is of one never
  hears of another. [Reference →](docs/customers.md)
- **Customer portal integration** — inspect published parameter coverage, compare
  two real customer sessions, adjust appearance and download a complete Node + React
  starter with the SDK. [Reference →](docs/integration-center.md)
- **Table metadata** — make a raw database presentable without modelling it. Per
  connection, an admin gives tables and columns display names and descriptions, **hides**
  the junk, declares **semantic types** (currency, percent, country, email…) with default
  formatting, and maps a foreign key to a **label**, so `customer_id` reads as
  `customers.name` everywhere — resolved with one batched lookup per preview, not one
  query per row. It is **advisory**: hiding a column removes it from pickers and
  previews and changes nothing about a widget that already queries it, and a schema sync
  marks metadata for a vanished column *orphaned* rather than deleting it.
  [Reference →](docs/table-metadata.md)

### Build

- **Widgets, three ways** — pick dimensions and metrics visually (drag-and-drop builder
  with live preview), write **raw SQL** with named parameters (Monaco, schema-aware
  autocomplete), or build **pivot tables** with row/column/value zones and subtotals.
  16 visualizations: KPI, bar, grouped/stacked bars, line, area, donut, gauge, funnel,
  stages, table, list, progress, scatter, combo, trend, pivot.
- **A focused analysis editor** — SQL/model editing pairs the result with a
  Data / Visual / Interactions inspector. Named chart recommendations, an expandable
  gallery and progressive preferences keep common choices close. Saved analyses have
  a dedicated reader with parameter filters and a result table; viewers enter it
  without an authoring specification. Result/copy timestamps remain separate from
  saved configuration. [Reference →](docs/analysis-editor.md)
- **Reports on pages** — any table becomes a document: groups inside of groups with their
  subtotals, a cover, a header and a footer with "page X of Y", in PDF, Excel, CSV or HTML.
  [Reference →](docs/reports.md)
- **Document templates and labels.** A file of Word filled in with the rows, and sheets of labels with QR codes and
  barcodes. [Reference →](docs/document-templates.md)
- **Period goals** — compare one metric with a target over fixed inclusive dates,
  preserving filters and showing the period in shared dashboards and exports.
  [Reference →](docs/analysis-editor.md#period-goals)
- **Dashboards** — grid layout with draft mode and autosave, then one-click **Publish**:
  immutable versions, change diffs, rollback (append-only history), no-op dedup.
  **Global filters** bind to each widget explicitly — field, parameter, or ignore — so
  one date picker drives twenty widgets correctly. **Drill-down**: click a bar, a table
  row or a pivot cell to filter the dashboard (with breadcrumbs), jump to another
  dashboard with parameters, or open a templated URL.
- **Reads on a phone** — a dashboard authored on the 12-column desktop grid reflows by
  itself: two columns on a tablet, one column in the document's reading order on a phone
  with KPI tiles paired two-up, and fixed-height cards compacted instead of leaving a
  full-width card's worth of dead space. The rule lives in **one shared resolver**, so
  the studio, an embedded iframe and a public link place every card identically — and
  the editor has a **desktop / tablet / phone preview** so an author sees the reflow
  before publishing (previewing never rewrites the layout). The studio's chrome follows:
  navigation becomes a drawer, filters a sheet with an active-filter count, dialogs
  bottom sheets, the assistant full-screen, and the view toolbar's secondary actions one
  overflow menu next to a single primary **Edit**.

### Explore

- **Ad-hoc exploration** — `/explore` answers a question without creating anything. Pick
  a model or a raw table, then chain steps — filter → group → summarize → sort → limit —
  with a live result that re-renders as you go. Click a bar, a row or a pivot cell to
  **filter by it** or to **see the rows behind it**; the step trail keeps every move
  editable, rewindable and undoable. Flipping between table, bar, line, KPI and pivot
  never loses the question, and a combination that cannot work is disabled with the
  reason spelled out. The whole question lives in the URL, so a refresh keeps it and a
  pasted link reproduces it for a colleague — under *their* permissions. One dialog
  saves it as a real widget, optionally landing it on a dashboard in the same step.
  [Reference →](docs/explore.md)
- **Browse data & X-ray** — `/browse` lists every table of every connection you may see,
  searchable across **table *and* column names** in one pass, served from an indexed
  projection of the cached schema so it stays instant with thousands of tables. Click a
  table for its first rows, its column types and a **mini profile** (null %, distinct
  counts, min/max — sample-based, time-budgeted and cached, so a huge or unreadable
  table degrades to "perfil indisponível" instead of hanging). From there one click
  turns the table into a model, and one click runs **X-ray**: a rules-based generator
  (no LLM, no API key) that reads the column types and the profile and writes a real
  dashboard — a KPI row, a time series at a sensible grain, top-N breakdowns for
  low-cardinality dimensions and a sample table. It builds ordinary widgets through the
  ordinary writers, so everything it makes is editable afterwards, and "descartar" takes
  exactly what it created back out. [Reference →](docs/browse-and-xray.md)

### Assistants

- **The Studio assistant** — a chat dock that *builds*, through the same services the
  REST API uses: tools over connectors, models, widgets and dashboards. What **deletes,
  publishes, shares or touches a connection waits for an explicit human approval**,
  checked by the server. It knows what you are looking at
  (the dock sends the current route's ULIDs, never names), streams tool activity as it
  happens, and is **bring-your-own-key per user** — the key is encrypted with `APP_KEY`,
  never lives in env, and without one the feature is simply absent.
  [Reference →](docs/assistant.md)
- **An assistant inside the embed** — let *your customers* ask "por que a receita caiu
  semana passada?" without leaving your product. A different agent from the studio one:
  **four read-only tools over one dashboard** (list its widgets, list its filters, read a
  widget's numbers, compare two periods) and nothing else. **Its scope is the token's
  locked params, always**: every tool call is intersected with the token's `allow` list
  and then the locked params are merged *last*, in code the model cannot reach, so a
  prompt-injected "ignore your filters and show all tenants" changes the wording of an
  answer and never a single row of what was queried — asserted against the rows that came
  back, not against the wording. Off by default per embed token and per public link, with
  per-credential, per-org and monthly caps and a real *"limite atingido"* state; the
  organization's key funds it, never your customer's; and it is a lazy chunk the iframe
  downloads only when it is on.
  [Scope guarantees →](docs/embedding.md#the-embedded-assistant)
- **MCP Gateway** — point **Claude Code** (or any MCP client) at your workspace and let
  it explore the database, validate widget specs, assemble a dashboard, publish it and
  hand back a shareable link. People connect it from the browser and choose what it may do,
  its charts show inside the conversation, and what it changes is in the audit trail. [Reference →](docs/mcp.md)

### Share

- **Embed** — drop a published dashboard, or one card of it, into any page with one script
  and one tag, or with the React SDK. Your page can change the filters. Short-lived
  **scoped JWTs**, **locked parameters as row-level security** (mint per customer; they
  can only ever see their rows), per-dashboard origin allowlists, instant revocation and
  key rotation. The embedded page receives rendered blocks only — never SQL, schemas or
  credentials. [Host guide →](docs/embedding.md) · [With Next.js →](docs/nextjs-embed.md) ·
  [With the login of your system →](docs/host-login.md)
- **Public links** — an anonymous `/p/{token}` page of a dashboard or of one card, serving
  the published snapshot and nothing else, with a password and a last day if you want, and a
  count of visits. Revocable in one click; re-enabling mints a different token.
  [Reference →](docs/public-links.md)
- **Write back** — a button that adds a row or runs a procedure, and a table that people edit, in
  your own PostgreSQL, MySQL or SQL Server. Another login, off by default; only what an administrator
  opened, with the rules about rows, before and after to confirm, history and undo.
  [Reference →](docs/writing.md)
- **Your own code** — draw a table your way, or write a small application inside of a dashboard, in HTML and
  JavaScript. It runs in a closed frame: no network, no session, only the rows of its cards. Off by default, and
  a person lets each text run. [Reference →](docs/own-code.md)
- **Python in the lake** — make a table with pandas where SQL is not enough. The code runs in a container without
  network, with limited time and memory, and gets only the tables that you choose. [Reference →](docs/python.md)
- **Customers** — clients, branches or projects, each with its own connections, dashboards, team,
  people and logo. Nobody of one sees that another exists. [Reference →](docs/customers.md)
- **Your brand** — name, logo, icon, color and font in the page to sign in, the studio, emails,
  public links and embeds, and saved themes that a dashboard or an embed names. Colors that
  nobody could read are refused. [Reference →](docs/brand-and-themes.md)
- **Published artifacts have an author's language.** An admin picks the workspace's
  **Idioma de publicação**, and the public page and the embed speak it — while every
  studio user keeps reading the studio in their own. A `?lang=` on a public URL, or the
  host's `host:init.locale` in an embed, still wins; the reader's browser is only the
  last resort. Before this, a pt-BR dashboard labelled itself "Export PDF" to an
  English-locale visitor. [Reference →](docs/embedding.md#which-language-a-published-dashboard-speaks)
- **Distribution** — scheduled dashboard digests and threshold alerts delivered to
  **email, Slack or your own webhook**. Channels are org-level objects with an encrypted
  config, a one-click **test send**, per-channel health and retry with backoff, so one
  dead integration never breaks a delivery run. Scheduled reports show their latest
  attempt, distinguish channel failures from incomplete reports and link to the
  relevant settings. Digests can attach **CSV/XLSX** per
  widget, webhooks arrive as a documented JSON payload signed with **HMAC-SHA256**, and
  any dashboard exports to a multi-page **PDF** that says what the screen says, from the
  studio, the API or a public link. [Reference →](docs/notifications.md)
- **Insight digests** — a subscription can mail what *changed* instead of what *is*.
  Anomaly detection runs first and is **deterministic**: period-over-period against the
  same weekday, a robust z-score (median/MAD) against a seasonality-aware band, the
  threshold alerts you already configured, and cadence gaps reported as missing data
  rather than as a drop. Only then does an LLM narrate what the detector flagged, and it
  attempts a **root cause by drilling** — breaking the metric down by the dashboard's own
  dimensions through the same render path, so no new SQL surface exists — bounded by a
  render and a time budget. Every claim ships next to the numbers it came from, the
  report says *"nenhuma anomalia relevante"* when there is nothing to say, and with no AI
  key configured the deterministic half still goes out: the AI is an enhancement, never a
  dependency. [Reference →](docs/notifications.md#insight-digests-mode-insight)

### Organize, trust, recover

- **Collections, and who may see them** — a collection groups dashboards, widgets and
  models, and is a *filter* rather than an owner: deleting a folder uncollects its items,
  it never deletes them. A collection or a connection can be **restricted** to named
  members (admins and owners always included), and restriction flows downstream — hiding
  a connection hides its models and widgets. Hidden means **absent**, not forbidden: an
  inaccessible dashboard 404s exactly like one from another organization.
- **Finding things, and trusting them** — **Favoritos** are a private star on any
  dashboard, widget, model or collection, filterable on every list and with its own ⌘K
  group. **Fixados** are the shared counterpart: an editor pins a card to the top of the
  home page or of a collection, in an order the team drags. **Vistos recentemente** is
  *derived* from the usage instrumentation that already exists — no second write path,
  nothing added to the render hot path — deduplicated, capped and permission-filtered at
  read time. And an admin can mark a dashboard or a model **verificado**, with an audit
  trail. The badge **expires on change**: publishing a new version or editing a model's
  definition revokes it and the card says so out loud ("verificado em 12/03, alterado
  desde então") rather than silently dropping it. Verified items rank first in search and
  in the palette. [Reference →](docs/governance.md)
- **Timelines & events** — annotate every time chart with what actually happened. A
  **linha do tempo** is a named, colored collection of dated notes (releases, campaigns,
  incidents), organization-wide or attached to one dashboard or model; each event draws a
  vertical marker with a hover/tap card. Adding one takes ten seconds: click a point on a
  chart and the date is filled in, or paste a CSV with a date and a title column (three
  languages of header names, `dd/mm/yyyy` included, unreadable rows reported by line
  number instead of guessed). Markers render in the studio, in the embed iframe and on a
  public link, and stay readable at phone width — events sharing a bucket collapse into
  one marker and the overflow into a single "+8 eventos". A published dashboard shows
  frozen numbers with **live** commentary, on purpose: events explain data, they are never
  data, so a widget's **data payload is unchanged by them** — they arrive in their own
  `events` key, never as a series, a point or a column. An organization with no timelines
  pays exactly zero: not one extra query per render, asserted by a test.
  [Reference →](docs/timelines.md)
- **Trash & restore** — deleting anything (dashboard, widget, model, connection,
  collection, snippet, alert, digest, notification channel, timeline, timeline event,
  glossary term)
  moves it to a **Lixeira** you can browse, search and restore from. Each row shows who
  deleted it, when it expires and exactly what stays broken meanwhile — and what will
  still need doing after the restore (a widget comes back to the library, but its
  dashboard placement was pruned on delete; a channel comes back with its secret but
  wired to nothing). Permanent deletion is admin-only behind a typed confirmation; a
  daily sweep enforces `MD_TRASH_RETENTION_DAYS` (30 by default).
- **Lineage & impact analysis** — every object knows where its data comes from, and now
  says so. An **Uso e dependências** panel on models, connections and dashboards lists
  what is upstream and what is downstream; a **quem usa isto** badge sits on the cards;
  and every delete confirmation states the damage first ("3 widgets em 2 dashboards, 1
  assinatura semanal, 1 link público") with links. The model editor stops a rename or a
  removal that would break a saved widget and names the widgets. `/lineage` draws the
  whole workspace as a searchable, collapsible map. The graph is **derived** from the
  stored definitions — no second source of truth to drift — and table-level edges read out
  of raw SQL are labelled *inferred*, never presented as fact.
  [Reference →](docs/lineage.md)

### Make it fast

- **Caching** — policies (`off` / TTL / **scheduled**) attach to the organization, a
  connection, a dashboard or a single widget and resolve most-specific-first, with the
  inherited level always shown on screen. Scheduled policies are refreshed by a warm-up
  sweep (plus an **Aquecer agora** button), so no human ever waits for a cold query. Hit
  rate and average render time per dashboard land in Settings › Usage.
- **Dataset materialization** — run a model's query once on a schedule into a managed
  table and route every query there while it is fresh, with the freshness stated out loud
  ("Dados de 08:00") on the model and on every widget built from it, and an automatic
  fallback to the source when a refresh fails or the copy ages out.
  [Reference →](docs/caching.md)
- **The lake** — copies of whole tables in your own server, chosen in five questions, all of them
  or only what changed, read in small parts so that the database does not notice, with personal
  data left out by default. Nothing is written to your database.
  [Reference →](docs/lake.md)
- **Pre-aggregations (aggregate-aware routing)** — a model can store one *aggregate* of
  itself ("receita e pedidos, por país e por mês") and the router answers a chart from
  those few thousand rows instead of the fact table. A query is routed that way only when
  it is **provably** the same answer — every dimension stored (or a *coarser* bucket of a
  stored one: months roll up from days, never the reverse), every metric additive (`avg`
  is re-derived from a stored sum/count pair; `countDistinct` is refused outright), every
  filter expressible on what is stored — and anything else falls back to the normal path,
  silently and correctly. The render says which pre-aggregation answered and when it was
  built, and the model screen **suggests** the ones worth creating from real usage ("3
  widgets consultam receita por mês e país"), one click to accept, never created
  automatically.
  [Reference →](docs/semantic-layer.md#pre-aggregations)

### Run it

- **Enterprise SSO — SAML 2.0 and SCIM 2.0** — sign in with **Okta, Entra ID, Google
  Workspace** or any OIDC provider, and let the directory create, update and — the part
  that actually matters — **remove** accounts on its own. SAML is configured per
  organization: paste the IdP metadata and every field fills itself in, download ours for
  the other side, then **test the connection** — and when a real sign-in fails, paste the
  `SAMLResponse` your browser posted and the same validator tells you exactly which check
  refused it. Groups map to roles deterministically (highest wins, `owner` is never
  assignable, a role an admin granted by hand is never overwritten). **Deprovisioning is
  real**: it kills every token and session immediately and leaves everything the person
  built with the organization. Security is the feature — signatures verified against the
  *configured* certificate, signature-wrapping blocked three ways, algorithm allowlist,
  audience/destination/recipient/`InResponseTo` binding, bounded clock skew, single-use
  assertion IDs, XML hardened against XXE/DTD/XSLT — each with a crafted-attack test
  named after the attack. A local-password admin can never be locked out.
  [Setup guide →](docs/sso-saml-scim.md)
- **Query history & performance** — every execution against a customer database is
  audited, and now visible: a server-backed **Histórico** in both SQL editors (search,
  re-run, insert at the cursor) and an admin **Desempenho** panel with the slowest
  queries, failure rate over time and per-connection averages. The executed statement is
  served by one endpoint only, to the person who ran it and to org admins — the render,
  embed and public channels stay SQL-free.
- **Runs in production, not just on a laptop** — one image of 57 MB with one program in it
  (no shell, no root, a read-only filesystem) serves the studio **and** the API, works on the
  queue and runs the schedule. It answers 0.2 s after it starts and rests in under 20 MB.
  Ship it three ways: `docker compose` (one container with SQLite, or one for each role with
  PostgreSQL), `deploy/install.sh` (one server, with HTTPS and systemd), or the Helm chart in
  `deploy/helm/mad-dash`. [Reference →](docs/self-hosting.md)
- **Observable** — `/health` for liveness and `/ready` for readiness (app database,
  cache store and queue, each with its own status; detail behind a token so nothing leaks
  to the internet), a **Prometheus** endpoint that is off by default and token-gated when
  on — HTTP latency by route family, widget renders with the cache hit ratio,
  client-database executions by engine, queue depth, scheduler ticks and worker activity — plus
  **OpenTelemetry** traces over OTLP and structured JSON logs with the id of each
  request. [Reference →](docs/self-hosting.md#watching-an-installation)

### Start well

- **Business kits** — sales, receivables and operations recipes map your table's
  columns to explicit indicator definitions. Review the mapping, status filter and
  currency before creating an ordinary editable dashboard draft. The generation is
  atomic and tenant-scoped. [Reference →](docs/business-kits.md)
- **A simpler starting point** — Home collects frequent destinations and removes
  repetitions between pinned, favorite and recent items. Data destinations are grouped;
  settings have addressable sections that only mount panels your role can use. New
  analyses start in the visual explorer; SQL, model and pivot builders remain available.
- **Access groups** — administrators manage teams once and grant restricted connections
  and collections to those groups. Membership changes apply downstream; leaving the
  organization or SSO deactivation removes its grants. View, Edit and Manage access
  levels control resource actions, with organization roles as the ceiling. [Reference →](docs/access-groups.md)
- **Downloads and audit** — a group, an embed token or a public link may keep results from leaving
  in a file, and administrators read who signed in, saw, downloaded, published and changed access.
  [Reference →](docs/audit.md)
- **Connection browsing by role** — readers inspect tables and dependencies; editors
  configure and test connections; administrators can delete them. Collapsed navigation
  keeps every grouped destination available through keyboard-accessible menus.
- **A fresh install does not drop you on an empty screen.** The first login opens a
  three-step, **skippable and resumable** checklist: upload a CSV, connect a database — or **load the
  sample data in one click** and open a ready small-business dashboard with sales,
  average order, a period goal and overdue receivables. Its fictional data runs through
  a real read-only SQLite connection and editable models. For your own data, choose a
  source and **generate a dashboard automatically**. [Sample definitions →](docs/onboarding.md#the-sample-data-is-a-real-database)
  Progress is stored per organization *and* per member, and the checklist reads the
  workspace itself, so connecting a database by hand outside the flow ticks the step
  instead of disagreeing with you.
- **Every empty list says what the missing object is**, why you would want one and the
  one action that fixes it — telling "nothing exists yet" apart from "your search found
  nothing" apart from "your filters excluded everything" (a widget with zero rows says
  which, and offers to clear the filters). A `?` popover explains the six concepts the UI
  cannot: model vs widget, draft vs published, filter binding, locked embed params, cache
  inheritance, fan-out cardinality.
- **Keyboard-first** — `g d`/`g m` to navigate, `c` to create, `⌘S` to save, `⌘⇧P` to
  publish, `⌘K` to search, `?` for the cheat sheet, with bare letters staying out of the
  way while you type in a field or in Monaco. [Reference →](docs/onboarding.md)
- **i18n** — pt-BR (the default), English, Spanish and French out of the box, ~7,000 keys each
  with three-way parity enforced in CI. The embed and public-link entries ship their own
  isolated bundles, so the studio's strings never reach a customer's iframe.

| Widget builder | Pivot builder | Embedded |
|---|---|---|
| ![Widget builder](docs/screenshots/widget-builder.png) | ![Pivot builder](docs/screenshots/pivot-builder.png) | ![Embed](docs/screenshots/embed.png) |

## Quickstart

To offer a signup-free trial of the real Studio, use the separate
[temporary demo stack](docs/public-demo.md). Each visitor gets a private, editable
small-business example with expiration and restart.

To try it you need Docker, `git` and `openssl`:

```bash
git clone https://github.com/mad-solutions/mad-dash && cd mad-dash
./docker/bootstrap.sh      # makes docker/.env.prod, with the secrets
sed -i.bak 's|^APP_URL=.*|APP_URL=http://localhost:8080|' docker/.env.prod
docker compose --env-file docker/.env.prod -f docker/compose.small.yml up -d --build
```

Open http://localhost:8080 and create the first account. That is a whole installation, in one
container. What to set before other people use it, HTTPS, PostgreSQL, Kubernetes, backups and
updates are in [docs/self-hosting.md](docs/self-hosting.md).

To run it from the source with the demo content, you need Go 1.27 and Node.js 22:

```bash
./dev.sh                   # http://localhost:8300
```

Log in with **`demo@mad-dash.dev` / `mad-dash-demo`** and open
the published **Sales Demo** dashboard — a real SQLite sales database, SQL and model
widgets, a pivot, and a bound country filter.

## How it works

Two apps in one repo: an API in Go (`backend/`) and a React SPA (`frontend/`, with
separate lightweight entries for embeds and public links). The core principle: **the
client never sees SQL**. Widgets are saved specs; the server compiles them per engine
and runs them through a guarded read-only transport, and returns declarative blocks the frontend just
draws.

```
mad-dash/
├── backend/    the server in Go — semantic compiler, transports, publish/versions, embed JWTs
├── frontend/   React 19 + Vite — studio SPA + isolated embed and public-link entries
├── packages/   mad-dash-api and mad-dash-cli — the client and the command line of the API
│               mad-dash-react — the embed SDK published to hosts
├── docker/     the compose files to install with, and databases to develop with
├── deploy/     installer for one server, Helm chart, backup and restoration
└── docs/       see below
```

| Doc | What is in it |
|---|---|
| [architecture](docs/architecture.md) | how the two apps fit together, and why the client never sees SQL |
| [self-hosting](docs/self-hosting.md) | install, Kubernetes, sizing, backup, updates, scheduled tasks and monitoring |
| [configuration](docs/configuration.md) | every setting |
| [caching](docs/caching.md) | cache policies, copies of models and pre-aggregations |
| [guided recovery](docs/recovery.md) | consistent Compose backups, isolated restore and migration rehearsals, recovery checklist |
| [connectors](docs/connectors.md) | per-engine setup, the read-only guarantee, BigQuery & Snowflake in depth |
| [social posts](docs/social-posts.md) | a calendar of posts for eight networks, which a person confirms before they go out |
| [changes of ads](docs/ad-changes.md) | pausing campaigns, turning them on and changing a creative, which a person confirms, with a limit for each month |
| [writing-a-connector](docs/writing-a-connector.md) | what a new database needs to be one of the engines |
| [connected accounts](docs/connected-accounts.md) | spreadsheets, APIs and other services, read on a schedule into tables |
| [a Google spreadsheet as a table](docs/connected-accounts.md#use-a-google-spreadsheet-as-a-table) | choose a sheet, and it is read again on a schedule |
| [tables in a spreadsheet or in BigQuery](docs/sending-tables.md) | the rows of a card, kept in Google Sheets or BigQuery on a schedule |
| [semantic-layer](docs/semantic-layer.md) | models, joins & fan-out, expressions, metrics, materialization, pre-aggregations |
| [spaces](docs/spaces.md) | a copy of the content to change apart, and bringing the changes back |
| [content-as-code](docs/content-as-code.md) | dashboards, cards and the rest as files, git, the command line, a setup file, replacing a connection |
| [models-as-code](docs/models-as-code.md) | the YAML format, export/import/validate, CI |
| [solution-packages](docs/solution-packages.md) | portable dashboard solutions, connection mapping, reviewed imports and updates |
| [table-metadata](docs/table-metadata.md) | display names, hidden columns, semantic types, FK labels |
| [browse-and-xray](docs/browse-and-xray.md) | the table browser and the X-ray heuristics |
| [sql](docs/sql.md) | writing SQL: the SQL of a question, reading models by a name, table parameters, snippets and the assistant |
| [explore](docs/explore.md) | ad-hoc exploration and how a question becomes a widget |
| [charts](docs/charts.md) | what each chart needs, colors by rule, goals, trend lines, axes, formats and the colors of the organization |
| [goals](docs/goals.md) | what is wanted of each number by year, month or day, the pace, spreadsheets, alerts |
| [analysis-editor](docs/analysis-editor.md) | focused editors, saved-analysis reading, data freshness and role-aware actions |
| [dashboard-filters](docs/dashboard-filters.md) | field/SQL parameter bindings, defaults, published versions and external filter scope |
| [dashboard cards](docs/dashboard-cards.md) | another look in one dashboard, several analyses in one card, numbers over a picture, pages of other sites, scenarios |
| [documents](docs/documents.md) | long texts with live charts, and numbers inside of a sentence |
| [comments](docs/comments.md) | conversations about a dashboard, its cards and its texts, and who is told of them |
| [tv-mode](docs/tv-mode.md) | dashboards on a screen that nobody touches: rotation, refresh and what happens without a network |
| [clicking on a number](docs/clicks.md) | records, other groups, levels and what a visitor may open |
| [tables and pivots](docs/tables.md) | what a reader arranges for themselves, the layout of the author, links and pictures in cells |
| [accessibility](docs/accessibility.md) | keyboard navigation, default contrast checks, audit coverage and outstanding findings |
| [session-isolation](docs/session-isolation.md) | separate browser sessions, draft/cache cleanup and late-response handling |
| [accounts](docs/accounts.md) | sessions, passwords, wrong attempts, who may enter an organization and the sign-in history |
| [sign-in providers](docs/sign-in-providers.md) | Google, Microsoft, GitHub and LDAP |
| [operation-center](docs/operation-center.md) | failing, broken, unused and repeated content, every alert and report, background work, security center, usage, search with filters |
| [operational-monitoring](docs/operational-monitoring.md) | explicitly authorized partner portfolio, recorded health signals and customer switching per tab |
| [api-keys](docs/api-keys.md) | keys for the servers of a customer: roles, expiry, what a key may not do |
| [api](docs/api.md) | the public API: its OpenAPI description, clients, a report ready to send |
| [accounts API](docs/accounts-api.md) | the customers of another system connect their accounts of other services with a link, and it reads the rows |
| [webhooks](docs/webhooks.md) | tells other systems what happens: events, signature, attempts |
| [automation](docs/automation.md) | the connectors of Zapier, Make and n8n |
| [public links](docs/public-links.md) | dashboards and cards for anyone with the address: password, last day, visits |
| [customers](docs/customers.md) | clients, branches or projects with their own connections, dashboards, people and logo |
| [templates](docs/templates.md) | one dashboard copied for each customer, and brought up to date |
| [brand and themes](docs/brand-and-themes.md) | name, logo, icon, color, font, saved themes and pictures in dashboards |
| [embedding](docs/embedding.md) | iframe embeds, scoped JWTs, locked params, the embedded assistant |
| [nextjs-embed](docs/nextjs-embed.md) | the same in an application made with Next.js |
| [host-login](docs/host-login.md) | people who enter with the login of your own system, in a page of it or in the studio |
| [assistant](docs/assistant.md) | the Studio assistant: BYOK keys, its tools, its limits |
| [assistant in Slack](docs/slack.md) | asking about the data from Slack: the app, who asks, where it answers |
| [mcp](docs/mcp.md) | the MCP Gateway for external agents |
| [notifications](docs/notifications.md) | channels, subscriptions, alerts, insight digests, PDF export |
| [governance](docs/governance.md) | collections, favorites, pins, recents, verified content |
| [metrics](docs/metrics.md) | the page of a metric, comparing, the library, the dictionary, records in the search |
| [spreadsheets in a dashboard](docs/sheets.md) | a small spreadsheet of numbers that are not in the database: cells, formulas and functions |
| [quotes and weather](docs/live-cards.md) | cards with numbers of the Central Bank of Brazil and the weather of a city |
| [campaign links and calculators](docs/tools.md) | links with UTM and the math of who buys ads |
| [timelines](docs/timelines.md) | timelines and events on time charts |
| [lineage](docs/lineage.md) | the dependency graph and impact analysis |
| [tutorial recordings](docs/tutorial-recordings.md) | reproduce the guided videos, captions and website trial entry |
| [first dashboard · English](docs/first-dashboard.en.md) / [Português](docs/first-dashboard.pt-BR.md) | guided CSV-to-dashboard walkthrough and recording |
| [customer embed · English](docs/customer-embed.en.md) / [Português](docs/customer-embed.pt-BR.md) | two-customer fixture, integration walkthrough and recording |
| [ERP dashboard · English](docs/erp-dashboard.en.md) / [Português](docs/erp-dashboard.pt-BR.md) | indicator definitions, reconciliation and repeatable customer rollout |
| [Laravel embed · English](docs/laravel-embed.en.md) / [Português](docs/laravel-embed.pt-BR.md) | session-backed Laravel broker and React integration files |
| [referrals](docs/referrals.md) | the link of an organization that brings others, and the list of who came |
| [public-demo](docs/public-demo.md) | dedicated anonymous demo, isolated workspaces, expiration, reset and hosting |
| [api-contract](docs/api-contract.md) | recording every API request of the test suite as replayable cases, for checking another backend |
| [engine-reference](docs/engine-reference.md) | input and output of the SQL compiler, blocks and guards for all seven engines, for checking another backend |
| [onboarding](docs/onboarding.md) | first run, empty states, contextual help, keyboard |
| [business-kits](docs/business-kits.md) | sales, receivables and operations with explicit field mapping |
| [sso-saml-scim](docs/sso-saml-scim.md) | SAML and SCIM, per identity provider |
| [api-errors](docs/api-errors.md) | the generated error-code catalog |
| [product analysis](docs/product-analysis-2026-09-08.md) | UI, UX, product and adoption proposals (Portuguese; proposals are not shipped features) |
| [comparison protocol](docs/product-comparison-protocol.md) | reproducible sales tasks and measurement plan; no comparative results yet |
| [delivery tracker](docs/product-execution.md) | implementation scope, progress and validation evidence for the product improvements |
| [UI/UX acceptance review](docs/product-acceptance-ui-ux.md) | implemented flows, verification evidence and remaining usability gaps (Portuguese) |
| [MVP readiness](docs/mvp-readiness-2026-09-12.md) | consolidated session, pilot scope and release gates (Portuguese) |

## Roadmap

Honest gaps, not a wish list.

- **Billing & plans.** `plan_code` is stored but read by nothing: no entitlement resolver, no gate that can issue `plan.upgrade_required`, no
  seat or resource quotas, no payment integration. Paid hosted plans will fund the
  project — none of the machinery is written yet.
- **Finer-grained permissions.** Restricted connections and restricted collections with
  per-user and group View/Edit/Manage access levels exist, and so do
  [rules for the rows and columns](docs/studio-row-security.md) that each member reads.
  Per-model grants and a separate curation role are not implemented. The
  `hidden` flag in table metadata is presentation, never a query-time control.
- **More databases.** MongoDB, Sybase, Vertica and Druid are not started.
- **Richer alerting and delivery.** Alerts are threshold comparisons on one series of one
  widget, including percentage change between consecutive dated periods and a
  condition preview before saving. Date-column age alerts detect when the latest
  observed record exceeds a chosen number of hours. The alert list shows the latest
  evaluation and partial/failed sending outcomes. Period goals and
  anomaly-triggered alerts remain open (the anomaly detector can currently be
  delivered inside an insight digest). Destinations
  are email, Slack and a generic webhook — Teams and Discord work only by hand-rolling
  the webhook, and there is no SFTP or Sheets drop.
- **Saved questions are not objects.** An `/explore` question lives in its URL and the
  only way to keep it is to turn it into a widget. A versionable, alertable "answer" you
  can point another question at is open, as is a multi-step SQL notebook.
- **Usage analytics is one fixed page.** Settings › Usage answers a single summary
  endpoint; there is no way to model, dashboard, alert on or export the usage and audit
  event stream.

Deliberately **out of scope**, not on the list: write-back and row actions (the whole
transport layer is read-only by construction), and native mobile apps (responsive web
plus the embed SDK).

## Contributing

PRs welcome — see [CONTRIBUTING.md](CONTRIBUTING.md) for setup, test commands and the
few hard rules (three-way i18n key parity, the Tailwind-free `shared/` boundary).
Security issues: [SECURITY.md](SECURITY.md).

## License

[AGPL-3.0](LICENSE) — free to self-host, modify and redistribute; if you offer a
modified mad-dash as a network service, you share those changes back. That keeps the
open-source version whole while a future hosted offering funds development.

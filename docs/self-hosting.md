# Self-hosting

mad-dash is two deployables: a **Laravel 13 API** (`backend/`) and a **static frontend
build** (`frontend/dist/` — the studio SPA plus the iframe embed and public-link
entries). Zero required infrastructure beyond PHP and a database: cache, sessions and
queue all default to the `database` driver.

This file is long because it is three documents that share a reader. Jump:

1. **Running it from source** — [Requirements](#requirements) · [Install](#install) ·
   [Configuration reference](#configuration-reference) ·
   [Caching and materialization](#caching-and-materialization) ·
   [Docker compose (dev/CI)](#docker-compose-devci) · [Production notes](#production-notes)
2. **[Production deployment](#production-deployment)** — the image, three ways to ship
   it, sizing, read-only database roles, backup/restore, upgrade and rollback
3. **[Observability](#observability)** — health and readiness, metrics, traces, the log
   schema, what to monitor

## Requirements

| Component | Version | Notes |
|---|---|---|
| PHP | **8.4.1+** | extensions: `pdo_sqlite`, `pdo_mysql`, `pdo_pgsql`, `intl`, `bcmath`, `zip`, `opcache`. The floor comes from the shipped `composer.lock`: it resolves Symfony 8, whose packages require `>= 8.4.1`, so `composer install` refuses to run on 8.3 and the generated platform check refuses to boot there. It is also what the production image and CI run |
| `pdo_sqlsrv` | optional | only to CONNECT to SQL Server data sources — mad-dash compiles their SQL without it |
| ClickHouse | no extension | ClickHouse speaks **HTTP** (port 8123, or 8443 with the `secure` option), so there is nothing to install: mad-dash talks to it with the framework's HTTP client |
| Composer | 2.x | |
| Node.js | **22+** | build-time only — the frontend deploys as static files |
| App database | SQLite or PostgreSQL | mad-dash's own storage (users, dashboards, specs). SQLite is fine for small teams. MySQL works as a data source, not here |
| `ssh` + `sshpass` binaries | — | only if you use SSH-tunnel connections (the tunnel transport spawns the system `ssh`) |

The data sources you *analyze* are separate — mad-dash connects to them read-only at
query time and stores only connection details (credentials encrypted at rest with
`APP_KEY`).

## Install

```bash
# backend
cd backend
composer install --no-dev --optimize-autoloader
cp .env.example .env
php artisan key:generate
php -r 'echo "MD_EMBED_SECRET=".bin2hex(random_bytes(32)).PHP_EOL;' >> .env
php artisan migrate --force
php artisan config:cache && php artisan route:cache

# frontend (build once, serve statically)
cd ../frontend
npm ci
npm run build          # → frontend/dist/
```

> Most self-hosters should skip this section and use the production container
> instead — one image that serves both halves, with probes, metrics and a
> one-command bootstrap. See [Production deployment](#production-deployment).
> What follows is the from-source path.

Serve `backend/public/` with PHP-FPM behind nginx/Caddy (a `php:8.4-fpm` Dockerfile
ships in `docker/backend.Dockerfile`), and `frontend/dist/` from any static host. The
SPA is client-routed: send unknown paths to `index.html` (`embed.html` is its own entry
and must stay reachable at `/embed.html`).

> **Serve the SPA and the API from ONE origin.** The three entries all fetch relative
> `/api/...` URLs, so the host that answers the HTML must also answer `/api`. Pointing
> the SPA at a different origin (the `VITE_API_URL` build variable) breaks the
> **public-link** channel outright — its router deliberately carries no CORS layer,
> because `/p/{token}` is served from our own origin — and breaks **embeds** unless
> `MD_EMBED_ALLOWED_ORIGINS` is configured. In development the same rule holds: the Vite
> dev server proxies `/api` to `MD_API_PROXY_TARGET` (`http://localhost:8000` by
> default; `./dev.sh` points it at the API port it just started) and leaves
> `VITE_API_URL` unset on purpose.

**Public dashboard links need one rewrite.** A link is `/p/{token}` — a path with no
file behind it — and it must serve `public.html`, the third build entry, *without*
changing the URL (the page reads the token out of `location.pathname`). Put the rule
**before** the SPA catch-all:

```nginx
# Public dashboard links: /p/{token} → the standalone public entry.
location /p/ { try_files /public.html =404; }

# Studio SPA (client-routed).
location / { try_files $uri /index.html; }
```

Caddy:

```caddyfile
handle /p/* { rewrite * /public.html; file_server }
handle { try_files {path} /index.html; file_server }
```

The token in the URL *is* the credential, deliberately: it grants read-only access to
one published snapshot and is revocable in one click from the dashboard's share
modal. Two consequences worth configuring for: keep public links off your access-log
retention if that log is shared widely, and note that `public.html` sends
`referrer: no-referrer` so the token is not leaked to sites a viewer clicks through
to. The channel itself is anonymous, GET-only and rate-limited on the `md-public` bucket
(240 requests per minute per token, falling back to the IP) — high enough that a NAT
full of readers opening a twenty-widget dashboard is not mistaken for an attack. It
serves the published snapshot and, when the link has it switched on, the
[embedded assistant](embedding.md#the-embedded-assistant); nothing else.

The language the page speaks is a **workspace** setting, not an env one: Settings ›
Organização › *Idioma de publicação*, overridable per visit with `?lang=`. See
[Which language a published dashboard speaks](embedding.md#which-language-a-published-dashboard-speaks).

To try the demo content on a fresh install: `php artisan db:seed --class=DemoSeeder`
(login `demo@mad-dash.dev` / `mad-dash-demo`). For the fuller **showcase** dashboard —
three tabs, a materialized model behind a pre-aggregation, a timeline, a verified badge
and a live public link — add `php artisan db:seed --class=ShowcaseSeeder`.

For the **enterprise** surface — a B2B SaaS warehouse of five tables and ~100k rows over
48 months, a five-tab executive dashboard (ARR, NRR, gross revenue churn, pipeline, SLA),
an ARR bridge that reconciles with the snapshot it explains, and a customer portal scoped
by a locked embed param — add `php artisan db:seed --class=EnterpriseSeeder`. It builds
`storage/app/demo/acme_cloud.sqlite` from a constant seed, so the numbers are identical on
every machine, and registers it as an ordinary read-only connection.

All three are idempotent and survive `migrate:fresh`; each calls `DemoSeeder`, so running
any one of them alone is enough.

## Configuration reference

Standard Laravel envs (`APP_KEY`, `APP_URL`, `DB_*`, `CACHE_STORE`, `SESSION_DRIVER`,
`QUEUE_CONNECTION`, `MAIL_*`) work as usual. Everything mad-dash-specific lives in
`config/mad-dash.php` and is entirely env-driven.

The tables below cover the knobs an operator tunes. A few families are documented
**with their feature** instead, because they only make sense next to it:
`MD_BROWSE_*`, `MD_XRAY_*` and `MD_DEFAULT_CURRENCY` in
[browse-and-xray.md](browse-and-xray.md#configuration), `MD_METADATA_*` in
[table-metadata.md](table-metadata.md), `MD_LINEAGE_*` in [lineage.md](lineage.md),
`MD_TIMELINES_*` in [timelines.md](timelines.md), and `MD_MCP_URL` in
[mcp.md](mcp.md). Between them and this page, every `MD_*` variable the code reads is
written down somewhere — `tests/Feature/DocumentationTest.php` fails the build if one
is not.

### Embed

| Env | Default | Meaning |
|---|---|---|
| `MD_EMBED_SECRET` | derived from `APP_KEY` | HS256 signing secret for embed JWTs. Give it a value of its own to be able to rotate it alone. Generate: `openssl rand -hex 32` |
| `MD_EMBED_PREVIOUS_SECRET` | — | dual-key rotation window: old tokens keep verifying against this while they drain |
| `MD_EMBED_TTL` | `600` | default token lifetime (seconds) |
| `MD_EMBED_MAX_TTL` | `86400` | hard cap on requested lifetimes |
| `MD_EMBED_ALLOWED_ORIGINS` | *(empty)* | comma-separated global CORS fallback for dashboards without a per-dashboard allowlist; literal `*` allows any origin |

### Security

| Env | Default | Meaning |
|---|---|---|
| `MD_BLOCK_PRIVATE_NETWORKS` | `false` | reject data sources resolving to private/link-local ranges (re-checked after DNS resolution). **Turn on** if untrusted users can create connections on a server inside your network |
| `MD_ALLOW_SQLITE` | `true` | allow SQLite data sources (they read files on the app server — see below) |
| `MD_SQLITE_ROOT` | — | when set, SQLite data source paths must resolve under this directory. **Set it in production** if SQLite sources are enabled |
| `MD_EXPOSE_DRIVER_ERRORS` | `true` | include raw driver error messages for owners/admins in API responses (viewers never see them). Covers every funnel: render, preview, SQL studio, dataset preview, table probe, the query-run detail's stored error, **and the connection test** — with it off, a failed test still names the cause (`auth_failed`, `host_unresolved`, `connection_refused`, `tls_failed`, …) but quotes nothing the driver said |

### Single sign-on (OIDC, SAML, SCIM)

Three protocols, two configuration surfaces. **OIDC is instance-wide and lives in
env**; **SAML and SCIM are per organization and live in Settings › SSO**, because a
SAML federation is a negotiated pair of metadata documents and one broken certificate
must not take every workspace down with it.

Full walkthroughs for Okta, Entra ID and Google Workspace — with the exact URLs and
attributes to paste — are in [docs/sso-saml-scim.md](sso-saml-scim.md).

> **There is no "SSO only" switch, deliberately.** Password sign-in keeps working
> whatever state a connection is in, so a mistyped certificate can never lock you out
> of the screen that holds the certificate field. From a shell,
> `laravel mad-dash:sso-disable [--org=slug] [--list]` turns SAML off without the
> studio; it can only ever *remove* a way in.

**OIDC** (one identity provider for the whole instance). The callback URL to register
is `{APP_URL}/api/v1/auth/oidc/callback`; everything else is read from
`{MD_OIDC_ISSUER}/.well-known/openid-configuration` and cached, so an IdP key rotation
needs no redeploy.

| Env | Default | Meaning |
|---|---|---|
| `MD_OIDC_ISSUER` | — | issuer URL; set it (with client id and secret) to enable OIDC |
| `MD_OIDC_CLIENT_ID` | — | client id registered at the identity provider |
| `MD_OIDC_CLIENT_SECRET` | — | client secret |
| `MD_OIDC_BUTTON_LABEL` | `SSO` | text inside the "Sign in with …" button |
| `MD_OIDC_SCOPES` | `openid email profile` | `openid` is mandatory; `email` identifies the user |
| `MD_OIDC_DISCOVERY_TTL` | `3600` | discovery + JWKS cache lifetime (seconds) |
| `MD_OIDC_HANDSHAKE_TTL` | `600` | how long an in-flight authorization request stays resumable |
| `MD_OIDC_HTTP_TIMEOUT` | `10` | outbound timeout for discovery / JWKS / token exchange |

**SAML 2.0.** Nothing per-provider lives in env — the IdP entity id, sign-on URL,
signing certificates (a *list*, so a rotation is not an outage), NameID format,
attribute mapping and group→role mapping are all edited in Settings › SSO and stored
per organization. What is left here are two clocks and one privacy switch.

| Env | Default | Meaning |
|---|---|---|
| `MD_SAML_HANDSHAKE_TTL` | `600` | how long an in-flight `AuthnRequest` stays answerable (seconds) |
| `MD_SAML_REPLAY_TTL` | `86400` | only the PHP backend reads it. The Go backend remembers a consumed assertion `ID` for as long as the assertion would be accepted |
| `MD_SAML_SHOW_ON_LOGIN` | `true` | list the organizations that have SAML enabled on the login page, so each gets a button. Turn off to keep workspace names off an unauthenticated page; SAML then works IdP-initiated or from a bookmarked sign-in URL |

The URLs an IdP admin needs are per connection and shown in the panel:
`{APP_URL}/api/v1/auth/saml/{connection}/metadata` (entity id **and** the importable
metadata file), `…/acs` (reply URL) and `…/login` (SP-initiated sign-in).
**`APP_URL` must be your https address** — every real identity provider refuses a
plain-http reply URL.

**SCIM 2.0** (`{APP_URL}/scim/v2`) is how the directory creates, updates and — the
part that matters — **removes** accounts. Credentials are per-organization bearer
tokens minted in Settings › SSO (stored hashed, shown once, revocable), never env.
Deprovisioning stamps the membership, deletes every API token and session the person
holds, and **leaves everything they built owned by the organization**.

| Env | Default | Meaning |
|---|---|---|
| `MD_SCIM_PAGE_SIZE` | `100` | default page size when a client sends no `count`. The ceiling (200) is not configurable — it is what keeps one sync from asking for every user in a single query |

The channel has its own throttle bucket (`md-scim`, 600/min per IP, sized so a
first import of a few thousand seats completes rather than half-provisioning the
company) and answers RFC 7644's error envelope rather than mad-dash's.

### Spreadsheet uploads (CSV and XLSX)

The [spreadsheet import guide](spreadsheet-imports.md) describes whole-file preview,
worksheet selection and recurring updates through import history. PHP needs the
`zip`, `xmlreader` and `dom` extensions; Composer installs the XLSX reader.

A spreadsheet upload becomes one table in a **managed SQLite file per organization**, plus an
"Uploads" data source pointing at it. The files live under `MD_SQLITE_ROOT/uploads/`
when that root is set, and under `storage/app/mad-dash/uploads/` otherwise — one file
per organization (`org_{ulid}.sqlite`), so tenants are separated by the filesystem
rather than by a `WHERE` clause. Uploading requires `MD_ALLOW_SQLITE=true`; with
SQLite disabled the endpoint answers `422 uploads.disabled`.

| Env | Default | Meaning |
|---|---|---|
| `MD_UPLOAD_MAX_KB` | `10240` | largest accepted CSV/XLSX upload (KB). Also bound by PHP's own `upload_max_filesize` / `post_max_size` — raise both if you raise this |
| `MD_UPLOAD_MAX_ROWS` | `200000` | data-row cap per file; over it the whole import rolls back with `422 uploads.too_large` |
| `MD_UPLOAD_MAX_COLUMNS` | `200` | column cap per table; 500 at most |

### Limits

| Env | Default | Meaning |
|---|---|---|
| `MD_PREVIEW_ROWS` | `100` | rows returned by builder previews |
| `MD_RENDER_ROWS` | `1000` | rows per widget render |
| `MD_PIVOT_CELLS` / `MD_PIVOT_COLS` / `MD_PIVOT_ROWS` | `20000` / `200` / `500` | pivot result caps |
| `MD_MAX_PAYLOAD_KB` | `2048` | response payload cap |
| `MD_CELL_BYTES` | `4096` | single-cell size cap |
| `MD_FIELD_VALUES_ROWS` | `200` | distinct values returned for filter dropdowns |
| `MD_AUTH_PER_MINUTE` | `5` | sign-in / register / invitation-accept attempts per minute per IP. This is the credential-stuffing budget — **leave it at 5 on any reachable instance**. It exists as a knob because the e2e suite signs in several times inside one minute |
| `MD_REGISTRATION_ENABLED` | `true` | set to `false` to disable public password registration and new-workspace creation through `/auth/register`. Login, administrator invitations and configured SSO provisioning remain available. The public auth configuration drives the login/register screens; the API independently enforces the setting. Apply configuration changes using the normal config-cache/restart procedure |

### Timeouts

| Env | Default | Meaning |
|---|---|---|
| `MD_CONNECT_TIMEOUT_MS` | `5000` | data source connect timeout |
| `MD_STATEMENT_TIMEOUT_MS` | `15000` | per-statement timeout, enforced in-session (`statement_timeout` on pgsql, `max_execution_time` on MySQL, `max_statement_time` on MariaDB), as a driver attribute (`SQLSRV_ATTR_QUERY_TIMEOUT` on SQL Server) or as a per-request setting (`max_execution_time` on ClickHouse). SQLite has no statement timeout — mitigated by the row/payload caps |
| `MD_SSH_READY_TIMEOUT_S` | `10` | SSH tunnel establishment timeout |

### Cloud warehouses (BigQuery / Snowflake)

These two connectors are the only ones where a careless query costs **money**
rather than just time, so their caps live next to the timeouts. Full setup —
warehouse-side roles, key generation, how the read-only guarantee works — is in
[connectors.md](connectors.md).

| Env | Default | Meaning |
|---|---|---|
| `MD_BIGQUERY_MAX_BYTES_BILLED` | `21474836480` (20 GiB) | **Hard per-query cost ceiling**, sent as the job's `maximumBytesBilled`. BigQuery bills what a query SCANS, so a job whose own estimate exceeds this is REFUSED before it runs and nothing is billed. A connection may override it (`options.max_bytes_billed`, editable in the connection form). Refusals surface as the `query.cost_limit` API error |
| `MD_SNOWFLAKE_MAX_PARTITIONS` | `10` | server-side result partitions the Snowflake transport pages through before it stops. The render-row cap normally ends paging long before this |

Both connectors reuse `MD_STATEMENT_TIMEOUT_MS`: BigQuery gets it as the job's
`jobTimeoutMs`, Snowflake as `STATEMENT_TIMEOUT_IN_SECONDS`. Neither has a
server-side read-only mode, so mad-dash refuses anything that is not a single
`SELECT`/`WITH … SELECT` **before** it reaches the wire — regardless of the
connection's read-only switch. Pair that with a read-only warehouse role; see
[connectors.md](connectors.md).

### Cache & entitlements

| Env | Default | Meaning |
|---|---|---|
| `MD_CACHE_TTL` | `60` | default widget-result cache TTL (seconds) when no policy applies |
| `MD_CACHE_MAX_TTL` | `3600` | instance ceiling — no `ttl` policy is ever stored for longer |
| `MD_CACHE_SCHEDULED_TTL` | `86400` | TTL a `scheduled` policy stores under. Deliberately NOT clamped by `MD_CACHE_MAX_TTL`: the entry has to outlive the gap between two warm-up runs |
| `MD_CACHE_WARM_MAX_DASHBOARDS` | `25` | dashboards one `mad-dash:warm-cache` tick may queue |
| `MD_CACHE_WARM_BUDGET_S` | `120` | wall-clock budget for one dashboard's warm-up (also bounds the manual "Aquecer agora") |
| `MD_CACHE_WARM_MAX_WIDGETS` | `40` | cells one warm pass renders per dashboard |
| `MD_ENTITLEMENTS_MODE` | `off` | `off` \| `log` \| `enforce` — plan/feature gating seam. Leave `off` when self-hosting |
| `MD_SCHEMA_TTL_HOURS` | `24` | how long a cached client-schema introspection is served before the read path re-introspects; `0` disables the cache |

### Dataset materialization and pre-aggregations

| Env | Default | Meaning |
|---|---|---|
| `MD_MATERIALIZE_ENABLED` | `true` | master switch. The tables live in one SQLite file for each organization, `copies/org_{ulid}.sqlite` under `MD_SQLITE_ROOT`; `MD_ALLOW_SQLITE` is about data sources and does not matter here |
| `MD_MATERIALIZE_MAX_ROWS` | `100000` | hard row cap for one materialized table; over it the run fails (`materialization.too_large`) and the model is answered by its source. **This is also the memory bound**: the rows are in memory until they are written, so budget roughly rows × columns × 100 bytes |
| `MD_MATERIALIZE_MAX_KB` | `51200` | approximate payload ceiling per run, enforced **while streaming** so a wide dataset is refused before it fills the disk |
| `MD_MATERIALIZE_MAX_AGE_S` | `86400` | how old a materialized table may be and still be queried. Past it, queries fall back to the source; `0` disables the age check |
| `MD_MATERIALIZE_MAX_DATASETS` | `10` | datasets one `mad-dash:materialize-datasets` tick may refresh |
| `MD_MATERIALIZE_BUDGET_S` | `300` | wall-clock budget for one materialization run |
| `MD_ROLLUP_MAX_ROWS` | `200000` | hard row cap for one **pre-aggregation** table. Higher than the materialization cap because a rollup row is a GROUP — a model needing 100M fact rows is usually a few thousand of these — and enforced the same way, while streaming |
| `MD_ROLLUP_MAX` | `25` | pre-aggregations one `mad-dash:refresh-rollups` tick may rebuild |
| `MD_ROLLUP_BUDGET_S` | `300` | wall-clock budget for one rollup sweep |

Pre-aggregations share `MD_MATERIALIZE_ENABLED`, `MD_MATERIALIZE_MAX_AGE_S` and
`MD_MATERIALIZE_MAX_KB` with materialization on purpose: they answer the same question
("how old may a stored answer be?"), and two staleness knobs would eventually disagree
about which one produced the number on screen.

### Retention

Three tables are swept on a schedule (see [Scheduled tasks](#scheduled-tasks)). The
windows below are the only thing standing between a busy install and unbounded growth.

| Env | Default | Meaning |
|---|---|---|
| `MD_USAGE_ENABLED` | `true` | master switch for the usage instrumentation (Settings › Uso, cache health, "vistos recentemente"). Off, no rows are written at all and the summary endpoint reports zeros |
| `MD_USAGE_RETENTION_DAYS` | `90` | `usage_events` older than this are deleted by `mad-dash:prune-usage` |
| `MD_USAGE_PRUNE_CHUNK` | `1000` | rows per `DELETE` the usage sweep issues. Not read by the Go backend, like the other two `_PRUNE_CHUNK` |
| `MD_USAGE_VIEW_DEDUPE_S` | `60` | how long a dashboard view suppresses further views of the same dashboard by the same viewer, so auto-refresh and tab switches do not inflate the count; `0` disables the dedupe |
| `MD_USAGE_SAMPLE_RENDERS` | `1.0` | fraction of widget **renders** recorded, `0.0`–`1.0`. One page view is a dozen renders, so this is the knob that matters at scale; views are never sampled |
| `MD_QUERY_RUN_RETENTION_DAYS` | `90` | `query_runs` (the per-execution audit log behind the query history and the performance panel) older than this are deleted by `mad-dash:prune-query-runs` |
| `MD_QUERY_RUN_PRUNE_CHUNK` | `1000` | rows per `DELETE` the query-audit sweep issues |
| `MD_QUERY_RUN_MAX_STATS_DAYS` | `90` | longest window Settings › Desempenho may aggregate over |
| `MD_TRASH_RETENTION_DAYS` | `30` | how long a deleted object stays restorable in the trash before `mad-dash:prune-trash` destroys it. The studio reads this value from the API, so the countdown on `/lixeira` always matches the server |
| `MD_TRASH_PRUNE_CHUNK` | `200` | objects the trash sweep force-deletes per pass (small: each one may cascade) |

**Query history and SQL.** `query_runs` stores the statement that was executed, and
`GET /api/v1/query-runs/{id}` is the one endpoint in the product that returns SQL to a
client. It serves the statement only to the person who ran the query and to
organization admins/owners, subject to current row-access restrictions described below;
list responses never select the column at all, and the
render, embed and public channels remain SQL-free. If that is more than your threat
model allows, lower `MD_QUERY_RUN_RETENTION_DAYS` — the audit rows are what the endpoint
reads.

**Row-access upgrade:** migration
`2026_09_09_100000_bind_query_run_connection_settings` adds an internal fingerprint
of the connection used for each new execution. Existing rows remain unbound;
the migration does not infer past connection settings. In organizations using row
security, non-admins retain their own activity records, but SQL, errors, row/binding
counts and related-content details are withheld unless a current, live, explicitly
unrestricted connection review matches that recorded fingerprint. SQL-text search
uses the same rule. Protected, unreviewed, managed, deleted and missing connections
cannot release these details. Administrators retain audit access. Installations
not using row security retain their existing history behavior. See
[Studio row security](studio-row-security.md) for the activation status.

### Notifications & delivery channels

Dashboard digests, threshold alerts and their destinations. Full reference:
[notifications.md](notifications.md).

**Upgrade action:** migration
`2026_09_09_090000_bind_notification_execution_principals` leaves existing alerts
and subscriptions awaiting an execution-access review. This applies even when row
security is disabled. An authorized editor must open each configuration, verify
recipients/channels and save again; subsequent jobs use that editor's current
access. Configurations and schedules are preserved, and saving does not enable a
disabled item. Do not backfill execution identities from `created_by`: it does not
identify who last authorized the destinations. See
[execution access and upgrades](notifications.md#execution-access-and-upgrades).

| Env | Default | Meaning |
|---|---|---|
| `MD_STUDIO_URL` | `APP_URL` | base URL every **shareable link** is built from — subscription and invitation emails, and the `/p/{token}` URL the dashboard's *copiar link* button hands out (`PublicLink::urlFor()` falls back to `APP_URL` only when this is empty). Set it whenever the studio SPA is served from a different origin than the API, or the button hands users a URL nothing serves |
| `MD_MAIL_MAX_ROWS` | `20` | rows per widget in the email/Slack/webhook body |
| `MD_MAIL_MAX_WIDGETS` | `12` | widgets per digest |
| `MD_MAIL_MAX_RECIPIENTS` | `20` | email addresses per subscription/alert (and per email channel) |
| `MD_NOTIFY_MAX_CHANNELS` | `10` | channels one subscription/alert may fan out to |
| `MD_NOTIFY_ATTEMPTS` | `3` | delivery attempts per channel; only transient failures (connection reset, HTTP 429, HTTP 5xx) are retried — a 4xx fails at once |
| `MD_NOTIFY_BACKOFF_MS` | `500` | exponential backoff base between attempts (500ms, 1s, 2s …) |
| `MD_NOTIFY_TIMEOUT` | `10` | outbound HTTP timeout, seconds |
| `MD_MAIL_MAX_ATTACHMENT_KB` | `5120` | cap for subscription attachments; a file over it is dropped and the message links the dashboard instead |
| `MD_MAIL_ATTACHMENT_ROWS` | `5000` | rows per table inside an attachment (the message body stays at `MD_MAIL_MAX_ROWS`). It slices an **already rendered** table, so the real ceiling is `MD_RENDER_ROWS` — raise that one too if you want deeper files |

Delivery is **outbound HTTP + SMTP from the worker process**. If your egress is
firewalled, allow `hooks.slack.com` for Slack channels and whatever hosts your webhook
channels point at. Channel configuration (recipient lists, incoming-webhook URLs,
signing secrets) is encrypted at rest with `APP_KEY` — the same key that protects data
source credentials, so the same backup rule applies.

Each channel stores its own health (`last_delivery_at`, `last_error`), shown in
Settings › Notificações, and every screen has an **Enviar teste** button that performs a
real delivery. That is the fastest way to prove SMTP credentials, a Slack webhook or a
receiver's signature verification actually work, without waiting for 09:00.

### AI assistants

Three separate features share one config block, and **none of them holds a key in
env**. The studio assistant is bring-your-own-key **per user**; the embedded assistant
and insight digests spend the **organization's** key. Both are stored encrypted with
`APP_KEY`, so the variables below only bound cost and choose defaults — with no key
configured anywhere, every AI surface is simply absent and the deterministic half of an
insight digest still ships.

| Env | Default | Meaning |
|---|---|---|
| `MD_AI_PROVIDER` | `openrouter` | provider a user gets before choosing one. `openrouter` or `minimax` |
| `MD_AI_MODEL` | `minimax/minimax-m2` | model a user gets before choosing one |
| `MD_AI_MAX_STEPS` | `16` | tool-call rounds the **studio** assistant may take per turn |
| `MD_AI_TIMEOUT` | `120` | seconds for each answer of the model |
| `MD_AI_TURN_TIMEOUT` | `600` | seconds for a whole studio turn, with its tools |
| `MD_AI_MAX_TOKENS` | `1000000` | tokens a studio turn may spend before it has to end with a text |
| `MD_AI_MAX_OUTPUT_TOKENS` | `16384` | tokens of each answer |
| `OPENROUTER_URL` / `MINIMAX_URL` | the address of each provider | another address for the same API, such as a gateway of yours. With `MD_BLOCK_PRIVATE_NETWORKS=true` it has to be a public address |

The **embedded** assistant (`docs/embedding.md` § [The embedded
assistant](embedding.md#the-embedded-assistant)) is answered by a much tighter loop,
because a customer-facing question is answered in a few reads or not at all. Its rate
and spend caps are documented with the feature; the loop and payload bounds are here:

| Env | Default | Meaning |
|---|---|---|
| `MD_AI_EMBED_ENABLED` | `true` | install-wide master switch. This is *not* the per-credential switch — the embed token's `ai` claim and a public link's `ai_enabled` are **off** by default, so turning AI on for someone else's customers is always an explicit act |
| `MD_AI_EMBED_MAX_STEPS` | `6` | tool-call rounds per question |
| `MD_AI_EMBED_TIMEOUT` | `45` | wall-clock seconds per question |
| `MD_AI_EMBED_MAX_QUESTION` | `500` | characters accepted in one question |
| `MD_AI_EMBED_PER_CREDENTIAL` | `5` | questions per minute per embed token (one token = one end customer's session) |
| `MD_AI_EMBED_PER_ORG` | `60` | questions per minute per organization |
| `MD_AI_EMBED_MONTHLY` | `1000` | questions per calendar month per organization; `0` = uncapped. Exceeding it is `ai.embed_limit_reached`, and it resets on the 1st rather than clearing on its own |
| `MD_AI_EMBED_MAX_SERIES` / `MD_AI_EMBED_MAX_POINTS` / `MD_AI_EMBED_MAX_ROWS` | `6` / `60` / `40` | caps on what a tool result may carry back. A tool result becomes prompt tokens, so an uncapped table is both a cost incident and a context overflow |

**Insight digests** (subscriptions with `mode: "insight"`, see
[notifications.md](notifications.md#insight-digests-mode-insight)) detect first and
narrate second. The detector is deterministic and always runs; everything below the
first two rows tunes it, not the model.

| Env | Default | Meaning |
|---|---|---|
| `MD_AI_DIGEST_ENABLED` | `true` | allow the narration half. Off, the digest still goes out with its deterministic findings |
| `MD_AI_DIGEST_TIMEOUT` | `60` | wall-clock seconds for the narration |
| `MD_AI_DIGEST_MAX_FINDINGS` | `8` | findings carried into the narration prompt and into the message |
| `MD_AI_DIGEST_MAX_DRILLS` | `4` | extra renders the root-cause drill may issue, in total. `0` switches drilling off |
| `MD_AI_DIGEST_DRILL_BUDGET` | `20` | seconds the whole drill phase may take before it stops early |
| `MD_AI_DIGEST_POP_THRESHOLD` | `0.25` | relative change against the previous period (same weekday a week back, on a daily series) worth reporting |
| `MD_AI_DIGEST_Z_THRESHOLD` | `3.5` | robust z-score (median/MAD) past which the last reading is outside its own history's band |
| `MD_AI_DIGEST_MIN_POINTS` | `6` | history needed before the z-rule means anything; below it the rule stands down rather than guessing from three numbers |

### Scheduled tasks

The commands below run on the scheduler. The dispatchers (`send-subscriptions`,
`check-alerts`, `sync-schemas`) only queue jobs and return, so a slow customer database
never stalls the scheduler process.

| Command | Cadence | What it does |
|---|---|---|
| `mad-dash:send-subscriptions` | every 15 min | queues due dashboard digests (email, Slack, webhooks) |
| `mad-dash:check-alerts` | every 15 min | queues due widget alert evaluations |
| `mad-dash:sync-schemas` | every 6 hours | queues one schema introspection per data source |
| `mad-dash:warm-cache` | every 15 min | queues a cache warm-up for every published dashboard whose policy is `scheduled` and whose window has passed |
| `mad-dash:materialize-datasets` | hourly | refreshes every dataset whose materialization schedule is due (works in process — see below) |
| `mad-dash:refresh-rollups` | hourly | rebuilds every pre-aggregation whose schedule is due, and prunes the stored tables no rollup claims (in process, own lock) |
| `mad-dash:prune-usage` | daily | deletes `usage_events` and `dashboard_cache_stats` older than `MD_USAGE_RETENTION_DAYS` |
| `mad-dash:prune-query-runs` | daily | deletes `query_runs` older than `MD_QUERY_RUN_RETENTION_DAYS` |
| `mad-dash:prune-trash` | daily, 03:20 | permanently deletes objects trashed longer ago than `MD_TRASH_RETENTION_DAYS` |

The three **prune** commands do their own work rather than queueing it, because a
chunked `DELETE` against our own database is cheap and needs no worker. Each takes
`--days=N` to override the configured window and `--dry-run` to report without deleting.

`mad-dash:prune-usage` and `mad-dash:prune-query-runs` keep the two tables that grow
with TRAFFIC rather than with content — one `usage_events` row per dashboard view and
per widget render, one `query_runs` row per execution against a client database — from
growing forever. Run them, or set `MD_USAGE_ENABLED=false` if you do not want the
analytics at all (`query_runs` has no off switch: it is the audit log).

`mad-dash:prune-trash` is what makes a soft delete eventually mean a real one. Deleting
a dashboard, widget, model, connection, collection, snippet, alert, subscription,
notification channel, timeline or timeline event moves it to the **trash**
(`/lixeira` in the studio). **Listing and restoring are different rights**: you see a
row if you could have seen the object before it was deleted, but restoring needs the
same role that deleting needed — `editor` for a widget, snippet, alert, subscription,
timeline or event, `admin` for a dashboard, model, connection, collection or channel.
An admin can also destroy a row early. This sweep
force-deletes whatever is past the window, together with the managed CSV-upload SQLite
file behind a destroyed connection and the stored copies of its models. It is
the one retention job that CASCADES (destroying a connection destroys its models and
widgets), which is why it runs at a quiet hour. **Without it, nothing is
ever really deleted** — plan for it if you have a data-retention obligation.

Two things stay in the trash for as long as they are in use, and the trash says so: a
widget that the published version of a dashboard still shows, and a restricted
collection with content inside, which would open to everyone without it. Nobody can
erase them by hand before that either (`trash.purge_blocked`).

`mad-dash:sync-schemas` keeps `data_source_schemas` warm ahead of the
`MD_SCHEMA_TTL_HOURS` window, so opening the model builder rarely waits on a live
introspection. It is a *freshness optimization*, not a correctness requirement: with
no scheduler at all, the cache simply expires and the next request re-introspects.
Each job re-stamps the data source's `status` / `last_checked_at`, so a sweep also
doubles as a health check. Both the scheduler and a worker must be running:

```sh
php artisan schedule:work    # in production: a single cron entry running schedule:run
php artisan queue:work
```

## Caching and materialization

Two independent levers make a dashboard over a big table open instantly. They compose:
a materialized dataset makes each query cheap, and a cache policy means most visitors
do not run one at all.

### Cache policies

A policy is `{mode, ttl_s?, schedule?}` and lives at four levels. The **most specific
level that says anything wins**, and the first one found ends the search:

| # | Level | Where it is stored | Who may set it |
|---|---|---|---|
| 1 | widget | `spec.display.cacheTtl` (an integer; `0` = never cache this tile) | editor |
| 2 | dashboard | `dashboards.cache_policy` | editor |
| 3 | data source | `data_sources.cache_policy` | editor |
| 4 | organization | `organizations.cache_policy` | admin |
| 5 | instance default | `MD_CACHE_TTL` | operator |

`NULL` at a level means **inherit**, which is deliberately different from
`{"mode":"off"}` — "this level says: do not cache". Without the distinction there would
be no way to turn caching off for one dashboard without also detaching it from the
organization default. The studio shows both the level's own policy and the effective
one, labelled with the level it came from.

The three modes:

- **`off`** — every visit executes the query. Always current, always slower.
- **`ttl`** — the first visit executes and stores; the next ones read the stored answer
  until it expires, and whoever arrives after that pays for the refresh. Clamped to
  `MD_CACHE_MAX_TTL`.
- **`scheduled`** — the stored answer is served until `mad-dash:warm-cache` replaces it.
  This is the only mode where **no human ever waits for a cold query**. The entry is
  stored under `MD_CACHE_SCHEDULED_TTL` (long by design, and not clamped by
  `MD_CACHE_MAX_TTL`), and the cadence is expressed as `{kind, hour, weekday|monthday,
  timezone}` in an IANA zone, so "every day at 06:00 in São Paulo" stays on the same
  wall clock across DST.

`mad-dash:warm-cache` is a **dispatcher**: it finds the due dashboards and queues one
`dashboards.warm` job each, so a slow customer database never stalls the scheduler.
Each job renders every cell of the PUBLISHED version with its default parameters, using
the same pipeline a viewer would. Per-cell failures are isolated and logged — one broken
connection never costs the other nineteen cells their warm cache — and the watermark
(`dashboards.cache_warmed_at`) advances whether or not every cell succeeded, so a
dashboard with one permanently failing tile does not re-warm on every tick. Editors also
get an **Aquecer agora** button, which runs the same thing inline and reports how many
cells were warmed and how many failed.

Scheduled mode therefore needs **both** `schedule:work` and `queue:work` running.
Without them the entries simply expire on their long TTL and the next visitor pays for
the query — degraded, never wrong.

**Cache health** (hit rate and average render time per dashboard) is in
Settings › Uso. It is fed by counters written after the response, aggregated per
dashboard per day in `dashboard_cache_stats`, and swept by `mad-dash:prune-usage` on the
usage retention window. `MD_USAGE_ENABLED=false` turns the capture off with the rest of
the analytics.

### Dataset materialization

A dataset with `materialization.mode = table` is **run once on a schedule and written
into a real table**, and every query over it then compiles against that table instead of
the source database. The table lives in `copies/org_{ulid}.sqlite` under
`MD_SQLITE_ROOT`, apart from the uploads. **No data source may point at that directory**,
whatever way the path takes (links, `..`, another case): whoever could would read the rows
of every copied connection. Creating, editing, testing and opening one are all refused.

Routing is **all or nothing per dataset**: when the copy is usable, every widget over
that dataset reads it; otherwise every widget reads the source. Query-level routing —
answering one chart from a smaller stored aggregate — is a separate mechanism,
[pre-aggregations](semantic-layer.md#pre-aggregations), which is tried first and falls
through to this one.

The copy is used only when **all** of these hold — every check fails back to the source:

1. the last run succeeded (`status = ok`);
2. it is not older than `MD_MATERIALIZE_MAX_AGE_S`;
3. its table is still in the file;
4. the organization timezone still matches the one the table was built under (date
   columns are materialized already converted — SQLite has no tzdata);
5. the request resolves the dataset's base parameters to their defaults (a SQL-based
   dataset produces a different relation per value, and one table holds one of them);
6. nobody's rows are restricted: a connection with rules about rows is never copied, and
   when another connection of the organization has some, only administrators read copies.

Guard rails: a dataset with a **required** parameter is refused outright
(`materialization.params_required` — a required parameter is per-request by definition);
runs over `MD_MATERIALIZE_MAX_ROWS` or `MD_MATERIALIZE_MAX_KB` are refused
(`materialization.too_large`), and after a run that failed the source answers; the whole
write is one transaction, so there is no state in which a reader sees half a table. Each
run writes a table with a new name, so a query is always about the rows it was written for.

The table never outlives what it was a copy of. Editing the definition of a model,
deleting it, pointing its connection at another database or deleting that connection drops
the table and clears the run state; the mode and the schedule survive, so the next
scheduled run rebuilds it. When the file is lost, the source answers until then.

The name of the table is part of the result-cache key, so a refresh can never be answered
from an entry built over the previous contents.

Freshness is visible everywhere the data is: a badge on the model
(`Dados de HH:MM`, or `Desatualizado desde …` once the age limit passed), the same badge
on every widget built from it, the last failure, and an **Atualizar agora**
button. The sweep works **in process** rather than queueing, because a refresh is one
query plus one bulk write and the default stack has no queue worker; its two bounds
(`MD_MATERIALIZE_MAX_DATASETS`, `MD_MATERIALIZE_BUDGET_S`) are what keep that safe, and a
failing dataset never stops the others or fails the tick.

### Pre-aggregations

`mad-dash:refresh-rollups` (hourly, `withoutOverlapping`) rebuilds every pre-aggregation
whose schedule is due, with the same in-process reasoning and the same kind of bounds
(`MD_ROLLUP_MAX`, `MD_ROLLUP_BUDGET_S`). Rollups live in the same file as the copies, and
the sweep also **prunes** the tables that nothing claims any more (a delete that ran while
the file was busy). Editing a model's definition, or
deleting the model, drops every rollup table it owned; the configuration survives so the
next run rebuilds it. What may and may not be answered from one — and why — is in
[semantic-layer.md](semantic-layer.md#pre-aggregations).

## Docker compose (dev/CI)

`docker/compose.yml` is a development stack, not a production deployment:

- `app-db` — PostgreSQL 17 for mad-dash's own database (`mad_dash`/`mad_dash`/`secret`, port 5432)
- `mysql-fixture` (port 3307) and `postgres-fixture` (port 5433) — throwaway **external**
  databases to exercise the connectors in tests and demos

```bash
docker compose -f docker/compose.yml up -d
# then point backend/.env at it:
#   DB_CONNECTION=pgsql  DB_HOST=127.0.0.1  DB_DATABASE=mad_dash  DB_USERNAME=mad_dash  DB_PASSWORD=secret
```

For a real deployment use the production image and stack instead — see
[Production deployment](#production-deployment) below. `docker/compose.yml` and
`./dev.sh` are unaffected by it and stay the right thing for development.

## Production notes

- **HTTPS is non-negotiable.** Bearer tokens (studio PATs and embed JWTs) ride in
  headers on every request. Terminate TLS at your proxy and set `APP_URL` to the
  https origin.
- **Read-only database roles.** Create a dedicated `SELECT`-only login per connected
  source and use *that* in the connection; never connect with a superuser. This matters
  most on **BigQuery and Snowflake, which have no session-level read-only mode at all** —
  there the warehouse-side role is not defence in depth, it is one of only two fences.
  Ready-made grants per engine: [Read-only database roles](#read-only-database-roles).
- **BigQuery costs.** `MD_BIGQUERY_MAX_BYTES_BILLED` is a per-query ceiling the
  server enforces, not a monthly budget. Pair it with a GCP **custom quota** on
  `BigQuery API — Query usage per day` so a whole dashboard of capped queries still
  cannot surprise you.
- **Cache store.** `CACHE_STORE=database` works out of the box. Query-result caching
  and embed-token verification hit the cache on every render, so busy installs
  benefit from `redis` — it's a config change, nothing else assumes Redis.
- **SQLite as the application database.** Fine for a single node. Parallel widget
  renders write to the same file, so a request waits up to `DB_BUSY_TIMEOUT`
  milliseconds (default `5000`) for its turn. Move to PostgreSQL or MySQL when you
  add web replicas.
- **Queue worker + scheduler.** The default is `QUEUE_CONNECTION=database`. Digests,
  widget alerts and schema syncs are all queued, so a worker
  (`php artisan queue:work`) *and* the scheduler (a cron entry running
  `php artisan schedule:run` every minute) are required for those features — see
  [Scheduled tasks](#scheduled-tasks). Everything interactive works without them,
  including the **Enviar teste** button, which delivers synchronously inside the
  request so a misconfigured channel is visible before any schedule exists.
  A delivery job talks to Slack/your webhook over the network: keep the worker's
  timeout comfortably above `MD_NOTIFY_TIMEOUT × MD_NOTIFY_ATTEMPTS` (the shipped
  jobs use `timeout = 300`, which covers the defaults many times over).
  The image includes `pcntl` for timeout/signal handling. Database, Redis and
  Beanstalkd reservations default to 360 seconds, longer than the 300-second
  production worker timeout; Compose grants workers 360 seconds to stop. If
  changing worker or job timeouts, keep `DB_QUEUE_RETRY_AFTER`,
  `REDIS_QUEUE_RETRY_AFTER` or `BEANSTALKD_QUEUE_RETRY_AFTER` and the container's
  shutdown grace longer than the largest job timeout. An explicit old 90-second
  reservation setting overrides the new default and must be reviewed on upgrade.
- **Secrets.** `APP_KEY` encrypts stored data source credentials — losing it orphans
  every saved connection. Back it up alongside the database. Rotate `MD_EMBED_SECRET`
  via the `MD_EMBED_PREVIOUS_SECRET` dual-key window (see
  [embedding](embedding.md#security-model)).
- **SQLite sources.** They read files on the app server, so in multi-tenant or
  untrusted setups either disable them (`MD_ALLOW_SQLITE=false`) or jail them
  (`MD_SQLITE_ROOT=/data/sqlite`).
- **Outbound SSRF.** On any server whose network location grants implicit access
  (cloud metadata endpoints, internal services), set `MD_BLOCK_PRIVATE_NETWORKS=true`.
- **Rate limits** are built in per route family (auth 5/min, connection tests 10/min,
  introspection 10/min, queries 60/min per user, embed and public renders 240/min per
  credential — one dashboard is many requests, so this bounds abuse, not use) —
  no proxy configuration needed, though a proxy-level limit on top never hurts.

---

# Production deployment

Everything above describes running mad-dash from source. This section is the
supported way to run it for real: **one container image**, three ways to
deploy it, and the operational surface (probes, metrics, logs, backups,
upgrades) that makes it something you can be on call for.

## The image

`Dockerfile` (repo root) builds ONE image that serves the built SPA **and** the
API. Three stages: Node builds the three Vite entries, Composer resolves the
PHP dependencies, and the final stage is FrankenPHP on Alpine.

```bash
docker build -t mad-dash:latest .          # from the repo root
```

Roughly **300 MB** uncompressed. It runs as uid 10001, listens on **8080**
(no privileged port, so no capability is needed), and declares a `HEALTHCHECK`
against `/api/v1/health`.

**Why FrankenPHP rather than php-fpm + nginx.** mad-dash ships four things
that must be served from one origin: the studio SPA (`index.html`), the embed
iframe entry (`embed.html`), the public-link page (`public.html`, reached as
`/p/{token}`) and the API. php-fpm cannot serve a file, so that route means
two processes, a supervisor, an nginx config, and a second place for the
`/p/` rewrite to be wrong. FrankenPHP is a single binary with Caddy's file
server built in: one process, one config (`docker/Caddyfile`), and a
healthcheck that means something.

One image, four roles — pass the role as the command:

| Command | What it runs |
|---|---|
| `web` *(default)* | FrankenPHP: SPA + API on :8080 |
| `worker` | `queue:work` — digests, alerts, schema sync, cache warm-up |
| `scheduler` | `schedule:work` — **exactly one replica, ever** |
| `migrate` | `migrate --force`, then exits |

Anything else is executed verbatim, so `docker run … php artisan tinker`
works.

The entrypoint fails fast on a missing `APP_KEY` (with the command to
generate one), warns on a missing `MD_EMBED_SECRET`, and builds the config /
route / event caches at **boot** rather than at build time — caching them into
the image would freeze the build machine's environment into every deployment.

### Worker mode

The image runs in FrankenPHP's **classic mode** by default: one framework
bootstrap per request, nothing shared between two requests. That is a
deliberate default, not caution. mad-dash resolves the active organization
into a request-scoped `TenantContext` that drives a **global Eloquent scope**,
so a container leaked between two requests is a cross-tenant data leak rather
than a cosmetic glitch.

The code is written to survive a long-lived worker anyway — every buffered
recorder (`UsageRecorder`, `CacheStatsRecorder`, `MetricsRecorder`, `Tracer`,
`RequestContext`) is a singleton that drains, clears and re-arms per request,
because a `terminating()` callback runs *after* scoped bindings are torn down
and therefore cannot depend on one. But worker mode also needs a long-lived
worker **script**, which is what `laravel/octane` publishes; plain
`public/index.php` returns after one request. Octane is not a mad-dash
dependency, so `MD_FRANKENPHP_WORKERS>0` refuses to start unless the worker
script is present, rather than silently falling back.

## Option A — one host, docker compose

`docker/compose.prod.yml`: app + Postgres 17 + a queue worker + the scheduler,
plus a one-shot `migrate` service every other service waits on (so replicas can
never race the same migration).

```bash
cp docker/.env.prod.example docker/.env.prod
./docker/bootstrap.sh        # generates APP_KEY, MD_EMBED_SECRET, POSTGRES_PASSWORD
docker compose --env-file docker/.env.prod -f docker/compose.prod.yml up -d --build
```

`bootstrap.sh` is idempotent — it never overwrites a value that is already
set, so it is safe to re-run after an upgrade. Every variable is documented
inline in `docker/.env.prod.example`.

The containers run with a **read-only root filesystem**; the only writable
paths are two volumes (`/data` for uploads and materialized datasets,
`/app/storage` for Laravel's own storage) and two tmpfs scratch dirs. Nothing
is published to the internet: put a TLS proxy in front of `app`.

> The `DemoSeeder` fixture is written to `/app/storage/app/demo/sales.sqlite`,
> which is **outside** the default `MD_SQLITE_ROOT=/data/sqlite` jail, so its
> widgets answer `datasource.invalid`. That is the guard working. To try the
> demo in a container, set `MD_SQLITE_ROOT=/app/storage/app`; leave it at
> `/data/sqlite` for a real install.

## Option B — one VM, one command

```bash
sudo ./deploy/install.sh --domain bi.example.com --email ops@example.com
```

Installs Docker if missing, lays the stack out under `/opt/mad-dash`,
generates the secrets once, puts **Caddy** in front for automatic Let's
Encrypt TLS, installs a systemd unit so the stack survives a reboot, runs the
migrations and waits for `/ready` to answer 200. Re-run with `--upgrade`
after a `git pull`.

**Why an install script and not a Terraform module.** Self-hosters split into
two groups. The ones with a Kubernetes cluster already have their own IaC and
want a chart — that is Option C. Everyone else has *one* VM from a provider
they picked for unrelated reasons. A Terraform module cannot serve that group
without choosing a cloud: an AWS module is useless on Hetzner, and maintaining
three is three ways to be out of date. The part Terraform would automate
(create a VM, open two ports) is the part every provider already makes
trivial; the part that actually goes wrong — key generation, TLS, migrations,
backups, upgrades — is what this script owns. Anyone who does want Terraform
can wrap it in a `remote-exec`, or wrap the Helm chart. The reverse is not
true.

## Option C — Kubernetes, Helm

`deploy/helm/mad-dash/` deploys the image in four roles: a `web` Deployment, a
`worker` Deployment, a **single** `scheduler` Deployment (`strategy: Recreate`,
no replica count to raise — two schedulers means two copies of every digest),
and a `migrate` **Job** wired as a `pre-install,pre-upgrade` hook so no new pod
ever serves a request against an unmigrated schema.

```bash
helm install mad-dash deploy/helm/mad-dash \
  --set image.repository=ghcr.io/you/mad-dash --set image.tag=0.1.0 \
  --set secrets.appKey="$(docker run --rm ghcr.io/you/mad-dash:0.1.0 php artisan key:generate --show)" \
  --set secrets.embedSecret="$(openssl rand -hex 32)" \
  --set secrets.databaseUrl='pgsql://mad_dash:pw@postgres:5432/mad_dash' \
  --set ingress.enabled=true --set ingress.hosts[0].host=bi.example.com
```

Also included: ingress + TLS, HPAs for web and worker, a PodDisruptionBudget
on the web tier, a PVC for uploads/materialization, an optional
`ServiceMonitor`, and a Secret annotated `helm.sh/resource-policy: keep` so an
accidental `helm uninstall` cannot destroy the key that decrypts every saved
connection.

**Probes are wired to two different endpoints on purpose:**

| Probe | Endpoint | Why |
|---|---|---|
| `livenessProbe` | `/api/v1/health` | never touches a dependency, so a database failover cannot turn into a cluster-wide restart loop |
| `readinessProbe` | `/api/v1/ready` | checks the app database, cache and queue, so a pod that cannot serve leaves the Service while staying alive to recover |

Pointing both at the same URL is the single most common self-inflicted outage
in a Kubernetes deployment.

The chart **refuses to render** rather than produce a broken install when
`secrets.appKey` or `secrets.databaseUrl` is missing, or when metrics are
enabled with several web replicas and a per-pod cache store (each replica
would report only its own share of the traffic — numbers that look plausible
and are wrong).

Postgres is deliberately **not** bundled: a database is stateful
infrastructure with its own backup, failover and upgrade story, and burying
one inside an application chart is how self-hosters end up with an
unbackupped production database.

Lint it with `helm lint deploy/helm/mad-dash`.

## Sizing

mad-dash's own resource use is dominated by *rendering*, and a render is
mostly waiting on somebody else's database. The numbers below assume the
result cache is doing its job (`MD_CACHE_TTL`, and a `scheduled` cache policy
on the dashboards people open every morning).

| Scale | Web | Worker | App database | Notes |
|---|---|---|---|---|
| Trial / one team, <20 users | 1 × 0.5 vCPU / 1 GB | 1 × 0.25 vCPU / 512 MB | 2 GB disk | SQLite is enough for the app DB; `database` cache/queue |
| Department, <200 users | 2 × 1 vCPU / 1 GB | 1 × 0.5 vCPU / 1 GB | Postgres, 2 vCPU / 4 GB | move `CACHE_STORE` to redis |
| Company-wide, <2000 users | 3–6 × 1 vCPU / 1 GB (HPA) | 2–3 × 0.5 vCPU / 1 GB | Postgres, 4 vCPU / 8 GB | redis cache; consider a read replica for `query_runs` reporting |

Sizing rules that matter more than the table:

- **A dashboard page is one request per visible cell.** A 20-widget dashboard
  opened by 50 people at 09:00 is 1000 requests in a few seconds. The
  `md-render` rate limiter allows 300/min per user; capacity planning should
  use *cells*, not page views.
- **PHP memory is sized by the biggest single operation, not by traffic.** A
  CSV upload and a dataset materialization both buffer their rows in PHP; the
  image sets `memory_limit=512M`, which covers the shipped
  `MD_UPLOAD_MAX_ROWS` / `MD_MATERIALIZE_MAX_ROWS`. Raising either cap means
  raising the limit — budget roughly `rows × columns × 100 bytes`.
- **Give the Go container a memory limit.** An answer is refused above 64 MiB, but each
  request has its own: eight of the largest at the same time took 2.7 GB. SQLite runs
  inside the server and makes a whole row before it can be counted (500 columns of 8 MiB
  at most), so an editor can write one row that takes up to 4 GB. Set the limit in the
  orchestrator, and `GOMEMLIMIT` to about 80% of it.
- **The app database grows with traffic, not with content.** `usage_events`
  and `query_runs` get one row per render and per client-database execution.
  Both are swept daily (`MD_USAGE_RETENTION_DAYS`,
  `MD_QUERY_RUN_RETENTION_DAYS`, 90 days each) — keep the scheduler running or
  shorten the windows.
- **Workers are I/O bound.** A digest job spends its life in SMTP and in
  someone else's database, so CPU is a poor scaling signal — use
  `mad_dash_queue_pending_jobs` (below) instead.

## Read-only database roles

mad-dash already enforces read-only at three layers: `SqlGuard` rejects
anything but a single `SELECT`/`WITH … SELECT`, the session is opened
read-only where the engine supports it, and every execution goes through
`QueryRunner`. Defence in depth is still cheap, and it is the one thing that
protects you from a bug in any of those three.

On **BigQuery and Snowflake** it is not depth at all: neither has a session-level
read-only mode, so the statement guard and the warehouse-side role are the only two
fences there. Grant `roles/bigquery.dataViewer` + `roles/bigquery.jobUser`, or a
Snowflake role holding only `USAGE` + `SELECT` — the walkthroughs are in
[connectors.md](connectors.md).

Create a dedicated login per connected source and grant it nothing but
`SELECT`:

**PostgreSQL**

```sql
CREATE ROLE mad_dash_ro LOGIN PASSWORD '…';
GRANT CONNECT ON DATABASE analytics TO mad_dash_ro;
GRANT USAGE ON SCHEMA public TO mad_dash_ro;
GRANT SELECT ON ALL TABLES IN SCHEMA public TO mad_dash_ro;
-- Tables created later are covered too, which is the step people forget.
ALTER DEFAULT PRIVILEGES IN SCHEMA public GRANT SELECT ON TABLES TO mad_dash_ro;
-- Belt and braces: even a bug that slips a write past SqlGuard fails here.
ALTER ROLE mad_dash_ro SET default_transaction_read_only = on;
-- Optional but worth it: a server-side statement timeout, independent of
-- MD_STATEMENT_TIMEOUT_MS, so a runaway query cannot outlive the request.
ALTER ROLE mad_dash_ro SET statement_timeout = '30s';
```

**MySQL / MariaDB**

```sql
CREATE USER 'mad_dash_ro'@'%' IDENTIFIED BY '…';
GRANT SELECT ON analytics.* TO 'mad_dash_ro'@'%';
-- SHOW VIEW is needed for schema introspection of views.
GRANT SHOW VIEW ON analytics.* TO 'mad_dash_ro'@'%';
SET GLOBAL max_execution_time = 30000;   -- or per-user with a resource group
```

**The app's own database is the opposite case** — mad-dash owns it and needs
full DDL there for migrations. Never point a data source at it: the
`InternalDatabaseGuard` blocks that, and `MD_BLOCK_PRIVATE_NETWORKS=true`
blocks the rest of your internal network.

## Backup and restore

Back up the application database, encryption/signing keys and **both** persistent
volumes (`/data` and `/app/storage`) from the same maintenance window. Saved
connections cannot be decrypted without the original `APP_KEY`. Include
`MD_EMBED_SECRET`, deployment configuration and access to the exact images.
External customer databases and external storage need their own backups.

**Single-host Compose: guided backup and restore rehearsal**

Use the [step-by-step recovery guide](recovery.md). The bundled tool discovers
actual volume names, stops application writers while taking a PostgreSQL dump
and archiving both volumes, and restarts the containers that were running.
The destination parent must exist and be private; the backup directory must be new.

```bash
python3 deploy/recovery.py backup --project minha-bi --output /secure/backups/before-upgrade
python3 deploy/recovery.py drill /secure/backups/before-upgrade --report /secure/backups/restore-report.json
```

The backup includes secrets **without additional encryption**: store it privately
and encrypted at rest. A checksum check alone is not a restore. The drill uses
new disposable volumes and an internal network, decrypts stored credentials,
checks local SQLite integrity and confirms the schema. It never starts scheduled
or queued deliveries. Read its reported coverage before relying on it.

**Backup — Kubernetes**

```bash
kubectl get secret mad-dash-secrets -o yaml > /secure/backup/mad-dash-secrets.yaml
```

Use your database provider/operator's backup procedure, or a matching PostgreSQL
client with private connection configuration. The application image does **not**
include `pg_dump`. Coordinate that backup with CSI snapshots of both persistent
storage paths while application/worker/scheduler writers are paused. The exact
PVC and database commands depend on the chart values and storage provider; the
single-host rehearsal tool does not claim Kubernetes recovery coverage.

**Restore**

Follow the [new-installation restore procedure](recovery.md#4-restaurar-em-uma-instalação-nova)
for Compose: use a new project with empty volumes, restore the original keys,
the app database and **both** volumes before starting the application. Validate
a known dashboard backed by a saved connection, then enable traffic and deliveries.
For Kubernetes, restore the Secret/database/PVC snapshots into a staging namespace
before switching traffic; preserve the original encryption keys.

PostgreSQL dumps are individually consistent, but that does not make a separate
file archive consistent with them. Stop all writers to the app database and
local stores for the shared backup window, or use a coordinated storage snapshot.
Copying a SQLite file mid-write is not a valid substitute; preserve its WAL or
use the SQLite backup API where a coordinated snapshot is not available.

## Upgrade and rollback

The schema migration is the only irreversible step, so the procedure is built
around it.

1. **Read the release notes for migrations.** `/api/v1/ready` reports pending
   ones (`checks.migrations.detail`) without ever failing the probe — a pod
   with a queued migration is still serving correctly.
2. **Back up first** (above), then rehearse the restore. For the bundled Compose stack, use `deploy/recovery.py drill` with `--candidate-image` to apply and check the candidate migrations on a disposable copy before the real upgrade.
3. **Deploy.**
   - compose: `git pull && docker compose --env-file docker/.env.prod -f docker/compose.prod.yml up -d --build`
     — the `migrate` one-shot runs before anything else starts.
   - one VM: `git pull && sudo ./deploy/install.sh --upgrade`
   - Helm: `helm upgrade mad-dash deploy/helm/mad-dash --set image.tag=NEW`
     — the pre-upgrade Job runs first and **aborts the release** if it fails,
     so a failed migration never half-applies.
4. **Watch the rollout.** The web tier uses `maxUnavailable: 0`, so a new pod
   must pass `/ready` before an old one is removed.
5. **Confirm**: `/api/v1/health` reports the new `version`; `/api/v1/ready`
   reports `migrations: up to date`; the error rate on
   `mad_dash_http_requests_total{status="5xx"}` stays flat.

**Rollback.** Redeploy the previous image tag (`helm rollback mad-dash`, or
`MD_IMAGE=…` + `up -d`). This is safe as long as the release you are leaving
added no migration; mad-dash migrations are additive by convention, so the
previous version tolerates the newer schema. If a release *did* remove or
rewrite a column, rolling the image back is not enough — restore the database
backup taken in step 2. Always pin `image.tag` / `MD_IMAGE` to a released
version in production, so an unplanned `up -d` can never be a surprise
upgrade.

---

# Observability

Three endpoints, all under `/api/v1/`, and all of them cheap. Everything is
**off by default** and costs nothing while it is off.

## Health and readiness

| Endpoint | Question | Failure |
|---|---|---|
| `GET /api/v1/health` | is the process alive? | never — it touches no dependency |
| `GET /api/v1/ready` | can it serve traffic? | `503 service.not_ready` |

`/health` keeps its original contract: `{"data":{"status":"ok","version":"…"}}`.

`/ready` checks the **app database**, the **cache store** (write *and*
read-back, so a store that silently drops writes fails here rather than at
render time) and the **queue connection**. It also reports pending
**migrations**, which never affect the verdict — during a rolling upgrade the
old pods are healthy and serving, and pulling them out of the load balancer
because a migration is queued turns a routine deploy into an outage.

```jsonc
// 200 — with detail (loopback, a trusted CIDR, or MD_PROBE_TOKEN)
{"data":{"status":"ok","checks":{
  "database":  {"status":"ok","latencyMs":5,"detail":"pgsql"},
  "cache":     {"status":"ok","latencyMs":3,"detail":"redis"},
  "queue":     {"status":"ok","latencyMs":1,"detail":"database"},
  "migrations":{"status":"ok","latencyMs":1,"detail":"up to date"}}}}

// 200 — anonymous caller from anywhere else
{"data":{"status":"ok"}}
```

The **status code is identical either way** — an orchestrator's contract must
not depend on who is asking — but the breakdown names your database driver,
cache driver and queue connection, which is a free map of the deployment for
anyone probing the endpoint. Failure detail is scrubbed through the same
redactor the logs use, so a PDO connect error never arrives carrying a DSN.

| Env | Default | Meaning |
|---|---|---|
| `MD_PROBE_TOKEN` | — | Bearer (or `X-Md-Probe-Token`) that unlocks the `/ready` breakdown |
| `MD_OBSERVABILITY_TRUSTED_IPS` | `127.0.0.1,::1` | callers that see detail without a token; CIDRs allowed |
| `MD_READY_QUEUE` | `default` | the queue whose reachability is probed |

## Metrics

`GET /api/v1/metrics` — Prometheus text exposition (`version=0.0.4`).

- **Disabled by default**, and a disabled endpoint answers **404**, not 403:
  an install that never turned metrics on should be indistinguishable from one
  that has no such endpoint.
- With `MD_METRICS_TOKEN` set, that token is the **only** way in. Without one,
  only `MD_OBSERVABILITY_TRUSTED_IPS` may scrape.
- **No organization, dashboard, widget or user ever appears as a label.**
  Cardinality control and tenant privacy happen to want exactly the same thing.

| Env | Default | Meaning |
|---|---|---|
| `MD_METRICS_ENABLED` | `false` | master switch |
| `MD_METRICS_TOKEN` | — | Bearer token for the scraper |
| `MD_METRICS_STORE` | *(default cache store)* | where counters aggregate. **Must be shared** across replicas — `database` and `redis` are; `file` and `array` are not. The Go backend does not read it: see below |
| `MD_METRICS_QUEUES` | `default` | queues whose depth and worker-loop activity are reported |

### What is exported

| Metric | Type | Labels |
|---|---|---|
| `mad_dash_http_requests_total` | counter | `group`, `method`, `status` (2xx/3xx/4xx/5xx) |
| `mad_dash_http_request_duration_seconds` | histogram | `group` |
| `mad_dash_widget_renders_total` | counter | `channel` (render/preview/embed/public), `cache` (hit/miss) |
| `mad_dash_widget_render_duration_seconds` | histogram | `channel` |
| `mad_dash_query_executions_total` | counter | `engine`, `status` (failures are `status="error"`) |
| `mad_dash_query_duration_seconds` | histogram | `engine` |
| `mad_dash_queue_jobs_total` | counter | `status` (processed/failed) |
| `mad_dash_queue_pending_jobs` | gauge | `queue` — read at scrape time |
| `mad_dash_queue_failed_jobs` | gauge | — read at scrape time |
| `mad_dash_queue_worker_loop_timestamp_seconds` | gauge | `queue` — last observed worker loop |
| `mad_dash_scheduler_tick_timestamp_seconds` | gauge | — entry into `schedule:run` |
| `mad_dash_scheduler_last_dispatch_timestamp_seconds` | gauge | `command` — background dispatch |
| `mad_dash_scheduler_last_run_timestamp_seconds` | gauge | `command` |
| `mad_dash_scheduler_last_duration_seconds` | gauge | `command` |
| `mad_dash_scheduler_failures_total` | counter | `command` |
| `mad_dash_build_info` | gauge | `version`, `php` — always 1 |

`group` is a route FAMILY (`dashboards`, `widgets`, `datasets`, `embed`,
`public`, `mcp`, …), with `render` split out on its own because a dashboard
page fans out one request per visible cell and folding those into `widgets`
would bury the one latency curve a viewer actually feels.

Cache hit ratio is
`sum(rate(mad_dash_widget_renders_total{cache="hit"}[5m])) / sum(rate(mad_dash_widget_renders_total[5m]))`.

### In the Go backend

The names, the labels and the authorization are the ones above. What changes:

- Requests, renders and queries are counted in the memory of each server, so
  Prometheus has to scrape **every replica**, not the address in front of them. They
  start again from zero with the server, which `rate()` already expects.
- What the scheduler and the workers do is written in the default cache
  (`CACHE_STORE`), which they share with the servers. It is the same whichever replica
  answers: use `max`, never `sum`, for `mad_dash_scheduler_*` and `mad_dash_queue_*`.
- With metrics on, the scheduler sends a small job through each queue of
  `MD_METRICS_QUEUES` every minute, and the worker that takes it writes the time down.
  So the timestamp proves that somebody works on **that** queue, and a queue whose
  worker stopped shows one pending job. These jobs are not in `mad_dash_queue_jobs_total`.
- Every task runs to its end inside the scheduler: the duration is the one of the task,
  and `mad_dash_scheduler_last_dispatch_timestamp_seconds` does not exist.
- `mad_dash_build_info` has `go` instead of `php`, and the usual `go_*` and `process_*`
  are there too.

### Process activity and task completion

Operators can open `/operations/runtime` in Studio (also linked from Operations
for organization administrators). The page uses `GET /api/v1/metrics/processes`
and the same authorization as Prometheus: `MD_METRICS_TOKEN` when configured,
otherwise the existing trusted network policy. A Studio login or organization
monitoring grant does not grant installation access. Metrics remain off by default;
disabled installations return 404 and unauthorized requests return 401.

Enter the metrics key and choose **Check processes**. The key stays in page memory;
the request omits session cookies and refuses redirects. **Refresh** takes a new
snapshot; **Clear access and results** removes the key and results and returns
focus to the key field. Leaving the page or a failed request also clears this
temporary access. The key is never placed in a URL or browser storage. Responses,
including access errors, use `Cache-Control: no-store`.

The page classifies recorded scheduler activity within five minutes and worker
activity within ten minutes as recent. Older timestamps are delayed; absent,
invalid or future timestamps are unknown. A cache outage therefore does not
produce a healthy signal. The displayed observation time matters: these are manual
snapshots, not continuous checks. The synchronous queue driver is explained without
claiming that a worker exists. No customer connection is queried or task dispatched
by this endpoint. Long jobs, queue priority and shared-cache configuration must be
considered before concluding that a process stopped.

The same screen can read a minimal operator-published backup status file. See
[recovery status setup](recovery.md#5-acompanhar-a-idade-da-cópia-na-aplicação) for
`deploy/recovery.py status`, the read-only directory mount, file ownership and
independent backup/rehearsal age limits. A recent recorded copy does not imply a
passed restore rehearsal. Missing or invalid evidence remains unknown; remote
backup availability and external customer database backups are not checked.

Enable metrics in the web, scheduler and worker processes and use the same shared
metrics store. A scrape cannot see a worker's private file cache. The gauges are
installation-level operational signals behind the existing metrics authorization;
they are not added to an organization's delegated portfolio response.

- The scheduler tick records entry into `schedule:run`, even when no task is due.
  It proves that invocation was observed, not that scheduled tasks completed.
- Background dispatch has its own timestamp. The last-run timestamp now advances
  on terminal task events, including failure, rather than on successful launch.
  The failure counter includes nonzero background exit codes. A terminal event
  alone does not prove a successful report; inspect its delivery status as well.
- Worker-loop timestamps update at most once per queue per minute per process,
  including when the queue is empty. Only queues listed in `MD_METRICS_QUEUES`
  and the worker's active queue list are included, and only for the configured
  default queue connection. The synchronous driver has no worker-loop signal.
  A loop does not prove every priority queue received service, and a long job can
  delay the next loop. Combine this with queue depth and task outcomes.
- The scheduler duration metric measures foreground runtime or background launch
  time, as supplied by Laravel. It cannot measure background task runtime. Metrics
  retained from an older version may include launch timestamps in the last-run
  series until a new terminal event replaces them.

Missing activity can also mean metrics are disabled in one process, the shared
store is unavailable, or the target queue is not being monitored. Investigate
those possibilities before declaring a process dead. Scrape failure itself needs
an `up` alert: no application metric can report that its endpoint is unreachable.

The guarded [process fixture](../backend/tests/fixtures/process-metrics.php) verifies
an empty scheduler invocation and a real worker on a private empty queue in the
isolated monitoring database. It temporarily enables metrics in that CLI process
and restores the two observed values afterward. The fixture deliberately enables
Laravel's normal console event bridge because the framework omits it in its
testing environment. It does not execute customer jobs. API/event tests separately
cover authorization, background completion/failure, queue selection and disabled
or unavailable metric storage.

### Cost

Recording is **free on the hot path**, and there is a test that proves it: a
widget render issues exactly the same number of database queries with metrics
on as with them off. Every `record*()` call adds an integer to an in-memory
buffer and registers one `terminating()` callback; all persistence happens
after the response has been sent, as a single batch of cache increments —
the same discipline `UsageRecorder` and `CacheStatsRecorder` already use. With
`MD_METRICS_ENABLED=false` each call returns on a boolean and no callback is
ever registered.

Scheduler events flush their small buffer immediately because their processes
can exit quickly. Worker-loop observation flushes at most once per monitored
queue/minute in each worker, and does not enqueue a probe job or execute a client
query. Ordinary render recording retains the buffered contract above.

**No dependency was added.** The two mature PHP clients
(`promphp/prometheus_client_php`, the OpenTelemetry SDK) each bring their own
storage abstraction — duplicating what Laravel's cache already provides — and
five to fifteen transitive packages, for a feature most installs leave off.
The exposition format is a documented, stable, line-oriented text format;
producing it is ~100 lines and a round of tests.

## Traces

OpenTelemetry over **OTLP/HTTP (JSON)**, behind its own switch.

The Go backend reads the standard variables of OpenTelemetry instead of the ones below:
`OTEL_EXPORTER_OTLP_ENDPOINT`, `OTEL_EXPORTER_OTLP_HEADERS`, `OTEL_SERVICE_NAME`, and
`OTEL_TRACES_SAMPLER=parentbased_traceidratio` with `OTEL_TRACES_SAMPLER_ARG=0.05`.
Without an endpoint nothing is sent, and without a sampler everything is.

| Env | Default | Meaning |
|---|---|---|
| `MD_TRACING_ENABLED` | `false` | master switch |
| `MD_OTLP_ENDPOINT` | — | e.g. `http://otel-collector:4318`; `/v1/traces` is appended when missing. Tracing stays off while empty |
| `MD_OTLP_HEADERS` | — | `key=value,key2=value2` (auth for a hosted collector) |
| `MD_TRACE_SAMPLE_RATIO` | `0.05` | head-based sampling |
| `MD_OTLP_TIMEOUT` | `5` | export timeout, seconds |

A request produces `http.server` → `widget.render` (one per rendered cell,
with `mad_dash.cache = hit|miss`) → `db.query` (one per execution against a
client database, with `db.system` and the row count). Spans are buffered in
memory and shipped **after the response**, so a slow collector cannot slow a
render. An inbound W3C `traceparent` is honoured including its sampled flag,
so a trace started at your proxy continues here instead of forking.

Every response carries `X-Request-Id`, and `X-Trace-Id` when a request is
sampled — quote either one in a support ticket.

**This is a minimal exporter, not the OTel SDK.** It speaks the documented
JSON encoding of the trace service, which every collector accepts (the OTel
Collector, Grafana Alloy, Jaeger, Tempo, Honeycomb, Datadog's OTLP intake).
What it does **not** implement: the metrics and logs signals, batch span
processors, retry queues, baggage, or context propagation to outbound HTTP
calls. That is a deliberate trade — the SDK is a dozen packages and a C
extension recommendation to send one JSON document — and it is stated here
rather than implied.

`compile` is not a separate span: the semantic compiler is inside the render
path and shows up as `widget.render` time. If you need that split, the
`db.query` duration subtracted from `widget.render` is the closest proxy.

## Log schema

Set `LOG_CHANNEL=json` (the container image already does) for one JSON object
per line on stderr — no file to rotate, and nothing to lose on a redeploy.

```json
{"ts":"2026-08-18T01:01:07.781465+00:00","level":"warning","severity":300,
 "logger":"production","message":"render failed","service":"mad-dash",
 "env":"production","version":"1.2.0","request_id":"01M095XG401RR59CFWTC4WZ37E",
 "trace_id":"4bf92f…","org_id":"01JORGULID","user_id":42,"source":"studio",
 "context":{"widget":"01JWIDGETULID"}}
```

| Field | Meaning |
|---|---|
| `ts` | RFC 3339 with microseconds |
| `level` / `severity` | PSR-3 name / Monolog numeric level |
| `logger` | Monolog channel |
| `message` | already scrubbed (below) |
| `service` / `env` / `version` | `MD_SERVICE_NAME`, `APP_ENV`, `app.version` |
| `request_id` | per request; echoed as the `X-Request-Id` response header, and adopted from an inbound one when your proxy sets it |
| `trace_id` | present when the request is sampled, so logs join traces |
| `org_id` | organization **ULID** — the public id, never the row id |
| `user_id` | null on the anonymous channels (embed, public links) |
| `source` | `studio` \| `embed` \| `public` \| `mcp` \| `queue` \| `console` |
| `context` | whatever the call site passed, minus anything redacted |

Correlation fields are stamped by a Monolog **processor**, not by a shared
context snapshot, so they are correct even on framework and vendor log lines —
the org and the user are only known after the auth and tenant middleware have
run.

### Redaction

Every shipped log channel is tapped with a redactor, because most sensitive
strings in a BI tool are not written by us:

- `Illuminate\Database\QueryException::getMessage()` appends
  `(Connection: …, SQL: …)` — the statement **with its bindings interpolated**.
  Every `$e->getMessage()` on a database failure is a PII disclosure waiting
  for a log reader.
- Guzzle appends the failing URI to connection errors and redacts only
  `user:pass@`, not the query string — and the ClickHouse transport passes
  bind values as `param_x=…` URL parameters.
- Symfony Mailer spells out recipient addresses and the SMTP username in its
  transport exceptions.

Removed: SQL text, URL query strings and userinfo, e-mail addresses, JWTs,
long opaque tokens, and any value under a secret-shaped key (`password`,
`token`, `api_key`, `ssh_private_key`, `dsn`, `bindings`, `sql`, …).
**Kept**, because they are what makes an incident diagnosable and none of them
is a credential: hostnames, IP addresses, HTTP status codes, driver error
codes, exception class names and public ULIDs.

## What to monitor

Tied to the metrics above. Thresholds are starting points, not gospel.

| Alert | Expression | Why it matters |
|---|---|---|
| **Scheduler activity missing** | `(time() - mad_dash_scheduler_tick_timestamp_seconds{job="YOUR_JOB",instance="YOUR_TARGET"} > 300) or absent(mad_dash_scheduler_tick_timestamp_seconds{job="YOUR_JOB",instance="YOUR_TARGET"})` | Checks both stale and never-observed ticks; investigate the process and metrics configuration |
| Worker activity missing | `(time() - mad_dash_queue_worker_loop_timestamp_seconds{job="YOUR_JOB",instance="YOUR_TARGET",queue="default"} > 600) or absent(mad_dash_queue_worker_loop_timestamp_seconds{job="YOUR_JOB",instance="YOUR_TARGET",queue="default"})` | For asynchronous queues; allow for long jobs and investigate queue/connection configuration |
| API error rate | `sum(rate(mad_dash_http_requests_total{status="5xx"}[5m])) / sum(rate(mad_dash_http_requests_total[5m])) > 0.01` | |
| Render latency | `histogram_quantile(0.95, sum by (le) (rate(mad_dash_widget_render_duration_seconds_bucket[5m]))) > 5` | p95 over 5s means viewers are watching spinners |
| Cache hit ratio collapsed | ratio (above) `< 0.5` for 15m | usually a cache policy that was turned off, or a TTL shorter than the refresh interval |
| Client database failing | `sum(rate(mad_dash_query_executions_total{status="error"}[5m])) by (engine) > 0.1` | a source went down, rotated credentials, or dropped a column |
| Queue backing up | `mad_dash_queue_pending_jobs > 100` for 10m | a dead worker, or one stuck on a slow delivery |
| Jobs failing | `rate(mad_dash_queue_jobs_total{status="failed"}[15m]) > 0` | |
| Failed jobs accumulating | `mad_dash_queue_failed_jobs > 0` | nothing retries these automatically |
| Readiness flapping | readiness probe failures across pods | almost always the app database or the cache store, not mad-dash |
| Scheduler event is slow | `mad_dash_scheduler_last_duration_seconds > 300` | Foreground runtime or background launch time only; not a background sweep's runtime |

Replace `YOUR_JOB` and `YOUR_TARGET` with the scrape target's actual job and instance
labels, and repeat
the worker rule for each expected monitored queue. Scope rules to one installation;
an unqualified global maximum can let another customer's healthy process mask a
missing one. Start with a five-minute `for` period and tune thresholds to the
installation's job timeout and cadence. These examples are operator configuration,
not alerts installed automatically by the product. The
[Prometheus `absent()` reference](https://prometheus.io/docs/prometheus/latest/querying/functions/#absent)
explains why the missing-series branch is necessary.

Two things worth watching that are **not** metrics: free space on the
`MD_SQLITE_ROOT` volume (CSV uploads and materialized datasets grow there and
nothing prunes them), and the age of your last verified restore.

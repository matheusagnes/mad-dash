# Configuration

mad-dash reads its settings from environment variables when it starts: in the files of
`docker/`, they go in `docker/.env.prod`. **Two are required, `APP_KEY` and `APP_URL`**, and out
of the image `DATABASE_URL` too.
The rest has a value that works, so set only what you want to change, and start the
containers again after it.

The settings of a feature are next to it: `MD_BROWSE_*`, `MD_XRAY_*` and
`MD_DEFAULT_CURRENCY` in [browse-and-xray.md](browse-and-xray.md#configuration),
`MD_METADATA_*` in [table-metadata.md](table-metadata.md), `MD_LINEAGE_*` in
[lineage.md](lineage.md), `MD_TIMELINES_*` in [timelines.md](timelines.md), `MD_MCP_URL` in
[mcp.md](mcp.md) and `MD_DEMO_*` in [public-demo.md](public-demo.md). A test fails when a
variable that the server reads is in no document, or the other way around.

## Contents

[The server](#the-server) · [Embed](#embed) · [Security](#security) ·
[Single sign-on](#single-sign-on-oidc-saml-scim) · [Uploads](#spreadsheet-uploads) · [Connected accounts](#connected-accounts) ·
[Limits](#limits) · [Timeouts](#timeouts) · [Warehouses](#cloud-warehouses-bigquery--snowflake) ·
[Cache](#cache) · [Copies](#dataset-materialization-and-pre-aggregations) ·
[Retention](#retention) · [Notifications](#notifications--delivery-channels) ·
[AI](#ai-assistants) · [Monitoring](#monitoring)

### The server

| Env | Default | Meaning |
|---|---|---|
| `APP_KEY` | — | encrypts the passwords of the connections, the notification channels and the AI keys. The server does not start without it. `docker run --rm mad-dash key:generate --show` makes one. **Whoever loses it loses every stored password** |
| `APP_PREVIOUS_KEYS` | — | the keys that `APP_KEY` had before, separated by commas. What was encrypted with them still opens, and [whoever was erased from the lake](lake.md#changing-app_key) is still recognized. Keep them |
| `APP_URL` | `http://localhost` | where people open mad-dash. Links in emails and sign-in with SSO use it |
| `DATABASE_URL` | `sqlite:/data/mad-dash.sqlite` in the image | mad-dash's own database: `postgres://user:password@host:5432/name?sslmode=…` or `sqlite:` and a path |
| `CACHE_STORE` | `database` | `database`, `redis` or `memory`. With more than one container it has to be one that they share |
| `QUEUE_CONNECTION` | `database` | `database` or `redis`. In the database, its tables are `jobs` and `failed_jobs` |
| `REDIS_URL` | — | `redis://user:password@host:6379/0`, or `rediss://` with TLS |
| `SERVER_HOST` / `SERVER_PORT` | every address, `8080` in the image | where the server listens |
| `SERVER_SHUTDOWN_TIMEOUT` | `20` | how many seconds the requests that are running have to end when the server stops |
| `MD_TRUSTED_PROXIES` | — | addresses or networks of the proxies in front, separated by commas, which may say who a request is from. Limits of attempts and the [allowed networks](accounts.md#networks) of an organization go by it. `*` trusts whoever connects: only for a port that nobody else reaches |
| `GOMEMLIMIT` | — | from where the server is careful with memory, about 80% of the limit of the container |
| `MAIL_MAILER` | `log` | `smtp` sends emails; `log` only writes them in the log |
| `MAIL_HOST` / `MAIL_PORT` / `MAIL_USERNAME` / `MAIL_PASSWORD` | — | the SMTP server |
| `MAIL_SCHEME` | — | `smtps` for TLS from the start, usually port 465. Otherwise STARTTLS is used when the server has it |
| `MAIL_FROM_ADDRESS` / `MAIL_FROM_NAME` | — | who the emails are from |
| `LOG_LEVEL` / `LOG_FORMAT` | `info` / `json` in the image | `LOG_FORMAT` is `json` or `text` |

### Embed

| Env | Default | Meaning |
|---|---|---|
| `MD_EMBED_SECRET` | derived from `APP_KEY` | HS256 signing secret for embed JWTs. Give it a value of its own to be able to rotate it alone. Generate: `openssl rand -hex 32` |
| `MD_EMBED_PREVIOUS_SECRET` | — | dual-key rotation window: old tokens keep verifying against this while they drain |
| `MD_EMBED_TTL` | `600` | default token lifetime (seconds) |
| `MD_EMBED_MAX_TTL` | `86400` | hard cap on requested lifetimes |
| `MD_HOST_SESSION_TTL` | `3600` | how long the [session of a person inside a page](host-login.md) lasts, in seconds. The page asks for another one before it ends |
| `MD_ALLOWED_SITES` | *(empty)* | comma-separated sites whose pictures may be shown in the [cells of a table](tables.md#links-and-pictures-in-a-cell), such as `cdn.example.com`, or `*.example.com` for all of its own. Only `https`. Without them the cell has a link. The same sites may be [pages inside of a dashboard](dashboard-cards.md#a-page-of-another-site), so list only the ones you trust |
| `MD_POSTAL_CODES` | *(empty)* | a CSV file with a postal code of Brazil, a latitude and a longitude in each line, for [points on a map](charts.md#points-on-a-map). Without it a map with postal codes says that there is no table of them |
| `MD_EMBED_ALLOWED_ORIGINS` | *(empty)* | comma-separated [sites that may show](embedding.md#3-allow-your-site) the dashboards without a list of their own; literal `*` allows any |

### Security

| Env | Default | Meaning |
|---|---|---|
| `MD_BLOCK_PRIVATE_NETWORKS` | `false` | reject data sources resolving to private/link-local ranges (re-checked after DNS resolution). **Turn on** if untrusted users can create connections on a server inside your network |
| `MD_LIVE_DATA` | `true` | [quotes and the weather](live-cards.md) in dashboards. The server asks `api.bcb.gov.br` and `api.met.no`, and gives the second one `MD_STUDIO_URL`, as its terms require. Turn off where the server may not reach the internet |
| `MD_CLOUD_IDENTITY_HOSTS` | *(empty)* | comma-separated databases that connections may enter with the [identity of this server in its cloud](connectors.md#the-identity-of-the-server-in-a-cloud) and no password. Each one says which organization it is for, by its ULID: `01JD8Z6M3V5T7X9A1C3E5G7J9K/shop.abc.eu-west-1.rds.amazonaws.com`. Without one, as in `shop.abc.eu-west-1.rds.amazonaws.com`, it only counts while the installation has a single organization. `*.` at the beginning of the name is for every name under it, and `bigquery.googleapis.com` is for BigQuery |
| `MD_ALLOW_SQLITE` | `true` | allow SQLite data sources (they read files on the app server — see below) |
| `MD_SQLITE_ROOT` | — | when set, SQLite data source paths must resolve under this directory. **Set it in production** if SQLite sources are enabled |
| `MD_EXPOSE_DRIVER_ERRORS` | `true` | include raw driver error messages for owners/admins in API responses (viewers never see them). Covers every funnel: render, preview, SQL studio, dataset preview, table probe, the query-run detail's stored error, **and the connection test** — with it off, a failed test still names the cause (`auth_failed`, `host_unresolved`, `connection_refused`, `certificate_untrusted`, …) but quotes nothing the driver said. The files in `docker/` turn it off |

### Single sign-on (OIDC, SAML, SCIM)

Three protocols, two configuration surfaces. **OIDC is instance-wide and lives in
env**; **SAML and SCIM are per organization and live in Settings › SSO**, because a
SAML federation is a negotiated pair of metadata documents and one broken certificate
must not take every workspace down with it.

Full walkthroughs for Okta, Entra ID and Google Workspace — with the exact URLs and
attributes to paste — are in [docs/sso-saml-scim.md](sso-saml-scim.md).

> **Owners always sign in with a password**, whatever state SAML is in, so a mistyped
> certificate cannot lock an organization out of the screen that holds the certificate field. From a shell,
> `mad-dash mad-dash:sso-disable [--org=slug] [--list]` turns SAML off without the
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
| `MD_OIDC_ATTRIBUTES` | — | claims to keep for the [data access rules](studio-row-security.md), like `seller_code=employee_number; region`: the name here, and the one of the provider when it is another |
| `MD_OIDC_DISCOVERY_TTL` | `3600` | discovery + JWKS cache lifetime (seconds) |
| `MD_OIDC_HANDSHAKE_TTL` | `600` | how long an in-flight authorization request stays resumable |
| `MD_OIDC_HTTP_TIMEOUT` | `10` | outbound timeout for discovery / JWKS / token exchange |

**Google, Microsoft and GitHub**, for the whole instance. What to register, and who gets an
account: [sign-in providers](sign-in-providers.md).

| Env | Default | Meaning |
|---|---|---|
| `GOOGLE_CLIENT_ID` / `GOOGLE_CLIENT_SECRET` | — | both turn on the button |
| `MICROSOFT_CLIENT_ID` / `MICROSOFT_CLIENT_SECRET` | — | both turn on the button |
| `MICROSOFT_TENANT` | `common` | the id of a tenant, to only take its people |
| `GITHUB_CLIENT_ID` / `GITHUB_CLIENT_SECRET` | — | both turn on the button |
| `GITHUB_URL` | — | a GitHub Enterprise Server |
| `MD_SOCIAL_SIGN_UP` | `false` | give an account and an organization of their own to people who are not here and were not invited |

**LDAP**, for the whole instance: [how it decides who enters](sign-in-providers.md#ldap-and-active-directory).

| Env | Default | Meaning |
|---|---|---|
| `MD_LDAP_URL` | — | `ldaps://host` turns it on. `ldap://host` needs `MD_LDAP_STARTTLS` |
| `MD_LDAP_STARTTLS` | `false` | encrypt an `ldap://` connection before anything else |
| `MD_LDAP_ALLOW_PLAINTEXT` | `false` | let passwords travel in the clear. Only for a network that is encrypted by other means |
| `MD_LDAP_CA_FILE` | — | certificates (PEM) to trust instead of the ones of the system |
| `MD_LDAP_TIMEOUT` | `5` | seconds to wait for each answer, from 1 to 60 |
| `MD_LDAP_BIND_DN` / `MD_LDAP_BIND_PASSWORD` | — | an account that may read, to look for people. Without it, the search is anonymous |
| `MD_LDAP_BASE_DN` | — | where the people are |
| `MD_LDAP_USER_FILTER` | `(&(objectClass=person)(mail={login}))` | finds one person by what was typed |
| `MD_LDAP_EMAIL_ATTRIBUTE` / `MD_LDAP_NAME_ATTRIBUTE` | `mail` / `displayName` | what is read about them |
| `MD_LDAP_ATTRIBUTES` | — | attributes to keep for the [data access rules](studio-row-security.md), like `seller_code=employeeNumber; region`: the name here, and the one of the directory when it is another |
| `MD_LDAP_GROUP_ATTRIBUTE` | `memberOf` | the groups, in the entry of the person |
| `MD_LDAP_GROUP_BASE_DN` | — | search for groups here too |
| `MD_LDAP_GROUP_FILTER` | `(\|(member={dn})(uniqueMember={dn}))` | finds the groups of the person |
| `MD_LDAP_ORGANIZATION` | — | the slug of the organization that they enter |
| `MD_LDAP_GROUP_ROLES` | — | like `BI Admins=admin; Sales=viewer`. Roles: admin, editor, viewer |
| `MD_LDAP_DEFAULT_ROLE` | — | the role without any of those groups. Empty means that they do not enter |

**SAML 2.0.** Nothing per-provider lives in env — the IdP entity id, sign-on URL,
signing certificates (a *list*, so a rotation is not an outage), NameID format,
attribute mapping and group→role mapping are all edited in Settings › SSO and stored
per organization. What is left here are two clocks and one privacy switch.

| Env | Default | Meaning |
|---|---|---|
| `MD_SAML_HANDSHAKE_TTL` | `600` | how long an in-flight `AuthnRequest` stays answerable (seconds) |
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

### Spreadsheet uploads

The [spreadsheet import guide](spreadsheet-imports.md) describes whole-file preview,
worksheet selection and recurring updates through import history.

A spreadsheet upload becomes one table in a **managed SQLite file per organization**, plus an
"Uploads" data source pointing at it. The files live under `MD_SQLITE_ROOT/uploads/`
when that root is set, and under `storage/app/mad-dash/uploads/` otherwise — one file
per organization (`org_{ulid}.sqlite`), so tenants are separated by the filesystem
rather than by a `WHERE` clause. Uploading requires `MD_ALLOW_SQLITE=true`; with
SQLite disabled the endpoint answers `422 uploads.disabled`.

| Env | Default | Meaning |
|---|---|---|
| `MD_UPLOAD_MAX_KB` | `10240` | largest spreadsheet accepted (KB). |
| `MD_UPLOAD_MAX_ROWS` | `200000` | data-row cap per file; over it the whole import rolls back with `422 uploads.too_large` |
| `MD_UPLOAD_MAX_COLUMNS` | `200` | column cap per table; 500 at most |

### Limits

| Env | Default | Meaning |
|---|---|---|
| `MD_PREVIEW_ROWS` | `100` | rows returned by builder previews |
| `MD_RENDER_ROWS` | `1000` | rows per widget render |
| `MD_PIVOT_CELLS` / `MD_PIVOT_COLS` / `MD_PIVOT_ROWS` | `20000` / `200` / `500` | pivot result caps |
| `MD_CELL_BYTES` | `4096` | single-cell size cap |
| `MD_FIELD_VALUES_ROWS` | `200` | distinct values returned for filter dropdowns |
| `MD_AUTH_PER_MINUTE` | `5` | sign-in / register / invitation-accept attempts per minute per IP. This is the credential-stuffing budget — **leave it at 5 on any reachable instance**. It exists as a knob because the e2e suite signs in several times inside one minute |
| `MD_REGISTRATION_ENABLED` | `true` | set to `false` to disable public password registration and new-workspace creation through `/auth/register`. Login, administrator invitations and configured SSO provisioning remain available. The public auth configuration drives the login/register screens; the API independently enforces the setting. |
| `MD_REFERRALS` | `false` | give each organization [a link to bring others](referrals.md), and write down who came with it |
| `MD_SESSION_IDLE_MINUTES` | `10080` | a session that nobody uses for this long ends (7 days). A dashboard that is open and refreshes counts as use. At least 5 |
| `MD_SESSION_MAX_HOURS` | `720` | a session ends this long after signing in, however busy it is (30 days) |
| `MD_PASSWORD_MIN` | `8` | characters a new password needs, from 8 to 64. Passwords that already exist keep working |
| `MD_PASSWORD_REFUSE_COMMON` | `true` | refuse new passwords that are among the first somebody would try |
| `MD_PASSWORD_MAX_DAYS` | `0` | days until a password has to be changed at the next sign-in. `0` is never, and [why](accounts.md#passwords-that-expire) |
| `MD_CAPTCHA_PROVIDER` | — | `turnstile` or `hcaptcha`, for the forms of people who have not signed in. Empty is off, and [why](accounts.md#a-captcha) |
| `MD_CAPTCHA_SITE_KEY` / `MD_CAPTCHA_SECRET` | — | the keys of that service. Both are needed |

### Timeouts

| Env | Default | Meaning |
|---|---|---|
| `MD_CONNECT_TIMEOUT_MS` | `5000` | data source connect timeout |
| `MD_STATEMENT_TIMEOUT_MS` | `15000` | per-statement timeout, enforced in-session where the database has one, and by closing the query where it does not |
| `MD_SSH_READY_TIMEOUT_S` | `10` | SSH tunnel establishment timeout |

### Cloud warehouses (BigQuery / Snowflake)

These two connectors are the only ones where a careless query costs **money**
rather than just time, so their caps live next to the timeouts. Full setup —
warehouse-side roles, key generation, how the read-only guarantee works — is in
[connectors.md](connectors.md).

| Env | Default | Meaning |
|---|---|---|
| `MD_MONGODB_MAX_DOCUMENTS` | `200000` | how many documents of a collection of MongoDB one question may read. They are in the memory of this server while it is answered and for a minute after, and a question that needs more is refused with the hint `too_many_documents` |
| `MD_BIGQUERY_MAX_BYTES_BILLED` | `21474836480` (20 GiB) | **Hard per-query cost ceiling**, sent as the job's `maximumBytesBilled`. BigQuery bills what a query SCANS, so a job whose own estimate exceeds this is REFUSED before it runs and nothing is billed. A connection may override it (`options.max_bytes_billed`, editable in the connection form). Refusals surface as the `query.cost_limit` API error |

Both connectors reuse `MD_STATEMENT_TIMEOUT_MS`: BigQuery gets it as the job's
`jobTimeoutMs`, Snowflake as `STATEMENT_TIMEOUT_IN_SECONDS`. Neither has a
server-side read-only mode, so mad-dash refuses anything that is not a single
`SELECT`/`WITH … SELECT` **before** it reaches the wire — regardless of the
connection's read-only switch. Pair that with a read-only warehouse role; see
[connectors.md](connectors.md).

### Cache

| Env | Default | Meaning |
|---|---|---|
| `MD_CACHE_TTL` | `60` | default widget-result cache TTL (seconds) when no policy applies |
| `MD_CACHE_MAX_TTL` | `3600` | instance ceiling — no `ttl` policy is ever stored for longer |
| `MD_CACHE_SCHEDULED_TTL` | `86400` | TTL a `scheduled` policy stores under. Deliberately NOT clamped by `MD_CACHE_MAX_TTL`: the entry has to outlive the gap between two warm-up runs |
| `MD_CACHE_WARM_MAX_DASHBOARDS` | `25` | dashboards one `mad-dash:warm-cache` tick may queue |
| `MD_CACHE_WARM_BUDGET_S` | `120` | wall-clock budget for one dashboard's warm-up (also bounds the manual "Warm now") |
| `MD_CACHE_WARM_MAX_WIDGETS` | `40` | cells one warm pass renders per dashboard |
| `MD_SCHEMA_TTL_HOURS` | `24` | how long a cached client-schema introspection is served before the read path re-introspects; `0` disables the cache |

### Files with all the rows of a table

The queue makes them, and the dashboards in PDF, in `files/` under `MD_SQLITE_ROOT`, and only
who asked can download one. The worker and the web server have to see the same directory. Memory does not grow with
the rows. `mad-dash:prune-exports` deletes the ones whose time is over, and the [pictures that
Slack read](notifications.md#charts-in-the-message), which are in `pictures/` beside them: the schedule runs it
every hour.

| Env | Default | Meaning |
|---|---|---|
| `MD_EXPORT_MAX_ROWS` | `1000000` | the most rows of one file. A table with more gives a file with the first ones, which says so |
| `MD_EXPORT_MAX_MB` | `500` | the most one file may weigh; it also ends there, and says so |
| `MD_EXPORT_HOURS` | `24` | for how long a file can be downloaded |
| `MD_PICTURE_HOURS` | `24` | for how long Slack can bring the [chart of a message](notifications.md#charts-in-the-message) from here |
| `MD_CLOSED_REPORTS_MAX_MB` | `2048` | how much the [closed reports](reports.md#closed-reports) of one organization may weigh, all of them. They stay until somebody deletes them |
| `MD_EXPORT_TIMEOUT_S` | `540` | for how long the query of a file may run, in place of `MD_STATEMENT_TIMEOUT_MS`; 570 at most |
| `MD_TYPST_PATH` | `typst` | the program that makes the PDF files, [Typst](https://github.com/typst/typst): a path, or a name in `PATH`. The image has it. From the source, `backend/typst.sh DIRECTORY` brings the version that is tested. Without it everything else works, and who asks for a PDF is told |
| `MD_CONVERTER_URL` | none | the address of a [Gotenberg](https://gotenberg.dev), as `http://converter:3000`, that makes a PDF of the [documents made of a file of Word](document-templates.md#a-pdf-of-a-file-of-word). Keep it in a network without a way out. Without it those documents are only files of Word |
| `MD_PDF_MAX_ROWS` | `50000` | the most lines of a PDF. A table with more gives the first ones, and says so |
| `MD_PDF_MAX_PAGES` | `2000` | the most pages of a PDF. One with more is not made |
| `MD_PDF_MAX_MB` | `100` | the most a PDF may weigh. A heavier one is not made |
| `MD_PDF_TIMEOUT_S` | `300` | for how long a PDF may be in the making, with the time its rows take to come; 570 at most |
| `MD_PDF_MEMORY_MB` | `1024` | how much memory Typst may reserve, on Linux. It uses about 120 MB |
| `MD_PDF_AT_ONCE` | `2` | how many PDF files one process makes at the same time. The others wait |
| `MD_CHARTS_PATH` | - | the code that draws the cards of a dashboard for a PDF, which `npm run build:charts` makes in `frontend/dist/server/charts.js`. The image has it in its place. Without it who asks for a dashboard in PDF is told |
| `MD_CHART_MAX_POINTS` | `10000` | the most points of a chart in a PDF. One with more has a warning in its place |
| `MD_CHART_TIMEOUT_S` | `15` | for how long one chart may be in the drawing |
| `MD_CHART_AT_ONCE` | `2` | how many charts one process draws at the same time. The others wait |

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

### Copies of whole tables

Another program keeps them (see [The lake](lake.md)). Nothing of this works without its socket.

| Env | Default | Meaning |
|---|---|---|
| `MD_LAKE_SOCKET` | — | where the engine answers, as `/data/lake/engine.sock`. Empty turns the lake off |
| `MD_LAKE_ROOT` | `/data/lake` | the folder that the server and the engine share, with one folder for each organization. No data source may be in it |
| `MD_LAKE_COPIES` | `2` | tables copied at the same time in the whole installation, from 1 to 32. Each one takes a place in the queue, so keep it below the `--concurrency` of the workers |
| `MD_LAKE_COPIES_PER_ORG` | `2` | and in one organization. A database is always read one table at a time |
| `MD_LAKE_PART_ROWS` | `1000000` | rows read before writing down how far it got. A server that stops loses at most this, or one minute |
| `MD_LAKE_MAX_ROWS` | `50000000` | rows read by one copy, or given by the query of one generated table; over it that one fails (`lake.too_many_rows`, `transform.too_many_rows`) and what was published stays |
| `MD_LAKE_MAX_MINUTES` | `120` | minutes that one copy may read, without the waiting (`lake.too_long`) |
| `MD_LAKE_MAX_GB` | `20` | what one organization may keep, with what is on the way. Over it there are no new copies (`lake.no_space`), and what is there can still be read |
| `MD_LAKE_VERSIONS_DAYS` | `30` | days until the files of an old version of a table are deleted |
| `MD_INSPECT_ROWS` | `200000` | rows that the numbers of an [inspection](lake.md#is-the-table-right) are made of. The ones of a larger table come from a sample, and the screen says so |
| `MD_INSPECT_COLUMNS` | `40` | columns of the table that an inspection looks at |
| `MD_INSPECT_SECONDS` | `30` | seconds that all the queries of one inspection may take. What was not ready is left without numbers |
| `MD_INSPECT_TTL` | `86400` | seconds that the answers of an inspection are kept. A table that is published again asks for new ones |

These are for the program of the lake, and not for mad-dash, which never has the key. They are only for the
[files in a bucket](lake.md#files-in-a-bucket). In Compose they go in `docker/.env.lake`.

| Env | Default | Meaning |
|---|---|---|
| `MD_LAKE_S3_BUCKET` | — | the bucket for the files of the tables. Empty keeps them on the disk |
| `MD_LAKE_S3_PREFIX` | — | a folder in it. Each installation has its own, and refuses to write in the one of another |
| `MD_LAKE_S3_ENDPOINT` | Amazon | `https://storage.example.com`, for any other service that speaks S3 |
| `MD_LAKE_S3_REGION` | `us-east-1` | the region. Amazon has no default |
| `MD_LAKE_S3_KEY_ID`, `MD_LAKE_S3_SECRET` | — | a key that may list, read, write and delete in that folder, and nothing else |
| `MD_LAKE_S3_CA` | — | a file with the certificate that signs the one of the service, when it is not a public one |
| `MD_LAKE_S3_TAKE_FROM` | — | the name of an installation that does not exist any more, whose folder this one goes on with, as after [restoring a backup](lake.md#backup) |
| `MD_LAKE_NETWORK` | `none` | in Compose, in `docker/.env.prod`: the network of the lake. It needs `bridge`, or the name of another one, for a bucket |

### Python in the tables of the lake

| Env | Default | Meaning |
|---|---|---|
| `MD_RUNNER_SOCKET` | — | where the program that runs [Python](python.md) answers, as `/run/mad-runner/runner.sock`. Empty, nobody can write any |

### Retention

Five tables are swept on a schedule (see [Scheduled tasks](self-hosting.md#scheduled-tasks)). The
windows below are the only thing standing between a busy install and unbounded growth.

| Env | Default | Meaning |
|---|---|---|
| `MD_USAGE_ENABLED` | `true` | master switch for the usage instrumentation (Settings › Usage, cache health, "vistos recentemente"). Off, no rows are written at all and the summary endpoint reports zeros |
| `MD_USAGE_RETENTION_DAYS` | `90` | `usage_events`, and the days of the [API keys](api-keys.md#what-each-key-asks-for), older than this are deleted by `mad-dash:prune-usage` |
| `MD_USAGE_VIEW_DEDUPE_S` | `60` | how long a dashboard view suppresses further views of the same dashboard by the same viewer, so auto-refresh and tab switches do not inflate the count. The visits of [public links](public-links.md#visits) follow it too; `0` disables the dedupe |
| `MD_USAGE_SAMPLE_RENDERS` | `1.0` | fraction of widget **renders** recorded, `0.0`–`1.0`. One page view is a dozen renders, so this is the knob that matters at scale; views are never sampled |
| `MD_QUERY_RUN_RETENTION_DAYS` | `90` | `query_runs` (the per-execution audit log behind the query history and the performance panel) older than this are deleted by `mad-dash:prune-query-runs` |
| `MD_QUERY_RUN_MAX_STATS_DAYS` | `90` | longest window Settings › Query performance may aggregate over |
| `MD_MCP_LOG_RETENTION_DAYS` | `90` | what each agent token called (`mcp_access_logs`) longer ago than this is deleted by `mad-dash:prune-agent-calls` |
| `MD_AUDIT_RETENTION_DAYS` | `365` | lines of the [audit trail](audit.md), and the history of what was [written in the databases](writing.md), older than this are deleted by `mad-dash:prune-audit` |
| `MD_WEBHOOK_RETENTION_DAYS` | `30` | messages of [webhooks](webhooks.md) older than this are deleted by `mad-dash:prune-webhooks`, with what each one was answered |
| `MD_TASK_RETENTION_DAYS` | `14` | lines of the [background work](operation-center.md#background-work), and of the commands of the scheduler, older than this are deleted by `mad-dash:prune-tasks` |
| `MD_SIGN_IN_RETENTION_DAYS` | `90` | sign-ins and refused attempts (`sign_ins`) older than this are deleted by `mad-dash:prune-sign-ins`, with the sessions and password links that ended |
| `MD_TRASH_RETENTION_DAYS` | `30` | how long a deleted object stays restorable in the trash before `mad-dash:prune-trash` destroys it. The studio reads this value from the API, so the countdown in the trash always matches the server |

**Query history and SQL.** `query_runs` stores the statement that was executed, and
`GET /api/v1/query-runs/{id}` is the one endpoint in the product that returns SQL to a
client. It serves the statement only to the person who ran the query and to
organization admins/owners, subject to current row-access restrictions described below;
list responses never select the column at all, and the
render, embed and public channels remain SQL-free. If that is more than your threat
model allows, lower `MD_QUERY_RUN_RETENTION_DAYS` — the audit rows are what the endpoint
reads.

In organizations that use row security, people who are not administrators do not see the SQL
or the errors of past runs, unless the connection was reviewed as unrestricted after them.
See [data access rules](studio-row-security.md).

### First organizations

| Env | Default | Meaning |
|---|---|---|
| `MD_SETUP_FILE` | *(empty)* | the path of a [setup file](content-as-code.md#a-new-installation-from-a-file), which `mad-dash:start` applies after the migrations. It makes the organizations that do not exist, and leaves the others alone |

### Brand

How an organization looks to others: [brand-and-themes.md](brand-and-themes.md).

| Env | Default | Meaning |
|---|---|---|
| `MD_BRAND_ORGANIZATION` | *(empty)* | the slug of the organization whose brand is in the page to sign in and in the emails about accounts. Empty, it is the only one of the installation, or none when there are more |
| `MD_PICTURE_MAX_KB` | `2048` | largest logo, picture or font that is accepted (KB) |

### Notifications & delivery channels

Dashboard digests, threshold alerts and their destinations. Full reference:
[notifications.md](notifications.md).

| Env | Default | Meaning |
|---|---|---|
| `MD_STUDIO_URL` | `APP_URL` | base URL every **shareable link** is built from — subscription and invitation emails, and the `/p/{token}` URL the dashboard's *copy link* button hands out Set it whenever the studio SPA is served from a different origin than the API, or the button hands users a URL nothing serves. [Passkeys](accounts.md#passkeys) belong to the name in it |
| `MD_MAIL_MAX_ROWS` | `20` | rows per widget in the email/Slack/webhook body |
| `MD_MAIL_MAX_WIDGETS` | `12` | widgets per digest |
| `MD_MAIL_MAX_RECIPIENTS` | `20` | email addresses per subscription/alert (and per email channel) |
| `MD_NOTIFY_MAX_CHANNELS` | `10` | channels one subscription/alert may fan out to |
| `MD_WHATSAPP_DAILY` | `200` | [WhatsApp](notifications.md#whatsapp) messages that one organization sends in a day, in its time zone; Meta charges for each one |
| `MD_NOTIFY_ATTEMPTS` | `3` | delivery attempts per channel; only transient failures (connection reset, HTTP 429, HTTP 5xx) are retried — a 4xx fails at once |
| `MD_NOTIFY_BACKOFF_MS` | `500` | exponential backoff base between attempts (500ms, 1s, 2s …) |
| `MD_NOTIFY_TIMEOUT` | `10` | outbound HTTP timeout, seconds |
| `MD_MAIL_MAX_ATTACHMENT_KB` | `5120` | cap for subscription attachments; a file over it is dropped and the message links the dashboard instead |
| `MD_MAIL_ATTACHMENT_ROWS` | `5000` | rows per table inside an attachment (the message body stays at `MD_MAIL_MAX_ROWS`). It slices an **already rendered** table, so the real ceiling is `MD_RENDER_ROWS` — raise that one too if you want deeper files |

Delivery is **outbound HTTP + SMTP from the worker process**. If your egress is
firewalled, allow `hooks.slack.com` for Slack webhooks, `slack.com` and `files.slack.com` for Slack apps, `api.telegram.org` for Telegram ones, `discord.com` for Discord ones, `graph.facebook.com` for WhatsApp ones and whatever hosts your webhook
channels point at. Channel configuration (recipient lists, incoming-webhook URLs,
signing secrets) is encrypted at rest with `APP_KEY` — the same key that protects data
source credentials, so the same backup rule applies.

Each channel stores its own health (`last_delivery_at`, `last_error`), shown in
Settings › Delivery channels, and every screen has an **Send test** button that performs a
real delivery. That is the fastest way to prove SMTP credentials, a Slack webhook or a
receiver's signature verification actually work, without waiting for 09:00.

### AI assistants

Three separate features share one config block, and **none of them holds a key in
env**. The studio assistant uses the account of each **person**, or the one of the
organization when it [shares it](assistant.md#accounts); the embedded assistant
and insight digests spend the **organization's**. Both are stored encrypted with
`APP_KEY`, so the variables below only bound cost and choose defaults — with no key
configured anywhere, every AI surface is simply absent and the deterministic half of an
insight digest still ships.

| Env | Default | Meaning |
|---|---|---|
| `SLACK_URL` | `https://slack.com/api` | where the API of Slack is, for the [assistant in Slack](slack.md) |
| `MD_AI_PROVIDER` | `openrouter` | provider a user gets before choosing one: any [provider](assistant.md#accounts) that needs no address |
| `MD_AI_MODEL` | `minimax/minimax-m2` | model a user gets before choosing one |
| `MD_AI_MAX_STEPS` | `16` | tool-call rounds the **studio** assistant may take per turn |
| `MD_AI_TIMEOUT` | `120` | seconds for each answer of the model |
| `MD_AI_TURN_TIMEOUT` | `600` | seconds for a whole studio turn, with its tools |
| `MD_AI_MAX_TOKENS` | `1000000` | tokens a studio turn may spend before it has to end with a text |
| `MD_AI_MAX_OUTPUT_TOKENS` | `16384` | tokens of each answer |
| `MD_AI_STUDY_MAX_QUERIES` | `40` | charts that a research or a presentation may ask the databases for |
| `MD_AI_STUDY_MAX_TOKENS` | `600000` | tokens that each one may spend |
| `MD_AI_STUDY_TIMEOUT` | `600` | seconds that each one may take, up to 29 minutes |
| `OPENROUTER_URL` / `MINIMAX_URL` / `ANTHROPIC_URL` / `OPENAI_URL` / `GEMINI_URL` | the address of each provider | another address for the same API, such as a gateway of yours. With `MD_BLOCK_PRIVATE_NETWORKS=true` it has to be a public address, and a public address needs `https` |
| `BEDROCK_URL` | the address of the region | the same, for Amazon Bedrock |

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

### Connected accounts

See [connected accounts](connected-accounts.md). Without the settings of a service, each
organization registers its own app there, in the studio.

| Env | Default | Meaning |
|---|---|---|
| `MD_CONNECTOR_GOOGLE_CLIENT_ID` / `MD_CONNECTOR_GOOGLE_CLIENT_SECRET` | — | the app of this installation at Google, for every organization without one of its own. It serves YouTube too. Its return address is `/connectors/callback` in the studio |
| `MD_CONNECTOR_META_CLIENT_ID` / `MD_CONNECTOR_META_CLIENT_SECRET` | — | the same for Facebook, Instagram and Meta Ads: the ID and the secret of an app at Meta |
| `MD_CONNECTOR_LINKEDIN_CLIENT_ID` / `MD_CONNECTOR_LINKEDIN_CLIENT_SECRET` | — | the same for LinkedIn: an app with the Advertising API |
| `MD_CONNECTOR_LINKEDIN_PAGES_CLIENT_ID` / `MD_CONNECTOR_LINKEDIN_PAGES_CLIENT_SECRET` | — | the same for the pages of LinkedIn: another app, with the Community Management API and nothing else |
| `MD_CONNECTOR_MICROSOFT_ADS_CLIENT_ID` / `MD_CONNECTOR_MICROSOFT_ADS_CLIENT_SECRET` | — | the same for Microsoft Ads: an app of Microsoft Entra |
| `MD_CONNECTOR_MICROSOFT_ADS_DEVELOPER_TOKEN` | — | the developer token of Microsoft Ads, which goes with that app |
| `MD_CONNECTOR_SPOTIFY_CLIENT_ID` / `MD_CONNECTOR_SPOTIFY_CLIENT_SECRET` | — | the same for Spotify Ads |
| `MD_CONNECTOR_PINTEREST_CLIENT_ID` / `MD_CONNECTOR_PINTEREST_CLIENT_SECRET` | — | the same for Pinterest and its ads: the ID and the secret of an app |
| `MD_CONNECTOR_THREADS_CLIENT_ID` / `MD_CONNECTOR_THREADS_CLIENT_SECRET` | — | the same for Threads: the ones of Threads in an app at Meta, which are not the ones of the app |
| `MD_CONNECTOR_TIKTOK_CLIENT_ID` / `MD_CONNECTOR_TIKTOK_CLIENT_SECRET` | — | the same for TikTok: the client key and the secret of an app |
| `MD_CONNECTOR_TIKTOK_ADS_CLIENT_ID` / `MD_CONNECTOR_TIKTOK_ADS_CLIENT_SECRET` | — | the same for TikTok Ads, whose app is of another portal: its ID and its secret |
| `MD_CONNECTOR_X_CLIENT_ID` / `MD_CONNECTOR_X_CLIENT_SECRET` | — | the same for X Ads: the client of OAuth 2.0 of an app that X approved for its Ads API |
| `MD_CONNECTOR_CARDAPIO_WEB_CLIENT_ID` | — | the same for Cardápio Web, whose apps have no secret |
| `MD_CONNECTOR_NUVEMSHOP_CLIENT_ID` / `MD_CONNECTOR_NUVEMSHOP_CLIENT_SECRET` | — | the same for Nuvemshop: the ID and the secret of an app of a partner |
| `MD_CONNECTOR_OLIST_CLIENT_ID` / `MD_CONNECTOR_OLIST_CLIENT_SECRET` | — | the same for Olist ERP, the one that was called Tiny |
| `MD_CONNECTOR_RD_CRM_CLIENT_ID` / `MD_CONNECTOR_RD_CRM_CLIENT_SECRET` | — | the same for RD Station CRM: an app that is only for this product |
| `MD_CONNECTOR_RD_MARKETING_CLIENT_ID` / `MD_CONNECTOR_RD_MARKETING_CLIENT_SECRET` | — | the same for RD Station Marketing, which needs an app of its own |
| `MD_CONNECTORS_AT_ONCE` | `3` | tables being read at the same time, in all of the installation |
| `MD_CONNECTORS_MAX_MB` | `2048` | space for the tables of each data source. From there on, readings stop with `connector.no_space` |
| `MD_CONNECTORS_PRIVATE_NETWORKS` | `false` | allow addresses of the internal network. Only when everybody who edits may reach them |

### Social posts

What is written and published in the social networks. See [social posts](social-posts.md). The apps
are not the ones of the connected accounts, which only read: each has its own registration, with
`/posts/callback` in the studio as its return address. Without one here, an administrator registers
the one of their organization in the studio.

| Env | Default | Meaning |
|---|---|---|
| `MD_POSTS_META_CLIENT_ID` / `MD_POSTS_META_CLIENT_SECRET` | — | Instagram and Facebook: an app at Meta with permission to publish |
| `MD_POSTS_THREADS_CLIENT_ID` / `MD_POSTS_THREADS_CLIENT_SECRET` | — | Threads: the ones of Threads in an app at Meta |
| `MD_POSTS_TIKTOK_CLIENT_ID` / `MD_POSTS_TIKTOK_CLIENT_SECRET` | — | TikTok: the client key and the secret of an app with the Content Posting API |
| `MD_POSTS_LINKEDIN_CLIENT_ID` / `MD_POSTS_LINKEDIN_CLIENT_SECRET` | — | the pages of LinkedIn: an app with the Community Management API |
| `MD_POSTS_GOOGLE_CLIENT_ID` / `MD_POSTS_GOOGLE_CLIENT_SECRET` | — | YouTube and Google Business Profile |
| `MD_POSTS_PINTEREST_CLIENT_ID` / `MD_POSTS_PINTEREST_CLIENT_SECRET` | — | Pinterest |
| `MD_POSTS_GOOGLE_DRIVE_CLIENT_ID` / `MD_POSTS_GOOGLE_DRIVE_CLIENT_SECRET` | — | choosing files of Google Drive |
| `MD_POSTS_CANVA_CLIENT_ID` / `MD_POSTS_CANVA_CLIENT_SECRET` | — | choosing designs of Canva |
| `MD_POST_FILE_MAX_MB` | `300` | the largest picture or video |
| `MD_POSTS_MAX_MB` | `5120` | space for the files of each organization. They are in `posts/` under `MD_SQLITE_ROOT` |
| `MD_POSTS_LATE_MINUTES` | `15` | how long after its time a post still goes out by itself, when the server was out. After it, a person is asked |

### Changes of ads

Pausing campaigns and ads, turning them on and changing what they show. See [changes of ads](ad-changes.md). The
app is neither the one that reads the ads nor the one that publishes posts, and has `/posts/callback` in the
studio as its return address too. `MD_POSTS_LATE_MINUTES` is also for a change that a server did not make in time.

| Env | Default | Meaning |
|---|---|---|
| `MD_ADS_META_CLIENT_ID` / `MD_ADS_META_CLIENT_SECRET` | — | Meta Ads: an app at Meta with the permission `ads_management`, and the ones that read pages to boost posts |

### Monitoring

What each one is for is in [Watching an installation](self-hosting.md#watching-an-installation).

| Env | Default | Meaning |
|---|---|---|
| `MD_METRICS_ENABLED` | `false` | numbers for Prometheus at `/api/v1/metrics`, which answers 404 while this is off |
| `MD_METRICS_TOKEN` | — | who reads the metrics has to present it. Without one, only the addresses below may |
| `MD_METRICS_QUEUES` | `default` | the queues to watch, separated by commas |
| `MD_PROBE_TOKEN` | — | shows each check of `/api/v1/ready` to whoever presents it |
| `MD_OBSERVABILITY_TRUSTED_IPS` | `127.0.0.1,::1` | addresses and networks that see the same without a token |
| `MD_READY_QUEUE` | `default` | the queue that `/api/v1/ready` tries |
| `MD_RECOVERY_STATUS_FILE` | — | the file that `deploy/recovery.py status` writes. See [recovery](recovery.md) |
| `MD_BACKUP_MAX_AGE_HOURS` / `MD_RESTORE_DRILL_MAX_AGE_HOURS` | `48` / `720` | from when a backup, or its rehearsal, is shown as old |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | — | a collector that takes OTLP over HTTP, such as `http://otel-collector:4318`. Without it there are no traces |
| `OTEL_EXPORTER_OTLP_HEADERS` | — | `name=value`, separated by commas, for a collector that asks who you are |
| `OTEL_SERVICE_NAME` | — | the name of this installation in the traces |
| `OTEL_TRACES_SAMPLER` / `OTEL_TRACES_SAMPLER_ARG` | everything | `parentbased_traceidratio` and `0.05` keep one request of each twenty |

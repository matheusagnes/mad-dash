# Self-hosting

mad-dash is **one container image of 57 MB**: a program that serves the studio, the API, the
embedded dashboards and the public links, works on the queue, and runs the schedule. It
needs a directory to keep its files. PostgreSQL and Redis are options.

[Install](#install) · [Kubernetes](#kubernetes) · [The image](#the-image) ·
[Before other people use it](#before-other-people-use-it) · [Sizing](#sizing) ·
[Read-only database roles](#read-only-database-roles) ·
[Backup and restore](#backup-and-restore) · [Update and rollback](#update-and-rollback) ·
[Scheduled tasks](#scheduled-tasks) · [Watching an installation](#watching-an-installation)

Every setting is in [configuration.md](configuration.md).

## Install

You need Docker with Compose v2, `git` and `openssl`. The image is built from the source the
first time, which takes a few minutes.

### In a computer or a server

```bash
git clone https://github.com/mad-solutions/mad-dash && cd mad-dash
./docker/bootstrap.sh      # makes docker/.env.prod, with the secrets
```

Open `docker/.env.prod` and set `APP_URL` to where people will open it: to try it in your
own computer, `http://localhost:8080`. Then choose one:

| | One container | One container for each role |
|---|---|---|
| File | `docker/compose.small.yml` | `docker/compose.prod.yml` |
| mad-dash's own data | SQLite, in the volume | PostgreSQL, in another container |
| Good for | trying it, one team | many people, more than one worker |
| Backup | [stop it and copy the volume](#one-container) | [with a rehearsal of the restoration](recovery.md) |

```bash
export MD_VERSION="$(git describe --tags --always)"      # what /api/v1/health says
docker compose --env-file docker/.env.prod -f docker/compose.small.yml up -d --build
curl -fsS http://localhost:8080/api/v1/ready      # {"data":{"status":"ok"}}
```

Open the address and create the first account. It owns the organization that is made with it.
Then set `MD_REGISTRATION_ENABLED=false`, if nobody else should make one, and run the same
`up -d` again: invitations go on working.

There is no way from one of these files to the other: choose PostgreSQL from the start for
an installation that will grow.

**Keep a copy of `docker/.env.prod` somewhere else.** Without `APP_KEY`, nobody can read the
passwords of the connections again.

`./docker/bootstrap.sh --lake` also turns on [the lake](lake.md), the copies of whole tables: another container
that keeps them, with no network and up to 3 GB of memory.

### In a Linux server, with HTTPS

Point the domain at the server, open the ports 80 and 443, and run, in the checkout:

```bash
sudo ./deploy/install.sh --domain bi.example.com
```

It installs Docker if there is none (it asks first), writes the settings and the secrets to
`/opt/mad-dash`, puts Caddy in front with a certificate of Let's Encrypt, and makes a service
of systemd that brings everything back after a restart. `--small` installs the single
container, and `--lake` adds [the lake](lake.md) to either. Without `--domain` it serves plain HTTP on the port 8080. Run it again after a
`git pull` to update: it keeps the settings, the domain and the kind of installation.

### In your computer, to develop

`./dev.sh` starts everything from the source, with Go and Node.js. See
[CONTRIBUTING.md](../CONTRIBUTING.md).

## Kubernetes

The chart in `deploy/helm/mad-dash` runs the server, the worker and one scheduler. It does
not bring a database: give it the address of a PostgreSQL that has its own backups. The image
is not in a public registry, so build it and push it to yours.

```bash
helm install mad-dash deploy/helm/mad-dash \
  --set image.repository=registry.example.com/mad-dash --set image.tag=0.1.0 \
  --set secrets.appKey="$(docker run --rm registry.example.com/mad-dash:0.1.0 key:generate --show)" \
  --set secrets.embedSecret="$(openssl rand -hex 32)" \
  --set secrets.databaseUrl='postgres://mad_dash:password@postgres:5432/mad_dash' \
  --set app.url=https://bi.example.com \
  --set ingress.enabled=true --set 'ingress.hosts[0].host=bi.example.com' \
  --set 'ingress.hosts[0].paths[0].path=/' --set 'ingress.hosts[0].paths[0].pathType=Prefix'
```

- Each pod migrates the database before it starts. A lock lets one at a time do it.
- `/data` is a volume that every pod uses. With pods in more than one node it has to be
  `ReadWriteMany`.
- The liveness probe asks `/api/v1/health`, which touches nothing else, so a database that
  is away for a moment does not restart every pod. The readiness probe asks `/api/v1/ready`,
  which tries the database, the cache and the queue.
- The Secret and the volume stay after `helm uninstall`: they have what cannot be made again.
- `--set lake.enabled=true --set lake.image.repository=registry.example.com/mad-lake` turns on
  [the lake](lake.md#turning-it-on). The server talks to it through a socket in a folder, so then every
  pod goes to the node where it runs.
- With `observability.metrics.serviceMonitor.enabled`, Prometheus reads each pod of the
  server.

## The image

`docker build -t mad-dash .` makes it. It has one program, the files of the studio, and
[Typst](https://github.com/typst/typst) for the PDF files: no shell, no package manager. It runs as the user 10001, listens on the port 8080, and writes
only in `/data` and `/tmp`, so the rest may be read-only. A read-only container needs a
`tmpfs` at `/tmp`, or it does not start.

The command says what it does:

| Command | |
|---|---|
| `mad-dash:start` *(the default)* | migrates the database, then serves, works on the queue and runs the schedule |
| `serve` | only the server |
| `queue:work --concurrency=4` | only a worker, with so many jobs at a time. Run as many as you want |
| `schedule:work` | only the scheduler. One is enough |
| `migrate --force` | prepares the database, or updates it |
| `mad-dash:healthy` | whether the server of this container answers, which Docker asks |
| `mad-dash:password EMAIL` | gives an account another password |
| `mad-dash:reset-second-factor EMAIL` | lets a person who lost their phone sign in with only the password |
| `mad-dash:allow-any-address --org acme` | lets an organization open from any network again, when its list left everybody out |
| `mad-dash:sso-disable` | turns off SAML, when a mistake in it leaves people out |
| `mad-dash:check-recovery /data` | whether a restored copy can be read. [recovery.md](recovery.md) uses it |

In a container that is running: `docker compose … exec app mad-dash mad-dash:sso-disable --list`.

**Stopping.** On `SIGTERM`, the server finishes the requests that are running, for up to 20
seconds, and the workers and the scheduler finish what they started. The longest job takes
ten minutes, so the files here give 11 before the container is killed.

## Before other people use it

- **HTTPS.** The access tokens go in every request. Put a proxy with TLS in front and set
  `APP_URL` to the address with https. The server already sends everything from one origin:
  the proxy needs one rule, and has to allow bodies of 64 MB for the spreadsheets.
- **Say who the proxy is**, in `MD_TRUSTED_PROXIES`. Without it, everybody behind the proxy
  shares one limit of attempts to sign in, and an organization cannot choose which networks
  it opens from. `*` trusts whoever connects, and is only for a
  port that nobody but the proxy reaches.
- **Data sources in your network.** The files here set `MD_BLOCK_PRIVATE_NETWORKS=true`,
  because whoever may create a connection could otherwise reach what the server reaches.
  Turn it off if your databases have private addresses and you trust who creates connections.
- **An account that only reads** for each data source: [the grants](#read-only-database-roles).
- **Email.** Until `MAIL_MAILER=smtp`, invitations and reports only go to the log. The
  button **Send test** of a notification channel delivers at once.
- **BigQuery charges what a query reads.** `MD_BIGQUERY_MAX_BYTES_BILLED` limits each query,
  not the month: set a quota in Google Cloud too.
- **Copies of `APP_KEY`** and of `/data`, in another place: [backup](#backup-and-restore).

## Sizing

Measured with [`bench/run.sh`](../bench/README.md) on 25/12/2026, in a laptop, with four CPUs
for the server ([results](verification/backend-go-2026-12-25.json)):

| | |
|---|---|
| Image | 57 MB |
| From the start of the container to the first answer | 0.2 s |
| Memory at rest | 11 MB for each role; about 18 MB with all of them in one container |
| 20 people opening dashboards of 12 widgets at the same time, without cache | 70 to 82 dashboards a second, half of them in under 0.28 s |

Most of a query is spent in the database that answers it. What takes memory is the size of
the answers:

- One CPU and 1 GB are enough for a team. With more people, add CPUs to the server before
  adding servers.
- **Always give the server a limit of memory**, and `GOMEMLIMIT` about 80% of it. An answer
  has up to 64 MB, but each request has its own: eight of the largest at the same time took
  2.7 GB. Compose reads `MD_MEMORY` (2 GB). SQLite runs inside the server and makes a whole
  row before it can be measured, so whoever writes SQL can write one row that takes up to
  4 GB: the limit is what stops it.
- A copy of a model is in memory until it is written: count rows × columns × 100 bytes, with
  `MD_MATERIALIZE_MAX_ROWS` as the limit.
- Copies and spreadsheets are in `/data`. Watch the free space there.
- The history of queries and of visits grows with use, and is erased after 90 days
  ([retention](configuration.md#retention)).
- More than one server needs PostgreSQL, and `/data` in a volume that they share. Redis
  (`CACHE_STORE=redis`) helps when the table of the cache becomes the slow part.

## Read-only database roles

mad-dash only sends a single `SELECT` or `WITH … SELECT`, and opens the session as
read-only where the database can. An account that cannot write is still worth having: it is
what protects you from a mistake in either of them.

It matters most on **BigQuery and Snowflake**, which have no read-only session. Grant `roles/bigquery.dataViewer` + `roles/bigquery.jobUser`, or a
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
-- A write fails here, whatever sent it.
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
full DDL there for migrations. Data sources that point at it are refused,
and `MD_BLOCK_PRIVATE_NETWORKS=true` refuses the rest of your internal network.

## Backup and restore

What cannot be made again: mad-dash's own database, the files in `/data` with the volume of
the lake in `/data/lake`, and `APP_KEY`,
which is in `docker/.env.prod`. They have to be of the same moment. The databases of your
data sources need their own backups.

### One container

Stop it, copy the volume, and start it again. The database is in the same volume:

```bash
compose() { docker compose --env-file docker/.env.prod -f docker/compose.small.yml "$@"; }
umask 077
compose stop
docker run --rm -v mad-dash_app-data:/data:ro -v mad-dash_lake-data:/data/lake:ro alpine tar czf - -C /data --exclude ./lake/installation . > mad-dash-backup.tar.gz
compose start
```

Do not copy the files while it runs: what is being written would be missing. `installation` is the name of this
one, and stays out because a copy of it is another: it only matters with the lake
[in a bucket](lake.md#files-in-a-bucket).

To restore, in a new installation with the **same** `docker/.env.prod`:

```bash
compose create
docker run --rm -i -v mad-dash_app-data:/data -v mad-dash_lake-data:/data/lake alpine tar xzf - -C /data < mad-dash-backup.tar.gz
compose run --rm app mad-dash:check-recovery /data      # reads the passwords and every file
compose up -d
```

`mad-dash` in the name of the volume is the project of Compose: see `docker volume ls`. With the lake,
start it before the check (`compose up -d lake`), and then [erase again](lake.md#erasing-a-person)
whoever was erased after the backup.

### With PostgreSQL

`deploy/recovery.py` makes the backup and **rehearses the restoration**, in volumes and a
network that it erases afterwards. It needs Python 3.10:

```bash
python3 deploy/recovery.py backup --project mad-dash --output /secure/backups/today
python3 deploy/recovery.py drill /secure/backups/today --report /secure/backups/today.json
```

It stops the server and the workers while it copies, and starts them again. The backup has
the secrets, not encrypted: keep it in a private place. The whole procedure, with the
restoration, is in [recovery.md](recovery.md).

### Kubernetes

Use the backups of your PostgreSQL and snapshots of the volumes (the lake has its own), all with the deployments
scaled to zero, and keep the Secret:

```bash
kubectl get secret mad-dash-secrets -o yaml > /secure/backups/mad-dash-secrets.yaml
```

## Update and rollback

1. **Make a backup.** With PostgreSQL, rehearse the new version over it first:
   `deploy/recovery.py drill … --candidate-image` applies its migrations to a copy.
2. **Update.** The database is migrated before the new version serves.
   - Compose: `git pull`, and the same two commands of the installation.
   - One server: `git pull && sudo ./deploy/install.sh`
   - Kubernetes: `helm upgrade mad-dash deploy/helm/mad-dash --reuse-values --set image.tag=NEW`.
     A pod whose migration fails does not start, and the old ones go on serving.
3. **Check** that `/api/v1/health` says the new version and `/api/v1/ready` answers 200.

To go back, start the previous image. Migrations are not undone: when one of them changed or
removed something that the previous version needs, restore the backup too. Name a version in
`MD_IMAGE` or `image.tag`, and not `latest`, so that nothing is updated by accident.

## Scheduled tasks

The scheduler looks for them every minute. Those that send things or read the databases of
the customers only put jobs in the queue, for the workers.

| Command | Cadence | What it does |
|---|---|---|
| `mad-dash:send-subscriptions` | every 15 min | queues due dashboard digests (email, Slack, webhooks) |
| `mad-dash:send-outlets` | every 15 min | queues the tables whose rows are due [at Google Sheets or BigQuery](sending-tables.md) |
| `mad-dash:check-alerts` | every minute | queues the alerts whose [frequency](notifications.md#when-the-number-is-looked-at) says that it is time |
| `mad-dash:mark-goals` | hourly | writes in the timelines how the goals of the last month and year ended |
| `mad-dash:sync-accounts` | every minute | queues the tables of the [connected accounts](connected-accounts.md) that are due, and renews the connections about to end |
| `mad-dash:check-models` | every minute | runs the [tests of the models](semantic-layer.md#tests-of-a-model) that are due |
| `mad-dash:make-tables` | every minute | goes on with the [generated tables](lake.md#tables-made-of-others) that wait for their turn |
| `mad-dash:sync-schemas --due` | every 15 min | queues a schema introspection for each data source whose [time has come](connectors.md#which-tables-are-shown-and-when-the-list-is-read): every 6 hours, or what its connection says. By hand and without `--due`, for all of them |
| `mad-dash:check-directory` | hourly, with `MD_LDAP_URL` | takes the access of [who left the LDAP directory](sign-in-providers.md#who-leaves-the-company), and gives it back to who returned |
| `mad-dash:warm-cache` | every 15 min | queues a cache warm-up for every published dashboard whose policy is `scheduled` and whose window has passed |
| `mad-dash:materialize-datasets` | hourly | refreshes every dataset whose materialization schedule is due |
| `mad-dash:refresh-rollups` | hourly | rebuilds every pre-aggregation whose schedule is due, and erases the stored tables that no pre-aggregation has |
| `mad-dash:prune-usage` | daily | deletes `usage_events` and `dashboard_cache_stats` older than `MD_USAGE_RETENTION_DAYS` |
| `mad-dash:prune-query-runs` | daily | deletes `query_runs` older than `MD_QUERY_RUN_RETENTION_DAYS` |
| `mad-dash:apply-ad-changes` | every minute | goes on with the [changes of ads](ad-changes.md) that a server left in the middle, and asks the network about the ones whose answer was lost. It never begins one |
| `mad-dash:publish-posts` | every minute | publishes the [posts](social-posts.md) that a person confirmed and whose time came, and asks the networks about the ones that nobody knows whether are out |
| `mad-dash:prune-post-files` | daily, 03:55 | deletes the files that have been in no post for sixty days |
| `mad-dash:prune-readings` | daily, 03:50 | deletes the history of the readings of the connected accounts, after as long as `query_runs`, and the connections of [links](accounts-api.md) that are over and that no account uses |
| `mad-dash:prune-tables` | daily, 03:55 | deletes the history of the generated tables, after as long as `query_runs` |
| `mad-dash:prune-agent-calls` | daily, 03:00 | deletes what each agent token called (`mcp_access_logs`) longer ago than `MD_MCP_LOG_RETENTION_DAYS` |
| `mad-dash:prune-audit` | daily, 03:30 | deletes lines of the [audit trail](audit.md) older than `MD_AUDIT_RETENTION_DAYS` |
| `mad-dash:prune-sign-ins` | daily, 03:10 | deletes sign-ins older than `MD_SIGN_IN_RETENTION_DAYS`, and the sessions and password links that ended |
| `mad-dash:prune-demos` | every 5 min | erases the visitors of a [public demonstration](public-demo.md) whose time ended |
| `mad-dash:copy-tables` | every minute, with `MD_LAKE_SOCKET` | asks for the tables of the [lake](lake.md) whose time has come, and goes on with the copies that a server left in the middle |
| `mad-dash:tidy-lakes` | daily, 04:00, with `MD_LAKE_SOCKET` | joins the small files of the lakes, and deletes old versions and what no copy needs |
| `mad-dash:prune-pictures` | daily, 03:40 | deletes the pictures that no version of a [dashboard](brand-and-themes.md#pictures-in-a-dashboard) has, a day after they were sent |
| `mad-dash:send-webhooks` | every minute | sends again the messages of [webhooks](webhooks.md) that did not arrive |
| `mad-dash:tell-comments` | every minute | sends the emails about [comments](comments.md) that waited for the pause between two of them |
| `mad-dash:prune-webhooks` | daily, 03:15 | deletes the messages of webhooks older than `MD_WEBHOOK_RETENTION_DAYS` |
| `mad-dash:prune-trash` | daily, 03:20 | permanently deletes objects trashed longer ago than `MD_TRASH_RETENTION_DAYS` |

`prune-usage`, `prune-query-runs`, `prune-agent-calls`, `prune-audit`, `prune-sign-ins` and `prune-trash` take `--days=N`, for
another age, and `--dry-run`, to only count. Any of them can be run by hand: `docker compose … exec app mad-dash mad-dash:check-alerts --dry-run`.
`mad-dash schedule:list` says when each one runs next.

What is deleted in the studio goes to the trash, and `mad-dash:prune-trash` is what erases it
for good, with the files behind it. Two things stay there while they are in use, and the
trash says so: a widget that a published dashboard shows, and a restricted collection with
content inside. **Without the scheduler, nothing is ever really erased**: take that into
account if you have to erase data by law.

### When the worker or the scheduler stops

People go on opening dashboards. What is missing are reports, alerts, copies and erasing what
is old. Neither has a port that Docker could ask, but a process that fails ends, and Docker
or Kubernetes starts it again. To know that one is stuck, watch
`mad_dash_scheduler_tick_timestamp_seconds` and
`mad_dash_queue_worker_loop_timestamp_seconds`, [below](#what-to-watch).

## Watching an installation

### Health

| Address | Question | When not |
|---|---|---|
| `GET /api/v1/health` | is the server alive? It says the version too | it does not answer |
| `GET /api/v1/ready` | do the database, the cache and the queue work? | `503`, `service.not_ready` |

`/ready` shows each check, and the migrations that are missing, to whoever comes from
`MD_OBSERVABILITY_TRUSTED_IPS` or presents `MD_PROBE_TOKEN`. Others only see the status,
because the details tell what the installation is made of. Missing migrations do not make it
fail: in an update, the old servers are still right.

```json
{"data":{"status":"ok","checks":{
  "database":  {"status":"ok","latencyMs":5,"detail":"pgsql"},
  "cache":     {"status":"ok","latencyMs":3,"detail":"database"},
  "queue":     {"status":"ok","latencyMs":1,"detail":"database"},
  "migrations":{"status":"ok","latencyMs":1,"detail":"up to date"}}}}
```

### Metrics

`GET /api/v1/metrics` answers what Prometheus reads, after `MD_METRICS_ENABLED=true`. With
`MD_METRICS_TOKEN`, the token is the only way in. No label is the name of an organization, a
person or a dashboard.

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
| `mad_dash_queue_worker_loop_timestamp_seconds` | gauge | `queue` — when a worker last took a job of it |
| `mad_dash_scheduler_tick_timestamp_seconds` | gauge | — when the scheduler last looked for tasks |
| `mad_dash_scheduler_last_run_timestamp_seconds` | gauge | `command` |
| `mad_dash_scheduler_last_duration_seconds` | gauge | `command` |
| `mad_dash_scheduler_failures_total` | counter | `command` |
| `mad_dash_build_info` | gauge | `version`, `go` — always 1 |

`group` is a family of routes, such as `dashboards` or `embed`. `render` is on its own: it is
the one that people wait for.

The usual `go_*` and `process_*` are there too.

- Requests, widgets and queries are counted in the memory of each server: Prometheus has to
  read **every one of them**, not the address in front. `rate()` expects them to start again
  from zero.
- What the workers and the scheduler do is in the cache that they share with the servers, and
  is the same whoever answers: use `max`, never `sum`, for `mad_dash_scheduler_*` and
  `mad_dash_queue_*`. Turn the metrics on in all of them.
- Every minute, a small job goes through each queue of `MD_METRICS_QUEUES`. The time of the
  worker that takes it proves that somebody works on that queue.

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

### Traces

With `OTEL_EXPORTER_OTLP_ENDPOINT`, requests, queries and jobs go to a collector of
OpenTelemetry, over HTTP. Without `OTEL_TRACES_SAMPLER`, all of them do: see
[the settings](configuration.md#monitoring).

### Logs

Each line of the output is a JSON object, except the ones that say that a command started or
that a job ran. Every line of a request has its `request_id`, which is also in the header
`X-Request-Id` of the answer: ask for it when somebody reports a problem. With traces on,
there is a `trace_id` too.

```json
{"time":"2026-12-26T00:20:07.784498643Z","level":"warning","message":"a message was not delivered",
 "channel":{"ulid":"01…","type":"webhook","host":"hooks.example.com"},"attempts":3,
 "error":"The host was not found.","request_id":"064efef04a59ee20ff688dc55a14df68"}
```

### What to watch

The limits are where to start from.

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
| A scheduled task is slow | `mad_dash_scheduler_last_duration_seconds > 300` | the next one waits for it |

Replace `YOUR_JOB` and `YOUR_TARGET` with the scrape target's actual job and instance
labels, and repeat
the worker rule for each expected monitored queue. Scope rules to one installation;
an unqualified global maximum can let another customer's healthy process mask a
missing one. Start with a five-minute `for` period and tune thresholds to the
installation's job timeout and cadence. These examples are operator configuration,
not alerts installed automatically by the product. The
[Prometheus `absent()` reference](https://prometheus.io/docs/prometheus/latest/querying/functions/#absent)
explains why the missing-series branch is necessary.

Watch also the free space of `/data`, and the age of the last restoration that you tried.

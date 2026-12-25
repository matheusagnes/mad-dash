# Public demonstration with temporary workspaces

The `/demo` entry lets a visitor try the actual Studio without signing up. Visitors
can choose Portuguese, English or Spanish before creating the example. Choosing
**Try with sample data** creates a private organization, a temporary editor and a
separate SQLite copy of the small-business example. It opens the ready dashboard:
sales, average order, a target, receivables and seller/customer breakdowns. All
figures are fictional BRL data from June–September 2026, including in English and
Spanish. See [sample definitions](onboarding.md#the-sample-data-is-a-real-database).

The visitor can inspect the data, change analyses, create dashboards and publish
inside that temporary workspace. The banner shows the remaining time and links to
the installation guide. **Restart** asks before discarding edits, creates a fresh
workspace and revokes the previous token. A failed replacement preserves the
original session. Reloading the same browser tab keeps the session; expired or
revoked credentials return to `/demo`. These are ordinary application objects and
queries, not browser mocks.

## Run a separate demonstration

Use a dedicated deployment and fresh volumes. `MD_DEMO_MODE=true` restricts the
whole instance to the demonstration. Never enable it on an existing customer
installation or attach customer database/storage volumes. The normal application
keeps demo mode disabled and its existing registration and authentication behavior.

Public-demo queries require Linux, the PHP CLI and the POSIX extension. The supplied
Docker image includes them and runs on Docker Desktop as a Linux container. A native
macOS/Windows server reports the runtime as unsupported and refuses to start a demo;
normal installations and the authenticated sample remain available there.

From the repository root:

```sh
./docker/bootstrap-demo.sh
docker compose --env-file docker/.env.demo -p mad-dash-demo -f docker/compose.demo.yml up -d --build
```

Open **http://localhost:8088/demo**. The gateway also redirects `/`, `/login` and
`/register` to the demo entry. The bootstrap generates a dedicated `APP_KEY`
without printing it, writes the environment file with mode 600 and preserves an
existing key when rerun. The compose stack migrates its fresh application database
before starting one web process and one scheduler; no seeded admin or shared demo
account is needed. It serves the built Studio and API from one origin.

The gateway binds to loopback and forwards to the PHP app on a separate internal
Docker network. Only the gateway joins the ingress network; the PHP app and scheduler
have no external egress. All services run as an unprivileged user with a read-only
root and drop all container capabilities. Writable data, framework storage and temporary directories are
explicit mounts. Each application service is limited to 1 GiB, two CPUs and 128 processes; the
gateway is limited to 256 MiB, one CPU and 64 processes. Each service’s
container logs rotate at three 10 MiB files. This is a single-host, single-web-replica
configuration: SQLite and the shared file-cache lock must remain together.

For public hosting, terminate HTTPS in a reverse proxy on the host, forwarding to
127.0.0.1:8088; set `APP_URL` to that HTTPS origin. Apply ingress request/concurrency
limits and monitor disk usage and container restarts for the expected audience.
The compose file intentionally does not publish a public hostname or provision TLS.
The demo is not an installation for customer data, mail credentials or AI keys.

`MD_TRUSTED_PROXIES` defaults to unset. The demo compose sets it to `*` only on the
unpublished PHP app, whose sole HTTP entrance is the internal gateway. Do not copy
that value onto a directly exposed app. The gateway trusts the host HTTPS proxy on
Docker's private network; configure that host proxy to replace untrusted forwarding
headers with the actual client IP. This preserves per-visitor IP rate limiting.
The gateway also rejects request bodies over 256 KiB before PHP processes them.

## Limits and lifecycle

| Setting | Default | Behavior |
| --- | --- | --- |
| `MD_DEMO_MODE` | `false` | Enables the dedicated demo surface and denies ordinary accounts on that instance. |
| `MD_DEMO_MINUTES` | `30` | Server-enforced lifetime, clamped to 5–120 minutes. |
| `MD_DEMO_MAX_SESSIONS` | `50` | Retained-session capacity, clamped to 1–500, including expired sessions pending removal. |
| `MD_DEMO_STARTS_PER_MINUTE` | `3` | Combined starts/restarts per IP per minute, clamped to 1–10. |

`MD_DEMO_IMAGE` and `MD_DEMO_PORT` select the compose image and loopback port. A reset
may briefly retain one extra expired workspace so capacity cannot prevent an active
visitor from restarting. A shared provisioning lock serializes capacity decisions.

Each session retains at most 30 analyses, 15 models, 10 dashboards, 10 collections
and 30 dashboard versions. Soft-deleted objects count; a write exceeding a budget
rolls back, including a kit that creates several objects. Demo API bodies are capped
at 256 KiB. Existing per-user query/render throttles still apply.

Each SQLite query runs in a child process with a three-second wall deadline,
two-second CPU limit, 128 MiB data-segment limit and 64 MiB PHP memory limit. Results
are capped at 10,000 rows and 2 MiB of encoded row data. SQL validation and a read-only
SQLite connection forbid writes; file/extension functions are disabled. Limit errors
are sanitized and do not expose SQL or filesystem paths. Metadata inspection uses
the fixed sample schema. A resource-intensive query can fail while the next normal
query still succeeds.

A named-route allowlist permits only the demonstration workflow. New routes are not
automatically exposed. Connection creation, uploads, account changes, invitations,
external sharing, embedding, subscriptions, notifications, AI, MCP and SCIM are
unavailable. The UI explains that these require the visitor's own installation.
Another visitor cannot read or modify the workspace, even with its dashboard URL.
Turning demo mode off does not promote temporary identities into ordinary accounts.

Authorization and token expiration apply immediately; cleanup runs every five minutes
through the scheduler. New starts also prune a bounded batch before checking capacity.
The Go server has the same routes, limits and `mad-dash:prune-demos`, and runs the
demonstration on any system: the queries stay inside its process. There, a query stops
after three seconds, and fails if its answer has more than 8 MiB, one value more than
256 KiB or a row more than 100 columns. Eight of the largest at the same time took 470 MB.
Its sample files are in `samples/`, and a file that cannot be deleted keeps the rest of
that demonstration for the next cleanup, without stopping the others.

For manual cleanup of expired sessions:

```sh
docker compose --env-file docker/.env.demo -p mad-dash-demo -f docker/compose.demo.yml exec app php artisan mad-dash:prune-demos
```

Cleanup verifies the registry-owned expired identity and file path, removes its
sample SQLite file, cached query results/key indexes, traffic query logs, application
objects and tokens. It preserves ordinary accounts and active demo sessions. The
command can run with demo mode disabled. A stopped scheduler cannot extend access,
but retained data still needs the command or a subsequent start to remove it.
Framework rate-limit/cache entries may live until their normal expiry; do not treat
this as a secure disk-erasure feature. SQLite may retain freed database pages.

Before rolling back the demo migration, disable demo mode, let all sessions expire
and run the prune command. The migration refuses rollback while temporary identities
or session records remain, preventing loss of the authorization boundary. An empty
migration can roll back and be reapplied without changing ordinary users.

To stop the dedicated stack while retaining its volumes:

```sh
docker compose --env-file docker/.env.demo -p mad-dash-demo -f docker/compose.demo.yml down
```

## Verification

`DemoSessionTest`, `DemoQueryBoundsTest` and `DemoMigrationTest` cover isolation,
real results, expiration, reset failure/capacity, cleanup, route restrictions,
resource-heavy SQL and rollback. Run the query/session tests in Linux; they explicitly
skip on unsupported native runtimes. Run normal backend tests with demo mode disabled.

The dedicated browser journey uses two visitors, including a 390-pixel touch viewport,
edits a goal, cancels and confirms reset, checks revoked tokens, and scans accessibility.
Against the already running compose app:

```sh
cd frontend
PLAYWRIGHT_BASE_URL=http://127.0.0.1:8088 PLAYWRIGHT_DEMO_EXTERNAL_SERVER=1 npx playwright test --config playwright.demo.config.ts
```

Run this against a disposable local demo. The test creates temporary sessions; the
normal seeded-login browser suite uses a separate, non-demo application instance.

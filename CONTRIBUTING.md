# Contributing to mad-dash

Thanks for helping! This is a monorepo: `backend/` (Go 1.27) and `frontend/` (React 19 +
Vite + TypeScript strict). Code, comments and docs are in **English**; UI strings go through
i18n (pt-BR, en, es).

## Dev setup

```bash
./dev.sh
```

It installs what is missing, makes `backend/.env` and a SQLite database the first time,
puts the demo content there, and starts the server, the worker, the scheduler and Vite. Open
http://localhost:8300 and sign in with `demo@mad-dash.dev` / `mad-dash-demo`. The API is at
`:8301`. For other ports: `APP_PORT=9000 API_PORT=9001 ./dev.sh`.

`backend/app.sh <command>` runs any command of the server with the same settings, such as
`backend/app.sh migrate`. To start again, delete `backend/database/development.sqlite`.
The rules and the layout of the backend are in [`backend/AGENTS.md`](backend/AGENTS.md).

**One origin, in dev as in production.** Vite sends `/api` to `MD_API_PROXY_TARGET`
(`http://localhost:8000` when it is not set). Do **not** set `VITE_API_URL` to another origin:
public links have no CORS on purpose, so `/p/{token}` stops working, and embeds need
`MD_EMBED_ALLOWED_ORIGINS`. If the studio works and a public link does not, look at this first.

For the fuller demo surface (three tabs, a semantic model, a timeline, a verified badge, a
live public link), add `backend/app.sh db:seed showcase`.

For the enterprise surface — five tables and ~70k rows of a B2B SaaS warehouse, a
five-tab executive dashboard and a customer portal that shows one customer at a time — add
`backend/app.sh db:seed enterprise`. It is the workspace the screenshots in
`docs/screenshots/` are taken on, which is why a test draws every card of it: a screenshot
that cannot be re-taken is a screenshot that rots. It is in English, and the first time it
switches the demo account and its organization to English too.

To take those pictures again, with that server at http://localhost:8300 (or at `MD_SCREENSHOTS_URL`):

```bash
cd frontend
npm run screenshots              # or only some: npm run screenshots -- embed dashboard
```

Do it when a screen in them changes, and look at each one before the commit.

Run them as often as you like: what is already there stays as it is, and so does a dashboard
of yours with the same name.

`docker compose -f docker/compose.yml up -d` starts MySQL, PostgreSQL and ClickHouse databases
to try the connectors with, and a PostgreSQL for mad-dash itself.

## Tests

Run both suites before opening a PR:

```bash
# backend
cd backend
gofmt -l . && go vet ./...
go test ./...            # CI adds -race to all but tests/contract

# frontend
cd frontend
npm run typecheck
npm run lint                   # eslint + shared-css guardrail + 3-way i18n parity
npm test                       # vitest
npm run build                  # tsc -b + vite build (three entries)
npm run test:e2e               # Playwright — needs the backend running & seeded (see below)
npm run test:e2e:isolated      # Playwright — starts its own disposable backend (see below)
npm run test:e2e:assistant     # Playwright — the chat, with the Go server alone and a scripted model
```

End-to-end tests (`frontend/e2e/`) run against a backend with the demo content on `:8000`.
Playwright starts Vite by itself:

```bash
backend/app.sh migrate && backend/app.sh db:seed demo
SERVER_PORT=8000 MD_AUTH_PER_MINUTE=60 backend/app.sh serve
```

The tests sign in more often than the usual limit allows, hence `MD_AUTH_PER_MINUTE`: keep the
default on reachable installations. For other ports, set `PLAYWRIGHT_BASE_URL`,
`PLAYWRIGHT_API_URL` and `MD_API_PROXY_TARGET`, the last one to that same API. The session of
the demo is kept for each address of the API, so two stacks do not share it.

Ten specs need fictional organizations and restricted users instead of the demo
seed. `npm run test:e2e:isolated` runs them against a backend and Vite server it
starts itself (ports 18773 and 18774), with a SQLite database that is made again
on every run; nothing has to be running and your local data is not touched. A spec
of that kind goes in the `isolatedSpecs` list of `frontend/playwright.config.ts`.
CI runs both suites. The three specs that drive a named Docker container
(`overdue-routines`, `process-activity`, `recovery-status`) run only through their
own configs, by hand.

The accessibility journey (`npm run test:e2e -- e2e/accessibility.spec.ts`) checks
five core screens in light/dark themes and real keyboard navigation/scrolling.
It saves screenshots and axe JSON reports, including **incomplete** findings that
still need review. Do not hide violations with rule exclusions. Passing these
checks is not a full accessibility certification; see [audit coverage](docs/accessibility.md).

### Tests that opt out

A handful of tests are skipped unless you give them something to talk to, and that is
deliberate — they are the only ones that need a resource CI does not have:

| Skipped unless | Covers |
|---|---|
| `MD_TEST_POSTGRES` | the application on PostgreSQL, and the connector |
| `MD_TEST_MYSQL`, `MD_TEST_MARIADB`, `MD_TEST_CLICKHOUSE` | the connectors and the SQL that is made for them. CI has them all |
| `MD_TEST_ORACLE`, `MD_TEST_ORACLE23`, `MD_TEST_FIREBIRD25`, `MD_TEST_FIREBIRD`, `MD_TEST_FIREBIRD5` | the same for an old and a new version of each. CI has them in a [workflow of their own](.github/workflows/databases.yml), which a draft only runs with the label `databases` |
| `MD_TEST_TRINO`, `MD_TEST_SPARK`, `MD_TEST_REDSHIFT` | the same, in that workflow too. Redshift is a PostgreSQL with `backend/engine/dbtest/redshift.sql` in it, for there is no image of the real one |
| `MD_TEST_MONGODB` | the same for MongoDB, in that workflow too |
| `MD_TEST_DRUID`, `MD_TEST_VERTICA`, `MD_TEST_SYBASE` | the same, in that workflow too. The scripts in `backend/engine/dbtest` start each one on a machine of CI |
| `MD_TEST_DUCKDB` | the path of the command line of DuckDB, which says whether it takes the SQL that is made for MotherDuck. CI has it in that workflow |
| `MD_TEST_SQLSERVER` | the same for SQL Server, which CI does not have |

Each one is `scheme://user:password@host:port/database`. BigQuery, Snowflake, Athena,
Databricks and MotherDuck are servers inside the tests.

Everything else must run everywhere. **Do not add a new skip** to get a suite green;
if a test needs a resource, gate it on an env var and add the row above.

## Code style

- **Go** — `gofmt` and `go vet`. Direct, idiomatic code; `engine/` is plain Go and imports
  neither the framework nor the application.
- **TypeScript** — ESLint + Prettier (`npm run format`). Feature-folder structure under
  `src/features/`; zustand stores stay small and focused.
- New API error codes go in `backend/api/codes.go`, in [docs/api-errors.md](docs/api-errors.md)
  and in the three translations of the frontend.

## Hard rules (CI-enforced)

- **i18n parity, three ways** — every key exists in all three of
  `frontend/src/app/i18n/{pt-BR,en,es}.json` (`node scripts/check-i18n.mjs`, wired into
  `npm run lint`). pt-BR is the default and the source of truth — write natural
  Brazilian Portuguese, not translationese. Never hardcode a user-facing string; error
  codes double as i18n keys in the `errors` namespace.
- **`shared/` and `embed/` are Tailwind-free and studio-free** — `src/shared/` (blocks,
  bridge, export, layout) and `src/embed/` may not import from `features/` or `app/`,
  and may not use Tailwind-shaped class names (`node scripts/check-shared-css.mjs`).
  They style with semantic classes themed twice (studio CSS + embed CSS). This keeps the
  iframe embed bundle small and independent.
- **The API never returns SQL** to any client — a recursive response assertion enforces
  it. The one exception is `GET /api/v1/query-runs/{id}`, served only to the author of
  the run and to org admins. Keep it that way in new endpoints.
- **Read paths stay read-only** — anything that touches the databases of the customers goes
  through the package `sources`, never through a connection of your own.
- **Tenancy** — rows that belong to an organization are read with `tenant.Query` and stored
  with `tenant.Create`; public ids are ULIDs; a job takes its organization from its own row,
  never from the request.
- **Documented knobs stay documented** — `backend/tests/docs` checks both directions: every
  `MD_*` variable and `mad-dash:*` command named in the README, in `docs/` or in the files to
  install with must exist, and every one that the server has must be documented. A new setting
  is a new row in [docs/configuration.md](docs/configuration.md).

## Pull requests

- Small and focused beats big and mixed. One logical change per PR.
- Behavior changes come with tests (Go and/or Vitest — e2e for user flows).
- User-facing features extend the relevant file in `docs/` and the README feature list.
  The README says "everything below is implemented and covered by tests" — that sentence
  is a promise, so do not add a bullet a test does not back.
- Prefer asserting a *property* over a count. An exact number of routes, files or keys
  is a tripwire for the next person, not a test.
- CI must be green: both suites, lint, style, guardrail scripts, Playwright.
- Breaking API changes (routes, envelope, error codes, widget spec, embed protocol) need
  an issue/discussion first — embed hosts and stored specs depend on them.
- Use clear commit messages (imperative mood; explain *why* in the body when the diff
  doesn't).

## Reporting bugs & proposing features

Use the issue templates. For security problems, **do not open an issue** — see
[SECURITY.md](SECURITY.md).

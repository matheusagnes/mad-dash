# Contributing to mad-dash

Thanks for helping! This is a monorepo: `backend/` (Laravel 13, **PHP 8.4+**) and
`frontend/` (React 19 + Vite + TypeScript strict). Code, comments and docs are in
**English**; UI strings go through i18n (pt-BR, en, es).

The PHP floor is real, not aspirational: the committed `composer.lock` resolves
Symfony 8, which requires `>= 8.4.1`, so `composer install` refuses to run on 8.3.

## Dev setup

```bash
# backend — http://localhost:8000
cd backend
composer install
cp .env.example .env && php artisan key:generate
php -r 'echo "MD_EMBED_SECRET=".bin2hex(random_bytes(32)).PHP_EOL;' >> .env
php artisan migrate
../backend-go/app.sh migrate --force
../backend-go/app.sh db:seed demo          # demo login: demo@mad-dash.dev / mad-dash-demo (needs Go 1.27)
php artisan serve

# frontend — http://localhost:7410 (dev server proxies /api to :8000)
cd ../frontend
npm install
npm run dev
```

`./dev.sh` from the repo root starts both at once instead (studio on `:8300`, API on
`:8301`, and it sets `MD_STUDIO_URL` so *copiar link* hands you a URL that works). The
e2e suite expects the `:8000` / `:7410` pair above.

**One origin, in dev as in production.** The Vite dev server proxies `/api` to
`MD_API_PROXY_TARGET` (default `http://localhost:8000`, which is what a bare `php
artisan serve` gives you). Do **not** set `VITE_API_URL` to point the SPA at another
origin: the public-link router deliberately has no CORS layer, so `/p/{token}` stops
working immediately, and embeds break unless `MD_EMBED_ALLOWED_ORIGINS` is configured.
This has bitten twice — if the studio works but a public link does not, check this
first.

**The Go rewrite.** `backend-go/` is replacing `backend/` route by route
([plan](docs/plans/2026-12-25-laravel-go.md)); PHP is still what ships. `MD_GO_FRONT=1 ./dev.sh` puts it in front of PHP, which keeps answering
everything that is not ported. New features go there; `backend/` only takes fixes. Its
rules are in [`backend-go/AGENTS.md`](backend-go/AGENTS.md). After adding a PHP migration,
run `backend-go/database/record-migrations.sh`: it hands the change to Go and checks that
both create the same database.

For the fuller demo surface (three tabs, a semantic model, a timeline, a verified badge, a
live public link), add `backend-go/app.sh db:seed showcase`.

For the enterprise surface — five tables and ~70k rows of a B2B SaaS warehouse, a
five-tab executive dashboard and a customer portal that shows one customer at a time — add
`backend-go/app.sh db:seed enterprise`. It is the workspace the screenshots in
`docs/screenshots/` are taken on, which is why a test draws every card of it: a screenshot
that cannot be re-taken is a screenshot that rots. It is in English, and the first time it
switches the demo account and its organization to English too.

Run them as often as you like: what is already there stays as it is, and so does a dashboard
of yours with the same name.

Optional: `docker compose -f docker/compose.yml up -d` provides a PostgreSQL app DB
plus MySQL/PostgreSQL/ClickHouse **fixture** databases used by the connector tests.

## Tests

Run both suites before opening a PR:

```bash
# backend
cd backend
php artisan test               # PHPUnit (app DB = sqlite :memory:)
./vendor/bin/pint --test       # code style (CI fails on drift; `pint` fixes)

# backend in Go
cd backend-go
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

End-to-end tests (`frontend/e2e/`) run against a live stack: backend on `:8000`,
migrated and seeded (in `backend/`: `php artisan migrate:fresh --force &&
../backend-go/app.sh migrate --force && ../backend-go/app.sh db:seed demo`). Playwright starts the Vite dev server itself.

Start the isolated E2E backend with `MD_AUTH_PER_MINUTE=60 php artisan serve`:
the suite now includes a real CSV-first registration journey in addition to the
auth tests. Keep the default lower limit on reachable installations. To test on
other local ports, set `PLAYWRIGHT_BASE_URL`, `PLAYWRIGHT_API_URL`, and
`MD_API_PROXY_TARGET` (the latter must point to that same test API). Demo-token
caches are scoped to the API endpoint so separate test stacks cannot share a token.

Ten specs need fictional organizations and restricted users instead of the demo
seed. `npm run test:e2e:isolated` runs them against a backend and Vite server it
starts itself (ports 18773 and 18774), with a SQLite database and storage recreated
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
| `MD_TEST_MYSQL_DSN` / `MD_TEST_PGSQL_DSN` / `MD_TEST_SQLSRV_DSN` (+ `_USER` / `_PASSWORD`) | date bucketing against a real engine (`Semantic/DateBucketTest`) — CI sets the first two |
| `MD_TEST_CLICKHOUSE_URL` | live ClickHouse transport |
| `MD_TEST_BIGQUERY_CREDENTIALS` | live BigQuery transport |
| `MD_TEST_SNOWFLAKE_ACCOUNT` + `MD_TEST_SNOWFLAKE_KEY` | live Snowflake transport |
| `MD_BENCH=1` | `RollupBenchmarkTest` — a 1.2M-row pre-aggregation benchmark. It asserts shape, never a ratio, so it is opt-in rather than a flaky CI gate |
| `ext-zip` | one XLSX attachment assertion that reads the archive back |

Everything else must run everywhere. **Do not add a new skip** to get a suite green;
if a test needs a resource, gate it on an env var and add the row above.

### Memory

`phpunit.xml` sets `memory_limit=1G`. The suite boots the framework per test class and
the render pipeline buffers result sets in memory, so the common 128M `php.ini` default
is not enough — and `php artisan test`'s parallel workers do not inherit a `-d` flag,
which is why it lives in the config file rather than in a command line.

## Code style

- **PHP** — Laravel Pint, default preset. Controller → Service → Model; no Actions/DTO
  layers. Services own behavior; controllers stay thin and speak the
  `{data, meta?}` / `{error: {code, message, details}}` envelope.
- **TypeScript** — ESLint + Prettier (`npm run format`). Feature-folder structure under
  `src/features/`; zustand stores stay small and focused.
- New API error codes go in `App\Support\ErrorCodes`, get a description in the
  `mad-dash:error-codes` command, and regenerate the doc:
  `php artisan mad-dash:error-codes` (a test fails if `docs/api-errors.md` is stale).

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
- **Read paths stay read-only** — anything touching external data sources goes through
  the transports and `QueryRunner`, never a raw PDO of your own.
- **Tenancy** — the `BelongsToOrganization` global scope; public ids are ULIDs; a job
  derives its `TenantContext` from its own row, never from the request.
- **Documented knobs stay documented** — `tests/Feature/DocumentationTest.php` checks
  both directions: every `MD_*` variable and `mad-dash:*` command named in the README or
  in `docs/` must exist, and every `MD_*` variable `config/` reads must be documented
  somewhere. Adding a knob means adding a row to
  [docs/self-hosting.md](docs/self-hosting.md).

## Pull requests

- Small and focused beats big and mixed. One logical change per PR.
- Behavior changes come with tests (PHPUnit and/or Vitest — e2e for user flows).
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

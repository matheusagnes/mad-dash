# mad-dash backend in Laravel for Go

The rewrite of `../backend` (PHP), in progress. Plan and reasons:
`../docs/plans/2026-12-25-laravel-go.md`. PHP is still what ships.

## Rules

- **The API does not change.** The answer of the PHP backend is the specification, down
  to error codes and `{}` against `[]`. `../docs/api-contract.md` and
  `../docs/engine-reference.md` describe the recorded cases to compare with.
- **`engine/` is plain Go.** Nothing below it imports the framework or the
  application; a test fails if it does.
- **The organization comes from the context**, never from a package variable: every
  request shares one process here.
- **Same settings and same database as PHP.** Read the `DB_*` and `MD_*` variables an
  installation already has. PHP owns the schema until the switch.
- A route that is not registered here is answered by PHP through `legacy/`.
- New features start here, not in PHP.

## Layout

- `bootstrap/`: application options and database settings.
- `routes/`: ported API routes (`api.go`) and the way to PHP (`bare.go`).
- `handlers/`, `models/`, `actions/`, `jobs/`, `commands/`: as in the framework's guides.
- `legacy/`: the proxy to PHP. Deleted at the switch.
- `engine/`: SQL, semantic layer, transports, guards, charts.
- `tests/feature/`: tests through HTTP.

## Commands

- `go test -race ./...`, `go vet ./...`, `gofmt -w .`
- `MD_GO_FRONT=1 ../dev.sh`: the whole product, with this server in front of PHP.
- `database/record-migrations.sh`: after a PHP migration changes, record it for Go.
- `./front.sh <port> <php-url>`: only this server, in front of a running PHP.

## Conventions

- Check the installed framework's documentation before using an API. Do not guess from
  Laravel PHP. The `writing-laravel-go-apps` skill finds the right version of it.
- The skills in `.agents/skills/` are the official ones. Where they disagree with the
  rules above, the rules above win.
- Write direct, idiomatic Go. Comments explain a non-obvious why, never what the code does.

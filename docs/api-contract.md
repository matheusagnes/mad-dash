# API contract recording

The feature suite already describes what the API does. This records it: every
request a feature test makes becomes one JSON file that another backend can replay.
It is the safety net for the [rewrite in Laravel Go](plans/2026-12-25-laravel-go.md).

```sh
cd backend
tests/Contract/record.sh          # writes storage/framework/testing/contract
```

The script records, checks coverage and replays the cases against this backend. CI
runs it on every pull request and keeps the result as the `api-contract` artifact.
The cases are generated, not committed.

## A case

`cases/<class>/<test>-<step>.json`:

| Key | Meaning |
|---|---|
| `test`, `step` | where it came from; a test that makes three requests writes three cases |
| `now`, `clockFrozen` | the instant the request ran at. The clock stands still during each request |
| `config` | settings the test changed, in dot notation |
| `databases` | customer SQLite files: path stored in `data_sources` → copy under `databases/` |
| `before` | every row of the application database before the request |
| `cacheKeys` | what was cached. Keys only: a warm cache cannot be reproduced |
| `request` | method, uri, headers, body, form parameters, files (base64) |
| `route`, `actor` | route pattern and signed-in user. No `authorization` header means the test signed the user in directly |
| `response` | status, the headers clients depend on, body |
| `outgoing` | calls to other services, with the answers the test faked |
| `changes` | rows added and removed by the request |

Each step carries the complete state, so cases run in any order and one failure does
not spoil the next. Bodies are kept as text: decoding them would already lose the
difference between `{}` and `[]`.

Encrypted columns use the fixed key set in `record.sh`. All data is fictional.

## Replaying

`backend/tests/Contract/ReplayTest.php` is the reference: load `before`, put the
customer files back, apply `config`, set the clock, answer `outgoing` in order, send
the request, compare. Before comparing, it hides what is generated per request (new
ULIDs, tokens, hashes, durations); identifiers that exist in `before` must match.

About 95% of the cases reproduce exactly. The others depend on something a file
cannot carry: a scripted AI agent, a simulated outage, a route a test registers for
itself, or a warm cache. `replay-*.json` lists each one with the first difference.
Treat those as documentation, and test them by hand in the new backend.

`backend-go/tests/contract` does the same for every route registered in Go, and also
compares headers and `changes`. It only runs the cases PHP itself reproduces.

## Coverage

`tests/Support/contract-coverage.php` fails when a route has no recorded success or
no recorded failure. A route that cannot have one is listed there with the reason.
Adding an endpoint therefore means adding both tests.

# API contract recording

The first backend was in PHP, and its feature tests described what the API does. Every
request that they made became one JSON file, and `backend/tests/contract` sends each one
to the server and compares. It was the safety net of the
[rewrite in Go](plans/2026-12-25-laravel-go.md), and still says when an answer changes.

The files are in `backend/engine/reference/php.tar.gz`. To look at them:
`tar xzf php.tar.gz -C <directory>`. All data in them is fictional, and their keys were made
by the tests. Nothing records any more. A new route has tests of its own, in
`backend/tests/feature`. When an answer should be different from now on, put the case and
the reason in the list `better` of the test. A new route, a field that an answer did not have
and a column that a table did not have are not differences, and need nothing.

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

Encrypted columns use a fixed key, which is in the test.

## Comparing

The test loads `before`, puts the customer files back, applies `config`, sets the clock,
answers `outgoing` in order, sends the request, and compares the answer, the headers and
`changes`. Before comparing, it hides what is generated per request (new ULIDs, tokens,
hashes, durations); identifiers that exist in `before` must match.

PHP reproduced about 95% of the cases from their file alone, and only those are compared. The
others depended on something a file cannot carry: a scripted AI agent, a simulated outage, a
route a test registered for itself, or a warm cache. `replay-*.json` lists each one with the
first difference. They have tests by hand.

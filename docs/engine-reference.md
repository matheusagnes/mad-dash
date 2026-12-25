# Engine reference recording

The engine turns a model and a question into SQL, and rows into charts. This records
what it answers: input and output of its pure functions, for every distinct call the
test suite makes. Together with the [API contract](api-contract.md) it is the safety
net for the [rewrite in Laravel Go](plans/2026-12-25-laravel-go.md).

```sh
cd backend
tests/Contract/record.sh          # writes storage/framework/testing/contract/engine
```

CI runs the same script and keeps the result in the `api-contract` artifact. The
files are generated, not committed.

## Files

One `<Class>.<method>.jsonl` per function, one case per line:

| Key | Meaning |
|---|---|
| `in` | arguments by name, defaults filled in |
| `out` or `error` | the result, or the exception with its code, status, message and details |
| `config` | `mad-dash.*` limits or currency the test changed; absent when none |
| `now` | present with a `timezone`: set the clock to it, because the MySQL fallback uses the zone's offset on the day it runs |
| `engine` | for `ScopedTableCompiler`, the engine it was built for |

Values without a JSON form are tagged: `$dataset` (a model definition, with the
`hash` of the original), `$datasetModel`, `$rowScope`, `$node` (expression tree),
`$float` (`NAN`, `INF`), `$base64`, `$datetime` and `$stringable`. PHP has a single
array type, so an empty map is written `[]`.

`SqlBuilder.engines.jsonl` is the file to start from. It takes each query the suite
builds and compiles it for **all seven engines**, including the ones its test never
used. When all seven refuse a query, the seven errors are the reference.

## Comparing another backend

`Validator.validate.jsonl` is not a recording of the suite: `tests/Contract/validation.php`
asks the validator about many values for every rule the API uses.

`backend-go/engine/reference` reads these files in Go tests. They use the recording of
the last `record.sh` run, or the one in `MD_REFERENCE_DIR`; without a recording they are
skipped, except in CI, where the `backend-go-parity` job uses the one just made.

## How it works

`tests/Contract/engine-bootstrap.php` registers an autoloader ahead of Composer's.
When a class listed in `EngineRecorder::RECORDED` is loaded, each listed method is
wrapped by one that writes the case. Product code and tests are unchanged, and an
ordinary test run does not load any of it.

`tests/Contract/engine-check.php` then calls every function again from the JSON alone
and fails unless every case gives the same result, or when a listed function was
never called. To record another function, add it to the list. It must depend only on
its arguments and on the recorded settings.

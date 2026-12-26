# Engine reference recording

The engine turns a model and a question into SQL, and rows into charts. These are the
answers of the first one, in PHP: input and output of its pure functions, for every distinct
call that its tests made. Together with the [API contract](api-contract.md) they were the
safety net of the [rewrite in Go](plans/2026-12-25-laravel-go.md). They are in the same file
as the ones of the API, and nothing records any more.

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

`Validator.validate.jsonl` does not come from the tests: the validator was asked about many
values for every rule the API uses.

`backend-go/engine/reference` gives these cases to the tests of the engine. Where the engine is
better on purpose, the test has the case and the reason in a list.

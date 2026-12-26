# Writing SQL

A SELECT is for editors, on a connection that they may see. Whoever has
[rules about rows](studio-row-security.md) there writes none, as no rule can be put in a text that
somebody wrote. Nobody else is ever shown SQL: not readers, not an embed, not a public link, not a file.

## What helps to write

- **Format** lays the text out for the dialect of the connection. It is done in the browser.
- **Run what is selected** asks only for that part, with the parameters that it names. The answer is
  only to look at: the analysis keeps the result of the whole text.
- **Write or fix with the assistant** takes words, the text that is there and what the database said
  of it. The answer comes as a comparison, line by line, and goes to the editor only when the person
  accepts it. It has to be one SELECT that only reads, by the same guard of any query, and nobody
  runs it before the person does. The provider gets the names and the types of up to 80 tables, the
  text and the error, and no rows. The error can have a value in it. It uses the key of the person or the one that the
  organization shares, and counts as a question of the month.

```
POST /api/v1/datasources/{ulid}/draft   {"ask": "orders of each month", "sql": "SELECT …", "error": "…"}
```

## The SQL of a question

In [explore](explore.md), **View SQL** shows an editor the statement of the question, and **Convert to
SQL** opens it in the editor as a new analysis, drawn the same way. The question stays as it was.

```
POST /api/v1/widgets/sql   the same body as /widgets/preview
{"sql": "select … where (\"o\".\"region\" = :value_1)", "params": [{"name": "value_1", …}],
 "columns": [{"key": "d0", "label": "Region", …}], "whole": true}
```

- Texts are never in the statement: each one is a parameter, and stays one after the conversion.
- A period such as *this month* becomes the days that it is today.
- `whole` is false when the server does something else with the answer, such as a calculation over
  it or the axes of a pivot table. The SQL is of what comes before that.
- With more than 20 texts there is no conversion, as a card has no more parameters than that.

## Reading models and saved questions

`reads` gives a `:name` to a model or to a saved question of the same connection. The name goes where a
table would:

```json
{"sql": "SELECT m.city, sum(s.revenue) FROM :sales s JOIN :customers m ON m.id = s.customer GROUP BY m.city",
 "reads": [{"name": "sales", "widget": "01JB…"}, {"name": "customers", "model": "01JA…"}]}
```

- The columns are the names of the fields of the model, or of what the question answers with.
- The server writes each one in the statement. Nothing of it is typed by the person, and the names go between the
  quotes of the database.
- The card is closed to whoever may not see one of them, as in [a join](semantic-layer.md#joins-in-a-question), with the
  same reasons. A model that is a SELECT cannot have `reads`.
- A model with a join to a table that has many rows for each of its own gives a row for each match:
  only the metrics of a model count each row once.
- Up to 10 in one SELECT.

## Exploring the result

A SQL analysis that ran and was saved is a source for [explore](explore.md), for joins and for other SQL,
as any saved question. Its columns are the ones of the last run, in `columns` of the spec. One without a
name, as `count(*)`, is not there until it gets one with `AS`. The parameters have their defaults.

## Choosing the table

A parameter of the type `table` lets the reader change the table that is read:

```json
{"sql": "SELECT count(*) FROM :source", "params": [
  {"name": "source", "type": "table", "options": ["orders", "orders_2025"], "default": "orders"}]}
```

Only the names in `options`, which the author wrote, are taken, letter by letter. Any other is
`params.invalid`, whoever sends it: a dashboard filter, an embed or the address of a public link.

## Snippets with names to fill in

Each `:name` of a snippet has a `kind`:

| `kind` | What happens when it is used |
|---|---|
| `value` | becomes a parameter of the analysis, with its `type` |
| `table` | the person chooses a table of the connection, which goes in the text between quotes |
| `column` | the same, with a column of those tables |

`POST /api/v1/snippets/{ulid}/write` takes `dataSourceUlid` and `names`, and gives the `sql` and the `params`
that are left. A name that is not in the schema that the person sees is refused (`name_not_found`).

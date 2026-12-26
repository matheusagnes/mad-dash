# History, owners and the glossary

Three things that say what a number means, who answers for it, and what it was before.

## History

Every time somebody saves a model or a widget, its content is kept as a new version, with
who saved it and when. It is in **History**, at the top of both editors, and only editors
see it.

- A version lists what is different from the one before: for a model, each field, segment,
  metric, table and join that was added, changed or removed. For a widget, the name, the
  question or how it looks.
- Saving without a change is not a version. Moving something to a folder or giving it
  another owner is not one either.
- **The history of one metric** is the history of its model, with only the versions that
  touched it. It opens from the metric, or from its name in the list.
- Everything is kept until the model or the widget is erased from the trash.

**Going back creates a new version**, equal to the one you chose. Nothing after it is lost,
and you can go back again. With the history of one metric open, only that metric goes back,
and the rest of the model stays as it is.

### What asks first

Going back and saving a model in the studio go through the same check, on the server. It asks
again when widgets would lose something or have other numbers:

- a field, a metric or a segment that they use is **removed**;
- it is **calculated in another way**: the aggregation, field, percentile, expression or
  conditions of a metric, the column, expression or type of a field, the conditions of a
  segment. Whatever is made of it counts too: a metric made of a metric, or a field of a field;
- **the rows come from somewhere else**: another SELECT, table, join or parameter. That is one
  notice for the whole model.

A label, a description or a format does not ask, and neither does something new, nor a change
that reaches no widget. The list names the widgets that the person may see, and only counts the
others. A dashboard that is published keeps its numbers until it is published again.

| Endpoint | What it does |
|---|---|
| `GET /api/v1/datasets/{ulid}/versions` | The versions, newest first. `name` keeps the ones that touched a metric, a segment or a field; `page` and `perPage` turn the pages |
| `GET /api/v1/datasets/{ulid}/versions/{version}` | One of them, with its content |
| `POST /api/v1/datasets/{ulid}/versions/{version}/restore` | Goes back. `name` brings only that part; `anyway` accepts what it breaks. Without it the answer is `409 version.breaks`, with `details.consequences` |
| `PATCH /api/v1/datasets/{ulid}` | Saves at once, unless `anyway` is `false`: then it asks in the same way |

Widgets have the same three under `/api/v1/widgets/{ulid}/versions`, without `name`.

Dashboards have a history of their own: one version for each time they are published.

## Owners

A model and a widget may have an owner: the person to ask about it. It starts as the one who
created it, and an editor changes it at the top of the editor, to any member or to nobody.
It gives no permission. In the API it is `owner`, and `ownerUlid` changes it.

## Descriptions

Models, fields, metrics and segments take a description, up to 1,000 characters for the last
three. People read it in the model, and the assistant and the
[agents](mcp.md) receive it with the model.

## Snippets

A piece of SQL that the organization reuses may be in a collection. Whoever sees the collection
sees it, whoever edits the collection changes it, and without one it is of everybody. Taking it to
where more people see it asks for a yes first (`confirmAccess`, see [collections](governance.md)).

## Glossary

**Data › Glossary** says what the words of the organization mean: "active customer", "net
revenue", "churn". Everybody reads it and editors write it. A term has up to 80 characters,
its definition up to 2,000, and there are at most 300 terms. A deleted one goes to the trash.

The assistant of the studio receives the definitions of the words that a message has, and
looks the others up. Agents use the `get_glossary` tool. The definition explains a word: to
make it a rule that numbers follow, create a segment or a metric.

The assistant that visitors use in an embedded or public dashboard does not receive the
glossary, which was written for the people of the organization.

| Endpoint | What it does |
|---|---|
| `GET /api/v1/glossary` | The terms by name. `search` looks in names and definitions |
| `POST /api/v1/glossary` | Creates one, with `name` and `definition` |
| `PATCH`, `DELETE /api/v1/glossary/{ulid}` | Changes it, or moves it to the trash |

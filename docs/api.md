# The public API

Everything that a server may do with an [API key](api-keys.md) is described in OpenAPI 3.1:

- of an installation: `GET /api/v1/openapi.json`, without a key;
- in the repository: [`backend/openapi/openapi.json`](../backend/openapi/openapi.json).

For JavaScript there is a client with types, [`@mad-dash/api`](../packages/mad-dash-api/README.md),
which is installed from the repository for now: it is not on npm yet.
For Zapier, Make and n8n there are [connectors](automation.md). For another language, make one from the description:

```bash
npx openapi-typescript https://your-mad-dash.example.com/api/v1/openapi.json -o mad-dash.d.ts
```

Each operation says two things more: `x-scope` is what a key with [limits](api-keys.md#limits-of-a-key)
needs, and `x-role` the smallest role that may do it. The routes for people only, such as the
ones about passwords and members, are not there, because no key opens them. Embeds and public
links have [routes of their own](embedding.md).

Answers are `{"data": …}`, with `meta` when there is something to say about the answer itself,
such as the page of a list. Errors are `{"error": {"code", "message", "details"}}`, and
[the codes](api-errors.md) do not change.

## A report, ready to send

A file is made in the queue, with the access of the key: its role, its groups and its
[row rules](studio-row-security.md). Only the key that asked for it takes it. A key that only
reads may ask.

```bash
KEY="Authorization: Bearer $MAD_DASH_API_KEY"
API=https://your-mad-dash.example.com/api/v1

# A table or a report, in pdf, xlsx, csv, html, ods, rtf, xls or json.
curl -s "$API/widgets/$WIDGET/exports" -H "$KEY" -H 'Content-Type: application/json' \
  -d '{"format": "pdf", "locale": "en"}'
# A whole dashboard, in pdf or xlsx, with the values of its filters.
curl -s "$API/dashboards/$DASHBOARD/exports" -H "$KEY" -H 'Content-Type: application/json' \
  -d '{"format": "pdf", "locale": "en", "filters": {"region": "north"}}'

# Both answer 202 with the ulid of the file. When its status is ready, take it.
curl -s "$API/exports/$FILE" -H "$KEY"
curl -sOJ "$API/exports/$FILE/file" -H "$KEY"
```

In place of asking again and again, wait for the [webhook](webhooks.md) `file.ready`, whose
`subject.url` is where the file is. A file is there for the time of `MD_EXPORT_HOURS`. Asking for
the same one while it waits gives the same file.

## The accounts of the customers of another system

A system may ask its customers to connect their ads, shops and social networks, and read the
rows of all of them in the same way: see [the accounts API](accounts-api.md).

## For who changes the API

The description is made of the source: the rules of each field come from `input.F`, the shape of
each answer from the type given to `api.OK`, and the text from the comment of the handler. CI
fails when it is not the one of the source. Write it again with:

```bash
cd backend && go test ./tests/openapi -update
```

A new route needs a scope in `backend/access/scopes.go`, or a test fails.

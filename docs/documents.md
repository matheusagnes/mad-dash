# Documents

A document is a text with cards in it, one under the other: a report that people read from the
top, with charts that are as new as the data. In **Dashboards**, choose **Document** when you
create one.

## It is a dashboard

A document is a dashboard with another form. Everything that dashboards have works the same way,
with the same rules:

- it has a draft and published versions, and readers only see what was published;
- it is in a collection, may be of a customer, and goes to the trash;
- it has filters, a public link, an embed, a PDF, subscriptions and a theme;
- it is in the [files of the content](content-as-code.md), in [packages](solution-packages.md) and
  in [templates](templates.md).

So a document is also in every list that has dashboards: the home page, the search, the
favorites, the trash, the counts of use, the API, the tools of agents, the page that an
organization opens first and [TV mode](tv-mode.md). There is no other rule for any of them. Only
the list of dashboards has a filter, by type. In the API it is `?form=document` or
`?form=dashboard`.

The form is chosen when it is created, and does not change.

What is different:

| | Dashboard | Document |
| --- | --- | --- |
| Place of each thing | a grid of 12 columns, with tabs | one column, in order |
| Characters in a text | 4,000 | 20,000 |
| Things in it | 60 | 300, of them 60 cards |
| PDF | wide pages | upright pages, with larger letters |

## Writing

Texts are Markdown. Point between two blocks to add another one there: a text, a card, a new
question, a callout, a picture or a link. A block moves with its handle, with the arrows of the
keyboard, and changes its height by its lower edge.

HTML in a text is shown as it was written, and never becomes part of the page.

## Numbers inside of a sentence

**Insert number** puts the number of a saved question in the text, also in the texts of a
dashboard:

```
We sold {{sales.s1.total}}, {{sales.s1.change.percent}} more than in the month before.
```

Choose the question, and then a ready sentence or only one number. The sentences that show are
the ones that fit the answer: the total, the average, the largest and the smallest with their
names, the first and the last of a period, how much changed, the parts of the total.

The number is never written in the document. It is counted when somebody reads:

- with the filters of the document. In the settings of a filter, the questions of the texts are
  in the list with the cards;
- with what that person may read. A member with [rules about rows](studio-row-security.md) gets
  the numbers of their rows, and somebody who may not open the question gets `—`;
- from the published version, for whoever reads what was published.

The page receives only the numbers that its texts name, already written in the language of the
reader. The rest of the answer stays in the server, and the question cannot be drawn, summed up
or downloaded through the document, its link or its embed. To show all of it, put the card in
the document too.

A text that names a question that is gone cannot be published: the error is
`layout.unknown_figure`.

### In the layout

`figures` gives each question the key that the texts use:

```json
{
  "form": "document",
  "tabs": [],
  "items": [
    { "kind": "text", "id": "t1", "variant": "text", "text": "We sold {{sales.s1.total}}.", "h": 1 },
    { "widget": "01j…", "h": 5 }
  ],
  "figures": [
    { "key": "sales", "widget": "01j…",
      "bindings": { "place": { "target": "field", "field": "region", "op": "=" } } }
  ]
}
```

- `GET /api/v1/widgets/{ulid}/figures` lists the numbers of a question, with their names.
- `GET /api/v1/dashboards/{ulid}/figures` gives the ones that the texts of a dashboard name.
  It takes `filters`, as JSON, and `locale`. `failed` says why a question has no numbers.

There may be 40 questions. A key without a point is a [filter](dashboard-filters.md), and one
with a point is a number.

## Comments

People [comment](comments.md) on a document as on a dashboard, also on one of its texts.

## With an assistant

An [agent](mcp.md) creates a document with `create_dashboard` and `form: "document"`, reads the
names of the numbers with `list_figures` and writes with `update_dashboard`. What it writes is a
draft. The assistant of the studio asks a person before it publishes.

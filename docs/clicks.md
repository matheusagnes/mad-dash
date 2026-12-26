# Clicking on a number

A click on a bar, a point of a line, a slice, a cell of a table or of a pivot, a map region or
a big number opens a menu about that number:

| | |
|---|---|
| **Filter the dashboard by this value** | when a filter of the dashboard is bound to the field. A month becomes all of its days |
| **See the records** | the rows of the model that the number was made of |
| **Break down by…** | the same number by another field |
| **See by month** (or quarter, week, day) | the same number in shorter periods |
| **Compare with the rest by…** | this value against everything else in the card, as shares of each total |
| **X-ray of this point** | the fields where this value differs the most from the rest |
| **Open in Explore** | the question of the card, with the filters of the dashboard, in [Explore](explore.md) |

Each step can be clicked again, up to eight times. The way back is above the card: **Start**
and each step until here. It ends when a filter changes, because the point may not be there any
more, and it is not saved with the dashboard or sent in a subscription or a PDF.

The button **Explore the numbers of this card** opens the same menu for a point chosen from a
list. It is the way with a keyboard, and the way in a card whose click does something else.

## Records add up to the number

The rows of a sum add up to the number that was clicked: the filters of the metric, of the card
and of the dashboard, the rules for rows and the joins are the same. For a metric calculated from others, and
for one that the database cannot trace back to rows, there are no records, and the menu does
not offer them. When the number came from a [copy](caching.md) and the records from the
source, they differ by what changed since then.

Whoever opens records is in the [audit trail](audit.md), with the card and the dashboard.

## What the author chooses

In **Interactions**, in the editor of a model or pivot card:

- **Go down level by level**: a click goes straight to the next field of a list, such as
  country, state, city. The rest of the menu stays on the button of the card.
- **Click on each column**: in a table, one column may filter, open a dashboard or an address,
  while the others do what the card does.
- **Break down by** and **Fields of the records**: what the menu offers. Without a choice,
  members get the text and date fields of the model that they may read.
- **For who sees it by a public link or an embed**: see below.

A card written in SQL has its own [clicks](analysis-editor.md), and none of this menu: nobody
knows which rows its numbers came from. Scatter, radar, stages, list, trend, progress and gauge
have no points to click either.

The same goes for a question [in steps](explore.md), or with columns or numbers written in it.
What the last step answers with is made by the question, and not by the model, so nobody can
tell which records are behind it. Such a card is saved without levels and without a menu.

## Visitors

In a public link or an embed a click goes down the levels of the card, when the author made
them. The menu is empty until the author marks what it may have: filter, records, break down,
shorter periods. Then only the fields that the author wrote down
are there, and never the ones that would be guessed for a member. A locked filter, a hidden
column and the rules for rows hold for every step, also for a request written by hand. Comparing
with the rest, the X-ray and Explore are for members with access to the model.

An embed token with [`drill`](embedding.md#clicks-and-questions-of-the-viewer) opens the whole menu,
comparison too, in the cards whose rows its locked values choose. The X-ray and Explore stay with the
members.

## API

`points=1` in a render asks for `meta.points`, with what can be opened, and for the keys of
each point in `k`: `"@0"` is the value of the first group, `"@1"` of the second, and `"#"` the
metric. The clicks go in the `path` of `reading`:

```http
GET /api/v1/widgets/{widget}/render?points=1&reading={"path":[
  {"at":{"@0":"SP"},"by":{"field":"city"}},
  {"at":{"@0":"Campinas","#":"revenue"},"records":"revenue"}]}
```

Each one has `at` and one of `by` (a field, with a `bucket` for a date), `records` (a metric) or
`rest`. `GET /api/v1/widgets/{widget}/question` with the same parameters gives the question to
open in Explore. In the spec of a card:

```json
{"display": {
  "drill": {"enabled": true, "mode": "levels", "levels": ["state", "city"],
    "columns": {"revenue": {"mode": "url", "emit": [{"from": "state"}],
      "target": {"urlTemplate": "https://example.com/{{state}}"}}}},
  "points": {"by": ["product", {"field": "day", "bucket": "month"}],
    "records": ["day", "customer", "total"], "outside": ["records", "by"]}}}
```

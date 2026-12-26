# Dashboard layout

`update_dashboard` REPLACES this document. Read the one there is with `get_dashboard`,
edit it and send it whole. To only add a widget, pass `addWidgetUlid` and let the server
place it.

```json
{
  "tabs": [{ "id": "sales", "title": "Sales", "icon": "shopping-cart" }],
  "items": [
    { "kind": "text", "id": "t1", "variant": "heading", "text": "By country",
      "x": 0, "y": 0, "w": 12, "h": 1, "tabId": "sales" },
    { "widget": "<ulid>", "x": 0, "y": 1, "w": 6, "h": 4, "tabId": "sales" }
  ]
}
```

## Grid

12 columns. `x` goes from 0 to 11, `w` from 1 to 12, `h` from 1 to 40, and `y` starts at 0.
Cards move up when there is room, so a gap in `y` does no harm. A good size for a chart is
`w: 6, h: 4`; for a number, `w: 3, h: 3`; for a heading, `w: 12, h: 1`. A widget is on a
dashboard only once.

## Tabs

`tabs: []` is a dashboard without a bar of tabs, which is right for a simple one. An item
without `tabId` is in the first tab. `icon` is one of: {{.Icons}}.

## Notes: `kind: "text"`

- `variant: "text"`: a box with Markdown.
- `variant: "heading"`: a small title with a line. Use it to separate rows of cards.
- `variant: "callout"`: a band, with `tone` (info, pos, warn or neg) and maybe a `title`.
- `variant: "link"`: a card to click on, with a `title`, and either `dashboard` (the ULID of
  another one) or `url` (an address with https). The `text` is what it says below.
- `variant: "image"`: a `picture` that a person sent in the studio. You cannot send one: keep
  its ULID. The `text` says what is in it, and `dashboard` or `url` may be where it leads.
- `variant: "sheet"`: a small spreadsheet, with a `title` and
  `sheet: {"columns": [{"label": "Branch"}, {"label": "Goal", "format": {"kind": "currency", "currency": "BRL"}}],
  "rows": [["South", 1000], ["Total", "=SUM(B1:B1)"]]}`. The format is number, currency or percent,
  with `decimals`; 0.1 is written as 10%. The first row is 1 and the names of the columns are not
  a row. A formula has + - * / ^ & %, comparisons, and {{.Formulas}}. It only reads cells of its own
  sheet: for numbers of the data make a widget. The `block` in the answers has the results, and is
  ignored when you send it.
- `variant: "live"`: public numbers that come from who publishes them, with a `title` and
  `live: {"quotes": [{{.Quotes}}]}`, some of these, or `live: {"city": "3550308"}` for the
  weather in a municipality of Brazil, by its number at IBGE.

`{{"{{"}}key{{"}}"}}` in a text, in a title too, becomes the value of the filter with that key.
In a `url` too, after the site: `https://example.com/orders?state={{"{{"}}state{{"}}"}}`.

## Style of one card: `items[].style`

`{accent, variant, spark, columns, hideTitle, hideEmpty}` changes how the widget looks in this
place only. With `hideEmpty` the card is not there while its answer has no rows. A row of five numbers gets five colors this way, without five copies of the widget.

## Filters: `filters`

`[{key, label, type, multiple?, options?, optionsSource?, default?, required?, group?, in?,
session?, place?}]`, with type one of:
{{.FilterTypes}}. The value of a date_range is a period like `last-30-days` (the others are
in the reference `widget-spec`), or two dates as in `2026-01-01..2026-01-31`. A filter gives its value to the param with its name in each widget. To
say something else for one card:
`items[].bindings: {<key>: {target: "field"|"param"|"ignore", field?, param?, op?}}`.

`optionsSource: {dataset, field, limit?, by?}` reads the options of a select from a field of a
model. In `by`, `{"<key of another filter>": "<field of that model>"}` leaves only the ones that
go with the value of the other filter, as the cities of a state.

A `period` changes by what the charts group their dates: `day`, `week`, `month`, `quarter` or
`year`, or fewer in `options`. It reaches every widget of a model that groups by one of them. A
SELECT gets the word in a param, for example in `date_trunc(:period, sold_at)`.

A `location` is a select of places, and `place` says of what: `country`, `state`, `city` or
`postal`. An `id` is typed, whole: a number or a code, or several with `multiple`.

`group` is a name that some filters go under. `in` puts a filter inside of an item, by the `id`
of a note or the ULID of a widget. `session: true` keeps what was chosen for the other
dashboards with a filter of the same key that also has it. `filterBar` in the layout is `side`
for a drawer, `floating` for a button that stays in sight, or nothing for a bar over the cards.

With `manualFilters: true` in the layout nothing changes until the reader presses a button.

## Limits

{{.MaxItems}} items, {{.MaxTabs}} tabs, {{.MaxFilters}} filters, and {{.MaxNote}} characters in a note. A sheet has {{.MaxColumns}} columns and
{{.MaxRows}} rows, and a dashboard has {{.MaxSheets}} of them.

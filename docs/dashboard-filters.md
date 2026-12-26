# Dashboard filters

In the dashboard filter manager, add a filter and select a dataset field or a
query parameter in each card's binding column. A Country filter can narrow a
revenue table and a pivot without editing their queries. For SQL widgets, select
a declared parameter, such as `country_code`; the filter itself can still be named
`country`. Choose Ignore for cards that should not receive the dashboard binding.

Field bindings work with model and pivot widgets. With no explicit operator, a
single value uses equality, multiple values use `in`, and a date range uses its
start/end bounds. Calendar ranges include the entire last day on datetime fields.
Either date boundary can be empty. The semantic compiler validates field names,
types, operators and sizes. Explicit parameter bindings must name a parameter the
widget or its SQL dataset declares; parameter values retain their declared types.
Invalid or required missing values fail visibly instead of silently returning all
rows. Parameter bindings do not rewrite arbitrary SQL or add a missing predicate.

Dashboard defaults apply when no selection is supplied, including scheduled
renders. An explicit empty value clears an optional default for the current
reading; resetting reading filters restores defaults. If no dashboard default or
selection exists, the widget's own parameter default continues to apply. Table and
pivot drill actions, fullscreen views and dashboard export lookups use the same
filter selections.

## Periods that move with the calendar

A date filter keeps a rule, not dates: `last-30-days` is stored as it is written and
becomes days when somebody reads. The days are the ones of the organization, whose time
zone is in its settings (UTC when it has none), so everybody in it sees the same thirty
days, and so do a public link, an embed, a subscription and an alert.

| Text | Days |
| --- | --- |
| `today`, `yesterday`, `tomorrow` | one |
| `this-month` | the whole month, also what is still to come |
| `month-to-date` | from the first of the month until today |
| `last-30-days`, `last-3-months` | complete ones, before the current: not today, not this month |
| `last-3-months-with-current` | three counting this one, until today |
| `next-2-weeks`, `next-2-weeks-with-current` | the same, forward |
| `last-30-days-from-7-days-ago` | as it would be read seven days ago |

Units are `day`, `week`, `month`, `quarter` and `year`. Weeks begin on Monday. A month
without the day that a rule asks for gives its last one: a month before March 31st is the
end of February. Last month is `last-1-month`.

A `date_range` filter takes one of these texts or two ends, as in
`2026-01-01..2026-01-31`. Either end may be empty, or be a rule too: `2026-01-01..today`.
Where only one day fits, as in a `date` filter, a period is its first day.

The same texts work in the filters of an analysis, of a model's metric and of a question
of the explorer. `=` means every day of the period, `>=` from its first day and `<=` until
its last. A list of days and "different from" accept only the rules that are one day.

### In SQL

Declare a parameter of type `date_range` and use its two ends. A parameter called `when`
fills `:when_from` and `:when_to`:

```sql
SELECT sum(total) FROM orders WHERE created_at BETWEEN :when_from AND :when_to
```

The query receives dates, always as bound values, and the last day is a date without a
time: over a column that has one, write `< date(:when_to, '+1 day')` or what your database
has for it. An end that is empty is `NULL`. The computed days are part of the cache key,
so yesterday's answer is never read as today's. The date picker in
`frontend/src/shared/period` shows the days with the same test cases as the server.

#### A condition on a column

A parameter with a **column** is the whole condition, and not only its value:

```sql
SELECT status, sum(total) FROM orders o WHERE :when AND :status GROUP BY 1
```

With `when` as a `date_range` on the column `o.created_at`, `:when` becomes the days of the
period with the last one included, whatever the hours in the column. Say that the column
**has hours, in UTC** for its days to begin at midnight in the time zone of the organization.
A text compares with `=`, `!=`, `contains`, `starts_with` or `ends_with`, and a number or a date
with `=`, `!=`, `>`, `>=`, `<` or `<=`. Without a value the condition is always true, so
nothing else has to be written for the filter to be optional.

The column is part of the query, so only a name fits there, with its table and its schema if
it needs them: `created_at`, `o.created_at`, `"Created At"`. Whoever only sees the
analysis is not told which one it is.

#### Several values

A parameter that **takes several values** goes between parentheses, as in
`WHERE state IN (:states)`, or has a column and needs none. A filter with several choices sends
all of them, and a value with a comma does not fit in such a filter, because the comma
separates them. In a filter of one value it is part of the value. A list has up to 200 values.

An editor who makes a dashboard filter of a parameter gets its options, its default and
whether it is required and takes several values.

#### Optional pieces

What is between `[[` and `]]` is only part of the query when every `:name` in it has a value:

```sql
SELECT sum(total) FROM orders WHERE status = 'paid' [[AND state IN (:states)]] [[AND total >= :least]]
```

One piece cannot be inside another. Both the whole query and the one without any piece have to
be a single statement that only reads, or it is not saved.

**Do not put in an optional piece, or in a condition on a column, the parameter that keeps the
rows of your customers apart, unless it is Required.** Without a value, both let every row in.

Values are always bound, in every kind of parameter: no text that somebody types, chooses or
puts in a link becomes part of the SQL.

## Options that depend on other filters

The options of a select can be fixed, or the values of a field of a model. In the second
case the author can say which other filters leave fewer of them, and the field that each
one is about:

```json
{ "key": "city", "label": "City", "type": "select",
  "optionsSource": { "dataset": "01…", "field": "city", "limit": 100, "by": { "state": "state" } } }
```

With SP chosen in the State filter, City only offers cities of SP. When the state changes, a city
that is no longer an option goes away together with it, so each card is asked for once.

```text
GET /api/v1/dashboards/{dashboard}/filters/city/options?filters={"state":"SP"}&search=san
```

The answer has `values`, and `truncated` when there are more than the limit; `search` finds
the others. The options are read with the access of who asks, with the
rules for rows and the limits of any other question. Embeds and public links have the same
route under their own prefix. There a filter only says that it has options (`choices`), and
never the model or the field they are read from; a locked filter gives none.

A visitor only gets values of rows that count in some card, and none when the filter reaches no
card. When every card that City reaches is
saved with `state = SP`, cities of other states are not in the list, also for who asks the
route directly. This is worked out from the cards made with the same model as the options. A card
of SQL, or of another model, does not say which rows it reads: when a filter reaches only
cards like these, visitors get all the values of the field, so choose one that they may
know, or write the options. Filters on metrics, as in "more than 5 orders", are not
considered.

## Places and codes

A `location` filter is about a country, a state, a city or a postal code (`place`). It works like
a select, with fixed options or the ones of a model, and shows `SP` as São Paulo and `BR` as
Brasil. The value that goes to the query is the one in the data. The names of states are the
Brazilian ones; another code stays as it is. The PDF writes countries by their code.

An `id` filter looks for the whole code, and has no options. With **Multiple** it takes a list
pasted from a spreadsheet: lines, spaces, commas and semicolons separate the codes.

## Where the filters are

`filterBar`, in the layout, puts the filters in a drawer at the side (`side`) or behind a button
that stays in sight while the page scrolls (`floating`). Without it they are in a bar over the
cards. `group` is a name that some of them are shown under.

`in` takes a filter out of the bar and puts it inside of a card, or of a text or a title, by the
ULID of the widget or the id of the note. It still changes every card that it reaches. When the
card is gone the filter goes back to the bar. A card with a filter in it does not hide without
results, or nobody could undo the filter. Where a filter is changes nothing about who may
change it: one that is locked shows its value and no control.

## The same choice in several dashboards

With `session`, the choice goes along to the other dashboards that have a filter with the same
key which is also marked. It stays in the tab of the browser, for that person in that
organization, until the tab is closed, and never goes to the server by itself. A value that is
not an option in the next dashboard is left out. This is only in the studio: a visitor of an
embed or of a public link has one dashboard.

## A dashboard set up by its address

```text
/dashboards/{dashboard}?state=SP&city=Santos,Campinas&tab=Stores&theme=dark
/p/{token}?state=SP&tab=Stores
```

Each filter is a parameter with its key, `tab` is the title or the id of a tab, and `theme` is
`light` or `dark`. A filter whose key is one of the names that the page uses, such as `tab`, goes
in `filters`, as JSON. **Copy link with the filters**, in the menu of a dashboard, writes the
address of what is on the screen. The filters come in this order: the address, what was chosen in
another dashboard, what the person left the last time and the default of the author. Opening an
address is not remembered as a choice.

The page leaves out a filter that the dashboard does not have, a value that is not one of the
fixed options, and every locked filter. The server checks all of that again. In an embed, the
filters and the theme come from the page around it.

## Applying with a button, and coming back

**Apply the filters with a button**, in the filter manager, is for dashboards with slow
cards (`manualFilters` in the layout). The person changes as many filters as they want, and
the cards are asked for once.

The studio opens a dashboard with the filters that the person left in it the last time, and
**Back to default** forgets them. A click on a chart is not remembered, and a link that
brings its own filters wins. Nothing is remembered for visitors of public links and embeds.

## Dates by day, week or month

A filter of the type `period` changes how the charts group their dates. Its options are
some of `day`, `week`, `month`, `quarter` and `year`, and without a choice each chart stays as
it was saved. It reaches every model or pivot card that is grouped by one of these periods,
without a binding; a binding to a field picks one of the dates, and Ignore leaves a card
alone. A card without such a date does not change. In SQL, bind it to a parameter and write
what each value means:

```sql
SELECT date_trunc(:by, created_at) AS period, sum(total) FROM orders GROUP BY 1
```

Give the parameter a default, for whoever chooses nothing.

## The value of a filter in a text

In a text card, `{{state}}` is the current value of the filter with that key, as the
filter bar shows it. It is always plain text: what somebody types in a filter cannot become
formatting, a link or HTML. A mark that is no filter stays as it was written.

The address of a link card or of a picture takes marks too, after the site:
`https://erp.example/orders?state={{state}}`. The value is escaped, so it is always one piece of the
address, and a mark in the name of the site is refused. It works in embeds, public links and the
PDF.

## Cards that hide without results

With **Hide without results**, in the style of a card, readers do not see it while its query
has no rows, and the cards below go up. It comes back by itself when there are some. While it
loads it stays as it was, and an error always shows. A number without groups always has a
row, so it does not hide. The editor shows every card.

## API and version contract

The render endpoints accept `filters`, a JSON object keyed by dashboard filter
names. Both of these bindings accept the same input, `{"country":"BR"}`:

```json
{"country":{"target":"field","field":"country"}}
```

```json
{"country":{"target":"param","param":"country_code"}}
```

```text
GET /api/v1/widgets/{widget}/render?dash={dashboard}&filters={"country":"BR"}
```

URL-encode JSON when building a URL. Existing `params` inputs remain supported for
SQL parameter destination names. The maps are separate: the client cannot choose a
field expression or a new destination through `filters`. When both maps address
the same bound parameter, the dashboard filter value takes precedence; credential
locks take precedence over both. Contradictory locks or equally authoritative
filter assignments to one SQL parameter return `params.invalid` rather than
silently choosing the last value.

Bindings, defaults, widget specs and dataset definitions come from the same
resolved document:

- Studio readers use the published version.
- Editors requesting `mode=draft` use the draft; viewers cannot opt into it.
- Embeds use the token's resolved version; public links use the published version.
- Scheduled delivery and embedded-assistant reads use their frozen document.

The server resolves parameter destinations before compilation, routing and cache
lookup. Resolved parameter values participate in the existing cache key. Field
conditions enter the transient spec hash before semantic compilation and rollup
selection. Saved specs and snapshots remain unchanged. Legacy comparison names
(`eq`, `ne`/`neq`, `gt`, `gte`, `lt`, `lte`) remain supported for field bindings.

## External scopes

Embed `allow` may authorize a dashboard key or its mapped parameter destination.
Locked `params` may fix either name. Locks propagate to other filters sharing that
same SQL parameter, and conflicting fixed values fail. A field filter remains a
separate destination from an unrelated SQL parameter with the same name.

The bootstrap metadata follows those resolved destinations. Pinned or non-adjustable
filters are read-only. Chips show the effective fixed value or applicable default;
when different cards have distinct fixed values, the chip says **Defined per chart**.
Table/pivot drill controls are omitted when their emitted keys have no adjustable
destination. A token renewal reloads this metadata, clears previous cards and the
fullscreen view, and drops selections that are no longer adjustable. Late results
and errors from the preceding credential are ignored.

Public visitors can address only the published filters and their bound SQL
parameter destinations. An unrelated declared SQL parameter stays inaccessible,
even if its name happens to match a remapped dashboard key. A direct parameter
lock is still enforced wherever the widget declares and uses that parameter;
Ignore skips the dashboard binding and does not remove that existing restriction.
Every relevant card must have its corresponding field binding or query condition
for a credential to restrict its data.

## Verification

`backend/engine/dashboard/resolve_test.go` and the recorded answers cover real
SQL/model/pivot results, canonical and legacy inputs, defaults, optional clearing, published/draft resolution, cache
separation, required values, calendar ranges, aliases, locked destinations and
public parameter isolation, shared targets, conflicts, separate field/SQL namespaces and fixed-value metadata. Existing assistant
isolation tests run through the same resolver. Materialization/rollup cases compare
filtered results against source queries.

The keyboard browser journey runs both field bindings and remapped parameters
through Studio, public pages and embeds. It renews credentials in the same iframe
and verifies real rows plus removal/restoration of keyboard actions. Separate
frontend tests cover cache identity, explicit clearing, default serialization,
read-only labels and late responses.

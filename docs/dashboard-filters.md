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
read-only labels, late responses and PDF export behavior.

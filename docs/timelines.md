# Timelines & events

> "Revenue dropped on the 14th" is a finding. "Revenue dropped on the 14th, and here is
> the release marker on the 14th" is an answer.

A **timeline** is a named, colored collection of dated notes. An **event** is one of
those notes: a deploy, a price change, a campaign, an outage. Every time chart in the
product draws the events that fall inside the range it is showing, as a vertical marker
with a label and a hover/tap card.

Nothing has to be configured for this to work. A dashboard with no setup shows every
timeline that applies to it, and an organization that has never created a timeline pays
**zero** for the feature — not one extra query per render (see
[Performance](#performance)).

---

## The objects

### Timeline

| Field | Meaning |
| --- | --- |
| `name` | What the reader sees in the card caption and in the picker. |
| `description` | Optional. What belongs on this timeline. |
| `icon` | One of `flag` `rocket` `alert` `star` `bell` `cart` `wrench` `calendar`. |
| `color` | `var(--c-1)…var(--c-6)` (preferred — dark mode follows) or a hex value. |
| `archived` | Kept, never drawn. Different from deleted (see [Trash](#trash)). |
| scope | `org` (the default), or attached to one dashboard, or to one dataset. |

A timeline that is about a dashboard or a model is as private as it is: whoever may not
open the dashboard, or may not know of the connection of the model, does not see the
timeline or its events, and whoever only reads it cannot write on its timeline. While the
dashboard or the model is in the trash, its timelines are out of sight too.

**Scope lives on the timeline, not on the individual event**, because the unit a
dashboard turns on and off is a timeline:

* **organization-wide** — every temporal chart in the organization;
* **dashboard** — only that dashboard's charts;
* **dataset** — only charts reading that model, on any dashboard (including a standalone
  render of one of those widgets).

### Event

| Field | Meaning |
| --- | --- |
| `title` | The marker's label and the card's heading. |
| `at` | `YYYY-MM-DD` (all day) or `YYYY-MM-DDTHH:MM`, read in the **organization timezone**. |
| `description` | Optional. The context that explains the number. |
| `icon` / `color` | Per-event overrides; absent means "inherit the timeline". |
| `number` | Optional. The number of a card, or of a goal that ended, [as it was then](#numbers). |

An event with a time is a moment, stored in **UTC** and shown on the clock of the
organization. One without a time is a **date**: "14 de agosto" is on the 14 August bucket
in every timezone, and stays there when the organization changes its own. The API gives its
`at` as `YYYY-MM-DD`, and `atUtc` is null, because a date is not a moment.

---

## Where events are drawn

Any block whose x-axis is **temporal**: `line`, `area`, `bar`, `bars`, `combo` and the
`trend` sparkline. All three channels render them — the studio, the embed iframe and the
`/p/{token}` public link.

### "Temporal" is decided on the labels, not on the column type

A frozen embed render, a SQL widget and a semantic model all arrive at the renderer as
strings, so the axis is accepted only when **every** label parses as a date **and** the
labels ascend strictly. Two consequences, both deliberate:

* a chart of product names is never annotated;
* a date chart **ordered by value** is never annotated either — putting a "deploy"
  marker between two unordered days would be a lie drawn confidently.

A **horizontal** bar chart is excluded: its category axis is vertical, so a "vertical
marker at a date" would cross the wrong axis.

### Bucket math

Label *i* covers `[t_i, t_i+1)`; the last label is as wide as the step before it, counted
in months when the labels are months. The
boundary rule is therefore unambiguous:

* an event stamped **exactly** at a bucket's start belongs to that bucket;
* an event at the chart's right edge is **outside** the range;
* nothing ever lands in two buckets.

### Density guard

The server sends every event in range (capped by `MD_TIMELINES_MAX_EVENTS_PER_BLOCK`,
default 60); the **client** decides how many to draw, because that depends on how wide
the card actually is — the same payload feeds a 190px KPI tile on a phone and a
full-width chart on a 27" display.

1. Events sharing a bucket collapse into **one** marker whose card lists all of them
   (three deploys on the same day are one day on the axis).
2. If the distinct buckets still exceed the budget — `floor(width / 90)`, clamped to
   `[2, 12]` — the first `budget - 1` markers stay as they are and the rest merge into a
   single **"+8 eventos"** marker, positioned at the first bucket it swallowed, with the
   whole list in its card.

Keeping the *head* (rather than "the most important" markers) is what makes the result
stable: the same chart resized twice never reshuffles which events are individually
visible.

---

## Published dashboards show the events that exist NOW

This is the one place the feature deliberately breaks the frozen-snapshot rule, and it
does so **explicitly**:

> A published dashboard renders frozen numbers and **live commentary**.

Events are commentary *about* the data, not data. Freezing them would mean an event
added at 09:00 only appears once every widget's cache TTL happens to expire — and that a
release marker could never be added to explain a chart somebody already published.
Concretely:

* annotations are attached **after** the render result cache, never stored in it (the
  cached numbers come back untouched, with today's markers beside them);
* a widget's **data payload is byte-identical** with and without events — they are never
  a series and never a data point;
* the per-dashboard timeline selection (`dashboards.timelines_json`) is a **live
  setting**, like the refresh interval, and is **not part of the version snapshot** — so
  ticking a timeline on or off never churns the version diff and never makes a published
  dashboard look "changed".

---

## Authoring

### From a chart — ten seconds

Click a point on any temporal chart in a dashboard: the event form opens with **the date
of that bucket already filled in**. Type a title, press Enter. There is also a
`calendar-plus` button in the cell's hover toolbar (same dialog, the chart's last bucket
pre-filled) so the flow is discoverable without a click-and-see.

A click that resolves a **drill-down** still drills — the event flow only claims clicks
the chart had nothing else to do with.

The form also asks which number of the card goes with the event. A card that shows a number and not
a chart has a button for that too, **Mark this number**, with the date of today.

### Numbers

An event can keep a number of a card: `label`, `value`, its format and the filters that the card had.
The server reads it from the card when the event is made, so nobody types one, and it stays as it was
when the card changes. An event can lose its number, and cannot get another.

* Whoever marks it sees the card and reads **all** of its rows: the number is for others to read too.
* Whoever does not see the card, or reads only part of its rows, has the event **without the
  number**, in the lists, in the charts and through MCP. What somebody wrote in the title is always there. The events that [goals](#the-end-of-a-goal) write are another matter.
* The charts of an embed and of a public link show events without their numbers. A
  [link to the timeline](#a-public-link) can show them.
* When the card belongs to a [customer](customers.md), the event is of that customer: the others, and
  whoever does not work for it, have no event at all. A timeline about something of a customer takes
  no number of another.
* Once the card is in the trash, the number is out of sight until it comes back.

### The end of a goal

A [goal](goals.md) can say in a timeline how each month and each year ended: an event on the last day,
"Goal met" or "Goal missed", with the number and what was wanted. Choose the timeline in the form of the goal. It is
written on the next morning, from 8:00 on the clock of the organization, with what the person who chose
the timeline reads. If it cannot be read, it is tried again for a week. Days end without an event, because there would
be one for each day.

The title tells the result, so the whole event is only for whoever may know the number: who sees the
model of the goal and reads **all** of its rows. For the others there is no such event, in the lists, in their
counts, in the charts, through MCP or in a [link](#a-public-link) without numbers, even when somebody took
the number out of it or wrote another title. The charts of an embed and of a public link never have it. It is
out of sight while the goal is in the trash, and goes away with it.

### The management screen

`/timelines` lists timelines, each expandable into its events (fetched only when
the row is opened). From the row: add an event, import a CSV, edit, **archive** and
delete. The events of a timeline are never fetched for a collapsed row.

Archiving and deleting are different decisions and the copy says so: archiving keeps the
history and stops drawing it; deleting sends the timeline **and its events** to the
trash.

### CSV import

Paste (or drop) a CSV with a date column and a title column. The import is deliberately
forgiving about **shape** and strict about **content**:

* the delimiter is sniffed (`,` or `;` — European exports use the latter);
* header names are matched in the languages of the studio: `date/data/fecha/when/quando/quand/at/timestamp`,
  `title/titulo/titre/name/nome/nom/event/evento/evenement`, `description/descricao/descripcion/notes/notas`;
* `YYYY-MM-DD`, `YYYY-MM-DD HH:MM[:SS]`, the `T` variants and `dd/mm/yyyy` are read;
  anything else, and a day that does not exist, is **reported with its line number**, never guessed (`strtotime` would
  happily read "13/08/2026" as a US date and put the marker four months away);
* a row that cannot be read is a **result** of the import (`skipped[]`), not a failure of
  the request. Only a file with no usable columns — or one over
  `MD_TIMELINES_IMPORT_MAX_ROWS` — is refused, with `timeline.import_invalid`.

### Per-dashboard toggle

The **Eventos** button next to a dashboard's title chooses which timelines annotate its
charts. It renders **nothing at all** until the organization has at least one applicable
timeline — a fresh install must not grow an empty control for a feature nobody uses.

`timelines_json` on the dashboard is `null` by default ("every timeline that applies", so
a new dashboard needs no setup); deselecting one materializes the explicit list, and an
**empty list** means "no markers on this dashboard". Re-selecting everything returns the
value to `null`, so the dashboard keeps picking up new timelines automatically.

---

## A public link

**Share** in the row of a timeline makes an address, `/p/timeline/{token}`, that shows its events to
anybody, without an account. It is the same as [the one of a dashboard](public-links.md): a password, a
last day, the count of the visits, and ending it for good. It has what happens from then on too, up to the last 1000 events.

* The numbers of the events are shown only when **Show the numbers** is on. Who turns it on has to
  see all of them, and a number of data with [rules about rows](studio-row-security.md) is never shown.
* There is one link for each customer, and one for nobody in particular. The one of a customer has the
  general events and the ones with its numbers. The other one has only the general events.
* It closes when the timeline has something of a customer that was not there when the link was saved,
  and opens again when somebody saves it. It opens nothing while the timeline is archived or in the
  trash, or while what it is about is.
* Whoever may write on the timeline may share it.

## In another site

The other part of **Share** puts a timeline inside of your own product, as an
[embedded dashboard](embedding.md): the server of your site asks for a short token, and the browser gives it
to the iframe.

```html
<script src="https://your-mad-dash.example.com/embed.js" async></script>
<mad-dash timeline="01J8…" token-url="/analytics/token"></mad-dash>
```

The element sends `{"timeline": "01J8…"}` to `token-url`, and your server answers what it got from
`POST /api/v1/timelines/{ulid}/embed/token`, with a key that has the scope `sharing`:

| Field | Meaning |
|---|---|
| `customerUlid` | The customer that it is for: the general events and the ones with its numbers. Without it, only the general ones. The page cannot change it |
| `numbers` | `false` (default). `true`: the events show their numbers. Whoever asks has to see all of them |
| `ttl`, `subject`, `theme` | As in [the token of a dashboard](embedding.md#1-mint-a-token-server-side) |

A timeline has no filters. So `params` and `allow` with something in them are refused with
`422 validation.failed`: a site that thinks that it locked a customer would show the events of all.

* The token opens that timeline and nothing else, and the one of a dashboard opens no timeline.
* The sites in **Share › Embed**, or `PUT /api/v1/timelines/{ulid}/embed/sites`, are the ones that may show it.
  Without any, they are the ones of [the installation](embedding.md#3-allow-your-site).
* It stops when the timeline is archived or in the trash, when what it is about is, and when it gets something of
  another customer. Then a key of the API gets no other token until a person makes one in the studio.
* `DELETE /api/v1/embed-tokens/{jti}` ends one at once, and `GET /api/v1/embed-tokens?timeline=` lists the ones that work.

---

## The block payload

Annotations ride **inside the block**, so no client ever queries for them separately:

```jsonc
{
  "type": "line",
  "xLabels": ["2026-08-12", "2026-08-13", "2026-08-14"],
  "series": [ /* … unchanged … */ ],

  "events": [
    {
      "id": "01k2…",                    // timeline event ulid
      "x": 1,                            // index into xLabels / categories
      "title": "v4.2 no ar",
      "description": "Migração do checkout",
      "date": "2026-08-13T00:00:00",     // LOCAL reading, always a full datetime
      "allDay": true,
      "color": "var(--c-2)",
      "icon": "rocket",
      "timeline": "Releases",
      "number": { "label": "Orders", "value": 91 } // only for who sees what it came from
    }
  ],
  "eventsDropped": 0                     // omitted when zero
}
```

Notes on the shape:

* `x` is resolved **server-side**. Only the backend knows the organization timezone and
  the truncation the SQL dialect applied; matching dates to labels on the client would
  mean re-implementing date bucketing in three channels and getting the DST edge wrong in
  all of them.
* `date` is always a **full** local datetime, never a bare `YYYY-MM-DD`: JavaScript's
  `new Date('2026-08-14')` parses as UTC midnight and would render the previous day in
  every negative-offset timezone. `allDay` is what decides whether a time is *shown*.
* the key is `events` (flat, like every other block field) rather than `annotations`,
  which a `stages` block already uses for its between-step captions.
* an event missing an id, a title or a usable `x` is **dropped** by the runtime
  validator rather than defaulted — a marker at bucket 0 that belonged at bucket 9 is
  worse than no marker.

Rendering goes through the existing ECharts option builder: one `markLine` on the first
series of the chart (never one per series), anchored on the bucket **label** rather than
its index — on a category axis a number would be read as a category named "3".

---

## Performance

| Situation | Cost |
| --- | --- |
| Organization has never created a timeline | **0 queries.** `organizations.timelines_epoch` is `null`, and the row was read to know who is calling. |
| The chart has no axis of dates | 0 queries. |
| Any other chart | 1 query, for the events between its first and last date, and 1 for their timelines. Its series share them. |

Every timeline or event write bumps `organizations.timelines_epoch`. Nothing keeps the
events, so there is nothing to forget after a change.

---

## Trash

Both objects go to the trash like everything else
(`timeline`, `event`; restore requires **editor**, the same role deleting them does).

* Deleting a timeline soft-deletes **its events with it**, rather than cascading them
  away — so a mis-click does not cost a year of release history. Restoring brings back
  exactly the events that went to the trash *in that sweep*; an event deleted on its own
  last week stays deleted and is restorable on its own.
* An event whose timeline is still in the trash cannot be restored alone
  (`trash.restore_blocked`) — restore the timeline first.
* The trash row for a timeline says how many events came along with it.

---

## API

```
GET    /api/v1/timelines                      list (?search, ?archived, ?scope, ?page)
POST   /api/v1/timelines                      create                       editor+
GET    /api/v1/timelines/{ulid}               show
PATCH  /api/v1/timelines/{ulid}               update / archive             editor+
DELETE /api/v1/timelines/{ulid}               soft delete (with events)    editor+

GET    /api/v1/timelines/events               list (?timeline=)
POST   /api/v1/timelines/{ulid}/events        create                       editor+
PATCH  /api/v1/timelines/events/{ulid}        update                       editor+
DELETE /api/v1/timelines/events/{ulid}        soft delete                  editor+
POST   /api/v1/timelines/{ulid}/import        CSV bulk import              editor+

GET    /api/v1/timelines/{ulid}/links         the links                    editor+
POST   /api/v1/timelines/{ulid}/links/public  make one, or change it       editor+
DELETE /api/v1/timelines/{ulid}/links/public  end it (?customerUlid=)      editor+

POST   /api/v1/timelines/{ulid}/embed/token   a token for another site     editor+
GET    /api/v1/timelines/{ulid}/embed/sites   the sites that may show it   editor+
PUT    /api/v1/timelines/{ulid}/embed/sites   change them                  editor+
```

An event is created with the number of a card by sending `widget`, its `ulid`. `dashboard` reads the
card with the filters of a dashboard, `metric` says which number when there are many, `point` is the label of
a point of the chart (the last one of a chart over time, without it), and `params`, `filters` and
`customerUlid` are the ones of reading a card. `PATCH` with `"widget": null` takes the number out.

The link takes `password`, `lastDay`, `numbers` and `customerUlid`. The page of the visitors uses
`GET /api/public/v1/timelines/{token}`, and `/unlock` and `/visits` as the ones of a dashboard. With a
key of the API, the links need the scope `sharing`, and marking a number needs `widgets:read` too.

Reading is open to every member who may open what the timeline is about: a viewer sees the markers on a dashboard, so hiding the
list that explains them would only make them unexplainable. Writing is editor+, the same
bar as building the widget the marker lands on — annotating a chart is authoring, not
administration.

---

## Configuration

| Env | Default | What it bounds |
| --- | --- | --- |
| `MD_TIMELINES_MAX_EVENTS_PER_BLOCK` | `60` | Events one block's payload may carry; the surplus is reported as `eventsDropped`. |
| `MD_TIMELINES_IMPORT_MAX_ROWS` | `500` | Rows one CSV import may carry. |

There is no feature switch, because there is nothing to switch off: an organization with
no timelines already pays nothing.

# Charts, colors, goals and formats

Everything on this page is chosen in the **Visual** tab of the [editor](analysis-editor.md),
kept in `display.style` of the widget, and **drawn by the server**: which cell is red, where a
goal is and which numbers a trend line has are the same in the studio, in an embedded dashboard,
in a public link and for an agent. The browser only paints them. The keys that an agent or a
script writes are in [`widget-spec.md`](../backend/tools/reference/widget-spec.md), which is also
the MCP resource.

The charts of emails and of Slack messages are drawn with these colors too, always on white.

The files with the rows of a table have the column of the goal and the numbers as they are written on
the screen, and no colors: a file is for working with the numbers.

## Which chart needs what

| Chart | Groups | Numbers | |
|---|---|---|---|
| Pie | 1 | 1 | |
| Waterfall | 1 | 1 | what adds, what takes away, and the total at the end |
| Heat map | 2 | 1 | a color for each pair |
| Calendar | 1 date | 1 | a square for each day |
| Map of Brazil | 1 | 1 | the state by its abbreviation, name or code of the IBGE, or the [municipality](#maps) |
| Radar | 1 | 1 or more | |
| Treemap, Sunburst | 1 to 4 | 1 | from the largest group to the smallest |
| Flow | 2 | 1 | from the first group to the second |
| Distribution | 1 to 4 | 1 | the quartiles of the rows of each group, by the first one |
| Timeline | a name and two dates | 0 | one more text gives the colors |

A chart says under it what it had to leave out, with a count and some examples: a name that is
not a state, a row without a date, a negative slice of a pie. In a heat map and in a map, a place
**without a number is not a zero**: it stays without a color, and the legend says so.

Charts with more than 45 dates get a slider to look closer at a part of them.

### Maps

A map has the states of Brazil unless **What the map shows** says something else:

| Region | How a place is found |
|---|---|
| states of Brazil | `SP`, `São Paulo` or `35` |
| municipalities of a state | `Campinas`, `Campinas - SP`, `campinas/sp`, or the number of the IBGE, with seven digits or without the last one |
| microregions of a state, or of the whole country | the name, with or without the state after it, or the number of the IBGE |
| countries of the world | the name in Portuguese, English, Spanish or French, or its ISO code of two or three letters |
| a [map of the organization](#maps-of-the-organization) | the name that is in its file |

Rows of a place that is not on the map are counted under the chart, with some of their names. A
place without a row is not zero: it has a dashed line. The buttons on a corner come closer, and then
the map moves by dragging, or with the arrows of the keyboard.

The outlines of Brazil are the public ones of the IBGE, and the ones of the world come from Natural
Earth, which is in the public domain. This installation has them (`GET /api/public/v1/places/{region}`),
and only who opens such a map loads the ones of its region. In a PDF, where nobody can point at a
place, the twelve largest are written under the map. There is no map of the municipalities of the
whole country, where most of them would be smaller than a dot.

A click that breaks a map by another field stays on a map when there is one inside of the place: the
country goes to its states, and a state or a microregion to the municipalities of its state. When fewer
than half of the names are there, as for a field that is not a place, the answer is a bar chart.

### Points on a map

**Points on a map** has a pin for each row, larger with its number. A row says where it is with:

- two columns in degrees, whose names begin with `lat` and `lng` (or `lon`); or
- one with a postal code of Brazil (`cep`, `postal` or `zip`), when the installation has a table of
  them. Nothing is asked from a service outside.

The first other text is the name of the point, and the first other number is its size. Points go on
Brazil, or on the world when one of them is out of Brazil, or on the region that the author chose. Rows
without a place, and points out of the region, are counted under the chart. A map has the 2,000 points
with the largest numbers.

With **squares** (`style.cells`, from 10 to 100 across) the points that are close become one, with the sum
of their numbers, or how many they are.

A table of postal codes is a CSV file with a code, a latitude and a longitude in each line, in
[`MD_POSTAL_CODES`](configuration.md). A code that is not in the file is where the others with the same
first five digits are.

### Maps of the organization

An editor may send a GeoJSON file, of up to 5 MB and 1,500 places, with sales areas or neighborhoods.
The points must be in longitude and latitude (WGS 84). Only the outlines and one property, with the
names, are kept, and the drawing has up to 400 KB. Two outlines with the same name are one place. Everyone
in the organization can use the map in a card, and who opens the card, a link or a PDF receives its
drawing. The map goes along in [packages](solution-packages.md), in [templates](templates.md) and in the
[files of the content](content-as-code.md). A map that goes to the trash leaves its cards with a message until it comes back. The outlines
are not drawn or changed here: that is for a program of maps.

## Colors by rule

In a table, a pivot, a scorecard and a trend. Each one is about a column:

- **A rule** colors what follows it: less than 20, between two numbers, empty, containing a text.
  It may compare with another column. The first rule that fits wins.
- **The size of the number** (table and pivot) goes from little to a lot, or from bad to good around
  a neutral point.
- **A bar in the cell** (table and pivot) goes from zero, to both sides when there are negatives.

The last two are about all the rows of a table, and not about the ones of a page, so a number looks
the same on every page.

A color never comes alone. A rule has a sign and the words of what it means, which screen readers
say too, and texts keep a contrast of at least 4.5 over it with the palettes of the product, in the
light and in the dark mode.

## Goals and trend lines

A goal is a fixed number, or a metric of the same question, which is then a line and not one more
series. The axis always has room for it. In a scorecard and in a trend it shows under the number;
in a gauge and in a progress bar it is the end; and **a table gets a column with how much of the
goal each row reached**.

A goal may also be **the number of another card**, for up to five goals of a chart: a scorecard, of which it is the first number, or a
gauge. It works in a query in SQL too, so the target may be in another database. Each person gets the
number that they see in that card, with the filters of the dashboard when it is on the same one, and
no goal when they may not see it. In a public link and in an embed the other card has to be on the
published dashboard. So does one that was made only for a dashboard. A card of a
[customer](customers.md) only takes numbers of cards of the same customer, or of its dashboard. When it is erased, or shows no number, the chart stays without that goal and
says so. A [solution package](solution-packages.md) leaves these goals out.

What a number is read against comes from the same places:

| | A number | A column | Another card | A part of the goal |
|---|---|---|---|---|
| **Goal** of a chart, a scorecard, a gauge, a progress bar or a table | yes | yes | yes | |
| **Bands** of a gauge | yes | yes | yes | yes: 70% of its end |
| **Rule of color** | yes | yes | yes | |

In the definition of the card, a band is `{"upTo": 20, "tone": "neg"}`, or has `share`, `col` or `card` in
place of `upTo`, and a rule has `card` in place of `value`. A card reads at most five others for all of them.

A limit that the reader may not see, or that is not there, is left out, and the card says so without naming
it. The other bands go with it, and so do the other rules of the same column: the next one would take
its place, with the color of something else. A gauge without its goal shows its number.

A goal may also be one [of the organization](goals.md), which has a value for each month, year or
day.

### A number made with other cards

A scorecard may show one number that is **worked out with the ones of up to ten other cards**: what two
networks spent together, or revenue divided by spend. In the preferences of the card, *Calculation with
other cards* takes the cards and a formula, in the same language as a metric made of others. In the
definition of the card it is in the style:

```json
{ "mix": { "formula": "revenue / spend", "cards": { "spend": "01J…" }, "label": "Return" } }
```

`revenue` is a metric (or a column) of the card itself. Every other card is drawn for whoever is
reading, with the filters of the dashboard, and the number is the one that this reader sees there.

- The numbers of the other cards are written under the result, so it says what is in it.
- One that cannot be read, or that the reader does not see, is an empty number: the result is empty
  too, and the card says how many are missing. `coalesce(spend, 0)` goes on without it, and the notice
  stays. An alert does not trust a result with something missing.
- A division by zero has no result.
- Numbers in two currencies make no result, and the card says which currencies they are.
- In a public link and in an embed the other cards have to be on the same dashboard.
- A calculation reads no other calculation, takes no goals and is in no closed report.

A trend line is the straight line closest to the points, by least squares. Over a stack it is the
one of the sum.

A fixed goal, the color of a fixed limit and a fixed end of an axis are for the period that the
author grouped by. When a [filter of a dashboard](dashboard-filters.md) changes it, the ones of a
sum, a count, a minimum or a maximum are left out, and a notice says it: what is good for a month
is too much for a week. The ones of an average or of a percentage stay, and so does zero. A goal
that is a metric is asked again for the new period, which fits every one of them.

## A series for each value of a group

Grouped bars, lines, areas and radars take a second group: revenue by month and country draws one
line for each country. Dates and days of the week go along the axis, whichever group comes first.
In an analysis of a query, the second column under **Dimensions** is the one that makes the
series.

A pair with nothing in it leaves a gap, and the rows without a value are in the series **—**. With
several metrics there is one series for each value and metric. The chart shows at most 50 of them,
the largest, and says how many were left out. A click filters by the label, which every series
has.

## One chart for each series

With **One chart for each series** (`display.style.panels`), bars by series, lines, areas and combined
charts become one small chart for each series, each with its own scale and the same labels or dates, so a small
series is not flat beside a large one. There are at most 12. Goals, trend lines and stacks are not drawn there.

## Columns only in the tooltip

`display.style.tooltip` lists up to 8 numbers of the answer that appear only when somebody points at the
chart, such as the margin beside the revenue. They have no bar, no legend and no place in the PDF. The
[column rules](studio-row-security.md) hold for them as for any other.

## A list by a template

`display.style.template` writes each item of a list in Markdown, with the columns of the answer between
`{{` and `}}`, and `{{#}}` for its place: `**{{#}}.** {{customer}} sold {{revenue}}`. A value is always
plain text, also when it has marks of Markdown or HTML in it.

## One series per year

In a line or in grouped bars over time, **One series per year** puts January next to January. It
works by day, week (ISO 8601), month and quarter, and the filter of the question has to reach more
than one year. A goal taken from another metric is left out of it, because each label then has one
goal for each year. A click on such a chart filters nothing: a month of all the years is not a
period.

## Axes and stacks

Titles, first and last number, how many marks, whether it begins at zero, and the scale. A
logarithm has no zero and no negatives: with one of them in the answer the chart goes back to the
ordinary scale and says so. The scale of a **power** measures the square root: it also gives more
room to the small numbers, and takes zeros and negatives. Neither goes with a stack, whose heights would
not add up.
**Stacked to 100%** shows what part of each label every series is, and the parts of each label add
up to 100.

## Formats

One for the widget, and one for each column over it. Besides number, currency and percent:

- **duration**, of a number in milliseconds, seconds, minutes, hours or days: 5400 seconds are
  `1 h 30 min`.
- **date**, in nine styles. Without a choice, months, quarters and years are written as such.
- a text **before** and **after** the number, of up to 12 characters, and a **multiplier**: 0.01 for
  an amount kept in cents.

A field and a metric of a model may have them for every widget at once: see
[semantic types](semantic-layer.md#semantic-types).

## The colors of the organization

**Settings › Preferences › Chart colors** has up to six colors, which take the place of the first
ones of the product in the studio, in embedded dashboards and in public links. Only owners and
admins change them (`PATCH /api/v1/organizations/current` with `palette`, a list of `#rrggbb`, or
`null` for the ones of the product). The screen warns about a color that is hard to see over the
light or over the dark background. When the page of a customer sends an accent
(`host:init.theme.accent`), it stays the first color of the charts there. A
[theme](brand-and-themes.md#themes) with colors of its own for the charts comes before these.

## What visitors are not told

A color, a goal or a percentage of a goal may come from a column that the widget does not show.
Somebody with a public link or an embedded dashboard gets the color and its words, and never the
name nor the value of that column. The line of a goal is drawn to be read, so its numbers do show;
its name is the one that the author wrote, or just "Goal".

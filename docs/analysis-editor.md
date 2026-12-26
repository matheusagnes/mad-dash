# Editing and reading analyses

Start an analysis from Home or the analysis library. The default opens a fresh
visual question; SQL, semantic-model and pivot builders remain available through
the creation chooser. Guided questions provide overall metrics, time trends and
top-ten comparisons with explicit field selection and a calculation review. See
[exploration](explore.md#guided-questions) for the question workflow and its limits.

## SQL and model editors

The result occupies the main area. A task inspector groups configuration into:

- **Data:** column mapping and the source schema for SQL, or dimensions, metrics,
  filters and the field catalog for semantic models. Model fields still support
  drag and drop as well as click/keyboard addition.
- **Visual:** title, unit, number formatting and compact display first. Expand
  **More visualization options** for the existing chart-specific controls, colors,
  legends and row limit.
- **Interactions:** [what a click opens](clicks.md) and, for SQL analyses, named query parameters.

Switching inspector tabs retains edits in the builder store. Save, undo/redo and
the unsaved-navigation confirmation retain their existing behavior. **Changes
saved** means that the analysis configuration was saved; it does not describe the
age of the underlying data or publish a dashboard.

The visualization picker initially presents up to four named choices. Choices
come from the current field mapping and the existing compatibility rules. An
uncommon saved choice remains visible. **Show all visualizations** opens the full
gallery; unavailable choices retain an explanation. Arrow keys, Home and End move
among compatible choices without changing their reading order.

On narrow screens the result and inspector stack.

When a parameter is required and has no default value, the result asks for one to see the
analysis with (**Value of account for the preview**). It stays on the screen, and is not saved
with the analysis: on a dashboard, the value comes from a filter.

What each chart needs, colors by rule, goals, trend lines, axes and formats are in
[charts](charts.md).

### Automatic category colors

With automatic colors, a category keeps the same palette slot when rows are
reordered, filtered or displayed in another card. Single-series bars, donuts and
funnels use the category label. Lines, areas, grouped bars and combo charts use
the series name. Scatter plots with a category color column use its value.
The shared renderer applies the rule in Studio, embedded dashboards and public
readers; the selected theme supplies the actual color for each slot.

The mapping is deterministic over the exact UTF-8 label using six existing
categorical tokens. When two labels of one chart ask for the same slot, one of
them takes the next that is free, so up to six are told apart, and with more no
two neighbors are alike. That one label may then have another color in a card
that does not have both, so legends, labels and values remain necessary. Renaming a category or translating a series name may
change its slot; this is not a semantic identity or a guarantee of unique colors.

Explicit per-series/per-point colors and authored `style.colors` palettes keep
their existing precedence and positional behavior. They can intentionally differ
between cards. Status tones, stage shade ladders and continuous heatmap scales
retain their own meaning. Automatic colors in existing charts may change once
on upgrade; versioned render cache keys prevent old positional results from
persisting alongside new ones. No saved chart specification is rewritten.

The [browser verification](../frontend/e2e/category-colors.spec.ts) checks real
SVG fills for reordered sellers and a one-seller subset in all three channels.

## Pivot editing

Pivot tables use the same Data / Visual / Interactions inspector. Data contains
model selection, the searchable field catalog and filters. Visual explains each
total/subtotal switch, including why subtotals require multiple row fields and why
an average total need not equal the sum of visible cells. Interactions retains the
existing drill configuration. Preferences survive task-tab changes and use the
ordinary saved specification and undo/redo history.

Rows, Columns and Values stay above the result. On phones these zones stack, and
the inspector comes first so model selection does not require scrolling past an
empty result. Each zone has a specifically named Add action. Each field's action
menu offers Move up/down, Move to another zone, and Remove. Incompatible and full
zones explain why a move is unavailable. Moving between axes retains date grouping;
moving a numeric field between values and axes uses the same rules as dragging.
Named metrics stay in Values. Date grouping uses a keyboard-selectable list with
an explicit Original dates choice.

After a move, focus follows the field's action button in its new position; its
accessible name includes zone and position. After removal, focus returns to Add in
the source zone. Dragging remains available. These changes cover pivot operations,
not every editor or dashboard drag surface.

Grand totals remain visible when row-total columns are off: the shared pivot
renderer adds a separately labeled total row for each measure. Tabular reading and
exports retain overall totals even when row/column totals are off, with empty cells
for omitted totals. All displayed totals come from the server; the client does not
sum visible values to reconstruct averages or other non-additive measures.

## Keyboard data actions

Interactive table rows and pivot values/subtotals contain buttons for their existing
configured actions. They preserve native table structure and independent URL/email
links. On a dashboard, the configured action can filter or navigate. In Explore,
selecting a result focuses Filter by this / See detail / Cancel. Escape or Cancel
returns to the source; choosing an action moves focus to the result area. Totals and
tables without a handler stay noninteractive. See [accessibility](accessibility.md)
for coverage and remaining focus/assistive-technology checks.

## Reader definitions, source notes and units

In the SQL/model editor's **Visual** inspector, expand **Explique esta análise**
to describe the calculation and relevant exclusions, and the source readers
should know. Pivot Visual preferences expose the same fields. These optional
texts are stored in `spec.display.style.readerNotes.definition` (up to 2,000
characters) and `.source` (up to 300). They follow ordinary save/undo behavior.
The editor explicitly explains that readers of embeds and public links also see
them. They are plain text; no HTML or Markdown is executed.

**Sobre esta análise** is available in the saved analysis reader, dashboard
**Informações dos dados** dialog, Studio fullscreen and embedded/public
fullscreen. It shows the author's definition and source note, plus the formats
actually carried by the rendered block. Multi-measure charts, KPIs, table columns
and pivots keep separate unit/format entries. A currency format names its ISO code;
formatting does not convert currency or validate a business formula. Missing
definitions, source notes and units are stated explicitly rather than inferred
from names such as `revenue_usd`.

The three render endpoints append only the allowlisted reader texts to
`meta.readerNotes` after the result cache. Dashboard renders read them from the
same resolved spec as the calculation: published readers retain published notes
when a draft is edited. Re-publish to deliver new text with the new calculation.
These notes do not automatically expose connection names, file paths, schema,
credentials or SQL, and do not override ordinary resource access. Source notes
are author declarations, not independently verified lineage; existing analyses
need their authors to document the meaning where absent.

The [compiled browser journey](../frontend/e2e/reader-info.spec.ts) saves notes
through the editor, opens the reader on desktop/phone, and checks published text
in embed/public readers after a draft-only edit. Automated accessibility checks
cover the new section at two viewport sizes, not the entire application.

## Reading a saved analysis

What each person can do to a table or a pivot while reading it is in [Tables and pivots](tables.md).

`/widgets/{ulid}` reads a saved analysis through the existing render endpoint.
It shows its name, description, safe parameter metadata, a refresh action and a
result table when the block has a tabular representation. Filters are applied on
form submission, not on every keystroke. An unsuccessful refresh shows an error
instead of presenting the previous result as successful.

A viewer enters this reader from the analysis library. An existing edit link
redirects to the reader when the API omits the authoring specification. The
reader does not need that specification. Editors and administrators can return
to editing from the reader.

## Saved configuration and data age

The editor summary, saved-analysis reader and dashboard fullscreen view show
timestamps from render metadata:

| Label | Meaning |
|---|---|
| Result calculated at | `generatedAt`: when this render result was produced |
| Data copy from | `materializedAt`: when the materialized data copy was produced, when present |
| Cached result | The response reused a cached result; calculation time remains the original timestamp |
| Changes saved | The analysis configuration has no unsaved changes |

A card tells only how old a copy is (**Data from 08:50**, or the day when it is not from today),
after its title, and leaves that out when there is no room for both. That a pre-aggregation
answered, and which one, is in **Data information**.

Timestamps use the interface locale and browser timezone. Missing or invalid
timestamps are omitted. A recent calculation can still read an older materialized
copy. Neither timestamp asserts that the source system has received all of its
latest transactions. Dashboard publication/version information keeps its separate
meaning: which saved layout and filters readers see.

## Dashboard reading

The reading header prioritizes refreshing results and sharing. Delivery settings,
embedding, Excel/PDF exports and version history use the same keyboard-accessible
menu on desktop and mobile. Editors retain an edit link, which goes to that menu on a phone; viewers retain refresh,
exports and history without write controls. Titles allow two lines, with favorite
and verification controls beside them; publication metadata occupies a separate
line. **Layout published on** identifies the saved layout date, not data age.

**Refresh results** invalidates this dashboard's reading render queries. Active
results refetch with their current filter parameters; inactive tab/filter variants
become stale for their next use. It does not refresh draft renders or another
dashboard. It follows existing server cache/materialization rules, so it is not a
promise to bypass cache or reload the source database. Existing automatic refresh
uses the same scope. The refresh button reports activity and prevents repeated
clicks while results are loading.

On a phone the cards come one after the other. Numbers and texts are as tall as what they say,
and the others keep the height of the layout. Public links and embeds do the same.

**Full screen** leaves only the dashboard, without menus or filters, for a wall or a
meeting. There the person chooses how often it refreshes, and whether its tabs change by
themselves every 10 seconds to 5 minutes. Both are for that visit only. Esc, or **Exit**,
goes back. The filters stay as they were chosen before. Public links and embeds do not have
it: the page around them decides their size.

A **link** card opens another dashboard or an `https` address. Those who may not see the
dashboard get a card that says so, without its name or address, and visitors of public
links and embeds do not get the card at all. Whoever may edit the dashboard finds in the
draft what its author wrote, even about a dashboard that they cannot open: without it, saving
would erase the link.

Each loaded analysis offers **Data information**, as a labeled menu action on touch
and a clock action on hover/keyboard. The dialog shows calculation/copy timestamps
and cached-result status from the render response. It identifies missing timestamps
and a failed subsequent refresh. It does not infer source ingestion freshness from
a query timestamp. Download actions explicitly describe their scope as loaded
results; other tabs that have never loaded are not silently presented as included.

## Arranging dashboard cards

In edit mode, **Position and size** is available on analysis and text cards. It
opens labeled position/dimension fields, full/half/third-width presets, one-step
movement buttons and **Place at the bottom**. The diagram previews the proposed
position alongside the other cards on the active tab. The form supports keyboard
operation and touch action menus. Cancel leaves the draft unchanged; **Apply to
draft** enters the ordinary autosave flow. Closing returns focus to the card.

Positions start at 1 on a 12-column original layout; dimensions use whole grid
units, with height from 1 to 40 rows. Changes must fit within the columns and avoid
other cards on the same tab. Errors keep the form values, explain the problem and
receive focus. A changed editing session or a card moved since opening requires
reopening the form. Other cards, tabs, text, bindings and styles stay unchanged.

Authored empty space is preserved in both editing and reading. Dragging and resizing
remain available on the full desktop grid; occupied space blocks a new placement
instead of pushing existing cards away. New analyses use available space beside
the last row when possible, or start below existing cards. Legacy overlapping
placements are not automatically repaired.

Phone/tablet layouts continue to reflow for reading. The form edits the original
layout even on a phone; the explanatory text and miniature show that layout, while
the page remains adapted to its current width. Derived responsive positions never
replace the saved original coordinates.

### Ready sections, tabs and width

**Text → Ready section** adds a group of places that already fit together: main numbers, a
summary with a chart, a chart with details, two side by side, or a grid. Choose the card of
each place, and a title if you want one. The section goes at the end of the tab, and then its
cards are like any others.

A tab can be [duplicated](governance.md#copies-of-dashboards-and-tabs), and the position dialog
of a card takes it to another tab with its filters.

**Full width** makes the dashboard as wide as the screen. Without it, the dashboard is never
wider than a page (1152 pixels) and stays in the middle. It is part of the layout
(`"width": "fixed"` when it is off), so it is published with a version and is the same in the
studio, on a public link and in an embed.

## Saving a dashboard draft

Changes autosave after 700 ms. The status distinguishes saving, pending changes,
confirmed saves and failed saves. A failed save keeps the current work open and
shows a focused error with a retry action. An older saved time is never presented
as confirmation of pending edits.

**Done** and **Save and leave** wait for server acknowledgement, including edits
made while an earlier request was running. **Publish** saves first and does not
create a version if that save fails. **Discard** waits behind earlier writes,
restores the entry snapshot on the server and leaves only after acknowledgement.
A failed restoration keeps both the current work and its backup available for retry.

Complete-document writes from this browser are serialized per dashboard, including
across editor remounts. Old editing/authentication sessions cannot write queued work
or apply late responses to a new draft. This is not a server lock between different
browsers or simultaneous authors; that collaboration boundary remains open.

In-app navigation offers staying, saving and leaving, or explicitly leaving without
saving. The last choice drops pending local work; requests already sent may have
reached the server. Reload/close requests trigger the browser's standard unsaved-work
warning when supported. Draft recovery is in memory, not an offline/disk backup:
closing or reloading after a failed save can lose those edits. Session termination
clears private drafts as described in [browser session isolation](session-isolation.md).

## Role-aware actions

The API remains the permission authority. The following interface actions now
follow its existing organization-role boundaries:

| Surface | Viewer | Editor | Admin / owner |
|---|---|---|---|
| Analysis library | Read, favorite, filter | Create, edit, move, delete | Same as editor |
| Dashboard library | Read, favorite, filter | Create, edit, move | Also delete |
| Collection filters | Select collections | Also create/rename | Also delete |
| Dashboard view | Read, filter, export, inspect history | Also edit, configure timelines, sharing and delivery | Same as editor |
| Version history | Read and compare | Also restore as a new version | Same as editor |
| Fullscreen result | Read and export | Also configure alerts | Same as editor |

Creation keyboard shortcuts and empty-state creation prompts follow these same
library boundaries. A viewer opening a dashboard edit URL returns to the reader
before the draft editor mounts. Connection/model management and other existing
screens remain part of the broader role-action audit; this table does not introduce
group permissions or Studio row-level policies.

## Verification

Component tests cover preserved edits across inspector tasks, progressive options,
named choices and keyboard movement, safe reader parameters, viewer redirects and
role-aware library/history controls. Browser tests edit and save real SQL/model
analyses against a seeded backend, reopen their rendered results and check phone
containment. A separate viewer journey verifies omitted authoring specifications
and actual readable results. Freshness tests distinguish result and copy timestamps.

These checks establish behavior, not a comparative usability result. A complete
accessibility audit and observed task comparison remain in the
[delivery tracker](product-execution.md).

Dashboard controls can also [filter dataset fields directly](dashboard-filters.md), including table and pivot drill actions, without declaring widget parameters.

## Expanded analysis reading

**Expand** opens a full-window reader with **Visualization** and **Data** tabs.
Arrow keys select tabs; Data is a named, keyboard-scrollable table of the returned
result. Download and alert actions are under **More actions**, including on phones.
Refresh and Close stay visible. Alerts remain available only when permitted.

Focus stays within the active dialog. Escape first dismisses an open menu or alert
window; closing the reader returns focus to the invoking card control when it
still exists. Deep links use a visible card action or the main region as fallback.

While refreshing, the reader announces loading and disables downloads. A failed
refresh replaces both chart and table with the error and withholds the previous
result from the underlying Studio card. Refresh can retry; a successful response
restores the selected tab's content. Refresh retains the ordinary server cache
semantics described above.

## Reading a table

A table asks the server for 100 rows at a time, whatever its size, on a dashboard, on a
public link and in an embed.

- The name of a column **sorts** the whole table, and not the rows that are on the screen.
- The arrow beside it opens the options of the column: a condition (**filter**), and what
  all of its rows add up to (rows, filled, different values, smallest, largest, sum and
  average).
- The buttons below turn the pages. A total row is of every page.
- Select cells and **copy**, or copy the page from the options: a spreadsheet gets rows,
  columns and numbers, not text.

Sorting and conditions run in the database, over what the person may read: a rule for rows
holds for the pages, the counts and the sums. What is hidden from the table cannot be sorted
or filtered, not even by who writes the request. A table grouped by a column comes whole, up
to `MD_RENDER_ROWS`, because a page would cut its groups. The total of an average or of a
ratio is calculated again by the database; it is left empty when somebody filters by a
calculated column, or when the analysis has a row limit that hides some of the rows.

In the API, the `reading` parameter of a render does it, as JSON:

```http
GET /api/v1/widgets/{widget}/render?reading={"page":2,"size":100,
  "sort":{"column":"revenue","dir":"desc"},
  "where":[{"column":"state","op":"=","value":"SP"}]}
GET /api/v1/widgets/{widget}/summary?reading={…}&column=revenue
```

`meta.table` tells the `page`, the `size`, whether there are `more`, how many `rows` there
are when that is known, and the type of each column. Public links and embeds take the same
parameter. Without it a render gives up to `MD_RENDER_ROWS` rows, as before.

### All the rows in a file

**Export all rows…**, in the actions of the expanded reader and on the page of a saved
analysis, makes a CSV, Excel, JSON, HTML or PDF file with the whole table, in the order and with the
conditions on the screen. The queue makes it, so the window can be closed. The numbers are
written **as on the screen**, where Excel still has numbers with a format and the file ends
with the total, or **unformatted**, for another system. Asking again for a file that is not
ready yet gives the same one.

The **PDF** is a table to print, always with the numbers as on the screen: its title and the
moment it was made are on every page, and so are the names of the columns. With more than six
columns the pages are wide. It has at most 50,000 rows, and says on the last page when there
are more. The paper, the groups with their subtotals and the texts of each page are chosen in
the **Pages** tab of the editor: see [Reports on pages](reports.md).

There are also **ODS**, for LibreOffice, **RTF**, for a word processor, with up to 63 columns, and
the **XLS** of Excel 97 to 2003, with up to 256 columns and 65,536 lines. A contract, a letter or a
sheet of labels made of the rows is a [document](document-templates.md).

The **HTML** is one page that opens in any browser without a connection, also always as on the
screen.

A file is only of who asked for it, even among administrators. It has the rows that this
person may read, and it is not handed over any more after they lose the access to the
analysis. It is there for a day. The limits are in
[configuration](configuration.md#files-with-all-the-rows-of-a-table).

Visitors of public links and embeds download at most `MD_RENDER_ROWS` rows, at once: they
have no account that a file could belong to.

```http
POST   /api/v1/widgets/{widget}/exports   {"format":"csv","raw":true,"dash":"…","reading":{…}}
GET    /api/v1/exports/{export}           {"status":"running","rows":120000,"total":500000,…}
GET    /api/v1/exports/{export}/file
DELETE /api/v1/exports/{export}           also stops one that is being made
```

## Period goals

In a model analysis, select **one metric without grouping**, then open **Data →
Period goal → Set a period goal**. Choose a date column, inclusive start and end
and a positive target. Applying selects the gauge, showing the measured amount,
target, percentage achieved and exact dates. For example, sales of 120 on August 1
and 80 late on August 31 produce **200 of 250 (80%)** for an August target of 250.
Sales in July or September are excluded. Values may exceed 100%; the reported
amount and percentage remain the actual result.

**Fill this month** fills fixed dates for the browser's current month. Dates do
not advance automatically, and the source's date values define which records
belong to the period; this control does not convert timestamps to another time
zone. Existing analysis, parameter, dashboard and row-access filters still apply.
The last day is included through an exclusive upper bound at the following day,
including fractional timestamps. Empty or NULL sums remain unavailable, rather
than becoming zero; an actual numeric zero is valid.

Save and reopen preserve the configuration. Undo restores a removed goal. Changing
models clears it along with the old field references. **Remove goal and period**
removes both the target configuration and its date bounds; the existing gauge
remains available as a regular visualization. Remove the goal before switching to
another visualization, grouping or selecting multiple metrics.

Public and embedded dashboards show the goal from their published snapshot until
republished. The period is included in the accessible data table, CSV/XLSX data,
notification tables and PNG chart export. For a period that follows the calendar, choose a
[goal of the organization](goals.md) in place of typed dates. That page also says what the gauge
tells about the pace, and how an alert waits for it.

The optional model specification property is:

```json
{
  "goal": {
    "field": "sold_on",
    "from": "2026-08-01",
    "to": "2026-08-31",
    "target": 250
  }
}
```

It requires `display.type: "gauge"`, one metric and no dimensions. `field` must
reference an existing date/datetime field. Target must be a positive JSON number.
`kind` is optional: `reach`, `limit` or `minimum`. Invalid dates, reversed bounds, extra options and unsupported analysis kinds are
rejected. The goal target determines gauge min/max regardless of presentation
settings. No migration is needed; the goal travels in the saved JSON specification.

# Reports on pages

A report is a table made to be printed, sent or filed: the rows in groups, one inside of the
other, with the total of each one, on paper with a header and a footer. It is a **saved table
analysis**, so everything that an analysis has works for it too: collections, versions, trash,
permissions, dashboards and [solution packages](solution-packages.md).

No SQL is needed. In the analysis editor, choose the columns as for any table, and open the
**Pages** tab, where the first page is drawn again at each change.

## Groups and totals

Choose up to four columns to group by, from the widest to the narrowest: region, then city.
Each value begins with a line of its own, and ends with a subtotal. For each level:

- **Subtotal**: turn it off for a level that is only a heading.
- **Break**: each value of the level begins on a new page.

At least one column has to stay out of the groups, to tell the rows apart.

Totals are **asked to the database again** for each level, with the same filters and the same
access. They are never the sum of what is on the page, which was already rounded, and an average
or a count of different customers is right in every level. Where the database cannot be asked,
as with a limit of rows or a condition on a metric, the ones that may be added are added before
they are rounded, and the others are left blank.

In a [question in steps](semantic-layer.md#questions-in-steps), the groups are of the last step, and the
totals are asked of the answer to the step before. After a step that only chooses rows, only what adds
up has a total.

Groups are of analyses made from a model. One written in SQL has all the rest.

## The paper

| Option | What it takes |
| --- | --- |
| Paper | A4, A3, letter or legal |
| Orientation | upright, wide, or whatever fits the columns |
| Size of the letters | from 6 to 14 points |
| Color | of the header of the table and of the lines of the groups |
| Stripes | every other row with a ground |
| Header and footer | a text on the left, in the center and on the right |
| Cover | a title, a subtitle and a text, on a page before the table |

The texts of the header and of the footer may have `{title}`, `{date}`, `{organization}`, `{page}`
and `{pages}`: `Page {page} of {pages}`. The names of the columns are repeated on every page.
Whatever people write comes out as text, whatever it looks like.

### Letterheads

A **letterhead** is a logo, a header and a footer with a name, which any report of the
organization may use. Whoever may edit makes one in the **Pages** tab, and changing it changes
every report that has it. A header or a footer that the report has of its own is used in place of
the one of the letterhead. The logo is a PNG, a JPEG or an SVG of up to 200 KB, and goes on the
cover too. A letterhead without one has the logo of the [brand](brand-and-themes.md). Deleting a letterhead leaves its reports with the usual header
and footer, and the trash brings it back.

## Files

**Export all rows…** makes the report as a **PDF**, an **Excel** workbook, a **CSV** or an
**HTML** page that works without a connection. All of them have the groups and the totals, but
for the unformatted CSV and the JSON, which are for other systems and have only the rows. How
the files are made, who may have them and for how long is in
[Reading a table](analysis-editor.md#all-the-rows-in-a-file).

A file with only some of the rows says so: the filters of the dashboard that reach the table, the
ones of its columns and the parameters that somebody chose are above the table in the PDF, the
HTML page and the workbook for reading. The CSV has only the table. When a total cannot be worked
out, as the average of a table with a limit of rows, it is blank and a note says why.

### Closed reports

A **closed report** is a file kept as it was on the day it was made. The numbers in it do not
change when the data, the model or the report changes, and it does not go away after a day.
Whoever may edit the widget closes one of their ready files, in the same window, and gives it a
name: *Closing of March*. Any format can be closed. The list says with which filters each one was made,
whatever its format.

Everybody who sees the widget finds it there, as long as they may read the same rows and columns
as whoever closed it: somebody who reads every row sees all of them, and whoever has other
[rules](studio-row-security.md) is not even told that it exists. It is asked again each time, and
[who may not download](access-groups.md#downloads) does not get the file.

Only deleting takes one away. While a widget has closed reports, the trash does not erase it, nor
its connection. They are beside the other [files](configuration.md#files-with-all-the-rows-of-a-table),
and belong in the backup. A whole dashboard cannot be closed.

Public links and embeds show a report as the table that it is, and have no file with all of
its rows.

## In the API

The report is in `spec.display.report` of a table:

```json
{
  "viz": "table",
  "report": {
    "groups": [{"col": "region", "break": true}, {"col": "city"}],
    "paper": "a4", "landscape": true, "size": 8, "accent": "#1d4ed8", "stripes": true,
    "letterhead": "01J…",
    "header": {"left": "{organization}", "right": "{date}"},
    "footer": {"center": "Page {page} of {pages}"},
    "cover": {"title": "Sales", "subtitle": "2026", "text": "For the board."}
  }
}
```

`noTotal` leaves out the subtotal of a level. Errors come as in the rest of the analysis, with the
field that is wrong: `report_table` for something that is not a table, `report_groups` for a
column that cannot be a group and `report_rows` when no column is left for the rows.

```http
POST /api/v1/widgets/preview/report       the body of a preview; {"pages":["data:image/png;base64,…"]}
POST /api/v1/widgets/{widget}/exports     {"format":"pdf"}, or "xlsx", "csv", "html", "ods", "rtf", "xls", "json"
                                          "docx" and "pdf" with "document": a template, see document-templates.md
```

```http
POST   /api/v1/exports/{export}/close                         {"name":"Closing of March"}
GET    /api/v1/widgets/{widget}/closed-reports                {"reports":[…],"mayClose":true}
GET    /api/v1/widgets/{widget}/closed-reports/{report}/file
DELETE /api/v1/widgets/{widget}/closed-reports/{report}
```

The preview is for editors. It draws the cover, when there is one, and the first page.

```http
GET    /api/v1/letterheads
POST   /api/v1/letterheads                {"name":"Board","logo":"data:image/png;base64,…","header":{"left":"…"},"footer":null}
PATCH  /api/v1/letterheads/{letterhead}   only what changes; null takes a part away
DELETE /api/v1/letterheads/{letterhead}
```

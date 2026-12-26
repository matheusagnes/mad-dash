# Document templates and labels

A table can fill in a **document**: a contract, a proposal, a letter to each customer, or a sheet of
**labels** with QR codes and barcodes. Somebody who edits the table makes the template once. Whoever
sees the table then makes the document, with the filters on their screen and the rows that they may read.

It is in **Export all rows…**: *Document templates* has the ones of that table, and they appear beside the
formats. A table has up to 30.

## A file of Word

Write the document in Word, or in LibreOffice saving as `.docx`, with the name of a column between double
braces where its value goes. **Download an example with the fields of this table** gives one to begin with.

| Write | What it becomes |
|---|---|
| `{{Customer}}` | the value of the column, as on the screen. Outside of a part that repeats, the one of the first row |
| `{{each}}` … `{{end}}` | repeats for each row. In a table, `{{each}}` goes in the first cell of the line and `{{end}}` in the last one |
| `{{each: Order}}` … `{{end}}` | repeats for each order, which may have inside another part for its rows: a master with its details |
| `{{page: Order}}` … `{{end}}` | the same, and each one begins on a new page |
| `{{sum: Total}}`, `{{average: Total}}`, `{{count}}` | of the rows of the part where it is, or of all of them |
| `{{number}}` | which one of the part this is, from 1 |
| `{{title}}`, `{{date}}`, `{{organization}}`, `{{logo}}` | of the document. The logo is the one of the [brand](brand-and-themes.md), or of the customer |
| `{{qr: Code}}`, `{{barcode: Code}}` | a picture. A size in centimeters may follow the word: `{{qr 3: Code}}` |

The words may also be in Portuguese, Spanish or French: `{{cada}}`, `{{fim}}`, `{{soma: Total}}`. When a
column has the name of a word, the column wins. A name that the table does not have is refused when the
file is sent, and the answer says which.

A barcode is an EAN-13 when the value has 13 digits and the last one is right, and a Code 128 otherwise.

### What a file may have

The file comes from outside, so it is read as something that may be hostile:

- only text, tables, headers and footers, lists, styles and pictures. A macro, a chart, a workbook
  inside of it or any other part is refused, and so is every link to something outside of the file,
  as a picture on the internet or a template on another computer;
- a picture in SVG is refused when it has a script or points to anything but itself, and so is a file
  that has the name of a picture and is not one;
- fields that read files, run something or ask the reader are refused;
- up to 5 MB, and up to a limit after it is uncompressed, whatever the file says of its own size.

Values of the rows are only ever text: `{{…}}`, markup or a formula inside of one is written as it is.

### A PDF of a file of Word

mad-dash does not convert Word files by itself. With the address of a [Gotenberg](https://gotenberg.dev)
in `MD_CONVERTER_URL`, people may ask for the document as a PDF. It is a program apart, with LibreOffice
inside, and it reads files that people sent: give it a network where it reaches nothing.

```yaml
services:
  web:                     # and the worker, with the same two lines
    environment:
      MD_CONVERTER_URL: http://converter:3000
    networks: [default, conversion]

  converter:
    image: gotenberg/gotenberg:8
    command: [gotenberg, --chromium-disable-routes=true, --webhook-disable=true, --api-disable-download-from=true]
    cap_drop: [ALL]
    security_opt: ["no-new-privileges:true"]
    mem_limit: 1g
    networks: [conversion]

networks:
  conversion:
    internal: true         # no way out to the internet, nor to the databases
```

The document leaves mad-dash with no address, name or token of anybody, besides what is written in it.

## Labels

A template of labels has the sheet, from a list of common ones or by its measures in millimeters, or a
roll of a label printer, with one label on each page. Each line of the text is a line of the label, with
the same `{{Column}}`, and the first one is in bold. A label may have a QR code or a barcode of a column,
and another column may say how many copies of each one to print. They always come in PDF, from the
[program](configuration.md#files-with-all-the-rows-of-a-table) that makes the other ones.

## Who may do what

| | |
|---|---|
| Making a document | whoever may export the table. [Not downloading](access-groups.md#downloads) holds here too |
| Seeing the templates, by name | whoever sees the table |
| Making, changing, opening and deleting a template | whoever edits the table |

A template that names a column hidden from somebody makes no document for them, and the error does not say
which column it is. A document has up to 10,000 rows: with more it is not made, because its totals would
be wrong. Making one is in the [audit](audit.md) as any other file.

They are of the studio. Public links, embeds, the people of a customer, subscriptions, MCP and the
[solution packages](solution-packages.md) have no templates: a packaged table arrives without them.

## In the API

```http
GET    /api/v1/widgets/{widget}/documents             {"documents":[{"ulid","name","kind"}],"mayEdit":true,"asPdf":false}
GET    /api/v1/widgets/{widget}/documents/fields      ["Customer","Total"]
GET    /api/v1/widgets/{widget}/documents/starter     a .docx; ?locale=en
POST   /api/v1/widgets/{widget}/documents             name, and file (a form) or labels (JSON)
PATCH  /api/v1/widgets/{widget}/documents/{document}  only what changes
GET    /api/v1/widgets/{widget}/documents/{document}/file
DELETE /api/v1/widgets/{widget}/documents/{document}
POST   /api/v1/widgets/{widget}/exports               {"format":"docx","document":"01J…"}
```

`format` is `docx` or `pdf` for a file of Word and `pdf` for labels. A file that is refused answers
`validation.failed` with a `reason`: `not_word`, `macro`, `foreign_part`, `external_link`, `field`,
`too_large`, `block`, or `unknown_places` with the `places`.

# Spreadsheets in a dashboard

**Text › Spreadsheet**, in the editor of a dashboard, puts a small spreadsheet in it: goals, budgets and
sums that are not in the database. It is part of the dashboard, so it is published, copied and restored
with it. It does not read the data of the dashboard, nor writes to any database: for numbers of the data
make a card.

A cell is a number, a text or a formula. Numbers are typed as in the language of the person (`1.234,5`,
`R$ 10`, `12%`), and what may be a code, such as `007`, stays a text. Cells that were copied from another
spreadsheet can be pasted. Rows and columns come and go only at the end, so a formula never starts to
mean another cell.

## Formulas

A formula starts with `=` and reads cells of the same sheet: `=B1*1.1`, `=SUM(B1:B3)`,
`=IF(B2=0, 0, B1/B2)`. The first row is 1, and the names of the columns are not a row. Decimals have a
point, and `,` or `;` go between arguments.

| Function | In Portuguese and in Spanish |
|---|---|
| `SUM` | `SOMA`, `SUMA` |
| `AVERAGE` | `MÉDIA`, `PROMEDIO` |
| `MIN`, `MAX` | `MÍNIMO`, `MÁXIMO` |
| `COUNT` | `CONTAR`, `CONT.NÚM` |
| `IF` | `SE`, `SI` |
| `ROUND` | `ARRED`, `REDONDEAR` |
| `ABS` | |

There are also `+ - * / ^ %`, `&` for texts, and `= <> < <= > >=`. What cannot be calculated shows a word:
`#DIV/0!`, `#VALUE!` (a text in the place of a number), `#REF!` (no such cell), `#NAME?` (no such function),
`#CYCLE!` (a formula that needs itself), `#NUM!`, `#LIMIT!` (too much to calculate) or `#ERROR!`.

## Who sees what

The server calculates it, once, for the studio, the embed, the public link and the PDF. Whoever may change
the dashboard has the formulas; everybody else receives the results only. The cells are the same for every
reader: [data access rules](studio-row-security.md) are about the data of the connections, so do not write
here what some reader of the dashboard may not see. The messages of a subscription have the cards and not
the spreadsheets.

A sheet has up to 20 columns, 200 rows and 500 characters in a cell, and a dashboard has up to 10 of them.

## API

It is an item of the layout, `{"kind": "text", "variant": "sheet", "title", "sheet": {"columns", "rows"}}`, and
the answers also have `block`, a table with the results, which is ignored when it is sent.
`POST /api/v1/sheets/calculate` with `{"sheet"}` gives the table of a sheet that is not stored, for editors.

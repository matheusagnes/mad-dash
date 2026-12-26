# Tables and pivots

What a person does to read a table is theirs: it does not change the dashboard, and nobody else
sees it. It works the same in the studio, in a public link and in an embed.

## Reading a table

- The header **sorts**, **filters** and **sums up** a column, over all the rows of the table.
- The menu of a column moves it **before** or **after**, or **hides** it. The button **Columns of
  the table**, under it, has all of them, and brings the hidden ones back.
- The edge of a header makes its column **wider or narrower**: with the mouse, or with the arrows
  when it has the focus. A double click, or Escape, makes the width automatic again.
- **Show as a list** gives each row a card, with the names of the columns in it. It is easier to
  read on a phone.
- **Open record** shows one row with all of its columns. The arrows go to the one before and the
  one after, also in the next page.

The order, the hidden columns, the widths and the list stay in the browser for the next visit,
in the studio and in a public link. An embed is a page inside of another site, and forgets them.

Only columns that the author shows can be there. One that the author left out does not come to
the browser, so there is nothing to bring back.

A file has the columns of the author, and not the ones of who downloads it.

## Reading a pivot

- The arrow of a group **closes** it into one row, with its subtotal. Without subtotals in the
  pivot the row is empty: an average, for example, cannot be made from the averages under it.
- **Rearrange** puts the fields in other places: another order, from the rows to the columns, or
  all of them swapped. The server makes the table again. It also hides numbers.

Every field stays in the pivot, and there can be up to three in the rows and two in the columns.
Asking for any other field is refused, also in a request written by hand, because a field is
asked for by its number in the pivot of the author:

```
GET /api/public/v1/dashboards/{token}/widgets/{ulid}/render?reading={"pivot":{"rows":[2],"cols":[0,1]}}
```

The totals follow the choice of the author. When the rows and the columns are swapped, so are
their totals. When only some fields change sides, there are totals only if the author shows both
kinds, because they would be of groups that the author never chose.

## What the author chooses

In **Preferences → Rows and columns**, in the editor of a table (`display.style.grid`):

| | |
|---|---|
| `freeze` | how many columns stay in place when the others scroll, from 0 to 5. Without a choice, the first one. On a narrow screen fewer stay, so that there is room to scroll |
| `stripes` | every other row in another shade |
| `numbers` | the number of each row, from the first one of the table |
| `wrap` | a long text goes on in the next line |
| `list` | each row as a card |
| `widths` | in pixels, from 48 to 800, by column |

## Links and pictures in a cell

A column with a text can be a **link**, an **email** or a **picture**, in **Format of each
column** (`display.style.formats`, with `kind` as `url`, `email` or `image`).

A picture is read by the browser from the address in the cell. It needs `https`, and to be on
one of the sites of [`MD_ALLOWED_SITES`](configuration.md). The policy of the page
(`Content-Security-Policy`) refuses any other, and the cell has a link instead. The site is not
told which page asked. Who sees the dashboard is known to it by their address on the network,
as with any picture, so allow only sites that you trust.

In PDF, e-mail and spreadsheets the cell has the address, and not the picture: the server does
not fetch it. Widths, stripes and the list are for the screen too.

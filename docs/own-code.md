# Your own code in the cards

When no chart of ours says what you want, you can write the card: HTML, styles and JavaScript, in one text.
There are two places for it:

- **Own drawing** of a table, in the editor of the card (**Visual**). Your code draws the rows in place of the
  table. Everything else still has the table: files, alerts, the assistant and MCP.
- **Own code**, a card of the dashboard (**Text › Own code**). It gets the rows of the other cards that you name,
  up to 20, and can change the filters: a small application inside of the dashboard.

## Turn it on

It is off until an administrator turns it on, in **Settings › Security › Code in cards**.

**Turn it on only if you trust everybody who edits.** The frame around the code keeps it from sending anything
out, but not from *showing* anything: it can draw a false table, or ask for a password that goes nowhere.
Turned off again, no page gets any code, at once.

Each text only runs after **a person lets it run**, with **Allow and use** in the studio, and their name and the
date are shown to who edits the card. One letter changed is another text. So what comes from an API key, an
assistant, a [file](content-as-code.md) or a [package](solution-packages.md) stays in the card, and waits
for somebody to open it, try it and allow it. Until then, a chart is drawn as a table. In place of a card of
text, who reads the dashboard in the studio sees *This card is not available yet*, and a public link or an embed
does not have the card. The [audit trail](audit.md) has each time, without the code.

## Write it

```html
<ul id="list"></ul>
<script>
  mad.on(({ columns, rows }) => {
    document.getElementById('list').replaceChildren(
      ...rows.map((row) => {
        const line = document.createElement('li');
        line.textContent = row.join(' · ');
        return line;
      }),
    );
  });
</script>
```

`mad.on(reader)` calls the reader at once, and again whenever something changes, with:

| | |
|---|---|
| `columns`, `rows` | of a drawing: the names of the columns, and each row as a list in the same order |
| `cards` | of a card of code: `{ name: { columns, rows } }`, by the names that you gave them. It is `null` while the card loads, or when the reader may not see it |
| `filters` | of a card of code: the filters of the dashboard that the reader chose, by their keys |
| `theme`, `colors`, `language` | `light` or `dark`, the colors of the page and the language of who reads |

The colors are also there for styles: `var(--ink)`, `var(--muted)`, `var(--line)`, `var(--surface)`, `var(--pos)`,
`var(--warn)`, `var(--neg)` and `var(--c-1)` to `var(--c-6)`.

`mad.filter(key, value)` changes a filter of the dashboard, as the reader could: one that is locked stays as it
is. Use it when somebody clicks. A code that changes filters more than 15 times in 10 seconds is stopped,
because each change asks your database.

- A text has at most 100,000 bytes. There is no internet inside, so libraries and pictures go in the text itself,
  the pictures as `data:`.
- The rows are what the reader sees in the card: with their filters, their [rules about
  rows](studio-row-security.md), and as many rows as the card shows.
- Write what comes from the data with `textContent`. With `innerHTML`, a name in your database could run code
  in the card. It would be as closed in as yours, and could still draw something false.
- A code that does not answer for about ten seconds is taken out, and whoever reads can try again.
- Say in the title what the card shows: it is what a screen reader tells of it.

## Where it runs

It runs in the studio, in [public links](public-links.md) and in [embedded dashboards](embedding.md). A PDF and a
subscription have the table of an own drawing, and nothing in the place of a card of code. The assistant and MCP
read the rows, and never run it.

## What keeps it closed in

The code runs in the browser of the reader, in a page of its own (`/code.html`):

- An `iframe` with `sandbox="allow-scripts"` and nothing else, and the same `sandbox` in the policy that the server
  sends with the page. Its origin is nobody's: it reaches no cookie, no storage and nothing of the page around
  it, and opens no window, no dialog and no other page in the place of ours.
- That policy starts with `default-src 'none'`. No request, socket, picture, font, script, form or frame of
  outside loads.
- No code can make a frame, or anything else that opens another page or connects by itself: `iframe`, `frame`,
  `object`, `embed` and `link` are refused, in the text and when a script makes them. A new page would have
  WebRTC, which no policy stops, and the page of the code does not.
- That page is inside of another one (`/frame.html`), that has nothing else and lets a frame have that one
  address. A code that sends its frame somewhere else, with what it read in the address, goes nowhere, not even
  to a site that `MD_ALLOWED_SITES` lets a dashboard show.
- It gets a message with the state above, and no token, name or address.

The refusal uses Trusted Types, which browsers have since Chrome and Edge 83, Safari 26 and Firefox 148. In an
older one no code runs, and the card says that the browser is too old. A text of yours cannot use `document.write`,
custom elements that extend one of the browser, `XSLTProcessor` or `setHTML`, and the words `<iframe` or `<link`
cannot be anywhere in it, not even in a comment.

One limit is worth knowing: a code can keep the processor of the reader busy until it is stopped. In a browser
that runs the frame in the same process as the page, the page waits along with it.

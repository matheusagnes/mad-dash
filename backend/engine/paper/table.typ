// One part of a table. Everything that people wrote comes in part.json, and only as text:
// nothing of it is ever read as markup.
#let part = json("part.json")
#let look = part.look
#let measuring = part.at("measuring", default: false)
#let last = part.columns.len()
#let accent = if look.accent != "" { rgb(look.accent) }
#let soft(share) = if accent == none { luma(100% - share * 0.4) } else { color.mix((accent, share), (white, 100% - share)) }

#let numbered(words) = words.replace("{page}", str(part.offset + here().page())).replace("{pages}", if part.total > 0 { str(part.total) } else { "…" })
// Its kind is in its first bytes.
#let logo(size) = if look.logo {
  let drawing = read("logo", encoding: none)
  context {
    let it = image(drawing, height: size)
    if measure(it).width > size * 6 { image(drawing, width: size * 6) } else { it }
  }
}
#let beside(it) = if look.logo { grid(columns: (auto, 1fr), column-gutter: 1em, align: horizon, logo(0.9cm), it) } else { it }
// The three texts at the top, or at the bottom, of every page.
#let band(texts) = context grid(
  columns: (1fr, auto, 1fr),
  column-gutter: 1em,
  text(numbered(texts.left)), align(center, text(numbered(texts.center))), align(right, text(numbered(texts.right))),
)

#set document(title: part.title)
#set text(font: look.font, size: part.size * 1pt, lang: part.lang, number-width: "tabular", hyphenate: false)
#set par(leading: 0.45em)
#set page(
  paper: look.paper,
  flipped: part.landscape,
  margin: (x: 1.4cm, top: 1.9cm, bottom: 1.5cm),
  header: beside(if look.header != none { text(fill: luma(90), band(look.header)) } else {
    grid(
      columns: (1fr, auto),
      column-gutter: 1em,
      text(1.25em, weight: "bold", part.title), align(right, text(fill: luma(110), part.note)),
    )
  }),
  footer: text(fill: luma(110), if look.footer != none { band(look.footer) } else { context align(right, text(numbered(part.page))) }),
)

#if part.cover != none {
  page(header: none, footer: none, margin: 2.5cm, {
    logo(1.8cm)
    v(1fr)
    if accent != none { rect(width: 3cm, height: 4pt, fill: accent) }
    text(28pt, weight: "bold", part.cover.title)
    if part.cover.subtitle != "" { block(above: 1.2em, text(15pt, fill: luma(80), part.cover.subtitle)) }
    v(2fr)
    set text(10pt)
    set par(leading: 0.65em)
    if part.cover.text != "" { block(text(part.cover.text)) }
    if part.note != "" { block(above: 1.4em, text(fill: luma(110), part.note)) }
    v(1cm)
  })
}

#let side(i) = if part.columns.at(i).right { right } else { left }
#let indent(level) = (left: 4pt + 8pt * level, rest: 4pt)

#let line(i, row) = {
  if row.kind == "group" {
    return table.header(
      level: row.level + 2,
      table.cell(
        colspan: last,
        inset: indent(row.level),
        fill: soft(calc.max(6, 18 - 6 * row.level) * 1%),
        strong(text(row.cells.first())),
      ),
    )
  }
  if row.kind == "note" {
    return table.cell(colspan: last, inset: 4pt, {
      if measuring [#metadata(i)<line>]
      text(fill: luma(90), row.cells.first())
    })
  }
  let bold = row.kind == "total"
  // After its total, a group is not named again on the next page. Only another header ends one,
  // and this one is not seen.
  let ended = if bold { (table.header(level: row.level + 2, repeat: false, table.cell(colspan: last, inset: 0pt, stroke: none, [])),) } else { () }
  row.cells.enumerate().map(((at, words)) => table.cell(
    align: side(at),
    inset: if at == 0 { indent(if bold { row.level } else { part.indent }) } else { 4pt },
    fill: if bold { soft(5%) } else if look.stripes and calc.odd(part.first + i) { luma(247) },
    breakable: false,
    {
      // Where each line went, for the next part to start in the right one.
      if measuring and at == 0 [#metadata(i)<line>]
      if bold { strong(text(words)) } else { text(words) }
    },
  )) + ended
}

// The groups that a page of its own begins with are again on it, inside of the ones before.
#let sheets = {
  let all = ((),)
  let open = ()
  for (i, row) in part.rows.enumerate() {
    if row.kind == "group" {
      open = open.filter(it => it.at(1).level < row.level)
      if row.at("break", default: false) and all.last().any(it => it.at(1).kind != "group") { all.push(open) }
      open.push((i, row))
    }
    all.last().push((i, row))
  }
  all
}

#if part.about != "" { block(below: 1em, text(fill: luma(90), part.about)) }
#for (at, rows) in sheets.enumerate() {
  if at > 0 { pagebreak() }
  table(
    columns: part.columns.map(it => it.width * 1fr),
    stroke: (x, y) => (bottom: 0.4pt + luma(215)),
    table.header(
      ..part.columns.enumerate().map(((i, it)) => table.cell(
        align: side(i) + bottom,
        inset: 4pt,
        fill: accent,
        stroke: (bottom: 0.8pt + luma(90)),
        strong(text(fill: if accent == none { black } else { rgb(look.ink) }, it.title)),
      )),
    ),
    ..rows.map(((i, row)) => line(i, row)).flatten(),
  )
}

#if measuring {
  // The first line of each page.
  context {
    let starts = ()
    for mark in query(<line>) {
      while starts.len() < mark.location().page() { starts.push(mark.value) }
    }
    [#metadata(starts)<starts>]
  }
}

// One part of a table. Everything that people wrote comes in part.json, and only as text:
// nothing of it is ever read as markup.
#let part = json("part.json")
#let measuring = part.at("measuring", default: false)
#let last = part.columns.len()

#set document(title: part.title)
#set text(font: "Inter", size: part.size * 1pt, lang: part.lang, number-width: "tabular", hyphenate: false)
#set par(leading: 0.45em)
#set page(
  paper: "a4",
  flipped: part.landscape,
  margin: (x: 1.4cm, top: 1.9cm, bottom: 1.5cm),
  header: grid(
    columns: (1fr, auto),
    column-gutter: 1em,
    text(1.25em, weight: "bold", part.title), align(right, text(fill: luma(110), part.note)),
  ),
  footer: context align(right, text(
    fill: luma(110),
    part.page.replace("{page}", str(part.offset + here().page())).replace("{pages}", str(part.total)),
  )),
)

#let side(i) = if part.columns.at(i).right { right } else { left }
#let indent(level) = (left: 4pt + 8pt * level, rest: 4pt)

#let line(i, row) = {
  if row.kind == "group" {
    return table.header(
      level: row.level + 2,
      table.cell(colspan: last, inset: indent(row.level), fill: luma(245 - 5 * calc.max(0, 2 - row.level)), strong(text(row.cells.first()))),
    )
  }
  if row.kind == "note" {
    return table.cell(colspan: last, inset: 4pt, {
      if measuring [#metadata(i)<line>]
      text(fill: luma(90), row.cells.first())
    })
  }
  let bold = row.kind == "total"
  row.cells.enumerate().map(((at, words)) => table.cell(
    align: side(at),
    inset: if at == 0 { indent(if bold { row.level } else { part.indent }) } else { 4pt },
    fill: if bold { luma(250) },
    breakable: false,
    {
      // Where each line went, for the next part to start in the right one.
      if measuring and at == 0 [#metadata(i)<line>]
      if bold { strong(text(words)) } else { text(words) }
    },
  ))
}

#table(
  columns: part.columns.map(it => it.width * 1fr),
  stroke: (x, y) => (bottom: 0.4pt + luma(215)),
  table.header(
    ..part.columns.enumerate().map(((i, it)) => table.cell(
      align: side(i) + bottom,
      inset: 4pt,
      stroke: (bottom: 0.8pt + luma(90)),
      strong(text(it.title)),
    )),
  ),
  ..part.rows.enumerate().map(((i, row)) => line(i, row)).flatten(),
)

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

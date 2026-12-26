// A dashboard on pages. Everything comes in board.json: what people wrote only as text, which
// is never read as markup, and the drawings as SVG that the server made.
#let board = json("board.json")

#set document(title: board.title)
#set text(font: board.font, size: if board.upright { 10pt } else { 8pt }, lang: board.lang, number-width: "tabular", hyphenate: false)
#set par(..if board.upright { (leading: 0.65em, spacing: 0.9em) } else { (leading: 0.5em, spacing: 0.7em) })
#set page(..if board.picture { (width: 480pt, height: auto, margin: 8pt) } else { (
  paper: "a4",
  flipped: not board.upright,
  margin: if board.upright { (x: 2cm, y: 2cm) } else { (x: 1.2cm, top: 1.2cm, bottom: 1.4cm) },
  footer: grid(
    columns: (1fr, auto),
    text(fill: luma(110), size: 7pt, board.title),
    context text(
      fill: luma(110),
      size: 7pt,
      board.page.replace("{page}", str(here().page())).replace("{pages}", str(counter(page).final().first())),
    ),
  ),
) })

#let faded = luma(110)
#let accent = if board.brand.accent != "" { rgb(board.brand.accent) }
#let strong-ink = if board.brand.strong != "" { rgb(board.brand.strong) } else { luma(0) }
// Its kind is in its first bytes.
#let logo = if board.logo {
  let drawing = read("logo", encoding: none)
  context {
    let it = image(drawing, height: 1cm)
    if measure(it).width > 6cm { image(drawing, width: 6cm) } else { it }
  }
}
#let hairline = 0.5pt + luma(220)
#let title-sizes = if board.upright { (17pt, 14pt, 12pt, 11pt, 10pt, 10pt) } else { (13pt, 11.5pt, 10pt, 9pt, 8pt, 8pt) }
#let apart = if board.upright { 14pt } else { 8pt }

// A text with the color, the weight and the ground that it has on the screen.
#let words(it, size: 1em) = {
  let shown = text(
    size: size,
    fill: if it.at("color", default: none) != none { rgb(it.color) } else { luma(25) },
    weight: if it.at("bold", default: false) { "bold" } else { "regular" },
    it.text,
  )
  if it.at("fill", default: none) != none { box(fill: rgb(it.fill), radius: 2pt, inset: (x: 3pt, y: 1.5pt), shown) } else { shown }
}

#let line(it) = {
  if it.at("sign", default: none) != none [#words(it.sign)#h(2pt)]
  text(
    fill: if it.at("color", default: none) != none { rgb(it.color) } else { luma(25) },
    weight: if it.at("bold", default: false) { "bold" } else { "regular" },
    it.text,
  )
  let bar = it.at("bar", default: none)
  if bar != none {
    v(-3pt)
    // Never so thin that nobody sees it.
    let long = calc.max(bar.to - bar.from, 0.004)
    pad(left: bar.from * 100%, box(width: calc.min(long / calc.max(1 - bar.from, 0.004), 1) * 100%, height: 2.5pt, radius: 1pt, fill: rgb(bar.color)))
  }
}

#let cell(it) = table.cell(
  breakable: false,
  colspan: it.at("span", default: 1),
  rowspan: it.at("tall", default: 1),
  align: (if it.at("right", default: false) { right } else { left }) + top,
  fill: if it.at("fill", default: none) != none { rgb(it.fill) },
  line(it),
)

#let grown(piece) = {
  let count = piece.widths.len()
  // Many columns ask for small letters.
  set text(size: if count > 14 { 5pt } else if count > 9 { 6pt } else { 7pt })
  table(
    columns: piece.widths.map(it => it * 1fr),
    inset: (x: 3pt, y: 3pt),
    stroke: (x, y) => (bottom: hairline),
    ..if piece.header.len() > 0 { (table.header(..piece.header.flatten().map(cell)),) },
    ..piece.rows.flatten().map(cell),
  )
}

#let figure-of(it, boxed) = block(
  width: 100%,
  inset: if boxed { 6pt } else { 0pt },
  stroke: if boxed { hairline },
  radius: 3pt,
  {
    set par(spacing: 0.55em)
    if it.label != "" { text(fill: faded, size: 7pt, it.label); parbreak() }
    words((text: it.value, color: it.at("color", default: none), bold: true), size: 15pt)
    for one in it.lines { parbreak(); words(one, size: 7pt) }
    let drawing = it.at("svg", default: none)
    if drawing != none { v(2pt); image(bytes(drawing), format: "svg", width: 100%, height: 22pt, fit: "stretch") }
  },
)

#let piece(it) = {
  if it.kind == "image" {
    // The size on the screen, or as much of it as fits.
    layout(size => {
      let width = calc.min(it.width * board.scale * 1pt, size.width)
      align(center, image(bytes(it.svg), format: "svg", width: width))
    })
  } else if it.kind == "figures" {
    grid(
      columns: (1fr,) * calc.max(1, it.columns),
      gutter: 8pt,
      ..it.items.map(one => figure-of(one, it.boxed)),
    )
  } else if it.kind == "table" { grown(it) } else { words(it.words) }
}

#let runs(some) = for run in some {
  let shown = if run.at("code", default: false) { raw(run.text) } else { text(run.text) }
  if run.at("bold", default: false) { shown = strong(shown) }
  if run.at("italic", default: false) { shown = emph(shown) }
  if run.at("href", default: none) != none { link(run.href, underline(shown)) } else { shown }
}

#let paragraph(it) = {
  if it.kind == "rule" { std.line(length: 100%, stroke: hairline) } else if it.kind == "list" {
    let items = it.items.map(runs)
    if it.isOrdered { enum(..items) } else { list(..items) }
  } else if it.kind == "heading" {
    block(sticky: true, text(size: title-sizes.at(it.level - 1), weight: "bold", runs(it.runs)))
  } else if it.kind == "table" {
    let row(cells, head) = cells.enumerate().map(((i, one)) => table.cell(
      align: (left: left, right: right, center: center).at(it.align.at(i, default: "left")),
      if head { strong(runs(one)) } else { runs(one) },
    ))
    table(
      columns: it.head.len(), inset: (x: 4pt, y: 3pt), stroke: (x, y) => (bottom: hairline),
      table.header(..row(it.head, true)), ..it.rows.map(one => row(one, false)).flatten(),
    )
  } else if it.kind == "code" {
    block(width: 100%, inset: 5pt, radius: 2pt, fill: luma(245), raw(it.text, block: true))
  } else if it.kind == "picture" {
    let file = "picture-" + it.picture
    if board.pictures != none and file in board.pictures { image(read(file, encoding: none), width: calc.min(1, board.pictures.at(file)) * 100%, alt: if it.text != "" { it.text }) } else { text(fill: faded, it.text) }
  } else if it.kind == "quote" {
    block(inset: (left: 6pt), stroke: (left: 1.5pt + luma(200)), text(fill: faded, runs(it.runs)))
  } else { par(runs(it.runs)) }
}

#let note(it) = {
  let body = {
    if it.title != "" { block(strong(text(it.title))) }
    if it.paragraphs != none { it.paragraphs.map(paragraph).join() }
    if it.at("url", default: "") != "" { block(link(it.url, text(size: 7pt, fill: faded, it.url))) }
  }
  if it.variant == "callout" {
    block(width: 100%, inset: 8pt, radius: 3pt, stroke: (left: 2.5pt + rgb(it.color)), fill: rgb(it.fill), body)
  } else if it.variant == "heading" {
    block(width: 100%, sticky: true, stroke: (bottom: hairline), inset: (bottom: 4pt), text(weight: "bold", fill: faded, body))
  } else { block(width: 100%, body) }
}

#let card(it) = block(
  width: 100%,
  inset: 7pt,
  radius: 4pt,
  stroke: hairline,
  breakable: it.long,
  {
    set text(size: 8pt)
    if it.title != "" {
      block(sticky: true, below: 6pt, {
        text(size: 8.5pt, weight: "bold", it.title)
        if it.unit != "" [#h(4pt)#text(size: 7pt, fill: faded, it.unit)]
      })
    }
    set block(spacing: 5pt)
    if it.pieces != none {
      for one in it.pieces { block(width: 100%, breakable: it.long, piece(one)) }
    }
    if it.warning != "" { text(fill: rgb("#92400e"), it.warning) }
  },
)

// A picture of the author, as large as on the screen.
#let photo(it) = layout(size => {
  let picture = image(read(it.file, encoding: none), width: calc.min(it.width * board.scale * 1pt, size.width), alt: if it.title != "" { it.title })
  let spots = it.at("spots", default: none)
  let shown = if spots == none { picture } else {
    let drawn = measure(picture)
    box(width: drawn.width, height: drawn.height, {
      picture
      for spot in spots {
        let tag = box(fill: rgb(spot.fill), radius: 2pt, inset: (x: 3pt, y: 2pt), align(center, {
          set par(spacing: 2pt)
          if spot.label != "" { text(fill: rgb(spot.ink), size: 5.5pt, spot.label); parbreak() }
          text(fill: rgb(spot.ink), size: spot.size * board.scale * 1pt, weight: "bold", spot.text)
        }))
        let own = measure(tag)
        place(top + left, dx: spot.x * drawn.width - own.width / 2, dy: spot.y * drawn.height - own.height / 2, tag)
      }
    })
  }
  align(center, if it.url != "" { link(it.url, shown) } else { shown })
})

// A block only keeps a title with what follows it when it is not inside another one, so the row
// that has nothing but titles has to say it.
#let is-title(it) = {
  if it.kind == "columns" {
    let parts = it.parts.filter(one => one.kind != "blank")
    parts.len() > 0 and parts.all(is-title)
  } else { it.kind == "text" and it.variant == "heading" }
}

#let place-of(it) = {
  if it.kind == "card" { card(it) } else if it.kind == "image" { photo(it) } else if it.kind == "text" { note(it) } else if it.kind == "rows" {
    for one in it.parts { block(width: 100%, spacing: apart, sticky: is-title(one), place-of(one)) }
  } else if it.kind == "columns" {
    grid(columns: it.widths.map(one => one * 1fr), gutter: 8pt, ..it.parts.map(place-of))
  }
}

#if not board.picture { block(width: 100%, below: 10pt, inset: (bottom: if accent != none { 6pt } else { 0pt }), stroke: (bottom: if accent != none { 1.5pt + accent }), grid(
  columns: (1fr, auto),
  column-gutter: 1em,
  {
    text(size: if board.upright { 22pt } else { 15pt }, weight: "bold", board.title)
    for it in board.about { parbreak(); text(size: 8pt, fill: faded, it) }
  },
  logo,
)) }

#for (i, section) in board.sections.enumerate() {
  if i > 0 { pagebreak() }
  if section.title != "" {
    heading(level: 1, block(below: 8pt, text(size: 11.5pt, fill: strong-ink, section.title)))
  }
  place-of(section.place)
}

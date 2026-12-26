// Sheets of labels. Everything that people wrote comes in labels.json, and only as text.
#let it = json("labels.json")
#let mm(size) = size * 1mm
#let each = it.columns * it.rows

#set document(title: it.title)
#set text(font: "Inter", size: it.size * 1pt, hyphenate: false)
#set par(leading: 0.35em, spacing: 0.35em)
#set page(margin: 0pt)
#set page(paper: it.paper) if it.paper != ""
#set page(width: mm(it.width), height: mm(it.height)) if it.paper == ""

#let code(label, ..size) = image(bytes(label.code), format: "svg", ..size)
#let words(label) = {
  for (i, line) in label.lines.enumerate() { par(if i == 0 { strong(line) } else { line }) }
}
#let inside = 2mm
#let drawn(label) = {
  let side = if it.center { center } else { left }
  let text = align(side + horizon, words(label))
  if label.code == "" {
    text
  } else if it.wide {
    if label.lines.len() == 0 { code(label, width: 100%, height: 100%, fit: "stretch") } else {
      grid(rows: (1fr, auto), row-gutter: 1mm, text, code(label, width: 100%, height: calc.max(it.height * 0.35, 4) * 1mm, fit: "stretch"))
    }
  } else {
    let size = calc.min(it.height - 4, it.width * 0.45)
    if label.lines.len() == 0 { align(center + horizon, code(label, height: mm(calc.min(it.height, it.width) - 4))) } else {
      grid(columns: (mm(size), 1fr), column-gutter: 1.5mm, align: horizon, code(label, width: mm(size)), text)
    }
  }
}

#for (i, label) in it.labels.enumerate() {
  let at = calc.rem(i, each)
  if at == 0 and i > 0 { pagebreak() }
  place(
    top + left,
    dx: mm(it.left + calc.rem(at, it.columns) * (it.width + it.gapX)),
    dy: mm(it.top + calc.quo(at, it.columns) * (it.height + it.gapY)),
    block(width: mm(it.width), height: mm(it.height), inset: inside, clip: true, stroke: if it.border { 0.3pt + luma(170) }, drawn(label)),
  )
}

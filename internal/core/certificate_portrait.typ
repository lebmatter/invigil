// Elegant Portrait: A4 portrait on cream, with a double frame, corner
// ornaments, a rosette at the top and a seal between the signatures.
//
// Invigil puts the certificate's values in data.json next to this file;
// every value is text. Logos are image files there too, or "" when there
// is none.
#let d = json("data.json")
// A training's certificate has no score, marks or duration.
#let training = d.at("kind", default: "exam") == "training"

#let wine = rgb("#6b1d2e")
#let gold = rgb("#b08d3c")
#let paper = rgb("#fbf8f1")
#let muted = rgb("#6f6259")

// fit sets a line in the largest size from max down to min at which it
// fits the width, so a long name stays on one line where it can.
#let fit(width, max, min, line) = context {
  let size = max
  while size > min and measure(line(size)).width > width { size -= 1pt }
  line(size)
}

#set document(title: "Certificate " + d.certificate_id)
#set page(paper: "a4", margin: 0mm, fill: paper)
#set text(font: "Libertinus Serif", size: 10pt, fill: rgb("#2b2420"))
#set par(leading: 0.6em)

// A rosette: thin ellipses turned about one centre, like an engraving.
#let rosette(radius, count, stroke) = box(width: 2 * radius, height: 2 * radius, {
  for i in range(count) {
    place(center + horizon, rotate(i * 180deg / count,
      ellipse(width: 2 * radius, height: radius * 0.5, stroke: stroke)))
  }
})

// A small diamond, for the corners and the dividers.
#let diamond(size, fill) = rotate(45deg, square(size: size, fill: fill))

#let divider(width) = box(width: width, grid(
  columns: (1fr, auto, 1fr),
  column-gutter: 2.5mm,
  align: horizon,
  line(length: 100%, stroke: 0.6pt + gold),
  diamond(2.2mm, gold),
  line(length: 100%, stroke: 0.6pt + gold),
))

// The frames.
#place(top + left, dx: 9mm, dy: 9mm, rect(width: 192mm, height: 279mm, stroke: 2.2pt + wine))
#place(top + left, dx: 13mm, dy: 13mm, rect(width: 184mm, height: 271mm, stroke: 0.6pt + gold))
#for (x, y) in ((13mm, 13mm), (197mm, 13mm), (13mm, 284mm), (197mm, 284mm)) {
  place(top + left, dx: x - 3mm, dy: y - 3mm, box(width: 6mm, height: 6mm,
    align(center + horizon, diamond(4mm, gold))))
}

// Everything else is one centred column.
#place(top + center, dy: 26mm, box(width: 150mm, align(center, {
  // The rosette, with the logo, or the site's initial, in its middle.
  box(width: 42mm, height: 42mm, {
    place(center + horizon, rosette(21mm, 18, 0.3pt + gold))
    place(center + horizon, circle(radius: 11.5mm, fill: paper, stroke: 0.8pt + wine))
    let logo = if d.partner_logo != "" { d.partner_logo } else if d.site_logo != "" { d.site_logo } else { "" }
    place(center + horizon, if logo != "" {
      image(logo, width: 16mm, height: 16mm, fit: "contain")
    } else {
      text(24pt, fill: wine, style: "italic", d.site_name.clusters().at(0, default: ""))
    })
  })
  v(7mm, weak: true)
  text(9pt, tracking: 4pt, fill: muted, upper(d.site_name))
  if d.partner_name != "" {
    v(2mm, weak: true)
    text(9pt, fill: muted, style: "italic")[in partnership with #d.partner_name]
  }
  v(10mm, weak: true)
  text(40pt, tracking: 6pt, fill: wine, upper[Certificate])
  v(4mm, weak: true)
  text(17pt, fill: gold, style: "italic")[of Excellence]
  v(7mm, weak: true)
  divider(90mm)
  v(12mm, weak: true)
  text(9pt, tracking: 3pt, fill: muted, upper[Proudly presented to])
  v(7mm, weak: true)
  fit(150mm, 32pt, 20pt, s => text(s, style: "italic", d.student_name))
  v(4mm, weak: true)
  line(length: 105mm, stroke: 0.6pt + gold)
  v(8mm, weak: true)
  text(11pt, fill: muted)[for successfully completing the #if training [training] else [examination]]
  v(4mm, weak: true)
  fit(150mm, 16pt, 12pt, s => text(s, fill: wine, weight: "bold", d.exam_title))
  v(5mm, weak: true)
  if training {
    text(11pt, fill: muted)[on #text(fill: wine, weight: "bold", d.completion_date)]
  } else {
    text(11pt, fill: muted)[with a score of #text(fill: wine, weight: "bold")[#d.score%],
      #d.marks_obtained of #d.total_marks marks]
  }
})))

// Signatures, with the seal between them.
#place(top + center, dy: 212mm, box(width: 160mm, grid(
  columns: (1fr, 40mm, 1fr),
  align: center + bottom,
  {
    text(11pt, d.completion_date)
    v(2mm, weak: true)
    line(length: 50mm, stroke: 0.5pt + muted)
    v(2mm, weak: true)
    text(7pt, tracking: 2pt, fill: muted, upper[Date of completion])
  },
  box(width: 32mm, height: 32mm, {
    place(center + horizon, rosette(16mm, 14, 0.3pt + gold))
    place(center + horizon, circle(radius: 10mm, fill: wine))
    place(center + horizon, circle(radius: 8.6mm, stroke: 0.5pt + gold))
    place(center + horizon, text(6.5pt, tracking: 1.5pt, fill: gold, weight: "bold", upper[Passed]))
  }),
  {
    line(length: 50mm, stroke: 0.5pt + muted)
    v(2mm, weak: true)
    text(7pt, tracking: 2pt, fill: muted, upper[Authorised signature])
  },
)))

// The id and where to check it.
#place(bottom + center, dy: -22mm, box(width: 160mm, align(center, {
  set text(7.5pt, fill: muted)
  text(font: "DejaVu Sans Mono", size: 7pt, d.certificate_id)
  [ · Issued #d.issue_date]
  if d.expiry_date != "" [ · Valid until #d.expiry_date]
  linebreak()
  text(6.5pt, [Verify at #d.verify_url])
})))

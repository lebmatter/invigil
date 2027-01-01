// The stock certificate, Classic Landscape: A4 landscape in navy and gold,
// a double frame with corner ornaments, the candidate's name in the middle
// and a seal between the signatures.
//
// Invigil puts the certificate's values in data.json next to this file;
// every value is text. Logos are image files there too, or "" when there
// is none.
#let d = json("data.json")
// A training's certificate has no score, marks or duration.
#let training = d.at("kind", default: "exam") == "training"

#let navy = rgb("#1a3a5c")
#let gold = rgb("#b8913a")
#let muted = rgb("#5e6670")

// fit sets a line in the largest size from max down to min at which it
// fits the width, so a long name stays on one line where it can.
#let fit(width, max, min, line) = context {
  let size = max
  while size > min and measure(line(size)).width > width { size -= 1pt }
  line(size)
}

#set document(title: "Certificate " + d.certificate_id)
#set page(paper: "a4", flipped: true, margin: 0mm)
#set text(font: "Libertinus Serif", size: 10pt, fill: rgb("#1e2328"))

// A rosette: thin ellipses turned about one centre, like an engraving.
#let rosette(radius, count, stroke) = box(width: 2 * radius, height: 2 * radius, {
  for i in range(count) {
    place(center + horizon, rotate(i * 180deg / count,
      ellipse(width: 2 * radius, height: radius * 0.5, stroke: stroke)))
  }
})
#let diamond(size, fill) = rotate(45deg, square(size: size, fill: fill))
#let divider(width) = box(width: width, grid(
  columns: (1fr, auto, 1fr),
  column-gutter: 2.5mm,
  align: horizon,
  line(length: 100%, stroke: 0.6pt + gold),
  diamond(2.2mm, gold),
  line(length: 100%, stroke: 0.6pt + gold),
))

// The frames, and an ornament in each corner.
#place(top + left, dx: 8mm, dy: 8mm, rect(width: 281mm, height: 194mm, stroke: 2.5pt + navy))
#place(top + left, dx: 12mm, dy: 12mm, rect(width: 273mm, height: 186mm, stroke: 0.7pt + gold))
#for (x, y) in ((12mm, 12mm), (285mm, 12mm), (12mm, 198mm), (285mm, 198mm)) {
  place(top + left, dx: x - 7mm, dy: y - 7mm, box(width: 14mm, height: 14mm, {
    place(center + horizon, rosette(7mm, 10, 0.3pt + gold))
    place(center + horizon, diamond(3.5mm, navy))
  }))
}

// The logo, if there is one, top left.
#let logo = if d.partner_logo != "" { d.partner_logo } else if d.site_logo != "" { d.site_logo } else { "" }
#if logo != "" {
  place(top + left, dx: 26mm, dy: 22mm, image(logo, height: 15mm, width: 45mm, fit: "contain"))
}

// The middle column.
#place(top + center, dy: 28mm, box(width: 220mm, align(center, {
  text(9pt, tracking: 4pt, fill: muted, upper(d.site_name))
  if d.partner_name != "" {
    text(9pt, fill: muted, style: "italic")[ · in partnership with #d.partner_name]
  }
  v(5mm, weak: true)
  text(36pt, tracking: 2pt, fill: navy)[Certificate of Achievement]
  v(6mm, weak: true)
  divider(80mm)
  v(14mm, weak: true)
  text(9pt, tracking: 3pt, fill: muted, upper[This certificate is presented to])
  v(8mm, weak: true)
  fit(210mm, 40pt, 22pt, s => text(s, style: "italic", d.student_name))
  v(4mm, weak: true)
  line(length: 120mm, stroke: 0.6pt + gold)
  v(8mm, weak: true)
  text(11.5pt, fill: muted)[for successfully completing the #if training [training] else [examination]]
  v(4mm, weak: true)
  fit(220mm, 18pt, 13pt, s => text(s, weight: "bold", fill: navy, d.exam_title))
  v(5mm, weak: true)
  if training {
    text(11pt, fill: muted)[on #text(fill: navy, weight: "bold", d.completion_date)]
  } else {
    text(11pt, fill: muted)[with a score of #text(fill: navy, weight: "bold")[#d.score%]
      · #d.marks_obtained of #d.total_marks marks · #d.exam_duration]
  }
})))

// Signatures, with the seal between them.
#let label(body) = text(7pt, tracking: 2pt, fill: muted, upper(body))
#place(top + center, dy: 146mm, box(width: 210mm, grid(
  columns: (1fr, 40mm, 1fr),
  align: center + bottom,
  {
    line(length: 60mm, stroke: 0.5pt + muted)
    v(2mm, weak: true)
    label[Authorised signature]
  },
  box(width: 32mm, height: 32mm, {
    place(center + horizon, rosette(16mm, 14, 0.3pt + gold))
    place(center + horizon, circle(radius: 10mm, fill: navy))
    place(center + horizon, circle(radius: 8.6mm, stroke: 0.5pt + gold))
    place(center + horizon, text(6.5pt, tracking: 1.5pt, fill: gold, weight: "bold", upper[Certified]))
  }),
  {
    text(11pt, d.completion_date)
    v(2mm, weak: true)
    line(length: 60mm, stroke: 0.5pt + muted)
    v(2mm, weak: true)
    label[Date of completion]
  },
)))

// The id and where to check it.
#place(bottom + center, dy: -18mm, box(width: 230mm, align(center, {
  set text(7.5pt, fill: muted)
  text(font: "DejaVu Sans Mono", size: 7pt, d.certificate_id)
  [ · Issued #d.issue_date]
  if d.expiry_date != "" [ · Valid until #d.expiry_date]
  [ · Verify at #d.verify_url]
})))

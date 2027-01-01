// Modern Landscape: A4 landscape. A deep band on the left carries the
// logo, the site's name and the certificate's id; the right side has the
// candidate's name set large, the exam and the results.
//
// Invigil puts the certificate's values in data.json next to this file;
// every value is text. Logos are image files there too, or "" when there
// is none.
#let d = json("data.json")
// A training's certificate has no score, marks or duration.
#let training = d.at("kind", default: "exam") == "training"

#let ink = rgb("#0e3b43")
#let ink-light = rgb("#1d5560")
#let amber = rgb("#d99a2b")
#let muted = rgb("#5b6b70")

// fit sets a line in the largest size from max down to min at which it
// fits the width, so a long name stays on one line where it can.
#let fit(width, max, min, line) = context {
  let size = max
  while size > min and measure(line(size)).width > width { size -= 1pt }
  line(size)
}

#set document(title: "Certificate " + d.certificate_id)
#set page(paper: "a4", flipped: true, margin: 0mm)
#set text(font: "Libertinus Serif", size: 10pt, fill: rgb("#1f2a2e"))

// The band, with rings in its lower corner.
#place(top + left, rect(width: 80mm, height: 210mm, fill: ink))
#place(top + left, box(width: 80mm, height: 210mm, clip: true, {
  for i in range(14) {
    place(top + left, dx: -30mm - i * 8mm, dy: 160mm - i * 8mm,
      circle(radius: 30mm + i * 8mm, stroke: 0.7pt + ink-light))
  }
}))
#place(top + left, dx: 80mm, rect(width: 2.2mm, height: 210mm, fill: amber))

// The band's top: logo and site name.
#place(top + left, dx: 14mm, dy: 18mm, box(width: 52mm, {
  let logo = if d.partner_logo != "" { d.partner_logo } else if d.site_logo != "" { d.site_logo } else { "" }
  if logo != "" {
    box(fill: white, inset: 3mm, radius: 1.5mm, image(logo, height: 13mm, width: 46mm, fit: "contain"))
    v(6mm)
  }
  text(8pt, tracking: 3pt, fill: amber, upper[Issued by])
  v(1.5mm, weak: true)
  text(15pt, fill: white, weight: "bold", d.site_name)
  if d.partner_name != "" {
    v(2.5mm, weak: true)
    text(9pt, fill: rgb("#c9d8da"))[in partnership with #d.partner_name]
  }
}))

// The band's foot: the id and where to check it.
#place(bottom + left, dx: 14mm, dy: -16mm, box(width: 54mm, {
  set text(fill: rgb("#c9d8da"))
  text(7pt, tracking: 2pt, fill: amber, upper[Certificate ID])
  v(1.5mm, weak: true)
  text(9pt, font: "DejaVu Sans Mono", fill: white, d.certificate_id)
  v(4mm, weak: true)
  text(7pt, tracking: 2pt, fill: amber, upper[Verify at])
  v(1.5mm, weak: true)
  text(6.5pt, d.verify_url)
}))

// The right side.
#place(left + horizon, dx: 106mm, dy: -8mm, box(width: 172mm, {
  text(9.5pt, tracking: 4.5pt, fill: amber, weight: "bold", upper[Certificate of achievement])
  v(16mm, weak: true)
  text(12pt, fill: muted, style: "italic")[This is to certify that]
  v(7mm, weak: true)
  fit(172mm, 46pt, 24pt, s => text(s, fill: ink, d.student_name))
  v(5mm, weak: true)
  line(length: 80mm, stroke: 1.8pt + amber)
  v(10mm, weak: true)
  text(12pt, fill: muted, style: "italic")[has successfully completed]
  v(4mm, weak: true)
  fit(172mm, 20pt, 14pt, s => text(s, fill: ink, weight: "bold", d.exam_title))
  v(16mm, weak: true)

  let stat(label, value) = box({
    text(7pt, tracking: 2pt, fill: muted, upper(label))
    v(1.8mm, weak: true)
    text(16pt, fill: ink, value)
  })
  let divider = box(height: 10mm, line(angle: 90deg, length: 10mm, stroke: 0.5pt + rgb("#c5cfd1")))
  if training {
    stat[Completed][#d.completion_date]
  } else {
    grid(columns: 7, column-gutter: 7mm, align: left + bottom,
      stat[Score][#d.score%],
      divider,
      stat[Marks][#d.marks_obtained / #d.total_marks],
      divider,
      stat[Duration][#d.exam_duration],
      divider,
      stat[Completed][#d.completion_date],
    )
  }
}))

// Signatures and validity along the bottom.
#place(bottom + left, dx: 106mm, dy: -22mm, box(width: 172mm, grid(
  columns: (1fr, 1fr),
  column-gutter: 14mm,
  align: left + bottom,
  {
    line(length: 62mm, stroke: 0.5pt + rgb("#9aa7ab"))
    v(2mm, weak: true)
    text(7pt, tracking: 2pt, fill: muted, upper[Authorised signature])
  },
  {
    text(10pt, fill: ink, d.issue_date)
    if d.expiry_date != "" { text(8.5pt, fill: muted)[ · valid until #d.expiry_date] }
    v(2mm, weak: true)
    line(length: 62mm, stroke: 0.5pt + rgb("#9aa7ab"))
    v(2mm, weak: true)
    text(7pt, tracking: 2pt, fill: muted, upper[Date of issue])
  },
)))

// The stock certificate: A4 landscape, a double frame, the candidate's name
// in the middle and the dates along the bottom.
//
// Invigil puts the certificate's values in data.json next to this file;
// every value is text. Logos are image files there too, or "" when there
// is none.
#let d = json("data.json")

#let navy = rgb("#1a3a5c")
#let gold = rgb("#c9a84c")

#set document(title: "Certificate " + d.certificate_id)
#set page(paper: "a4", flipped: true, margin: 0mm)
#set text(font: "Libertinus Serif", size: 10pt, fill: black)

// The frames: an outer rule and a thin inner one.
#place(top + left, dx: 8mm, dy: 8mm, rect(width: 281mm, height: 194mm, stroke: 2.5pt + navy))
#place(top + left, dx: 11mm, dy: 11mm, rect(width: 275mm, height: 188mm, stroke: 0.75pt + navy))

// Top row: the partner's logo (left), the title (centre), the seal (right).
#place(top + left, dx: 28mm, dy: 18mm, box(width: 241mm, grid(
  columns: (42mm, 1fr, 42mm),
  align: (left + top, center + top, right + top),
  if d.partner_logo != "" { image(d.partner_logo, height: 14mm, fit: "contain") }
  else if d.site_logo != "" { image(d.site_logo, height: 14mm, fit: "contain") },
  [
    #text(9pt, tracking: 3.5pt, fill: navy, upper(d.site_name))
    #v(1.5mm, weak: true)
    #text(26pt, tracking: 1.5pt, fill: navy)[Certificate of Achievement]
    #v(3mm, weak: true)
    #line(length: 48mm, stroke: 1.2pt + gold)
  ],
  circle(radius: 9mm, stroke: 2pt + gold, inset: 0mm,
    align(center + horizon, text(6pt, tracking: 1pt, fill: gold, upper[Certified \ Passed]))),
)))

// The middle: who, for what, and how well.
#place(center + horizon, dy: 4mm, box(width: 233mm, align(center)[
  #text(9pt, tracking: 2pt, fill: rgb("#555555"), upper[This certificate is presented to])
  #v(4mm, weak: true)
  #text(30pt, style: "italic", d.student_name)
  #v(5mm, weak: true)
  #text(10pt, fill: rgb("#444444"))[for successfully completing the examination]
  #v(3mm, weak: true)
  #text(13pt, weight: "bold", fill: navy, d.exam_title)
  #v(5mm, weak: true)
  #let stat(value, label) = align(center)[
    #text(12pt, weight: "bold", fill: navy, value) \
    #text(8.5pt, fill: rgb("#555555"), label)
  ]
  #grid(columns: 3, column-gutter: 10mm,
    stat(d.score + "%", [Score]),
    stat(d.marks_obtained + " / " + d.total_marks, [Marks]),
    stat(d.exam_duration, [Duration]),
  )
]))

// The bottom row: signature line, the certificate's id, completion date.
#let label(body) = text(7pt, tracking: 1.5pt, fill: rgb("#888888"), upper(body))
#let rule = line(length: 40mm, stroke: 0.5pt + rgb("#aaaaaa"))
#place(bottom + left, dx: 32mm, dy: -18mm, box(width: 233mm, grid(
  columns: (1fr, 1fr, 1fr),
  align: center + bottom,
  [#rule #v(1.5mm, weak: true) #label[Authorised signature]],
  [
    #text(7pt, font: "DejaVu Sans Mono", fill: rgb("#999999"))[ID: #d.certificate_id] \
    #text(7.5pt, fill: rgb("#999999"))[Issued #d.issue_date]
    #if d.expiry_date != "" { text(7.5pt, fill: rgb("#999999"))[ · valid until #d.expiry_date] } \
    #text(6.5pt, fill: rgb("#999999"), d.verify_url)
  ],
  [
    #text(9pt, fill: rgb("#333333"), d.completion_date)
    #v(1mm, weak: true)
    #rule #v(1.5mm, weak: true) #label[Date of completion]
  ],
)))

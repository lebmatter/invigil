# Certificates

Candidates who pass can get a certificate, drawn by
[Typst](https://typst.app/docs/): a page to view, print or download as a PDF,
which is also attached to their email, with an ID anyone can verify.

## Setting it up

1. In **Admin > Certificates > Templates**, edit the default template or press
   **+ New template**.
2. On the exam's **Certificate** tab, tick **Issue a certificate to candidates
   who pass**, choose the template and set **Valid for (years)**; 0 means no
   expiry.

## Issuing

Certificates are issued per schedule, once it is complete: **Send
certificates** in **Admin > Schedules** or in the Studio's schedule menu.

Everyone who passed and has no certificate yet gets one, with an email linking
to it. Running it again is safe. For exams that need evaluation, finish the
evaluation first.

Issued certificates are listed under **Admin > Certificates > Issued**, where
one can be sent again.

## Templates

A template is a [Typst](https://typst.app/docs/) document. The certificate's
values are in a file next to it, `data.json`, all of them text:

```typst
#let d = json("data.json")

#set page(paper: "a4", flipped: true)
#align(center)[
  #text(26pt)[Certificate of Achievement]

  #text(30pt, style: "italic", d.student_name)

  passed #d.exam_title with #d.score%
]
```

| Value | |
|---|---|
| `student_name`, `exam_title` | The candidate and the exam |
| `score`, `pass_percentage` | Percentages, without the `%` |
| `marks_obtained`, `total_marks` | Marks |
| `completion_date`, `exam_duration` | e.g. `15 Jan 2026`, `60 minutes` |
| `certificate_id`, `verify_url` | The ID, and the link that checks it |
| `issue_date`, `expiry_date` | `expiry_date` is `""` when it never expires |
| `site_name`, `partner_name` | Who issues it |
| `site_logo`, `partner_logo` | Image file names, for `image(d.partner_logo)`; `""` when there is none |

The default template shows most of them, and a new template starts as a copy
of it.

### Editing and previewing

The editor compiles the template with sample values and shows the result
beside it: it does so when a template is opened, on **Preview**, and on
Ctrl+Enter (Cmd+Enter on a Mac). Click a value under the editor to insert it
at the cursor.

There is no separate validator: compiling is the check. When Typst finds
errors, the preview lists them with their line and column, and clicking one
selects that line. Warnings, such as a font that is not installed, are listed
too, but do not stop the template. A template is saved only if it compiles.

### Fonts and limits

- Typst comes with Libertinus Serif, New Computer Modern and DejaVu Sans
  Mono. For other fonts, put them in a folder and set `certificates.fonts`
  (see [Configuration](/configuration)).
- A template can read only its own folder: `data.json` and the logos.
- It cannot use the network, so `#import "@preview/..."` packages from Typst
  Universe do not load.
- Templates are not HTML, and no script runs in them or in the drawing.

### Templates from before Typst

Certificates used to be HTML pages. `--upgrade` replaces the stock HTML
template with the Typst one. A template that an admin wrote in HTML also
becomes the Typst default, with the old HTML kept at the end as comments to
copy the wording from. Delete those comments when done.

## The certificate page and PDF

`/certificate/<id>` shows the certificate to its holder, staff, and the
exam's partner, with **Download PDF** and **Print**. The email that announces
it links there and has the PDF attached. If Typst is not available, the
certificate is still issued and emailed as a link. The page then says the
drawing is unavailable, and the email has no attachment.

## Verification

Anyone with an account can check a certificate at `/verify-certificate` by
entering its ID. The page shows the candidate, exam, issuer, and the issue and
expiry dates.

Every check is recorded under **Admin > Certificates > Verification log**.

# Certificates

Candidates who pass can get a certificate, drawn by
[Typst](https://typst.app/docs/): a page to view, print or download as a PDF,
which is also attached to their email, with an ID anyone can verify.

## Setting it up

1. Pick a template. Invigil comes with three, each drawn on A4:
   - **Default Certificate**: landscape, navy and gold, with a double frame
     and a seal.
   - **Modern Landscape**: landscape, with a deep band on the left for the
     logo, the issuer and the certificate's ID.
   - **Elegant Portrait**: portrait on cream, with a rosette and a seal.

   Use one as it is, edit it, or make a copy and change that. Admins do this
   in **Admin > Certificate templates**; managers and admins in
   **Studio > Certificates**.
2. On the exam's **Certificate** tab, tick **Issue a certificate to candidates
   who pass**, choose the template and set **Valid for (years)**; 0 means no
   expiry. The tab shows the certificate as this exam's will look: its title,
   duration, pass mark and expiry, and its partner's name and logo when a
   partner is chosen, with a sample candidate. It is
   drawn again as you change them.

## Issuing

Certificates are issued per schedule, once it is complete: **Send
certificates** in **Admin > Schedules** or in the Studio's schedule menu.

Everyone who passed and has no certificate yet gets one, with an email linking
to it. Running it again is safe. For exams that need evaluation, finish the
evaluation first.

Issued certificates are listed under **Admin > Certificates**. Each has a
page of its own, `/admin/certificates/<id>`: the certificate as drawn, with
links to its candidate, exam, schedule and submission, **Email again**, the
PDF, and a **Verifications** tab listing every check of it.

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

The stock templates show most of them. A new template is named first and
starts as a copy of the default one; **Make a copy** starts one from any
other. Each template has a page, `/admin/certificate-templates/<name>`: its
editor, and **Used by**, the exams whose certificates it draws.

Templates belong to the site, not to a team: an edit changes the certificates
of every exam that uses the template, including those already issued, the
next time they are drawn. The three stock templates can be edited but not
deleted, because each upgrade would put them back. Any other template can be
deleted once no exam uses it.

### The gallery

**Studio > Certificates** shows every template drawn with sample values.
Click one to open it in the viewer: `data.json` on the left, the certificate
on the right. Change any value, such as a very long name, a partner or no
expiry date, and the certificate is drawn again with it (or press
**Preview**). The arrows (or the arrow keys) step through the templates with
the same values. **Edit** opens the template in the editor. The **Overview**
page links here from a Certificates card, for staff.

### data.json

Invigil writes `data.json` itself, each time it draws a certificate, from the
certificate's values; nobody edits the real one. To change what a
certificate says, edit the template (wording, layout), the exam (title,
validity), the candidate's name, or the site's or partner's name and logo.

The `data.json` in the viewer and in the editor's **data.json** tab is only
for previews. It starts as the sample, keeps your changes while the page is
open, and **Reset to the sample** puts the sample back. A value left out
keeps the sample's, and a logo can only be left out (`""`), as logos are
files from the settings.

### Editing and previewing

The editor compiles the template with sample values and shows the result
beside it. It compiles when a template is opened, a moment after you stop
typing (untick **Live preview** to stop that), on **Preview**, and on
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
- A logo that Typst cannot read, such as a damaged upload, is left out, and
  the preview warns about it. The certificate is still drawn.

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

Every check is recorded under **Admin > Certificates > Verification log**. A
check of a real certificate opens that certificate's page, on its checks.

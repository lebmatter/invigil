# Certificates

Candidates who pass can get a certificate: a page they can print or save as a
PDF, with an ID anyone can verify.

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

A template is a whole HTML page. These values are filled in:

```
{{ .StudentName }}     {{ .ExamTitle }}
{{ .Score }}           {{ .PassPercentage }}
{{ .MarksObtained }}   {{ .TotalMarks }}
{{ .CompletionDate }}  {{ .ExamDuration }}
{{ .CertificateID }}   {{ .SiteName }}
{{ .IssueDate }}       {{ .ExpiryDate }}
{{ .PartnerName }}     {{ .PartnerLogo }}
```

**Preview** renders the template with sample values. Scripts do not run on
certificates, and images must be uploads of this site.

## PDF attachments

The email carries a link, and, when a PDF renderer is configured, the
certificate as a PDF too. The container image includes WeasyPrint and turns
this on by default. When running the binary yourself, name a renderer in the
config:

```toml
[certificates]
pdf_command = "weasyprint - -"
```

The program reads HTML on standard input and writes the PDF to standard
output, and must be installed where Invigil runs. Details in
[Deployment](/deployment#certificates-as-pdf).

The page it is given carries a `<base>` of the site's root URL, so uploads
such as a partner's logo (`/uploads/...`) load. WeasyPrint is not a browser:
it runs no scripts, draws flexbox and grid layouts only in part, and does not
centre content vertically in table cells. Lay templates out with blocks,
table cells and absolute positions, as the default template does, and check
a template by having a certificate mailed before relying on it.

## Verification

Anyone with an account can check a certificate at `/verify-certificate` by
entering its ID. The page shows the candidate, exam, issuer, and the issue and
expiry dates.

Every check is recorded under **Admin > Certificates > Verification log**.

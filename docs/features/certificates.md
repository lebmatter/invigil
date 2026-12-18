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
{{ .StudentName }}    {{ .ExamTitle }}       {{ .Score }}
{{ .MarksObtained }}  {{ .TotalMarks }}      {{ .PassPercentage }}
{{ .CompletionDate }} {{ .ExamDuration }}    {{ .CertificateID }}
{{ .IssueDate }}      {{ .ExpiryDate }}      {{ .SiteName }}
{{ .PartnerName }}    {{ .PartnerLogo }}
```

**Preview** renders the template with sample values. Scripts do not run on
certificates, and images must be uploads of this site.

## PDF attachments

By default the email carries a link. To attach the certificate as a PDF as
well, name a renderer in the config:

```toml
[certificates]
pdf_command = "weasyprint - -"
```

The program reads HTML on standard input and writes the PDF to standard
output, and must be installed where Invigil runs. Details in
[Deployment](/deployment#certificates-as-pdf).

## Verification

Anyone with an account can check a certificate at `/verify-certificate` by
entering its ID. The page shows the candidate, exam, issuer, and the issue and
expiry dates.

Every check is recorded under **Admin > Certificates > Verification log**.

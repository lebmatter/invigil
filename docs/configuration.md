# Configuration

Invigil reads `config.toml` (or the file named with `--config`). Write a
commented sample with:

```sh
./invigil --new-config
```

[`config.sample.toml`](https://github.com/lebmatter/invigil/blob/main/config.sample.toml)
documents every setting.

## Environment variables

Any value can come from the environment instead of the file:
`INVIGIL_<SECTION>__<KEY>`, with a double underscore after the section.

```sh
INVIGIL_APP__ROOT_URL=https://exams.example.com
INVIGIL_DB__PASSWORD=...
INVIGIL_SESSION__SECURE_COOKIES=true
```

Keep credentials in the environment or a secret store, not in the file.

## Sections

| Section | What it sets |
|---|---|
| `[app]` | Listen address, public `root_url`, site name, trusted proxies. |
| `[db]` | PostgreSQL host, user, database, `ssl_mode`, pool sizes, session limits. |
| `[session]` | How long a login lasts; HTTPS-only cookies. |
| `[smtp]` | Outgoing email. Without it, mail is not sent (see [Email](#email)). |
| `[uploads]` | Where studio images go: `filesystem`, or `storage` (the recordings bucket). |
| `[storage]` | Where webcam video and screenshots go: a directory on this server (the default), Garage, Amazon S3 or Cloudflare R2. |
| `[recordings]` | How many recording uploads and playbacks stream at once, and how long one may take. |
| `[oidc]` | Single sign-on next to password login. |
| `[payments]` | Razorpay, for paid public exams. |
| `[ai]` | AI generation in the studio. |
| `[certificates]` | The `typst` program that draws certificates (default: `typst` on `PATH`), and a folder of extra fonts. |
| `[mcp]` | The `/mcp` endpoint for AI agents ([AI Agents](/features/mcp)). |
| `[api]` | The REST API at `/api/v1` for integrations ([REST API](/features/api)). |
| `[audit]` | How long the [audit log](/features/audit-log) keeps changes and access entries. |
| `[demo]` | A public [demo site](/deployment#a-demo-site) that empties and refills its own database. |

Everything below `[uploads]` is optional and off until configured.

## The minimum

```toml
[app]
address = "127.0.0.1:9000"
root_url = "https://exams.example.com"   # no trailing slash

[db]
host = "127.0.0.1"
user = "invigil"
database = "invigil"
ssl_mode = "verify-full"                 # for a database on another host

[session]
secure_cookies = true                    # whenever root_url is https
```

Set `INVIGIL_DB__PASSWORD` in the environment.

## Database session limits

The running site cancels any one statement that takes longer than
`statement_timeout`, so a few slow reports or exports cannot hold every pooled
connection while an exam is on. A connection left idle inside a transaction
for `idle_in_transaction_timeout` is closed by PostgreSQL.

```toml
[db]
statement_timeout = "15s"              # the default; "0" turns it off
idle_in_transaction_timeout = "1m"     # the default; "0" turns it off
```

`--install` and `--upgrade` connect without these limits, so a long migration
is not cut short.

## Settings in the admin area

**Admin > Settings** holds the options an admin changes without a restart:

| Setting | What it does |
|---|---|
| App: site name | Page titles, header, footer, emails and certificates. Overrides `app.site_name`. |
| App: logo and favicon | Uploaded images that replace the Invigil logo (with an optional one for dark mode) and tab icon. |
| App: contact email | Shown in the footer and on error pages; <span v-pre>`{{ .ContactEmail }}`</span> in email templates. |
| App: time zone | An IANA zone such as `Asia/Kolkata`. Schedule times typed in the studio are read in it; emails, certificates, schedule cards, API dates and recording watermarks are written in it. Empty means the server's zone (`TZ`). |
| App: theme | An accent colour for buttons and links, and whether pages open light, dark or as the visitor's system is set. |
| Allowed email domains | New accounts must use one of these. Empty allows any. |
| Sign-up | Lets anyone create a candidate account at `/signup`. |
| Single sign-on (OIDC) | Provider URL, client, button label, auto-create accounts. |
| Share text | The LinkedIn and X text on a candidate's result page. |
| AI generation | Provider, key and the text and image models. |
| Outgoing email | SMTP, Gmail or Microsoft 365. |
| Storage | Where recordings are kept (this server, Garage, S3, R2 or off), a size limit, a button to test it, how long recordings are kept (a year by default), and what they take and the room for the next week's exams. |
| Online payments | Razorpay keys. |
| Demo content | Import demo exams and quizzes. |

A change to the App settings shows at once on the server it was saved on, and
within 30 seconds on the others.

Secrets saved here are stored securely and never shown again. The wording of
the emails the site sends is under **Admin > Email templates**: each email has
a page, `/admin/email/<id>`, with its **Wording** and a **Preview** of the
wording as it stands, before it is saved.

## Email

Configure email before real use: invitations, password links and certificates
all go by mail. Until then nothing is sent. A site whose `root_url` is
`localhost` (development) writes each mail, links and all, to the server
log; any other site logs only who a mail was for and its subject, since a
password link in a log signs in whoever reads it.

```toml
[smtp]
host = "smtp.example.com"
port = 587
username = "invigil"
from = "Invigil <noreply@example.com>"
tls = "starttls"        # none, starttls or tls
```

Set the password with `INVIGIL_SMTP__PASSWORD`.

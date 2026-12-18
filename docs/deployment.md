# Deploying Invigil

Invigil is one process and one PostgreSQL database. Put a reverse proxy
that terminates TLS in front of it.

## What you need

- PostgreSQL 14 or newer, with a database and a user that owns it.
- A reverse proxy with a certificate (TLS 1.2 or newer).
- SMTP, to send invitations, password links and certificates.
- An S3-compatible bucket, only if exams use video proctoring or screen
  recording.

## Install

Binary:

```sh
make build
./invigil --new-config                  # then edit config.toml
./invigil --install --admin-email admin@example.com
./invigil --config config.toml
```

Container:

```sh
docker build --build-arg VERSION=$(git describe --tags --always) -t invigil .
docker run --env-file invigil.env invigil --install --admin-email admin@example.com
docker run -d --env-file invigil.env -v invigil-data:/data -p 127.0.0.1:9000:9000 invigil
```

The image holds only the binary, root certificates and time zone data, and
runs as an unprivileged user. Configure it with `INVIGIL_*` variables; a
config file mounted at `/etc/invigil/config.toml` is read if present. Pin
the base images in the `Dockerfile` by digest for release builds.

`--install` prints a one-time link for the first admin to set a password.
The link is valid for 7 days and is the only thing in that output that
needs care: treat it like a password until it is used.

## Settings that matter in production

```toml
[app]
address = "127.0.0.1:9000"              # only the proxy should reach it
root_url = "https://exams.example.com"
trusted_proxies = []                    # see below

[db]
ssl_mode = "verify-full"                # for a database on another host

[session]
secure_cookies = true                   # required when root_url is https
```

Set every credential from the environment: `INVIGIL_DB__PASSWORD`,
`INVIGIL_SMTP__PASSWORD`, `INVIGIL_STORAGE__ACCESS_KEY`,
`INVIGIL_STORAGE__SECRET_KEY`, `INVIGIL_OIDC__CLIENT_SECRET`,
`INVIGIL_PAYMENTS__KEY_ID`, `INVIGIL_PAYMENTS__KEY_SECRET`,
`INVIGIL_AI__API_KEY`.

### Reverse proxy

- Forward to `app.address` and pass `X-Forwarded-For`.
- **`trusted_proxies`**: login and quiz PIN attempts are limited per
  visitor address. Invigil believes `X-Forwarded-For` only from a proxy on
  the same machine, or from the addresses listed here. If the proxy runs
  elsewhere (another host, another container) and is not listed, every
  visitor appears to come from the proxy and shares one limit. List the
  proxy's address or network, nothing wider.
- Live updates use long-lived event streams on `/api/events` and
  `/api/events/quiz/...`. Do not buffer them, and allow them to stay open
  (a read timeout of a few minutes; the server sends a ping every 25
  seconds). Invigil sends `X-Accel-Buffering: no`, which nginx honours.
- Allow request bodies up to 25 MB (image uploads, exam imports).
- `GET /api/ping` answers `{"message":"pong"}` for health checks.

A minimal nginx server block:

```nginx
server {
    listen 443 ssl;
    server_name exams.example.com;
    ssl_protocols TLSv1.2 TLSv1.3;
    # ssl_certificate / ssl_certificate_key ...

    client_max_body_size 25m;

    location / {
        proxy_pass http://127.0.0.1:9000;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
    }
    location /api/events {
        proxy_pass http://127.0.0.1:9000;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_http_version 1.1;
        proxy_set_header Connection "";
        proxy_buffering off;
        proxy_read_timeout 1h;
    }
}
```

### Storage bucket (proctoring recordings)

Candidates' browsers upload webcam video and screenshots straight to the
bucket through short-lived signed URLs; the recordings never pass through
Invigil.

- Keep the bucket private. No public access, no public listing.
- Give Invigil a key that can only get, put, list and delete objects in
  this one bucket. No account-wide or wildcard permissions.
- Add a CORS rule for your site only:

```json
[
  {
    "AllowedOrigins": ["https://exams.example.com"],
    "AllowedMethods": ["PUT", "GET"],
    "AllowedHeaders": ["content-type"],
    "MaxAgeSeconds": 3600
  }
]
```

- Recordings are personal data. Decide how long to keep them and set a
  lifecycle rule on the bucket to delete older ones.
- Admin > Settings shows whether storage is configured.

Studio image uploads (question and exam images) are separate: with
`uploads.provider = "filesystem"` they are files under `uploads.path`
(`/data/uploads` in the container), served at `/uploads/...` to anyone who
has the unguessable file name. With `"s3"` they go to the same bucket under
`uploads/`.

### Payments

Paid public exams use Razorpay's hosted checkout, which is the one script
loaded from outside the site, and only on the registration page of a paid
exam. Card details go to Razorpay and never reach Invigil; it stores the
order id, payment id and amount. Refunds are made in the Razorpay dashboard.

### Certificates as PDF

A certificate is a page at `/certificate/<id>`; its holder prints it or saves
it as a PDF from the browser, and the email they get carries the link. To
also attach the certificate to that email as a PDF file, set
`certificates.pdf_command` to a program that reads an HTML page on standard
input and writes the PDF to standard output, for example `weasyprint - -`.

- The program must be installed where Invigil runs. The container image
  holds only the Invigil binary, so build your own image on top of one that
  has the renderer, or run the binary on a host that does.
- The command is split at spaces and started directly, not through a shell.
  It gets `PATH`, `HOME` and the locale and font variables, and none of the
  `INVIGIL_*` settings. A run is stopped after 60 seconds, and a file over
  10 MB is dropped.
- When the PDF cannot be made, the mail is sent with the link alone and the
  reason is logged. Invigil refuses to start if the program is not found.
- The renderer loads whatever a certificate template refers to (images,
  fonts, style sheets), from the network too. Only admins can edit
  templates; keep them to sources you trust, or block the renderer's
  outbound access.

### AI generation

Off unless `INVIGIL_AI__API_KEY` is set. When on, prompts and any reference
file a studio user attaches are sent to the provider at `ai.base_url`. Turn
it on only if that is acceptable for your question content.

## Running it

- **One instance.** Live updates, rate limits and the background jobs
  (auto-submitting expired exams, closing schedules, sending mail) live in
  the process. Do not run two copies against one database.
- **Restart** is safe at any time: sessions, exam progress and queued mail
  are in the database. Open pages reconnect on their own. Rate-limit
  counters start again from zero.
- **Back up** the database, and `uploads.path` if images are on the
  filesystem. The bucket needs its own retention policy.
- **Logs** go to standard output. Without SMTP, outgoing mail (including
  password links) is written there, so configure SMTP before real use.
- **Upgrading.** Back up the database, replace the binary, run
  `./invigil --upgrade`, then start it. `--upgrade` runs the migrations the
  database has not had yet, each in its own transaction, then creates
  whatever tables and columns are new, and adds default templates the site
  does not have. It is safe to run when there is nothing to do, and to run
  again after a migration failed: it carries on from that one. The server
  refuses to start on a database that still has a migration waiting, and on
  one that a newer version has upgraded. `--install` only creates what is
  missing and never runs a migration; `--install --upgrade` does whichever
  the database needs, which suits a deploy script.

## Before an exam with many candidates

Run the load test against a staging copy with the expected number of
candidates: see [the load test guide](https://github.com/lebmatter/invigil/blob/main/loadtest/README.md). Signing in
is deliberately expensive (bcrypt), so the start of an exam is the peak.

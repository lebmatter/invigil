# Deploying Invigil

Invigil is one process and one PostgreSQL database. Put a reverse proxy
that terminates TLS in front of it.

## What you need

- PostgreSQL 14 or newer, with a database and a user that owns it.
- A reverse proxy with a certificate (TLS 1.2 or newer).
- SMTP, to send invitations, password links and certificates.
- A [Garage](https://garagehq.deuxfleurs.fr) cluster on the private network,
  only if exams use video proctoring or screen recording.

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
    # Recordings stream through to Garage as they arrive.
    location /api/media/ {
        proxy_pass http://127.0.0.1:9000;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_http_version 1.1;
        proxy_request_buffering off;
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

### Recordings storage (Garage)

Webcam video and screenshots are kept in [Garage](https://garagehq.deuxfleurs.fr),
an open-source object store you run yourself. Garage stays on the private
network: **no browser ever reaches it**. The exam page uploads each file to
Invigil, which checks it and streams it into Garage; proctors play
recordings from Invigil, which checks their access on every request.

How an upload works:

1. The exam page asks for an upload ticket for a file of a given size.
   Invigil checks that the attempt is the candidate's own and under way, that
   the exam records that kind of media, the rate limit (one video chunk per
   5 seconds, one screenshot per 2) and the attempt's recording allowance
   (below). It picks the file's name itself.
2. The ticket is a single-use link to Invigil, good for one minute, for that
   user, name, size and type.
3. The page PUTs the file to it with its session and CSRF token. Invigil
   takes exactly the declared number of bytes, checks that the file starts
   like a WebM video or a JPEG, and streams it into Garage. At most 128
   uploads and 64 playbacks stream at once; more wait up to 5 seconds, then
   get a 503 and the page drops that chunk.

What Garage enforces, as `invigil --setup-storage` sets it up:

- Invigil's access key can read and write the one bucket and nothing else:
  not delete or reconfigure it, not see other buckets.
- The bucket has a hard size limit (`--storage-max-size`). Garage refuses
  uploads beyond it, so recordings can never fill its disks.
- No CORS rule and no anonymous access.
- Invigil's admin token can only read the cluster's status and health and
  the bucket's size (`GetClusterStatus`, `GetClusterHealth`,
  `GetBucketInfo`).

**Each attempt's recording allowance.** What one attempt may upload is capped
at 16 MiB plus, per minute of the exam (with extra time and 10 minutes of
grace), 3 MiB of video and 1 MiB of screenshots. That is about three times
what the exam page sends (150 kbps video). A tampered page that asks for the
largest chunk as often as it may hits the cap; other candidates are not
affected.

**Bandwidth.** Recordings now pass through Invigil: about 19 MB/s of
uploads for 1,000 candidates at once, plus whatever proctors watch. Size the
server's network and the reverse proxy for it: the nginx block above
passes uploads on as they arrive (`proxy_request_buffering off` on
`/api/media/`) instead of writing each one to disk first.

#### Setting it up

1. Run Garage (one node or more) on the private network, with an
   `admin_token` in its config. Expose its ports (3900 S3, 3901 RPC, 3903
   admin) to Invigil and the other Garage nodes only. For one machine,
   `dev/garage.toml` is a starting point; for several, lay the cluster out
   with `garage layout assign` and `garage layout apply` first.
2. Set `storage.bucket`, `storage.endpoint` (Garage's S3 API, e.g.
   `http://10.0.0.5:3900`) and `storage.admin_endpoint` (e.g.
   `http://10.0.0.5:3903`) in `config.toml`. Plain http is accepted only to
   this machine or a private address.
3. Run, once and after any change:

   ```sh
   INVIGIL_STORAGE_SETUP_TOKEN=<garage admin_token> ./invigil --setup-storage --storage-max-size 500GiB
   ```

   Add `--storage-single-node` for a one-node cluster without a layout. It
   makes the bucket, the access key and the read-only admin token, sets the
   size limit, removes any CORS rule, and saves the key and token in the
   database (Admin > Settings > Storage). Running it again keeps the key.
   The full admin token is read from the environment only and never stored.
4. Start (or restart) Invigil, and check **Admin > Settings > Storage**: it
   tests the bucket and shows the disks, the bucket against its limit, and
   whether the next week's proctored exams fit.

#### Retention

Recordings are personal data. **Admin > Settings > Storage > Retention**
says how many days after an attempt ends its recordings are deleted: a year
unless changed (1 to 3,650 days). Invigil deletes them hourly, oldest first,
and notes on the attempt when it did.

#### Monitoring

The Storage settings page is for planning, not alarms. Watch the Garage
nodes' disks with your own monitoring too: node_exporter on each node, and
Garage's Prometheus metrics at `/metrics` on the admin port (set
`metrics_token`). Alert well before a disk is full.

Studio image uploads (question and exam images) are separate: with
`uploads.provider = "filesystem"` they are files under `uploads.path`
(`/data/uploads` in the container), served at `/uploads/...` to anyone who
has the unguessable file name. With `"garage"` they go to the same bucket
under `uploads/`.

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
  filesystem. Recordings are deleted after the retention period; back up
  Garage's metadata directory if you need them to survive losing the
  cluster (Garage keeps snapshots of it with
  `metadata_auto_snapshot_interval`).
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

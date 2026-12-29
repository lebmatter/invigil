# Deploying Invigil

Invigil is one process and one PostgreSQL database. Put a reverse proxy
that terminates TLS in front of it.

## What you need

- PostgreSQL 14 or newer, with a database and a user that owns it.
- A reverse proxy with a certificate (TLS 1.2 or newer).
- SMTP, to send invitations, password links and certificates.
- For video proctoring or screen recording, room for the recordings: a
  directory on the server's disk (the default), or a
  [Garage](https://garagehq.deuxfleurs.fr) cluster, an Amazon S3 bucket or a
  Cloudflare R2 bucket ([Recordings storage](#recordings-storage)).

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

The image holds only the binary, root certificates, time zone data and
[Typst](#certificates), which draws certificates, and runs as an
unprivileged user. Configure it with `INVIGIL_*` variables; a
config file mounted at `/etc/invigil/config.toml` is read if present. Pin
the base images in the `Dockerfile` by digest for release builds.

Recordings go to `/data/recordings` in the container (`recordings` next to
the binary) unless `storage.provider` says otherwise: see
[Recordings storage](#recordings-storage). With `storage.provider = "garage"`
and `INVIGIL_STORAGE_SETUP_TOKEN` set, `--install` (and `--upgrade`) also
set up Garage: see [Garage](#garage).

`--install` prints a one-time link for the first admin to set a password.
The link is valid for 7 days and is the only thing in that output that
needs care: treat it like a password until it is used. Later runs (every
upgrade) print no link once the admin has a password; a forgotten one is
reset with **Forgot password**.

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

A minimal nginx setup. The first part goes in the `http` block:

```nginx
# Recording uploads are limited per signed-in session, not per address: a
# whole exam hall often shares one public address. Requests without a
# session fall back to their address (Invigil answers them 401 anyway).
map $cookie_invigil_session $invigil_media_key {
    ""      $binary_remote_addr;
    default $cookie_invigil_session;
}
# One candidate sends a chunk every 10 s and a screenshot every 30-120 s;
# after a reconnect the page catches up at under 1 request a second.
limit_req_zone  $invigil_media_key  zone=invigil_upload:20m rate=2r/s;
limit_conn_zone $invigil_media_key  zone=invigil_upload_conn:20m;
# A coarse outer limit per address, generous enough for a hall of 500.
limit_req_zone  $binary_remote_addr zone=invigil_media_ip:20m rate=100r/s;
limit_req_status  429;
limit_conn_status 429;

# Static files (about 16 MB of face-tracking models per proctored
# candidate) are kept by nginx, so exam start does not hit the app for them.
proxy_cache_path /var/cache/nginx/invigil keys_zone=invigil_static:10m max_size=1g inactive=7d;
```

and the server block:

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
    # Recording uploads stream through to storage as they arrive.
    location /api/media/upload/ {
        limit_req  zone=invigil_upload burst=20 nodelay;
        limit_req  zone=invigil_media_ip burst=500 nodelay;
        limit_conn invigil_upload_conn 4;
        client_max_body_size 11m;      # a chunk is at most 10 MiB
        client_body_timeout 30s;       # longest pause between two reads
        proxy_pass http://127.0.0.1:9000;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_http_version 1.1;
        proxy_request_buffering off;
    }
    # Proctors' players fetch many recordings at once: only the per-address
    # limit applies.
    location /api/media/recording/ {
        limit_req zone=invigil_media_ip burst=500 nodelay;
        proxy_pass http://127.0.0.1:9000;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_http_version 1.1;
        proxy_buffering off;
    }
    # Pages link static files with the release's version (?v=...), which
    # Invigil answers with a year-long, immutable Cache-Control; nginx
    # follows it, and keeps each version apart (the query string is part of
    # the cache key). proxy_cache_valid only applies to a reply without one.
    location /static/ {
        proxy_pass http://127.0.0.1:9000;
        proxy_set_header Host $host;
        proxy_cache invigil_static;
        proxy_cache_valid 200 1h;
        proxy_cache_use_stale updating error timeout;
        proxy_cache_lock on;
        gzip on;
        gzip_vary on;
        gzip_types application/javascript application/wasm text/css application/octet-stream;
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

Invigil applies its own limits behind these (upload tickets per attempt,
each attempt's allowance, transfers at once); nginx only stops a flood
before it reaches the app. With 429 from nginx the exam page keeps the file
and tries again later.

For many concurrent candidates, raise the open-file limit of nginx and
Invigil (`LimitNOFILE=65536` in their systemd units) and nginx's
`worker_connections` (8192): each candidate holds an event stream and one
or two other connections.

### Static files and caching

Every page links its scripts, styles and the face-tracking models as
`/static/<file>?v=<version>`. The version is a hash of all static files, so
it changes only when a release changes one of them, and is the same on
every server running that release. A request for the current version is
answered with `Cache-Control: public, max-age=31536000, immutable`: a
browser downloads the models once per release, not once an hour. Anything
else (no version, an old page's version, fonts that CSS loads) gets one
hour.

The files are part of the binary; nothing has to be copied next to it.

### Behind Cloudflare or another CDN

A CDN in front of the whole domain takes the exam-start rush for static
files off the server. With Cloudflare's proxy on the domain:

- Add a cache rule for `/static/*`: eligible for cache, edge TTL "use cache
  control header if present", and the query string included in the cache
  key (Cloudflare's default). Without the rule, Cloudflare may skip `.wasm`,
  `.data` and `.tflite`, which are most of the bytes.
- Do not cache anything else: pages and `/api/` answers belong to one
  signed-in person.
- Event streams (`/api/events`) work through it: Invigil pings every 25
  seconds, inside Cloudflare's idle limit.
- Recording uploads go to the storage bucket, not through the CDN.
- Set `trusted_proxies` to Cloudflare's address ranges only if Invigil sees
  them directly; behind nginx, have nginx restore the visitor address
  (`real_ip_header CF-Connecting-IP`) and list nginx as usual.

### Files from jsDelivr

MediaPipe's code (its loader scripts and WebAssembly, the bulk of the face
tracking download) and the Inter fonts come from `cdn.jsdelivr.net`, at
exact versions; the face tracking models and everything else come from
Invigil. So:

- Exam devices, exam-hall networks and Safe Exam Browser URL filters must
  allow `https://cdn.jsdelivr.net`. Without it, the exam still runs but face
  tracking does not, and pages fall back to system fonts.
- Candidates' browsers contact jsDelivr, which sees their IP addresses.
  Mention it where you tell candidates who processes their data.
- Script tags carry Subresource Integrity. The WebAssembly and fonts are
  fetched by MediaPipe and by CSS, which cannot check integrity, so they
  are trusted by pinned version; `static/vendor/VENDORED.md` lists them.
- Face tracking needs WebGL. On a browser without it, it is not started.

### Recordings storage

Webcam video and screenshots go where `storage.provider` says, which an
admin can also change in **Admin > Settings > Storage**:

| Provider | Where | Good for |
|---|---|---|
| `filesystem` (default) | Files in `storage.path` on the server (`/data/recordings` in the container) | One server. Nothing more to run. |
| `garage` | A [Garage](https://garagehq.deuxfleurs.fr) cluster you run on the private network | Your own hardware, copies on several machines, room grown by adding nodes. |
| `s3` | An Amazon S3 bucket, or any server that speaks the S3 API | Managed, durable storage. Playback is AWS egress, billed. |
| `r2` | A Cloudflare R2 bucket | Managed, durable storage without egress fees. |
| `none` | Nowhere | Sites that never record. |

Whichever it is, **no browser ever reaches the store**. The exam page
uploads each file to Invigil, which checks it and streams it on; proctors
play recordings from Invigil, which checks their access on every request.
A bucket therefore needs no CORS rule, no public access and no presigned
URLs: keep it private.

A config written before there was a choice, with `storage.bucket` set and no
provider, still means Garage. Changing the provider does not move recordings
already made: they stay where they are, and cannot be played from Invigil
until it is switched back. Change it before recordings matter, or copy them
across yourself (keys are the same in every provider:
`<attempt>/<time>-<random>.webm` and `<attempt>/screenshots/...jpg`).

::: warning Recordings are personal data
Webcam video and screen captures of candidates are personal data. Keeping
them with S3 or R2 hands them to a third party: choose the region or
jurisdiction to suit your data protection obligations, and check the
provider's data processing terms before you use it.
:::

The exam page records the webcam at up to 480 pixels wide, 10 frames a
second and 100 kbps (about 12.5 KB a second, 45 MB an hour), cut into
10-second chunks. Each candidate's first chunk is 2 to 10 seconds long, at
random, so candidates who start together do not upload in the same second.
Screenshots are JPEGs at most 1,600 pixels wide, taken every 30 to 120
seconds and on events. The webcam is recorded as WebM, or as MP4 (H.264) in
a browser that cannot record WebM, such as Safari before 18.4 and Safe Exam
Browser on older macOS; proctors play either.

On a computer that cannot keep up, the recording steps down, between
chunks, to 360 pixels at 6 frames a second and 60 kbps, then to 320 pixels
at 4 frames a second and 40 kbps, and face tracking looks at the camera
less often. The exam page steps down after two 10-second chunks in a row
that show strain: the browser reports serious CPU pressure (Chrome, Edge),
long tasks block the page a quarter of the time (Chrome, Edge), the page
misses over half of the camera's frames, or six recordings wait to be
uploaded. A computer the browser reports as having two cores or fewer, or
2 GB of memory or less, starts one level down. After five minutes without
strain the recording steps back up, waiting twice as long each time it has
to come down again (up to 20 minutes). Each change leaves a note from the
system in the attempt's messages, written by Invigil from what the page
reports. The proctor and staff see it; the candidate does not, and it is
not a warning. Upgrading to this release runs a migration that lets the
messages table hold these notes.

How an upload works:

1. The page saves each chunk or screenshot in the browser (IndexedDB) as
   soon as it is recorded, and uploads them oldest first. A file leaves the
   browser only once Invigil has stored it, or when Invigil says it never
   will (the attempt is over, its allowance is used up, the file is
   refused). A dropped connection, a busy server or a reload only delays
   it: the page tries again after 1, 2, 4 ... up to 30 seconds, with a
   random extra, and a reloaded exam page carries on where it was. At most
   200 MB wait in the browser; past that the oldest go. When the candidate
   submits, the page spends up to 20 seconds sending what is left, then
   deletes what it could not send: no page sends an ended attempt's files
   later.

   A computer may be shared, by candidates who sit one after another. Each
   file is kept with whose it is. An exam page deletes every other user's
   files as it opens, and the same user's files of another attempt after
   15 minutes; logging out deletes them all. A page never sends files but
   its own attempt's, and Invigil would refuse them.
2. For each file the page asks for an upload ticket for its size. Invigil
   checks that the attempt is the candidate's own and under way (or ended
   less than 10 minutes ago, for what was recorded before the end), that
   the exam records that kind of media, the rate limit (one video ticket
   per 5 seconds, one screenshot ticket per 2) and the attempt's recording
   allowance (below). It picks the file's name itself.
3. The ticket is a link to Invigil, good for one minute, for that user,
   name, size and type, signed with a key Invigil keeps in its database
   (`app_secrets`), so any Invigil server of the site can take the upload.
   It works once: the first upload that is stored uses it up
   (`upload_claims`). An upload that fails on the way may try the same
   ticket again.
4. The page PUTs the file to it with its session and CSRF token. Invigil
   takes exactly the declared number of bytes, checks that the file starts
   like what the ticket was for (a WebM or MP4 video, a JPEG), and streams
   it into Garage.

**Room.** Recordings can never fill the store:

- `filesystem`: Invigil keeps 5% of the disk (at least 1 GiB) free, and to
  `storage.max_size` if it is set.
- `s3`, `r2`: Invigil keeps to `storage.max_size` (no limit if empty), as
  counted from what attempts have uploaded.
- `garage`: the bucket's hard limit, which Garage enforces
  ([Garage](#garage)).

When there is no room, the exam page is told to try later: it keeps the
files in the browser (up to 200 MB) and sends them once an admin has made
room or raised the limit. **Admin > Settings > Storage** warns at 80%.

**Each attempt's recording allowance.** What one attempt may upload is capped
at 16 MiB plus, per minute of the exam (with extra time and 10 minutes of
grace), 3 MiB of video and 1 MiB of screenshots. That is about three times
what the exam page sent before its recordings were made smaller (150 kbps
video), and over four times what it sends now. A tampered page that asks for the
largest chunk as often as it may hits the cap; other candidates are not
affected.

**Bandwidth.** Recordings pass through Invigil: about 13 MB/s of uploads
(100 Mbps) for 1,000 candidates at once, plus whatever proctors watch, and
the same again from Invigil to Garage. Size the server's network and the
reverse proxy for it: the nginx block above passes uploads on as they
arrive (`proxy_request_buffering off` on `/api/media/`) instead of writing
each one to disk first.

**Transfers at once.** `[recordings]` in `config.toml` sets how many uploads
(`max_uploads`, 1,024 by default) and playbacks (`max_playbacks`, 256) one
server streams at once, and how long one may take (`transfer_timeout`, a
minute), so a stalled connection gives its slot back. More wait up to 5
seconds, then get a 503 and the page tries again later. A slot is held only
while a file arrives: at about a second per chunk, 1,024 slots carry some
10,000 candidates. Each costs about 32 KB of memory.

**One server.** Invigil runs as a single instance (see
[Running it](#running-it)). Upload tickets are already signed with a key
kept in the database and used up there, so they would work across several
servers, but live updates, rate limits and the background jobs do not yet.
To carry more candidates, give the one server more room, and move
PostgreSQL and the recordings to their own machines or a bucket
([Sizing](#sizing-how-many-candidates-at-once)). Should several servers
ever share the work, `filesystem` needs a directory they all mount (NFS,
EFS); the buckets need nothing.

#### On the server's disk

The default. Set `storage.path` (`INVIGIL_STORAGE__PATH`), or keep the
container's `/data/recordings` on the `/data` volume. Invigil makes the
directory and writes each file under a temporary name, flushes it to disk
and renames it, so a crash never leaves half a recording. Files are
readable by the app's user and group only (`0640`). Put the directory on a
volume of its own, so recordings cannot fill the disk PostgreSQL is on, and
include it in your backups if recordings must survive losing the server.

#### Amazon S3

1. Make a bucket in the region you want (e.g. `ap-south-1`). Leave Block
   Public Access on; add no bucket policy, CORS rule or website settings.
2. Make an IAM user (or role) whose policy allows `s3:GetObject`,
   `s3:PutObject`, `s3:DeleteObject` and `s3:ListBucket` on that bucket
   alone (`arn:aws:s3:::<bucket>` and `arn:aws:s3:::<bucket>/*`), and
   nothing else.
3. Set `storage.provider = "s3"`, `storage.region`, `storage.bucket`, and
   the key in `INVIGIL_STORAGE__ACCESS_KEY` / `INVIGIL_STORAGE__SECRET_KEY`
   (or in **Admin > Settings > Storage**). Leave `storage.endpoint` empty.
   For another S3 server, give its URL in `storage.endpoint` instead.
4. Set `storage.max_size` to what you are willing to pay to keep.

#### Cloudflare R2

1. Make an R2 bucket; choose a jurisdiction if you need one. Leave public
   access and custom domains off; add no CORS policy.
2. Make an R2 API token with **Object Read & Write**, limited to that
   bucket.
3. Set `storage.provider = "r2"`, `storage.bucket`, `storage.endpoint`
   (`https://<account id>.r2.cloudflarestorage.com`, as the bucket's
   settings show it, with the jurisdiction in it if you chose one), and the
   token's access key ID and secret as the keys.
4. Set `storage.max_size`.

Playback from R2 costs no egress fees, which matters when proctors watch a
lot of video.

`go test ./internal/media -run S3Live -v` checks a bucket end to end before
you use it: see the comment on `TestS3Live` for the variables it reads.

#### Garage

`invigil --install` and `invigil --upgrade` set Garage up themselves, every
time they run, when `storage.provider` is `garage` (or a bucket is
configured with no provider) and they are given Garage's admin token.
Nothing else needs doing.

1. Run Garage on the private network, with an `admin_token` in its config.
   Expose its ports (3900 S3, 3901 RPC, 3903 admin) to Invigil and the
   other Garage nodes only. For one machine, `dev/garage.toml` is a
   starting point. A cluster of several nodes needs its layout first
   (`garage layout assign`, `garage layout apply`); a single node is laid
   out by Invigil.
2. Set `storage.provider = "garage"`, `storage.bucket`, `storage.endpoint` (Garage's S3 API, e.g.
   `http://10.0.0.5:3900`) and `storage.admin_endpoint` (e.g.
   `http://10.0.0.5:3903`) in `config.toml`. Plain http is accepted only to
   this machine, a private address or a `.internal` name.
   `storage.max_size` (e.g. `500GiB`) is the bucket's size limit; without
   it a new bucket gets 90% of the smallest Garage data disk, and a limit
   set later is kept.
3. Give the install step Garage's admin token in the environment:

   ```sh
   INVIGIL_STORAGE_SETUP_TOKEN=<garage admin_token> ./invigil --install --upgrade --admin-email admin@example.com
   ```

   It waits up to two minutes for Garage to answer, then lays out a
   one-node cluster that has no layout, makes the bucket, the access key
   and the read-only admin token, sets the size limit, removes any CORS
   rule, and saves the key and token in the database. Run again, it checks
   all of that and repairs what is wrong, keeping the key. The full admin
   token is read from the environment only, never stored, and the running
   server never has it: give it to the install or upgrade step alone.
   Without it, install says whether the bucket is already set up and goes
   on. `invigil --setup-storage` does only this step.
4. Start (or restart) Invigil, and check **Admin > Settings > Storage**: it
   tests the bucket and shows the disks, the bucket against its limit, and
   whether the next week's proctored exams fit.

What Garage enforces, as `invigil --install` sets it up:

- Invigil's access key can read and write the one bucket and nothing else:
  not delete or reconfigure it, not see other buckets.
- The bucket has a hard size limit (`storage.max_size`, or 90% of the
  smallest data disk). Garage refuses
  uploads beyond it, so recordings can never fill its disks.
- No CORS rule and no anonymous access.
- Invigil's admin token can only read the cluster's status and health and
  the bucket's size (`GetClusterStatus`, `GetClusterHealth`,
  `GetBucketInfo`).

#### Retention

Recordings are personal data. **Admin > Settings > Storage > Retention**
says how many days after an attempt ends its recordings are deleted: a year
unless changed (1 to 3,650 days). Invigil deletes them hourly, oldest first,
and notes on the attempt when it did.

#### Monitoring

The Storage settings page is for planning, not alarms. Watch the disk that
holds recordings with your own monitoring too: node_exporter on the server
(or on each Garage node, with Garage's Prometheus metrics at `/metrics` on
the admin port, `metrics_token` set), or the bucket's size and bill for S3
and R2. Alert well before a disk is full.

Studio image uploads (question and exam images) are separate: with
`uploads.provider = "filesystem"` they are files under `uploads.path`
(`/data/uploads` in the container), served at `/uploads/...` to anyone who
has the unguessable file name. With `"storage"` they go to the recordings
bucket (Garage, S3 or R2) under `uploads/`.

### Payments

Paid public exams use Razorpay's hosted checkout, which is the one script
loaded from outside the site, and only on the registration page of a paid
exam. Card details go to Razorpay and never reach Invigil; it stores the
order id, payment id and amount. Refunds are made in the Razorpay dashboard.

### Certificates

Certificates are drawn by [Typst](https://typst.app), a separate program:
the page at `/certificate/<id>`, its PDF download, and the PDF attached to
the email that announces it.

- The container image has Typst at `/usr/local/bin/typst` and points
  `INVIGIL_CERTIFICATES__TYPST` at it. Nothing to set up.
- When running the binary yourself, install Typst on the host. `make typst`
  fetches the release Invigil is tested with, with its checksum checked, into
  `bin/`. Then set `certificates.typst` to its path, or put it on `PATH`.
- Without Typst, Invigil starts anyway and says so in its log. Certificates
  are still issued and emailed as a link, but cannot be shown, downloaded or
  attached until Typst is installed.
- Each certificate is compiled in a temporary folder of its own (under
  `TMPDIR`), with the template, its values and the logos. Typst can read
  nothing outside that folder, gets none of the `INVIGIL_*` settings, and has
  no network: its proxy settings point at a closed port, so templates cannot
  fetch packages or anything else.
- A run is stopped after 30 seconds, and output over 10 MB is refused. Four
  run at once on a server; the rest wait. One certificate takes about a tenth
  of a second.
- For fonts beyond Typst's own (Libertinus Serif, New Computer Modern, DejaVu
  Sans Mono), mount a folder and set `certificates.fonts`.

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
  filesystem. Recordings are deleted after the retention period; to have
  them survive losing the server, back up `storage.path` (filesystem) or
  Garage's metadata directory (Garage keeps snapshots of it with
  `metadata_auto_snapshot_interval`). S3 and R2 keep their own copies.
- **Logs** go to standard output. Without SMTP, outgoing mail is not sent,
  and only its recipient and subject are logged, never its links: configure
  SMTP before real use.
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

## Sizing: how many candidates at once

::: warning Estimates, not measurements
No end-to-end load test has been run at these sizes yet, and the load test
does not send recordings yet. The figures below are worked out from the
measured cost of each piece (requests, queries, sign-ins) and the bytes a
proctored candidate sends. Run the load test on a staging copy at your
size before relying on them.
:::

### What one live candidate costs

For a candidate with video proctoring and screen recording on:

| | Per candidate | Per 1,000 at once |
|---|---|---|
| API requests (answers, tracking, tickets, messages) | about 0.26 a second | about 260 a second, about 1,300 SQL statements a second |
| Recordings in (webcam 100 kbps, screenshots about 30 kbps) | about 16 KB a second | about 130 Mbps in, and the same again into a bucket (not with `filesystem`) |
| Recording storage | about 58 MB an hour | about 115 GB for a two-hour exam |
| Open connections | 2 to 3 | 2,000 to 3,000 |
| At exam start: sign-in | one bcrypt check, 40 ms of CPU | 40 CPU-seconds, spread over however long sign-in takes |
| At exam start: page and face-tracking files | about 16 MB, once per browser | about 16 GB, in the first minutes |
| Proctors watching | about 130 kbps per candidate watched | |

Exams without video proctoring or screen recording send no recordings:
only the API load applies, and the same server carries several times as
many candidates.

What runs out first, in order: CPU at exam start (sign-ins and the file
downloads), then outbound bandwidth at exam start (16 MB per candidate),
then disk space for recordings over the retention period. Steady-state CPU
and memory are not tight at these sizes.

### Starting points

All on one machine (Invigil, PostgreSQL and nginx, recordings on its disk or in Garage there too), with dedicated
CPUs. Shared-CPU sizes (DigitalOcean Basic droplets, EC2 `t3`/`t4g`) run
out of CPU credit or get throttled under a long, steady load: use them for
trials, not for exams.

| Size | DigitalOcean | AWS EC2 | Railway | Proctored candidates at once |
|---|---|---|---|---|
| 2 vCPU, 4 GB | CPU-Optimized 2 vCPU / 4 GB | `c7i.large` | invigil 2 vCPU / 2 GB, Postgres 1 vCPU / 1 GB, Garage 1 vCPU / 1 GB | about 300 |
| 4 vCPU, 8 GB | CPU-Optimized 4 vCPU / 8 GB | `c7i.xlarge` | invigil 4 vCPU / 4 GB, Postgres 2 vCPU / 2 GB, Garage 1 vCPU / 2 GB | about 1,000 |
| 8 vCPU, 16 GB | CPU-Optimized 8 vCPU / 16 GB | `c7i.2xlarge` | invigil 8 vCPU / 8 GB, Postgres 4 vCPU / 4 GB, Garage 2 vCPU / 2 GB | about 2,000 |
| 8-16 vCPU for Invigil, PostgreSQL and Garage on their own machines | CPU-Optimized + Managed PostgreSQL + droplets for Garage | `c7i.2xlarge`-`c7i.4xlarge` + RDS + Garage instances | | about 3,000 to 4,000, then the single-instance limit |

Memory-heavier equivalents (DigitalOcean General Purpose, EC2 `m7i`) work
as well and leave PostgreSQL more cache. A 2 vCPU size is enough only if
candidates sign in over several minutes (open the exam's doors early).

Disk: put recordings (`storage.path`, or Garage's data) on a volume of
their own (DigitalOcean Volumes, EBS `gp3`, a Railway volume), sized for
your exams over the retention period: for example, four two-hour exams of
1,000 candidates a month, kept a year, is about 5.5 TB. Garage's metadata
wants an SSD. With S3 or R2 there is no disk to size; set
`storage.max_size` to the budget instead.

Network: inbound traffic (the recordings) is not charged on DigitalOcean
or EC2; outbound (pages, files, proctors watching) counts against the
plan's transfer allowance or is billed. Railway bills egress. Check your
plan.

### Settings for each size

| Setting | 2 vCPU | 4 vCPU | 8 vCPU and up |
|---|---|---|---|
| `[recordings] max_uploads` | 512 | 1024 (default) | 2048 |
| `[recordings] max_playbacks` | 128 | 256 (default) | 512 |
| `[recordings] transfer_timeout` | 60s | 60s | 60s |
| `[db] max_open` | 15 | 25 (default) | 40 |
| PostgreSQL `max_connections` | 50 | 100 | 100 |
| PostgreSQL `shared_buffers` (same machine) | 512MB | 2GB | 4GB |
| nginx `worker_connections`, `LimitNOFILE` | 4096, 65536 | 8192, 65536 | 16384, 65536 |
| `storage.max_size` | filesystem: empty (the disk, less 5%); Garage: empty (90% of its volume); S3, R2: your budget | | |

Sign-in checks run at most half the CPUs at once, so a sign-in rush queues
instead of starving candidates already writing.

### Provider notes

- **DigitalOcean.** Recordings on a Volume mounted at `storage.path` need
  nothing else. For Garage on another droplet, use its VPC address
  (`http://10.x.x.x:3900` is accepted) and keep its ports closed to the
  internet with a cloud firewall. Spaces speaks S3 (`storage.provider =
  "s3"` with its endpoint) but is not needed.
- **EC2.** Recordings on an EBS volume at `storage.path`, or in S3 in the
  instance's region (inbound to S3 and transfer within a region are free;
  proctors' playback is not). For Garage, keep its ports to the security
  group of the Invigil instance, not `0.0.0.0/0`. The smaller sizes' network is "up to" a burst
  figure with a lower baseline; 1,000 candidates (about 130 Mbps in) is
  within the baseline of the sizes above. Put a CDN (CloudFront) in front
  of `/static/` for exams over about 1,000 candidates, to take the
  exam-start download off the instance.
- **Railway.** Run Invigil and PostgreSQL, with a volume on Invigil for
  `/data` (uploads and recordings), or Garage as a third service with its
  own volume, reached over the private network
  (`http://garage.railway.internal:3900` is accepted), or an R2 bucket. Railway's own proxy
  stands in for nginx, so the nginx limits above do not apply and Invigil's
  own limits are the only ones; check its limits on request size and
  duration against 10 MB uploads and hour-long event streams. Service and
  volume sizes are capped by your plan.

## Before an exam with many candidates

Run the load test against a staging copy with the expected number of
candidates: see [the load test guide](https://github.com/lebmatter/invigil/blob/main/loadtest/README.md). Signing in
is deliberately expensive (bcrypt), so the start of an exam is the peak.

## A demo site

Demo mode runs the same program as a public site for people to try:

```toml
[demo]
enabled = true
reset_every = "24h"   # at least 10m
```

Give it an empty database of its own and start the server, without
`--install`. At every start it **empties that database** and fills it with
sample exams, candidates, results and certificates, dated around today. After
`reset_every` it starts over by itself, and everyone is signed out. It refuses
a database holding tables it did not make, so it cannot empty a real site.
Run one server per demo database.

Visitors pick a role on the login page, with no password: candidate, examiner,
exam manager or administrator. Each candidate gets an account of their own,
registered for an exam that is open. The other three are shared.

On a demo site:

- Email is dropped, and recordings, AI, payments, single sign-on, `/mcp` and
  the REST API are off, whatever the rest of the configuration says. An exam
  with video proctoring shows the candidate their camera and records nothing.
- Settings, passwords, profiles, existing users and their roles, API tokens,
  uploads and CSV user imports cannot be changed or made.
- Pages ask search engines not to list them.

Everything else can be changed, and visitors see what others enter until the
next reset; the pages say so.

`dev/docker-compose.demo.yml` runs one with its database on
`http://localhost:9001`. To put it on the internet, use a host of its own that
cannot reach anything private, point the domain at it, open ports 80 and 443,
and write `dev/.env`:

```sh
INVIGIL_DEMO_URL=https://demo.example.com
INVIGIL_DEMO_SECURE=true
INVIGIL_DEMO_DB_PASSWORD=...
```

```sh
docker compose -f dev/docker-compose.demo.yml --profile public up --build -d
```

The `public` profile adds Caddy, which gets the certificate and is the one
proxy the app trusts for visitors' addresses. Use Docker or rootful Podman:
rootless Podman hides those addresses, and all visitors would then share one
limit of 60 logins an hour. For the same reason give the domain an A record
only, no AAAA. Do not run the demo where idle
apps are put to sleep: each start empties the site.

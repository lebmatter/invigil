<p align="center">
  <a href="docs/index.md">
    <img src="docs/public/logo-readme.svg" alt="Invigil" width="340">
  </a>
</p>

<h3 align="center">Exams &amp; quizzes, made simple.</h3>

<p align="center">
  Create proctored exams, host live quizzes and run training sessions.<br>
  Self-hosted: one Go binary and a PostgreSQL database.
</p>

<p align="center">
  <a href="docs/index.md"><b>Documentation</b></a> ·
  <a href="docs/installation.md"><b>Installation</b></a> ·
  <a href="https://demo.invigil.app"><b>Live demo</b></a> ·
  <a href="https://github.com/lebmatter/invigil/issues"><b>Issues</b></a>
</p>

<br>

<table>
  <tr>
    <td width="25%" valign="top"><b>Exams</b><br>Timed papers with live proctoring and automatic grading.</td>
    <td width="25%" valign="top"><b>Quick quizzes</b><br>Share a link or PIN; people answer at their own pace.</td>
    <td width="25%" valign="top"><b>Live quizzes</b><br>A host, timed questions and a live leaderboard.</td>
    <td width="25%" valign="top"><b>Training</b><br>Guided practice with help text and feedback.</td>
  </tr>
</table>

## Features

- **Question bank**: categories, choice and written questions, images, help text.
- **Exam studio**: papers drawn from categories, fixed or flexible schedules, batches, invite links.
- **Live proctoring**: webcam and screen recording, proctor chat, warnings, attention score, replay.
- **Evaluation**: automatic marking of choices, blind marking of written answers.
- **Certificates**: your own HTML templates, emailed to those who pass, verifiable by ID.
- **Quick and live quizzes**: by link or PIN, no account needed, Kahoot-style hosting.
- **AI generation**: draft questions and images from a topic or a reference file, with your own provider.
- **Public and paid exams**: open registration, sign-up, Razorpay checkout.
- **Analytics**: per-question statistics, trends across schedules, proctoring incidents, leaderboards.
- **Teams and partners**: keep content inside a department or an outside organisation.
- **AI agents (MCP)**: Claude and other agents work inside one team with personal tokens, every call audited.
- **REST API**: roster sync, schedules, results and certificates for an ERP or an LMS, with team tokens.
- **Single sign-on**: any OpenID Connect provider, next to password login.

Templates, CSS, JavaScript and SQL are packed into the binary. An Invigil site
starts empty; exams exported as JSON from the studio can be imported.

## Quick start

### With containers

`docker-compose.yml` runs Invigil and its PostgreSQL together, with nothing to
install but Docker or Podman:

```sh
git clone https://github.com/lebmatter/invigil.git
cd invigil

docker compose up --build -d    # or: podman compose up --build -d
docker compose logs install     # the one-time link to set the admin password
```

The site is at `http://localhost:9000`, bound to this machine only. The admin
is `admin@example.com` unless `INVIGIL_ADMIN_EMAIL` is set in a `.env` file.

```sh
docker compose logs -f app                       # server log; outgoing mail is written here
docker compose up --build -d --force-recreate    # after changing code (the data is kept)
docker compose down                              # stop; add -v to also drop the data
```

This file is for development. For a real deployment see
[Deployment](docs/deployment.md).

### From source

You need Go 1.26 and PostgreSQL 14 or newer.

```sh
make build                      # builds ./invigil with the assets packed in
./invigil --new-config          # writes config.toml; set the [db] section
./invigil --install --admin-email you@example.com
./invigil
```

`--install` creates the tables, the default email and certificate templates
and the first admin, and prints a one-time link where that admin sets their
password. It is safe to run again.

After replacing the binary with a newer version, run `./invigil --upgrade`
once before starting it.

## Configuration

`config.sample.toml` documents every setting. Any value can come from the
environment instead: `INVIGIL_<SECTION>__<KEY>`, for example
`INVIGIL_DB__PASSWORD`. Keep credentials in the environment or a secret
store, not in the file.

Optional integrations are off until configured:

| Section | What it turns on |
|---|---|
| `[smtp]` | Sending email. Without it, mail is written to the log. |
| `[storage]` | Where webcam video and screenshots go: a directory on this server (the default), Garage, Amazon S3 or Cloudflare R2. |
| `[recordings]` | How many recording uploads and playbacks stream at once, and how long one may take. |
| `[oidc]` | Single sign-on next to password login. |
| `[payments]` | Razorpay for paid public exams. |
| `[ai]` | AI generation in the studio. Prompts and reference files are sent to the configured provider. |

## Documentation

| | |
|---|---|
| **Get started** | [Installation](docs/installation.md) · [Configuration](docs/configuration.md) · [Deployment](docs/deployment.md) · [Your first exam](docs/first-exam.md) |
| **Exam management** | [Questions](docs/exams/questions.md) · [Exams](docs/exams/exams.md) · [Schedules & candidates](docs/exams/schedules.md) · [Proctoring](docs/exams/proctoring.md) · [Evaluation & results](docs/exams/results.md) · [Taking an exam](docs/exams/taking-an-exam.md) |
| **Features** | [Quizzes](docs/features/quizzes.md) · [AI generation](docs/features/ai.md) · [Certificates](docs/features/certificates.md) · [Public & paid exams](docs/features/public-exams.md) · [Analytics](docs/features/analytics.md) · [Users & roles](docs/features/users-roles.md) · [Teams & partners](docs/features/teams-partners.md) |
| **Developers** | [Building & testing](docs/for-developers/building.md) · [End-to-end tests](e2e/README.md) · [Load testing](loadtest/README.md) |

The docs are a VitePress site in `docs/`: `make docs-dev` previews it,
`make docs` builds it.

## Development

```sh
make run         # run from source, reading static/, templates/ and the SQL files from disk
make typst       # fetch Typst, which draws certificates, into bin/ (pinned, checksum checked)
make test        # everything: test-unit, then test-e2e
make test-unit   # go vet, then the Go tests with the race detector
make test-e2e    # the Cypress end-to-end tests, in a real browser
make cover       # fails if internal/core or internal/auth drop below 80%
```

The Go tests need a PostgreSQL they can create schemas in: point
`INVIGIL_TEST_DB` at it (see `internal/testutil`). Without a reachable
database the tests that need one are skipped locally and fail in CI. The
same goes for Typst: run `make typst` once, or set `INVIGIL_TEST_TYPST`. The
end-to-end tests need Node 22 or newer as well; see
[e2e/README.md](e2e/README.md).

```
cmd/invigil/      the binary: flags, wiring, --install, --upgrade
internal/core/    all the rules (no HTTP): exams, submissions, scoring, quizzes ...
internal/web/     routes, handlers, page rendering
internal/auth/    passwords, sessions, OIDC, role checks
internal/...      store, media, mailer, jobs, realtime, cache, ai, payments
models/           data types
schema.sql        tables
queries.sql       every SQL statement, by name
templates/        Go html/template pages and partials
static/           CSS, JavaScript and pinned third-party assets
loadtest/         load test of the exam-taking path
e2e/              Cypress end-to-end tests and the Go runner that hosts them
```

The API is `POST /api/<group>/<function>` with JSON or form arguments. A
reply is `{"message": ...}`; an error is a 4xx or 5xx status with
`{"message": "why"}`. Requests that change something need the CSRF token
from the `invigil_csrf` cookie in an `X-CSRF-Token` header.

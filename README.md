# Invigil

Invigil runs online exams: question banks, exams and schedules, a proctored
exam page for candidates, live proctoring, evaluation, certificates, quick
quizzes and an admin area. It is one Go binary and a PostgreSQL database.
Templates, CSS, JavaScript and SQL are packed into the binary.

It replaces exampro (a Frappe app). There is no data import: an Invigil
site starts empty. Exams exported as JSON from the studio can be imported.

## Quick start (development)

You need Go 1.26 and PostgreSQL 14 or newer.

```sh
make build                      # builds ./invigil with the assets packed in
./invigil --new-config          # writes config.toml; set the [db] section
./invigil --install --admin-email you@example.com
./invigil
```

`--install` creates the tables, the default email and certificate templates
and the first admin, and prints a one-time link where that admin sets their
password. It is safe to run again. The site is then at
<http://localhost:9000>.

After replacing the binary with a newer version, run `./invigil --upgrade`
once before starting it: it brings the database up to that version (see
[docs/deployment.md](docs/deployment.md)).

### With containers

`docker-compose.yml` runs Invigil and its PostgreSQL together, with nothing
to install but podman or docker:

```sh
podman compose up --build -d    # or: docker compose up --build -d
podman compose logs install     # the one-time link to set the admin password
podman compose logs -f app      # server log; outgoing mail is written here
podman compose down             # stop; add -v to also drop the data
```

The site is at <http://localhost:9000>, bound to this machine only. The
admin is `admin@example.com` unless `INVIGIL_ADMIN_EMAIL` is set in a `.env`
file. After changing code, rebuild and replace the containers with
`podman compose up --build -d --force-recreate` (the data is kept). This file
is for development; for a real deployment see [docs/deployment.md](docs/deployment.md).

`make run` runs from source without packing (it reads `static/`,
`templates/` and the SQL files from the working directory).

## Configuration

`config.sample.toml` documents every setting. Any value can come from the
environment instead: `INVIGIL_<SECTION>__<KEY>`, for example
`INVIGIL_DB__PASSWORD`. Keep credentials in the environment or a secret
store, not in the file.

Optional integrations are off until configured, and Admin > Settings shows
which are on (never their values):

| Section | What it turns on |
|---|---|
| `[smtp]` | Sending email. Without it, mail is written to the log. |
| `[storage]` | S3-compatible bucket for webcam video and screenshots. |
| `[oidc]` | Single sign-on next to password login. |
| `[payments]` | Razorpay for paid public exams. |
| `[ai]` | AI generation of questions in the studio. Prompts and reference files are sent to the configured provider. |

## Who can do what

| Role | Reaches |
|---|---|
| candidate | Dashboard, their exams, results, certificates |
| proctor | `/proctor` for the schedules they are assigned to |
| evaluator | `/evaluate` for the submissions they are assigned |
| partner | `/studio` and analytics, limited to their own partner's content |
| manager | Studio and analytics, within their exam teams (see below). `/admin` and its API are for admins only |
| admin | Everything |

Everyone lands on `/dashboard`, which shows each role its own blocks:
what is running and waiting (the whole site for admins, their teams for
managers, their own partner for partners), assigned proctoring and
evaluation, and the user's own exams.

### Exam teams

For training and exams that should stay inside a department, an admin
makes exam teams in `/admin/teams` and names each team's managers. A
manager can manage several teams.

- A team owns exams (with their schedules, submissions, results and
  certificates) and question categories (with their questions). What a
  manager creates goes to their team.
- A manager sees and changes only their teams' content. Content of no team
  is open to every manager, so an installation without teams works as
  before. An admin sees everything.
- Per team, the admin sets who else can see its **questions** and its
  **results**: this team only (the default), all teams, or selected teams.
  Shared questions can be read and used in the other team's exams; shared
  results cover the candidate list, scores, the results export and
  analytics. Shared content is never editable, and sharing results does not
  show the questions.
- Batches and quick quizzes are not team-owned.
- A team that still owns exams or categories cannot be deleted.

Content (categories, questions, exams, schedules, batches, quizzes) is made
in `/studio`. Users, partners, exam teams, submissions, certificates, payments and
settings are in `/admin`.

## Layout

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

## Tests

The Go tests need a PostgreSQL they can create schemas in. Point
`INVIGIL_TEST_DB` at it (see `internal/testutil`), then:

```sh
make test        # everything: test-unit, then test-e2e
make test-unit   # go vet, then the Go tests with the race detector
make test-e2e    # the Cypress end-to-end tests, in a real browser
make cover       # fails if internal/core or internal/auth drop below 80%
```

Without a reachable database the Go tests that need one are skipped locally
and fail in CI.

The end-to-end tests cover the site as its users see it: signing in, user
management and roles, exam teams, the studio, taking an exam, proctoring,
evaluation, certificates, quick quizzes and the admin page. They need Node
22 or newer as well. Each run builds the server from the working tree and
starts it on its own port with an empty database on the same test
PostgreSQL, so it does not touch a development site or its data. See
[e2e/README.md](e2e/README.md).

## Deploying

See [docs/deployment.md](docs/deployment.md). Load testing: [loadtest/README.md](loadtest/README.md).

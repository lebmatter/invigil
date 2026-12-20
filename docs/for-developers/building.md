# Building & Testing

## Build

Requires Go 1.26 or newer.

```sh
make build      # ./invigil, with templates, CSS, JavaScript and SQL packed in
make run        # run from source; reads static/, templates/ and the SQL files from disk
```

`make build VERSION=v0.1.0` sets the version that `--version` prints.

## Layout

```
cmd/invigil/      the binary: flags, wiring, --install, --upgrade
internal/core/    all the rules (no HTTP): exams, submissions, scoring, quizzes
internal/web/     routes, handlers, page rendering
internal/auth/    passwords, sessions, OIDC, role checks
internal/ops/     operations API tokens may call: argument structs, permissions, routes
internal/mcp/     /mcp, the MCP server for AI agents (personal tokens)
internal/rest/    /api/v1, the REST API for integrations (team tokens)
internal/...      store, media, mailer, jobs, realtime, cache, ai, payments
models/           data types
schema.sql        tables
queries.sql       every SQL statement, by name
templates/        Go html/template pages and partials
static/           CSS, JavaScript and pinned third-party assets
loadtest/         load test of the exam-taking path
e2e/              Cypress end-to-end tests and the Go runner that hosts them
```

## API

Every call is `POST /api/<group>/<function>` with JSON or form arguments.

- A reply is `{"message": ...}`.
- An error is a 4xx or 5xx status with `{"message": "why"}`.
- Requests that change something need the CSRF token from the `invigil_csrf`
  cookie in an `X-CSRF-Token` header.
- `GET /api/ping` answers `{"message":"pong"}`.

## Tests

The Go tests need a PostgreSQL they can create schemas in. Point
`INVIGIL_TEST_DB` at it, then:

```sh
make test        # everything: test-unit, then test-e2e
make test-unit   # go vet, then the Go tests with the race detector
make test-e2e    # the Cypress end-to-end tests, in a real browser
make cover       # fails if internal/core or internal/auth drop below 80%
```

The end-to-end tests need Node 22 or newer. Each run builds the server from
the working tree and starts it on its own port with an empty database, so it
does not touch a development site. Narrow a run with
`make test-e2e SPEC='cypress/e2e/auth*.cy.js'`.

## Load testing

Before an exam with many candidates, run the
[load test](https://github.com/lebmatter/invigil/blob/main/loadtest/README.md)
against a staging copy. Signing in is deliberately expensive, so the start of
an exam is the peak.

## These docs

The docs are a [VitePress](https://vitepress.dev) site in `docs/`.

```sh
cd docs
npm ci
npm run dev       # live preview
npm run build     # static site in docs/.vitepress/dist
```

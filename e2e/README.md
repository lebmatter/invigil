# End-to-end tests

Cypress tests that drive Invigil in a real browser: signing in, the studio,
taking an exam, proctoring, evaluation, quizzes and the admin page.

```sh
make test-e2e                                   # the whole suite, headless
make test-e2e SPEC='cypress/e2e/auth*.cy.js'    # some specs
make test-e2e-open                              # the Cypress app
make test                                       # the Go tests, then these
```

You need Go, Node 22 or newer and the test PostgreSQL the Go tests use
(`INVIGIL_TEST_DB`, see the root README). `INVIGIL_E2E_DB` names a different
server for these tests; its user must be allowed to create databases, and it
must be on this machine. The first run installs Cypress with `npm ci`.

## How a run works

`e2e/runner` (Go) does the setting up, so a run never touches the
development site on port 9000 or its data:

1. creates an empty database `invigil_e2e_<port>`,
2. builds the server from the working tree and runs `--install`,
3. starts it on `127.0.0.1:<port>` (9100 unless `E2E_PORT` says otherwise),
   with no SMTP, storage, OIDC or payments, and none of your `INVIGIL_*`
   settings,
4. serves a control API on the next port,
5. runs Cypress, then stops the server and drops the database.

Two runs on different ports do not disturb each other:
`make test-e2e E2E_PORT=9200`.

The control API is what a test uses for the few things a browser cannot do
through the site:

| Command | What it does |
|---|---|
| `cy.mail(to)`, `cy.mailLink(to, /pattern/)` | Reads the outgoing mail (nothing is ever sent). |
| `cy.setPassword(email)` | Gives a user the standard test password. |
| `cy.shiftSchedule(name, minutes)` | Moves a schedule in time, to make a running one completed. |
| `cy.sql(query, args)` | Anything else, on the throwaway database. |

It also stands in for the AI provider, with fixed answers
(`runner/fakeai.go`), so AI generation in the studio is tested without a key
or a network.

## Writing tests

- Shared commands are in `cypress/support/commands.js`: `cy.login(email)`,
  `cy.loginAdmin()`, `cy.api("studio.save_exam", {...})`, the `seed*`
  commands, `cy.toast(text)`, `cy.confirmDialog()`.
- A spec makes its own data, under names from `uid()`, and does not rely on
  another spec having run. Set data up through the API (`cy.api`, `seed*`)
  and keep the browser for what the spec is about.
- Sessions are cached per user (`cy.session`), so signing in costs one
  request per user per run. Tests of the login form itself use fresh users.
- The server limits failed logins and password links per address. Keep
  deliberate failures few.

Cypress (and its bundled Electron) is the only dependency, pinned to an
exact version in `package.json`. Crash reporting is switched off by the
runner; nothing about a run leaves the machine.

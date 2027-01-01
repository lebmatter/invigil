# Invigil migration tasks

Port of exampro to a single-binary Go app. A box is ticked only when the code is committed and its tests pass.

## Phase 1: Skeleton

- [x] Go module, Makefile (`build`, `test`, `cover`), `.gitignore`
- [x] Config loading (koanf: `config.toml` + `INVIGIL_*` env), `config.sample.toml`, `--new-config`
- [x] stuffbin embedding of `static/`, `templates/`, `queries.sql`, `schema.sql`
- [x] `schema.sql` (full data model)
- [x] `--install` (schema, first admin, default templates)
- [x] `queries.sql` loader; every named query prepared at startup
- [x] Test harness: `internal/testutil` (Postgres test DB per package, fake clock)
- [x] Core: users, roles, passwords, set/reset tokens, settings
- [x] CI workflow (`go vet`, `make test` with Postgres service)
- [x] `internal/cache`: TTL cache and rate limiter
- [x] Auth: bcrypt passwords, sessions in Postgres, CSRF, role middleware
- [x] Auth: set/reset password tokens and emails
- [x] Auth: OIDC login
- [x] Mailer: `email_outbox` + SMTP worker, editable email templates
  - [x] Outbox worker: mails are leased (`next_attempt_at`) and not locked while sending, sent 4 at a time, retried after 1 min, 5 min, 30 min and 2 h, and sent at once when queued (timed pass every 15 s as the fallback)
  - [x] `email_outbox` is `outbox` (migration 6), with a `type` per message: only `email` today, and the mailer claims only emails, so another channel (WhatsApp, SMS) adds its type and a worker of its own
  - [x] Admin > Outbox (`/admin/outbox`): every queued message, searched and filtered by type and status, with when it was queued and sent, attempts and the last error; a message's page draws it sandboxed with its password tokens hidden; failed messages are counted beside the menu link; a user's page links to theirs
  - [x] Outbox retention: sent and failed messages are deleted by the hourly retention job, in batches, a set number of days after they were queued (Settings > Email, 90 by default, 1 to 3650); pending ones are kept; `created_at` and `sent_at` come from the app's clock
  - [x] Outbox priority (migration 7): password links and exam reminders are urgent, certificates normal, registration emails bulk; due mail is claimed most urgent first, so a bulk send never holds back a reset link
  - [x] Sending rate: the mailer spaces sends to a rate a minute (Settings > Email; default 300 SMTP, 60 Gmail, 30 Microsoft Graph); a "slow down" refusal (SMTP 421/45x, HTTP 429, Gmail's rate-limit 403) puts the mail back without counting a try (for up to a day) and pauses sending
- [x] Exam emails: every registration (added by email or batch, invite link, open registration, payment, API roster) queues the `exam-assignment` email; a job every minute queues the `exam-reminder` an hour before the start for registered candidates (not those who registered within that hour, left, or whose schedule or exam is archived), and a moved start reminds them again
- [x] HTTP: Echo server, `{message}` envelope, error handling, form + JSON binding
- [x] Templates: `base.html`, FuncMap, renderer
- [x] Vendored frontend assets (pinned), website CSS, Inter fonts
- [x] `static/js/invigil.js` (`invigil` shim: call, ready, alerts, session, realtime)
- [x] Existing CSS copied unchanged into `static/css/`
- [x] Pages: `/login`, `/forgot-password`, `/set-password`, `/profile`, `/logout`
- [x] Page: `/dashboard` shell

- [x] End a user's other sessions when their password changes or is reset (`auth.EndSessions`, index on the session's user)
- [x] Vendor RecordRTC and MediaPipe (with phase 3)

## Phase 2: Content and Studio

- [x] Users core (create, roles, allowed email domains)
- [x] Partners core and tenant scope (`core.Scope`)
- [x] Question categories
- [x] Questions (validation, help section, help quiz)
- [x] Exams (validation, question picking, totals, duplicate)
- [x] Exam import/export JSON v1.0 (atomic, images embedded, reads exampro exports)
- [x] Schedules (status, end time, conflicts, invite link)
- [x] Schedule examiners and batch assignments
- [x] Batches and batch users (bulk add, create users)
- [x] Submission registration (add candidates, auto-assign from batches)
- [x] Uploads core (images only, by content) and filesystem provider
- [x] Uploads: `/api/upload` and `/uploads/:name` endpoints
- [x] Uploads: bucket provider (`uploads.provider = "garage"`, same bucket as recordings, under `uploads/`)
- [x] AI: OpenRouter client, question / help text / image generation
- [x] Studio drafts
- [x] API group `studio`
- [x] Page: `/studio` (exams, questions, users, calendar tabs; Quick Quiz tab comes with phase 7)
- [x] Studio gaps: exam image, show_result, leaderboard, examiners, batch assignments, import/export
- [ ] Studio: look over every tab in a real browser (not done yet; only HTTP and script syntax are tested)
- [x] Studio schedule menu: results CSV, send certificates, view certificate

## Phase 3: Exam taking

- [x] Submission state machine (start, end, terminate, expiry)
- [x] Answers: prepare, get question, submit response, auto-grading
- [x] Scoring (`evaluation_values`)
- [x] Messages and warnings (auto-termination rules)
- [x] Media: video / screenshot upload tickets, list, delete (through the application since the Garage move, below)
- [x] Tracking info and attention score
- [x] Realtime SSE hub (`/api/events`)
- [x] Sweeper job (auto-submit expired, Not Attempted)
- [x] API group `submission`
- [x] Pages: `/exam`, `/exam/:submission` (result, show-result policy); `/my-exams` redirects
- [x] Image fields accept only uploaded files; option text and explanations sanitised
- [x] Certificate link on the result page
- [x] Pages: `/exam/invite/:code`, `/exams/register/:id`, `/open-exams`; `schedule.accept_invitation`, `payment.register_for_free`
- [x] `/dashboard` candidate cards and completed exams
- [x] Dashboard: certificate and leaderboard links

## Phase 4: Proctor and evaluate

- [x] Examiner load balancing and reassignment (`core.Reassign`; its admin screen comes with phase 5)
- [x] API group `proctor`; page `/proctor`; proctor cards on `/dashboard`
- [x] Page `/proctor-archive`
- [x] API group `evaluate`; page `/evaluate` (blind marking, candidate answers escaped)
- [x] `/dashboard` proctor and evaluator cards

## Phase 5: Admin

- [x] `/admin` shell and role gating (admin: everything; manager: no Users, Settings, Email templates)
- [x] Overview tab (counts, running schedules, latest submissions); later moved to `/dashboard`
  - [x] chart: exams started per day, last 14 days (with a table view)
- [x] Schedules tab (board with counts, bulk add, force terminate with typed confirmation, recompute, results CSV, invite link, archive link)
  - [x] 30s auto-refresh of a running schedule's board; export of all answers (CSV); send certificates
- [x] Submissions tab (search/filter, detail, extra time, reassign, terminate, messages, video, screenshots)
  - [x] gaze charts in the detail view (drawn on request)
- [x] Users tab (list/search, create + invite, roles, enable/disable, password link)
  - [x] CSV import (email, first_name, last_name, roles; up to 1000; failures reported per line)
- [x] Partners tab (CRUD, members)
  - [x] logo upload control
- [x] Certificates tab (templates with sandboxed preview, issued, verification log); templates are admin-only
- [x] Payments tab: read-only ledger with search and status filter
- [x] Settings tab (site settings, integration status without values)
- [x] Admin > Settings > App: site name, logo (and one for dark mode), favicon, contact email, default time zone, accent colour, default light/dark/system theme; used by every layout, emails (`{{ .ContactEmail }}`), certificates, server-written times, API dates (`models.DateTime` in the site zone), naive studio times and recording watermarks; cached 30 s per server
  - [x] storage connectivity test (reason for a failure goes to the server log only)
- [x] Email templates tab

## Phase 6: Certificates, email, analytics, payments

- [x] Certificate templates and rendering (`/certificate/:id`, printable HTML under a no-script CSP)
  - [x] optional `certificates.pdf_command` (HTML on stdin, PDF on stdout; no shell, own environment, 60 s, 10 MB) attaches the certificate as a PDF to its email, through SMTP, Gmail and Microsoft; `outbox.certificate_id` marks the mail and the PDF is made when it is sent; without it, or when it fails, the mail goes with the link alone
  - [x] certificates drawn by Typst instead of HTML: templates are Typst source (`certificate_templates.source`, migration 2) reading `data.json`; `/certificate/:id` shows the SVG with Download PDF and Print, `/certificate/:id/certificate.pdf`, and the PDF goes with the email; each run in its own temp folder with no network, no site settings, 30 s, 10 MB, 4 at once; `certificates.typst` (default `typst` on PATH, missing = warn and send links only) and `certificates.fonts`; HTML templates turned into the Typst default with the HTML kept as comments on install/upgrade
  - [x] template editor compiles on open, on Preview and on Ctrl+Enter, shows the SVG beside the source, lists Typst errors and warnings by line (click selects the line), inserts values with a click; save refuses a template that does not compile
  - [x] Typst pinned with checksums in `dev/fetch-typst.sh`, used by the Dockerfile (back to a scratch image), `make typst` and CI
  - [x] three stock templates installed and kept up to date (Default Certificate redrawn as Classic landscape, Modern Landscape, Elegant Portrait); they fit long names and titles, are listed first, and cannot be deleted
  - [x] Admin > Certificate templates is its own page (table, like Email templates); Studio > Certificates for staff: gallery of templates drawn with sample values (`/studio/certificate-template.svg`, kept per source and values), a viewer that steps through them, and the editor inline; the editor is shared (`cert_editor.html`, `cert-editor.js`) and previews live as you type; Make a copy; a new template may not take a used name; managers write templates too
  - [x] a logo Typst cannot decode is left out with a warning instead of stopping every certificate
  - [x] previews take a data.json: the studio viewer is data.json beside the drawing, the editor has a data.json tab, both share the values (`get_certificate_sample`; previews may change known values only, logos only to none); Certificates card on the studio overview for staff; the exam editor's Certificate tab previews the chosen template with the exam's title, duration, pass mark and expiry, and the chosen partner's name and logo (previews take `partner`)
- [x] Certificate issue (per schedule), email with link, resend; links on result page and dashboard
- [x] `/verify-certificate` (signed-in, logged, rate limited)
- [x] Notification emails (exam assignment, certificate)
- [x] Leaderboard (`/leaderboard/:submission`; names only, own submission or staff)
- [x] API group `analytics`; page `/exam-analytics` (summary, question stats, incidents + CSV, schedule comparison)
- [x] Razorpay: order, verify (`[payments]` config; keys from env only; schedule taken from the order; checkout script is the one remote asset)

## Phase 7: Quick Quiz and partner pages

- [x] Quiz core (join, answer, finish, results, leaderboard, host controls); participant token, server-side timing, PIN guess limit, restart archives
- [x] API groups `quiz`, `quizstudio`; room stream `GET /api/events/quiz/:uuid`; `quiz.get_live_state` polling fallback
- [x] Page `/quiz/:uuid`, `/quiz/:uuid/host` and `/quiz/:uuid/leaderboard`
- [x] Studio Quick Quiz tab (incl. AI drafts and import from the question bank)
- [x] Pages `/partner/exam/:name`, `/partner/schedule/:name`; API group `partner` (scoped; `/partner` redirects to the studio)

## Phase 8: Hardening and release

- [x] Coverage gate green (80% on `internal/core`, `internal/auth`)
- [x] Load test retargeted: `loadtest/` rewritten as a Go tool (`seed`, `run`), tried locally with 40 candidates
- [x] Dockerfile (scratch image with Typst for certificates; unprivileged user; built and started locally)
- [x] `docker-compose.yml` for development (app, one-shot install, PostgreSQL; started locally with podman)
- [x] Deployment notes (`docs/deployment.md`) and overview (root `README.md`)
- [x] Login limit counts failed attempts only; `X-Forwarded-For` believed only from `app.trusted_proxies`
- [x] Root `README.md` (the overview; `docs/overview.md` was folded into it)
- [x] Studio and admin on a sidebar layout with Oat UI and the Invigil theme (`templates/console.html`); `/admin` and `/api/admin/*` for admins only; each section has an address (`/studio/:section`, `/admin/:tab`)
- [x] Dashboard on the same layout and theme (sidebar shows Studio to staff and partners only, Admin to admins only)
- [x] `/open-exams` on the same header and theme, without the sidebar (guests get "Log in"); "Open exams" link in the sidebar
- [x] Public layout (`templates/public.html`) for `/open-exams`: centred logo, login at the right end, slot for header links, footer
- [x] Front end on Alpine throughout, no jQuery: alerts, dialogs and navigation are Alpine stores drawn by the layouts; every page script is an Alpine component (camera, recording, gaze and canvas charts stay plain JS); `x-feather` directive for icons; vendored jQuery removed
- [x] One `/dashboard` for every role, built from blocks: counts and running schedules (staff site-wide, partners their own), 14-day chart (staff), latest submissions (admin), proctoring and evaluation work, own exams, open exams; `/admin/overview` and `admin.get_overview` removed
- [x] Exam teams: `exam_teams`, managers of one or more teams, `team_id` on exams and question categories; `core.Scope` narrows managers to their teams (content of no team stays open to all managers); per-team visibility of questions and results (team, all teams, selected teams), read-only for the other team; `/admin/teams`; team pickers and "results only" / "read only" states in the studio. Existing databases get the columns from `schema.sql` on `--install`
- [ ] Exam teams: look over `/admin/teams` and the studio's team pickers in a real browser (only HTTP and script syntax are tested)
- [x] `--upgrade` with versioned migrations: `store.Migrations` (numbered, in Go, each in its own transaction and recorded in `schema_migrations`), run before `schema.sql`; a new database starts with all of them marked; the server refuses to start with one waiting or on a database from a newer version; `--install --upgrade` does whichever is needed (used by the compose file). No migration exists yet
- [x] End-to-end tests in a real browser (`e2e/`, Cypress): Go runner with a throwaway database and server, control API and fake AI provider; specs for login, users, roles, teams, settings, studio, questions, quizzes, exam taking, results, proctoring, evaluation, certificates, analytics, partner pages. `make test` runs `test-unit` then `test-e2e`
- [x] Fix the app bugs the end-to-end tests found (studio categories, question delete and counts, exam edit defaults, schedule examiner check, quiz key and hosted play, chat input, question 1 warnings, recording error dialog, gaze note, analytics charts); no test is skipped
- [x] Background user import: `user_imports` table (now `bulk_imports`) and a worker (`jobs.RunImports`); `admin.import_users` queues the CSV and `admin.get_user_import` reports progress, which the dialog follows; resumes after a restart from the row it reached; up to 20,000 users; the uploaded file is dropped when the import ends
- [x] Studio batch CSV import runs in the background: `studio.import_batch_users` queues the file on `user_imports` (`batch_id`) and `studio.get_batch_import` reports progress, which the Batches section follows (also after a reload); the worker makes each row a candidate whatever roles the file names, needs a first name, and adds the user to the batch. `studio.create_users_and_add_to_batch` stays for the one-user form, inside the request, up to 50 rows
- [x] Demo exams: the two exampro sample exams (World Capitals Quiz, mixed; Earth and Space Quiz, choices) ship with the program as export documents (`internal/core/demo/`). Admin > Settings > Demo imports each with one click; `exams.demo_key` (unique) marks the imported exam, so a demo exam is imported once, also when it has been renamed since
- [x] `/practice`: the exam page over a paper drawn from the mixed demo exam, with chat and camera on, for anyone signed in, shown as the last card on `/open-exams`. The run stays in the browser (`static/js/practice.js` answers the page's API calls from sessionStorage); the server stores nothing and no video is recorded. Removed again 2026-12-22: demo mode (below) takes its place
- [x] Demo quick quizzes: one simple (Earth and Space Quick Quiz) and one hosted, Kahoot-style (World Capitals Live Quiz), from the same sample questions (`internal/core/demo/quiz_*.json`). Admin > Settings > Demo imports each once (`quizzes.demo_key`, unique), as a draft with a random PIN, ready to publish; a copy of one is an ordinary quiz
- [x] Studio is one page again, as in exampro: a "Studio" title with its sections (Exams, Exam Questions, Quick Quiz, Batches) as tabs under it. Each tab keeps its address (`/studio/:section`) and switches in place
- [x] Calendar is a page of its own (`/calendar`, `static/js/calendar.js`), linked in the sidebar below Studio; `/studio/calendar` redirects there
- [x] Admin sections are each one list (`dataTable` in `static/js/admin.js`, drawn by `templates/partials/admin/datatable.html`): search, filters on the columns with few values, sorting on a column header, pages of 20, 50 or 100. A row opens its record in a dialog: the edit form (exam, partner, team, user, email, certificate template), the board (schedule), the attempt (submission), or its facts (payment, issued certificate, verification). The paged calls take `page_size`, `sort` and `dir`; the sort column is one of a fixed set per list
- [x] Admin > Exams (`/admin/exams`, `admin.get_exams`, `admin.get_exam_options`): every exam of the site, with all of an exam's settings and its question categories in the dialog (read and saved through the studio's calls)
- [x] Candidates (no role besides candidate) get `/my-exams` in place of the dashboard: live, upcoming and completed exams as cards on the public layout, in the style of `/open-exams`; `/dashboard` sends them there (`?tab=` becomes a `#section`), and `/studio`, `/calendar` and `/admin` send them to the dashboard and so on to My exams. The public header has Open exams and My exams for a candidate; `/profile` is on the public layout too, one row per setting
- [x] `/dashboard` is gone: `/studio` opens on an Overview tab for admins, managers, partners, proctors and evaluators. Live exams with their counts and warnings, a section of shortcut cards per role held (Admin, Proctoring, Evaluation, Exam authoring), and activity for 24 h / 7 d / 30 d / all time (exams held, candidates, done, pass rate, awaiting evaluation, chart of exams started). Every number is scoped: site, teams, partner, or for a proctor/evaluator without content scope only their assigned submissions. `/dashboard` redirects (candidates to My exams, everyone else to the studio); Studio is the sidebar's home and My exams is in it for everyone
- [x] Overview: exam authoring as the website's large feature cards; no Admin section, the sidebar's admin links carry site-wide counters instead (exams, upcoming schedules, awaiting evaluation, partners, teams, active users), read only when the sidebar renders for an admin
- [x] Overview charts, from a new `internal/analysis` package (its own queries and tests, to build further analysis on): attempts by outcome for every role; for authors the busiest exams (pass rate, waiting, terminated, linking to their analytics), drop-off, score distribution with the pass mark, the next 14 days and the evaluation backlog; for admins load by hour and attempts by partner and team; for proctors warnings by type and their noisiest sessions; for evaluators their queue by age, turnaround and throughput. Submissions record `evaluated_at`
- [x] No answer is saved but left unscored at exam end: `close` locks the submission row (`lock-submission`, `FOR UPDATE`) from the scoring read to the close in one transaction, and `save-answer` only updates while the submission is Started, waiting on that lock (`FOR SHARE`); a save that loses is refused. Test `TestAnswerDuringCloseIsCountedOrRefused` saves an answer between the scoring read and the close
- [x] Database session limits: `[db] statement_timeout` (default 15s) and `idle_in_transaction_timeout` (default 1m), `0` for off, sent as startup parameters on the site's pool (`config.AppDSN`); `--install` and `--upgrade` connect without them. Tests: config defaults, explicit 0, env override, validation; a live connection cancels a slow statement (57014)
- [x] `[db] max_idle` defaults to `max_open` (was 10) and is capped at it, so bursts at exam start and end do not close connections the next burst has to open and re-prepare. Test `TestMaxIdleFollowsMaxOpen`
- [x] Password work is capped (`core/passwords.go`): every bcrypt hash and compare (login, the unknown-email dummy check, change and set password) holds one of `Opt.PasswordChecks` slots, default half the CPUs and at least 1, so a sign-in burst cannot starve candidates already in an exam. A check that waits 10 s for a slot gets a 503 "try again in a few seconds", which the login throttle does not count as a failed attempt. Tests: busy when full (not 401), waits for a freed slot, never more than the cap at once
- [x] Login timing does not reveal which emails have accounts: every attempt runs exactly one bcrypt compare at the site's cost, against a per-Core dummy hash (made at start-up, at the configured cost; it was made at the minimum cost) for an unknown email, an account without a password, or an over-long password. Test `TestLoginTimingDoesNotRevealAccounts` checks one compare at the configured cost on every failure path
- [x] Forgot-password and sign-up do not reveal which emails have accounts through timing: they answer "ok" first and look up the account, make the token or account and queue the mail afterwards (`App.background`, waited for at shutdown by `App.Wait`). Sign-up checks the allowed email domains for every address before any lookup (an outside-domain address with an account used to get "ok", one without a 400). Test `TestAccountWorkIsNotTimed`: nothing is queued or made before the response; the same refusal for an outside-domain address with or without an account
- [x] Proctor board video listing scales with new chunks, not exam length: `proctor_video_list_batch` takes `since` (per tile, the newest chunk the page has) and signs only chunks newer than that less `videoSinceOverlap` (upload URL lifetime + 10 s, for late uploads); the page merges them and asks for a full, re-signed listing on first load and every 10 min (URLs last 15). One query loads the batch's submissions with their exams' video setting (`get-video-tiles`); bucket listings run 8 at a time; the per-submission cache (15 s, never pruned) is gone. The board's offline check compared ms with seconds and never fired: it now uses the server's clock (`now` in the response) and 30 s. Tests: only new chunks signed, late upload picked up, bad since = full, since opens no other tile, listings parallel but bounded, `since` and `now` over HTTP
- [x] One paper that fails to close no longer stops the sweeper: `Sweep` pages through the due list by id (`query-due-submission-ids` takes the last id seen), skips a failure and reports the failures together (count and the first); `SweepOnce` logs it and goes on while batches are full. The four pages that sweep before showing (proctor archive, issue certificates, results export, schedule board) no longer fail on another paper's error. Tests: a failing first paper with five good ones (all five closed, error names it, a batch of 2 gets past it, the pages load), and a full backlog drained despite a skipped paper
- [x] Versioned static links: `assetVersion` (hash of every file under /static/, stable across restarts and servers) is appended by the `asset` template function to every static link (all templates; a test fails on any that is not) and given to scripts as `invigilBoot.assetVersion` (gazer.js versions the MediaPipe files); `?v=` of the current version is answered `public, max-age=31536000, immutable`, anything else an hour. Docs: static caching, nginx follows Cache-Control (`gzip_vary on`), Cloudflare cache rule for `/static/*`
- [x] MediaPipe code (loader scripts with SRI, SIMD and plain WebAssembly) and the Inter fonts load from jsDelivr at pinned versions (`TestExternalResourcesArePinned`); only the MediaPipe models stay embedded (static 33 MB → 5.9 MB, every moved file checked byte for byte). gazer.js skips face tracking without WebGL and stops it after 3 failed frames in a row (it used to refetch the WebAssembly every frame). Docs: VENDORED.md, deployment "Files from jsDelivr" (allow-list, candidate privacy note)

## Safe Exam Browser

- [x] `exams.require_seb` ("Require Safe Exam Browser" on the exam's Proctoring tab in the studio and admin): turns screen recording off (SEB blocks screen capture), off for Training, copied with the exam and in exports. An SEB badge marks such exams in the studio list and selection, the admin exam dialog, and a Browser column and filter in Admin > Exams
- [x] Config generation (`core/seb.go`): settings plist (unencrypted XML) and its Config Key (SEB-JSON: keys sorted case-insensitively, nothing escaped, empty dictionaries and `originatorVersion` left out); one-time launch tokens (`seb_launches`, hashed, 5 min, used once, pruned hourly a day after expiry); `SubmissionRequiresSEB`, cached 30 s
- [x] Routes: `/api/seb/launch`, `/seb/:token/config.seb`, `/seb/:token/start` (signs the candidate in inside SEB), `/seb/quit`; `/exam` checks the Config Key hash SEB for Windows sends, `/api/seb/verify` takes the hash SEB's JavaScript API gives on macOS and iPad; either marks the session as in SEB for that submission, and the submission calls (tracking too) turn down the candidate's session otherwise. Proctors and staff are not held to it
- [x] Candidate side: outside SEB, `/exam` of an SEB exam is `exam_seb.html` (none of the exam's scripts): "Start exam in Safe Exam Browser" and a dialog that explains SEB, links the download for the candidate's device (Windows/macOS: safeexambrowser.org, iPad/iPhone: App Store; Linux, Android and Chromebooks told to use another device), the steps, and Open in Safe Exam Browser (`static/js/seb.js`). In SEB no fullscreen prompt; Quit Safe Exam Browser on the result and alert pages
- [x] My exams card: "Start Exam in Safe Exam Browser" (or Continue) and a Safe Exam Browser badge
- [x] End-to-end spec `e2e/cypress/e2e/49-seb.cy.js`: the setting and its badges in the studio and admin, the dialog's download per device (stubbed user agent), the exam opening in "SEB" (its JavaScript API stubbed) and not without it
- [ ] Try it in a real Safe Exam Browser (Windows, macOS, iPad) against an HTTPS address: that SEB takes the unencrypted XML config from the sebs:// link, the Config Key it reports matches ours (SEB's verbose log prints its "JSON for Config Key"; keep one as a test fixture), the camera works, and the quit link closes it

## MCP access

Plan: `/home/mattra/.claude/plans/check-how-flowctl-implemented-luminous-crescent.md`. Admins grant MCP permissions to an exam team; its managers (and admins) make personal API tokens for that team, holding some of the grant, lasting 7, 30 or 90 days; every call is checked again and narrowed to the team.

- [x] Schema (`mcp_team_grants`, `api_tokens`, `audit_log`), permission catalogue (`core.Permissions`; a write implies its read), grants, tokens (`inv_pat_`, SHA-256 only, 10 live per user, revoked on a new password) and `AuthenticateToken` (live token, enabled user still in charge of the team, enabled grant, token ∩ grant), audit log
- [x] Strict team Scope (`core.MCPScope`): only the bound team's rows, never content of no team nor another team's shared content; what it saves stays in the team. List queries match `COALESCE(team_id, '')` against the scope's teams, "" standing for no team
- [x] Profile: API tokens (create, shown once with the Claude Code command and an `mcpServers` snippet, list, revoke), for admins and managers of a granted team while `[mcp] enabled`; `auth.get_token_options`, `get_tokens`, `create_token` (20 an hour), `revoke_token`; admin calls `get_mcp_grants`, `get_mcp_grant`, `set_mcp_grant`, `get_tokens`, `revoke_token`, `get_audit_log`; token and grant changes are audited (channel `web`). `[mcp]` config section
- [x] Admin: MCP access per team (in the team dialog: on/off, permissions, longest lifetime), Admin > API tokens (`/admin/tokens`): every token with revoke, and the audit log, both searchable
- [x] `/mcp` endpoint (`internal/mcp`): stateless Streamable HTTP on the standard library (no SDK dependency): one JSON-RPC message per POST, `initialize`, `ping`, `tools/list` (only the tools the token may call now), `tools/call`; bearer token only (outside the session and CSRF group), Origin checked, body capped, rate limited per token, protocol versions 2025-06-18, 2025-03-26, 2024-11-05; every tool call audited (ok, denied, error), arguments not kept. 404 "turned off" while `[mcp] enabled` is false
- [x] Tools (31), each with a strict argument struct that is both its JSON Schema and its checks (unknown arguments refused at every depth, lengths, ranges, enums, patterns): questions (list, get, breakdown, create category, create up to 50, update, reading time), exams (list, get, questions, save with a safe subset of settings, duplicate), schedules (list, get, ongoing, examiners, save), candidates (list, register existing candidate-only accounts), submissions (list, get, extra time up to 60 min, reassign), results (per schedule, summary, questions, incidents), evaluations (pending, answers, marks, finish). Nothing deletes, terminates, grants roles or touches batches (batches belong to no team). Candidates shown as a per-token pseudonym without `pii:read`
- [x] Docs (`docs/features/mcp.md`, linked from the sidebar, configuration and teams pages) and end-to-end spec `e2e/cypress/e2e/15-mcp.cy.js` (grant in the team dialog, token made on the profile and shown once, used at `/mcp` until revoked, admin token list and audit log); the e2e runner turns MCP on
- [x] Try it from a real Claude Code against a running server (connected 2026-12-20)

## REST API for integrations

Plan: `~/.claude/plans/invigil-rest-api-for-integrations.md`. Team tokens (made by admins, no person behind them) for ERPs and LMSes, with the MCP rules: one team, the grant caps every token, checked on every call, no deletes, `pii:read`, audited, rate limited.

- [x] Grants per channel (`team_grants`, mcp and api; migration 1 moves the MCP grants), team tokens (`inv_tok_`, REST only, at most 20 live per team, 30 to 365 days), personal tokens MCP only; API catalogue (no evaluations, adds `candidates:create`); `[api]` config; admin calls for both channels and `create_team_token`; team dialog has MCP and API access
- [x] Shared operations package (`internal/ops`): each operation has one argument struct (schema and checks), a permission, and an MCP tool name and/or a REST route; `/mcp` lists the MCP ones
- [x] Team-scoped core (`internal/core/integrations.go`): attempt detail and extra time by team; results and certificates feeds since a time with cursor paging by (time, id), changes shown once 5 s old; roster sync (`SyncCandidates`): existing enabled candidate-only accounts registered and never changed, new candidate accounts only with `candidates:create` and within allowed domains, staff and disabled accounts refused alike, idempotent per row
- [x] `/api/v1` (`internal/rest`, standard library): 32 routes over the shared operations plus `/me` and `/openapi.json` (OpenAPI 3.1 from the argument structs); team tokens only, outside the session and CSRF group, no CORS; strict input (unknown query parameters and body fields refused, a name from one place only, GET takes no body, JSON only, body capped); `{"data": ...}` answers, feeds with `next_cursor`, `{"error": {"code", "message"}}`; 201 on creation; `Idempotency-Key` on POST/PUT/PATCH kept a day (same answer again, 422 if reused for another request); `X-RateLimit-*` headers and 429 with Retry-After; every call audited (channel api). New API-only operations: create/update exam and schedule, roster sync, results and certificates feeds. Development compose and the e2e runner turn it on
- [x] Admin > API tokens: "New team token" (team, permissions within its API grant, 30 to 365 days; shown once with a curl example), Kind column and filter, Channel column and filter on the audit log; end-to-end spec `e2e/cypress/e2e/16-api.cy.js` (grant in the team dialog, token made and shown once, exam, schedule and roster made through the API, staff email refused, results feed, revoked → 401, audit log)
- [x] Docs (`docs/features/api.md`: team tokens, permissions, every call, errors, retries, rate limit, roster sync and gradebook recipes; linked from the sidebar, configuration, teams and MCP pages)
- [x] No launch links (decided 2026-12-20): the API never issues links that sign a candidate in, since one leaked or misused would let its holder sit exams as that candidate. Candidates sign in to Invigil themselves (password or SSO); accounts made by roster sync are emailed a set-password link, as batch uploads are
- [ ] Signed webhooks for finished results and issued certificates (polling the feeds for now)

## Recordings on Garage

Decided 2026-12-21: recordings move from S3/R2 to a self-hosted Garage cluster (v2.6), kept on the private network; every recording passes through Invigil. Blobasaur, MinIO and SeaweedFS were weighed and set aside (no presigned URLs/auth/listing; archived upstream; heavier to run).

- [x] `internal/media`: Garage client over the S3 protocol (path style, region `garage`, endpoint https or http only to this machine or a private address), streaming `Put` (unsigned payload) and `Get` with Range; no AWS/R2 options, no presigned URLs, no public endpoint
- [x] Garage admin API v2 client; usage report (health, bucket bytes/objects against its quota, each storage node's data and metadata disks, free space on the fullest disk)
- [x] `invigil --setup-storage` (full admin token from `INVIGIL_STORAGE_SETUP_TOKEN` only): layout for one node, bucket, access key with read and write only (owner denied), no CORS, hard size limit, abort unfinished multipart uploads after a day, read-only admin token scoped to GetClusterStatus/GetClusterHealth/GetBucketInfo; saves key and token in the settings; idempotent
- [x] Uploads through Invigil: single-use ticket (1 min, bound to user, key, size, type) to `PUT /api/media/upload/:token` (session, CSRF, SEB); exact byte count, WebM/JPEG signature checked, streamed to Garage; at most 128 uploads and 64 playbacks at once (5 s wait, then 503)
- [x] Playback through Invigil: `GET /api/media/recording/:sub/*`, proctor or staff checked (remembered a minute), recording names only, Range/206/416, type from the name, `Cache-Control: private`, sandbox CSP
- [x] Per-attempt recording allowance: 16 MiB + 3 MiB/min video + 1 MiB/min screenshots over the exam's minutes, extra time and 10 min grace (`submissions.media_bytes`, reserved atomically when a ticket is made)
- [x] Retention: Admin > Settings > Storage, default 365 days (1 to 3650); hourly job deletes recordings of attempts ended longer ago, marks `recordings_purged_at`, retries what failed
- [x] Admin > Settings > Storage: Garage fields (no public endpoint), retention, usage report with warnings (cluster not healthy, a disk or the bucket 80% full, next 7 days' proctored exams not fitting the free space or the quota); `admin.get_storage_report`
- [x] Development compose: `garage` (no published ports, `dev/garage.toml`), set up by `install`
- [x] Tests: media unit tests against a fake S3 and admin API, `TestGarageLive` against a real Garage (streamed put, quota, Range, no anonymous access, no CORS, app key cannot change the bucket, read-only token cannot write; skipped without `INVIGIL_TEST_GARAGE_*`), core (tickets, receive, playback, allowance, retention, report), web (upload and playback over HTTP), e2e settings spec
- [x] Docs: deployment (how it works, setup, allowance, bandwidth, retention, monitoring, nginx `/api/media/`), proctoring, configuration, sample config
- [x] Signed upload tickets (HMAC-SHA256, key made once in `app_secrets`, shared by every server), single use through `upload_claims` (released when storing fails, so the same ticket may be tried again; expired claims deleted by the retention job): uploads may land on any server
- [x] `[recordings]` config: `max_uploads` (1024), `max_playbacks` (256), `transfer_timeout` (1 min, read/write deadline on the connection and the storage call)
- [x] An attempt takes recordings for 10 minutes after it ends (from its deadline if closed late), for what the page recorded before the end
- [x] Exam page: recording queue in IndexedDB (`static/js/recordingQueue.js`; memory where unavailable): oldest first, separate video and screenshot lanes paced to the ticket rate, retries with randomised backoff up to 30 s, same ticket after a failed PUT, survives a reload, drops only what the server will never take, 200 MB cap; up to 20 s flush on submit; last partial chunk queued; first chunk 2–10 s at random; recording at most 480 px wide, 10 fps, 100 kbps; e2e spec for busy server and reload
- [x] Screenshots at most 1,600 px wide, JPEG quality 0.8 (a 4K screen cost about 1 MB a shot); e2e spec `63-screen-capture`. Webcam rate in the docs and comment corrected to 12.5 KB a second (it said 45 KB)
- [x] Adaptive webcam recording (`static/js/recordingQuality.js`): normal 480 px / 10 fps / 100 kbps, reduced 360 / 6 / 60, minimal 320 / 4 / 40, face tracking 10 / 7 / 5 fps. Down after two strained 10 s chunks (CPU pressure, long tasks over 25%, under half the camera frames handled, 6+ files waiting; frames and long tasks not counted while hidden); up after 5 calm minutes, doubling to 20 after each fall back; small computers (≤ 2 cores or ≤ 2 GB) start reduced. The watermark canvas now draws only at the recording's rate. Each change is a General candidate message, not a warning. Specs: `64-recording-quality`, and the exam page in `42-exam-rules`
- [x] Recording quality notes are proctor-only System messages: `submission.post_recording_quality` (level, from, reasons) → `core.PostRecordingQuality` writes the text (`core.RecordingLevels`, known reasons only), sender System, General, warning type `recordingquality` (migration 4 widens the check), proctor notified, 10 a minute; `Messages` leaves them out for the candidate. The proctor's chat shows System messages in the middle. Tests: core, migration, e2e `42-exam-rules`, `50-proctor`
- [x] `TestRecordingQualityMatchesThePage` reads `static/js/recordingQuality.js` and fails when its levels (width, fps) or reasons differ from `core.RecordingLevels` and `recordingQualityReasons`
- [x] Safari before 18.4 records MP4 only: RecordRTC asked it for WebM, got MP4 under its default, and every chunk was refused as not WebM. The page now picks WebM, else MP4 (`RECORDING_TYPE`), always with the browser's MediaRecorder (`recorderType`); the queue sends `format` with the ticket and the chunk's own Content-Type. The server makes `.mp4` tickets (`VideoUploadURLAs`), checks the `ftyp` box, lists `.mp4` chunks with the `.webm` ones and serves them as `video/mp4`. Tests: core `TestMP4Chunks`, e2e `42-exam-rules` (a browser without WebM records real MP4, stored and played back)
- [x] Recordings on a shared computer: the queue keeps each file with its owner (the user's email); an exam page deletes other users' files (and ownerless ones) as it opens, the same user's other attempts' after 15 min (was 1 h); an ended attempt deletes what it could not send after the 20 s flush; logging out deletes the whole `invigil-recordings` store. E2e `42-exam-rules`: recordings on a shared computer
- [x] Connection pool to Garage kept open for as many uploads as run at once (Go's default kept 2 per host, so nearly every upload opened a new connection)
- [x] Plain http to Garage also allowed to `*.internal` names (Railway, EC2 private DNS)
- [x] Deployment docs: nginx rate limits per session and per address for `/api/media/`, static file cache, open-file limits; sizing per candidate and starting sizes for DigitalOcean, EC2 and Railway with settings (estimates until the load test sends recordings)
- [x] `--install` and `--upgrade` set Garage up on their own when given `INVIGIL_STORAGE_SETUP_TOKEN` (wait up to 2 min for Garage, lay out a one-node cluster, bucket, key, limit, monitor token; repair on every run); `storage.max_size`, default 90% of the smallest data disk for a new bucket, a later limit kept; `--storage-single-node`, `--storage-max-size` and the compose `storage-setup` step removed; checked on a fresh stack with empty volumes
- [ ] Later (decided 2026-12-21): one-click installs without an `/install` web page: install on first start (`app.auto_install`, admin from `INVIGIL_ADMIN_EMAIL`, link in the log or by email, a database lock so one instance installs), a Railway template, and cloud-init for DigitalOcean and EC2
- [ ] Load test: simulate recording uploads (ticket + PUT of a 125 KB chunk every 10 s), then replace the sizing estimates with measurements
- [x] A real exam's webcam chunks go through to storage and play back in a browser (e2e, filesystem provider)
- [ ] Prometheus alerting on Garage's `/metrics` and node disks in the real deployment

## Recordings: filesystem by default, Garage, S3 or R2 (decided 2026-12-23)

Garage is optional: every recording already passes through Invigil, so a directory on the server does the job for one server. `storage.provider`: `filesystem` (default, `storage.path`), `garage`, `s3`, `r2`, `none`; a config with a bucket and no provider stays Garage. Buckets stay private (no CORS, no presigned URLs) whichever provider.

- [x] `media.Disk`: keys as paths under one directory through `os.Root` (no escape by name or link), temporary file + fsync + rename, Range reads, empty directories removed; `Space` (statfs) and `Usage` (walk)
- [x] `media.Bucket` (was `Garage`): one S3 client for Garage, S3 (virtual-hosted on AWS, path style with an endpoint) and R2 (region `auto`); `media.Open` picks the store
- [x] Size limit kept by Invigil for filesystem, S3 and R2 (`storage.max_size`, from `submissions.media_bytes`, cached 30 s), 5% (at least 1 GiB) of a local disk kept free; no room → 503 on the ticket, so the page keeps the file and retries
- [x] Usage report: filesystem (files, disk), S3/R2 (uploaded bytes against the limit), Garage as before
- [x] Admin > Settings > Storage: provider choice, size limit, directory shown read-only (config only); keys not carried to another provider
- [x] `uploads.provider` `"storage"` (`"garage"` still accepted); `--setup-storage` only for Garage
- [x] Container: `INVIGIL_STORAGE__PATH=/data/recordings`; dev compose on the filesystem, `docker-compose.garage.yml` adds Garage
- [x] Tests: disk store (escapes, links, partial uploads, ranges, concurrency), provider signing and addressing, `TestS3Live` against any bucket (run against Garage as s3 and r2), core room and report, settings, recording over HTTP on disk, e2e settings and a real webcam chunk stored and played back
- [x] Docs: deployment (providers, room, S3 and R2 setup with least-privilege keys, data protection note), configuration, proctoring, sample config
- [ ] Run `TestS3Live` against a real Amazon S3 bucket and a real R2 bucket (only Garage, as s3 and r2, so far)
- [ ] A tool to copy recordings from one provider to another (switching does not move them)

## Phase: One design system (Oat), no Bootstrap (decided 2026-12-22)

Every page on the Oat layouts (`public.html`, `console.html`) with our own CSS on its tokens; CSS and templates first, then the scripts.

- [x] Result, leaderboard, certificate, verify, invitation, registration and error pages on the public layout
- [x] Quick Quiz pages on the public layout; a quiz's theme only changes colour tokens
- [x] Evaluate, analytics and partner pages on the console layout
- [x] Proctor dashboard and archive (native dialogs; the review of one candidate is one shared partial)
- [x] Exam page and practice (native dialogs; high contrast only changes tokens; e2e for text size and contrast)
- [x] Remove `base.html`, Bootstrap, Feather, flatpickr and the old website stylesheet, and the code that served them
- [x] Chart.js 4.6.3 (jsDelivr, pinned, SRI) instead of the old chart library; charts use the theme's colours and follow light/dark
- [x] `bootstrap-calculator.js` renamed to `calculator.js`
- [x] CSS clean-up: dark mode, contrast and phone widths checked on every page; the pastel tints are theme tokens; no one-off inline styles; `.icon` only sizes drawings, not buttons
- [ ] Dead scripts removed

## Audit log of changes

Plan: `~/.claude/plans/invigil-audit-log.md`. Decided 2026-12-21: one row per business action written in core right after the change succeeds (not row triggers; built: not in the change's transaction, so a crash in between can lose a row, never a change); `audit_log` extended with `kind` (call, change, access), `entity`, `entity_id`, `changes` JSONB (`{"field": [old, new]}` from `audit_diff(to_jsonb(old), to_jsonb(new))`), `meta` JSONB, `request_id`. Bulk actions are one row. Page views are not logged, only sensitive reads. Candidate runtime is not logged. No personal data copied in (people are ids, personal fields recorded as "changed", secrets dropped, shown masked per viewer). Visible with the same scope as the rest of the app: admins all, managers their teams (and shared teams by kind), partners their partner, tokens their team; access-control and settings rows admin only.

- [x] Migration: new columns (incl. `owner_team`, `owner_partner`, `share_kind`, `admin_only`), entity, user, team and partner indexes, `audit_diff()` with personal and secret field lists; `core.Actor` (user, token, channel, IP, request id) on `Scope`; record helper; tests (create, delete, no-op writes nothing, skipped and secret fields, values over 4 KB hashed, personal fields stored as "changed", secrets dropped)
- [x] Staff actions on candidates: marks, finish evaluation, extra time, terminate exam/schedule, reassign, automatic terminations (the candidate's own end is candidate runtime, not logged)
- [x] Access control: roles, enable/disable, create/update user, teams and managers, partners, grants, tokens (web token audit moved onto the helper)
- [x] Exams, schedules, questions, categories, quizzes, batches; bulk adds and imports as one row (counts, ids up to 1000, import id)
- [x] Settings and templates (secrets skipped)
- [x] Access rows for exports, recording playback and downloads (one per actor, entity and hour)
- [x] Token transport keeps only denied/error rows for writes; joined to core rows by request id
- [x] Retention (changes 730 days, access 90 days, configurable) in an existing sweeper
- [x] Scoped audit query (one SQL filter from `Scope`, like the list queries) with tests per role: admin, manager, strict, shared team, partner, own actions, token with and without `pii:read`; names masked per viewer, IPs admin only, search inside scope
- [x] Audit log page of its own: `/audit` with an "Audit log" sidebar link (after Calendar) for admins, managers and partners, one page for all, rows scoped and masked; table with cursor paging, drawer with the diff, filters in the query string (time, actor, entity, kind, channel, outcome, team, search); `audit.get_audit_log`, `get_audit_entry`, CSV export (logged); Admin > API tokens audit table replaced by links to `/audit?token=...`
- [x] History panels on exam, schedule, submission and user pages linking to `/audit?entity=...&id=...`; `get_audit_log` token op behind a new `audit:read` permission
- [x] Docs (`docs/features/audit-log.md`) and e2e spec for the page per role; `15-mcp` and `16-api` read the audit log on `/audit`


## Record pages instead of dialogs

Decided 2026-12-30: a row of an admin list opens as a page of its own with tabs (studio tab design, `.panel` per section), at an address that can be shared; dialogs stay for confirmations and small forms. Done section by section, schedules and submissions first.

- [x] Routing: `/admin/<section>/<id>[/<tab>]` (`adminRecords` in `handlers_admin.go`, `RECORDS` in `admin.js`); an unknown tab leads to the record's first; Back and Forward move between a list and its records; the link back returns to the list as it was left (search, filters)
- [x] DataTable `rowHref`: a row's first cell links to its page, so Ctrl/Cmd-click, middle click and "Copy link" work; a plain click stays in the page
- [x] Shared layout (`templates/partials/admin/record.html`): link back, loading and "cannot be shown" states, page head, tabs, panels
- [x] Schedule page: Candidates (add, table; a row links to the attempt's page), Actions (results, invite link, force terminate)
- [x] Submission page: Overview, Messages, Recordings; Recordings has two views at their own addresses, video and screenshots (/recordings) and gaze (/gaze), each loaded when first opened
- [x] Gaze metrics redrawn in the app's own type and ink (light or dark), sharp on dense screens and redrawn on resize: attention score card, donut with the time by state, lane timeline; one partial (gaze.html) shared by the admin page and the proctor modals; lane colours unchanged except No Face, which lightens in dark mode (`--gaze-noface`)
- [x] Exam page: the seven tabs of the old dialog; `/admin/exams/new` for a new exam, which moves to its own address once created; deleting returns to the list
- [x] Team page: Details, Sharing, Managers, MCP access, API access, Tokens; a new team is made in a small dialog (its name is its address) and then opens; the token dialogs stay dialogs
- [x] User page (`/admin/users/<id>`, the id, not the email): Details, Roles, Submissions (`get_submissions` takes `candidate`, a user id); `get_user`; a new user is made in a dialog and then opens
- [x] Partner page: Details, Members; a new partner is made in a dialog and then opens; members and team managers link to their user page
- [x] Certificate page (`/admin/certificates/<id>`): the drawing and its facts, linked to their records; Verifications (`get_certificate_verifications` takes `certificate`); `get_certificate`. A check of a real certificate in the log opens its page
- [x] Payment page (`/admin/payments/<id>`): Details; Their orders (`get_payments` takes `schedule` and `candidate`); `get_payment`. Record pages write dates as the tables do (`DataTable.date`); facts are one shared block (`facts` in record.html)
- [x] Email template page (`/admin/email/<id>`): Wording; Preview, of the wording as it stands, saved or not; History
- [x] Certificate template page (`/admin/certificate-templates/<name>`): Template (the editor), Used by (`get_exams` takes `certificate_template`); a new template or a copy is named in a dialog, then opens
- [x] Import page (`/imports/<id>[/failures]`): Summary, Failed rows; a running import is read again until it ends. The shared record blocks (`partials/record.html`) serve every page, not only the admin's
- [x] Audit entry page (`/audit/<id>[/changes|/history]`): Details, Changes, Record's history (the log of the same record); admins open the record's own page

## Team dialog in tabs

- [x] Admin > Teams: the team dialog has tabs (Details, Sharing, Managers, MCP access, API access, Tokens); the last four wait until a new team is saved; permissions show only while access is on; what is not saved on one tab survives saving another
- [x] API tokens moved into the team's Tokens tab (its team and personal tokens, new team token, revoke; `get_tokens` takes `team`); the API tokens page and sidebar link are gone and `/admin/tokens` leads to `/admin/teams`


## Demo mode

Decided 2026-12-22: a public demo is the ordinary program with `[demo] enabled`, not a separate build; it replaces the practice exam.

- [x] `internal/demo`: `Reset` empties a database it made itself (marker table `invigil_demo`; any other database with tables is refused) and installs the schema; `Seed` makes users, a team, a batch, both demo exams and quizzes, a finished sitting with certificates, one waiting to be marked, two open exams and an upcoming one, through the core on a movable clock
- [x] The server resets and seeds at every start, and restarts itself in place after `demo.reset_every` (default 24h, at least 10m); `--install`, `--upgrade` and `--setup-storage` are refused
- [x] Login page with one click per role (`auth.demo_login`); each candidate is a new account registered for the open exam; "Demo, resets in ..." in the header leads back to it
- [x] Email dropped; storage, AI, payments, OIDC, MCP and API forced off; the exam page shows the camera and records nothing (`no_recording`); calls that would lock others out or change how the site runs are refused (`demoLocked`)
- [x] `dev/docker-compose.demo.yml` (port 9001), docs (deployment, configuration), tests (config, reset and seed, pages and locked calls)
- [x] `public` profile of the demo compose file: Caddy with its certificates, on a fixed address that is the app's one trusted proxy
- [ ] Put demo.invigil.app on demo mode


## Import dialogs

- [x] Studio > Questions: **Import CSV** into the selected category (`studio.import_questions`); columns as `static/templates/questions.csv`; up to 2,000 rows; every row is checked and all or none are saved, failures listed by line
- [x] Every file import opens a dialog that links a template served from `/static/templates/` (users, batch users, questions, exam JSON); the batch CSV import and the exam import moved into dialogs; core tests import the shipped templates
- [x] Bulk imports page (`/imports`, sidebar link for admins, managers and partners): the history of every import (`user_imports` renamed `bulk_imports` by migration 3, with `kind`, `target` and `filename`; question and exam imports recorded whether saved or refused); `imports.get_imports` (paged, by kind) and `imports.get_import` (with failures); admins see all, others their own; an Import menu opens the same dialogs, which moved into one shared partial (`templates/partials/import_dialogs.html`, `static/js/imports.js`) used by the admin page, the studio and this page


## One data table

Decided 2026-12-24: one table component for every list, UI only; the list calls are unchanged.

- [x] `static/js/datatable.js` and `static/css/datatable.css` (scoped to `.dt`): search, typed filters (text, number, date, choice, yes or no) with match all or any, sort and hide from a column's menu, pages or "Older", phone card layout; search, filters, sort and page in the address (Back works); `destroy()`. A list the server pages offers only the filters its call takes, one choice each; a list loaded whole filters every column in the browser
- [x] Admin page: all twelve lists (`dataTable` in `static/js/admin.js` mounts it in `templates/partials/admin/datatable.html`); the old Alpine table and its CSS are gone
- [x] Audit log (`/audit`): the table with "Older"; old links (`?entity=&id=`, `?token=`, `?team=`) still open the right view
- [x] Bulk imports (`/imports`): the table with "Older", filtered by kind


## Partners in the studio

Decided 2026-12-24: no separate partner pages; partners work in the studio, which shows each role what its scope allows.

- [x] `/partner/exam/:name`, `/partner/schedule/:name`, `/partner/export/results`, the `partner` API group and `static/js/partner.js` removed
- [x] Studio calls `get_exam_questions`, `get_exam_question_options`, `add_exam_question`, `remove_exam_question` (an exam's Questions dialog, for exams whose partner manages the questions), `send_certificates` and `GET /api/studio/export_results` (full export for staff, candidates and results for a partner)
- [x] Partners get the exam menu (Questions, Analyse exam), the schedule menu (certificates, results CSV, analytics; no Edit or invite link) and "+ Add" candidates; the add result names the addresses it could not add
- [x] Go tests and the partner e2e spec drive the studio

## Live monitor

Decided 2026-12-24: exampro's Schedule Dashboard comes back as `/monitor`, for admins, managers and partners, in place of links into the studio.

- [x] `core.MonitorLive` (the running schedules in scope) and `core.MonitorSchedule` (counts, time left, proctoring of those sitting, warnings by kind, flagged, results so far with a score spread, papers to be marked, candidates with progress, sitting first); partners get no proctoring figures
- [x] `/monitor` (live cards, reloads every 30 s), `/monitor/<schedule>` (refreshes every 15 s while live; filters and search), `monitor.get_live`, `monitor.get_schedule`; "Live monitor" in the sidebar
- [x] The overview's live cards open the monitor from the card itself (no "Open schedule" link); the studio's Live banner, its schedule menu and the admin board link to it; the studio's `?exam=&schedule=` links are gone
- [x] Core, web and e2e tests (`26-monitor.cy.js`, the partner's view in `56-partner.cy.js`, roles)

## Analysis page

Decided 2026-12-24: one `/analyse` page for admins, managers and partners, with an Exam ▸ Schedule ▸ Candidate picker. Every card is the same width, and the cards change with the level picked and with the caller's scope. It replaces `/exam-analytics` and the studio overview's hidden chart cards. Proctoring figures (warnings, attention, gaze, proctor and evaluator names) are for staff only, as in the live monitor. Partners do not get them.

- [x] analysis package: `OnePeriod`, and scope-wide `Alerts`, `Noisy` and `PassRates` in place of the per-proctor record. Per exam, schedule or attempt: `Statuses`, `Attempts`, `WarningTimes`, `Proctors`, `Evaluators`, `Answers` and `Messages`
- [x] `core.Analyse`: checks exam → schedule → candidate in that order through the scope, fills the picker lists, and builds the cards of each level (all exams 11, exam 14, schedule 14, candidate 9). Site cards are for admins, proctoring cards for staff, and question cards follow question sharing. The overview stops computing its chart data
- [x] `/analyse` page and `analyse.get`. The cards are drawn as SVG (`static/js/svg-draw.js`, `static/js/an-page.js`, `static/css/analyse.css`). Clicking a row opens that exam, schedule or candidate, and the address keeps the picks. "Analyse" is in the sidebar
- [x] `/exam-analytics` redirects there. The old analytics API calls, page, JS and CSS are removed; the incidents CSV stays. The studio, monitor and calendar links point to the new page, and Chart.js is no longer loaded
- [x] Overview: the hidden chart cards and their JS and CSS are removed, and the Analysis section links to the page
- [x] Web tests (`analyse_test.go`) and e2e (`55-analyse.cy.js`, which checks that every card has the same width; roles, teams, studio, calendar and partner specs updated)

## Archive and delete

Decided 2026-12-30: every record in the admin and studio lists can be archived (a flag; it leaves the lists and takes no new activity) or deleted (for good, with a confirm that offers to archive instead). Both cascade: a schedule or submission of an archived exam, a submission of an archived schedule and a question of an archived category count as archived through their parent, worked out when read, so bringing a parent back never brings back a child archived on its own. Kinds: exams, schedules, submissions, partners, teams, certificate templates, question categories, questions, quizzes (by their status). Deleting an exam or schedule is refused while candidates have paid for it, and archiving or deleting waits while an attempt is under way. Candidates keep their results and certificates.

- [x] Schema: `archived_at`/`archived_by` on the eight tables; `recording_deletions`, the queue of recordings of deleted attempts
- [x] Core: `SetArchived`, `DeleteImpact` and `Delete` for every kind; the delete of an exam, schedule or submission queues its attempts' recordings in its transaction and deletes them after, and the retention job retries what is left (deleting an exam used to leave its recordings in the bucket). Reads fill `archived`, `archived_via` and `archived_on`. Tests: archived through a parent, a child archived on its own kept, running attempts, recordings deleted and retried, payments, permissions, content and config kinds
- [x] Archived records leave the lists and pickers and take no new activity: exam, schedule, category and submission lists take an `ArchiveFilter` (live by default); public listing, invite and registration links, adding candidates, batch auto-assign, new schedules on an archived exam and attempt starts are refused; archived questions (or of an archived category) are never picked or counted as available; archived certificate templates leave the exam picker; archived or inactive partners leave the pickers. Proctor and evaluator queues are left as they are. Tests for each
- [x] API: `archive`, `delete`, `delete_impact` (kind, name) under `/api/admin` and `/api/studio`; `get_exams` and `get_submissions` take `archived` and answer `archived_total`; `get_schedules` (admin) answers every schedule with its flag; partners, teams and certificate templates carry theirs. An exam whose certificate template is archived keeps it in its form. Web tests
- [x] DataTable: `archive` (an "Archived N" button beside View that shows the archived rows alone, kept in the address as `archived=1`; a badge on each archived row, "Archived with exam" when through a parent; `toggle: false` for a list that holds both) and `rowMenu` (a "..." button closing each row, danger actions last)
- [x] Admin page: exams, schedules, submissions (and a user's), partners, teams and certificate templates get the Archived button and row menu; every record's "..." menu has Archive/Unarchive and Delete, and an archived record says so above its tabs with Unarchive. The delete dialog (`static/js/archive.js`, shared with the studio) lists what goes, offers Archive instead, says why when it cannot delete, and wants the name typed when attempts go. The old confirm-and-delete of exams, partners, teams and templates is gone; specs updated (13, 14, 52, 54, 58)
- [x] Studio: categories and quizzes get an "Archived N" button by their search (`studio.get_archived_categories`); categories and saved questions a "..." menu with Archive/Unarchive and Delete, and an Archived badge; the quiz menu Archive, Unarchive (back as a draft) and Delete. The question editor's Remove and the quiz Archive use the shared dialog; `archive.js` loads for partners too
- [x] e2e: `65-archive.cy.js` (archiving an exam from its row with its schedules and submissions, the Archived views and badges, the record banner and Unarchive, deleting a schedule with attempts by typing its name or archiving instead, a paid exam kept, a studio category and question); 31 and 35 updated

## Header in place of the sidebar

Decided 2026-12-30: no sidebar. The app's header is the public pages' header, as wide as the page (76rem), and every page of the app keeps to that width too.

- [x] Header sections by role: Studio for everyone but a candidate; Live monitor and Analyse for admins, managers and partners; Proctor (`/proctor`) for proctors and Evaluate (`/evaluate`) for evaluators; then a menu (Admin for an admin, with the admin sections and their counters; More for a manager or partner) with Audit log and Bulk imports. Candidates have none. Calendar moved to the account menu. The public layout uses the same header. On a phone the sections are a scrolling row under the logo
- [x] Record pages: three cards a row at most in a tab
- [x] Web tests (header by role) and the e2e specs that used the sidebar

## Proctoring rules: which warnings end the exam

Decided 2026-12-31: besides tab changes, each exam chooses whether monitor changes, fullscreen exits, a lost webcam and a lost face end it, and when. Monitor changes and fullscreen exits are counted (1–100); a lost webcam or face is timed in seconds without a break (10–600). Defaults: a lost webcam or face ends the exam after 60 seconds (as the docs already said, though the page never sent the timeouts); monitor changes (after 3) and fullscreen exits (after 5) only warn unless turned on. A covered lens counts as no face; there is no brightness check.

- [x] Schema and migration 5: the eight `exams` columns with defaults and bounds; `models.ProctorRules`, embedded in the exam and the exam page's payload; `ExamInput`, validation, copy, export and import (an older file gets the defaults). The server ends an attempt by the rules, and ignores a webcam or face timeout when its rule is off or the exam has no video proctoring. Tests: limits, rules off, defaults, no video, migration
- [x] Exam settings: the rules in the Proctoring section of the studio and admin exam forms (`templates/partials/exam_rules.html`, `examRules` in console.js); a threshold is greyed while its rule is off, the webcam and face rules show only with video proctoring and fullscreen not with Safe Exam Browser. e2e: 20 and 58
- [x] Exam page: a face out of view for 5 seconds is warned (`noface`, at most every 30 seconds) with a banner, and with its rule on a countdown that ends the exam (`nofacetimeout`) and stops when the face is back; a lost webcam counts down the same way (`nowebcamtimeout`), and a camera plugged back in, or **Reconnect camera**, reloads the page without a tab-change warning; nothing is timed when face tracking cannot run; Start waits for a face once face tracking runs. e2e (42): fullscreen limit, the start gate, face warned and timed out, face rule off, webcam timed out, with a stand-in for the face tracker
- [x] Docs: proctoring (warnings, the rules and their defaults), exam settings, taking an exam
- [x] Admin > Question categories (`/admin/categories`, `admin.get_categories`, `admin.get_category`) and Admin > Questions (`/admin/questions`, `admin.get_questions`, `admin.get_question`), in the Admin menu after Exams: every category and question of the site, paged, searched, sorted and filtered on the server (team, partner; category, type, difficulty), with the Archived button and row menu. A category's page lists its facts, moves it to another team (`studio.set_category_team`) and lists its questions; a question's page shows it as written (options and the right one, accepted answers, help) with Archive/Delete. "Open in the Studio" goes to `/studio/questions?category=<name>`, which opens that category. Spec `66-admin-question-bank.cy.js`; 12 counts 13 admin links
- [x] Admin edits the question bank: a category's page renames it (`core.RenameCategory`; questions and exams follow by `ON UPDATE CASCADE`), moves it to a team and sets its help reading time (`admin.save_category`; the name first, so a taken name changes nothing). A question's page is its editor, with Question (text, category, difficulty, marks, four options with correct and explanation, or four accepted answers), Help (when, type, URL or text, quick quiz) and Images (question, options, help; uploaded) tabs at their own addresses; saved by `studio.update_question`, and a new category by `admin.move_question` (`core.MoveQuestion`: an update still never moves a question). Save waits for what is missing and says it. Go tests and spec 66
- [x] Admin adds to the question bank: "+ New category" on Admin > Question categories (dialog: name, team; `studio.create_category`; its page opens), "+ New question" on Admin > Questions and on a category's Questions tab (`/admin/questions/new[?category=]`, the same editor with a Type choice and "Create question"; `admin.create_question` answers with the id and its page opens). Go test and spec 66
- [x] Admin imports questions from CSV with the studio's dialog (`import-dialog-questions`, template download, `studio.import_questions`, recorded in the import history): "Import CSV" on Admin > Questions (a category chosen in the dialog) and on a category's Questions tab (into it); the lists and the category's count follow when it ends. Spec 66
- [x] Admin exports questions as CSV (`GET /api/admin/export_questions`, `core.ExportQuestionsCSV`): "Export CSV" on Admin > Questions (what the list shows: its search, filters and order) and on a category's Questions tab. The import template's columns plus `category`; text as stored (HTML), so a file imports again as the same questions (the importer ignores `category` and takes off the ' that guards a formula-like cell). At most 10,000 at a time; recorded in the audit log as an access. Images and help quizzes are not in it. Go tests (round trip) and spec 66
- [x] Bulk archive and delete of questions: `DataTable` takes `select` (a box per row and one for the page, a bar with the count and the actions; ticks are the page's and drop on reload), used by Admin > Questions and a category's Questions tab: Archive (the live ones ticked), Unarchive (those archived by themselves), Delete (the shared delete dialog, plural, with Archive instead). `bulk_archive`, `bulk_delete`, `bulk_delete_impact` (admin and studio, kind question; `core.ArchiveQuestions`, `DeleteQuestions`, `QuestionsImpact`): up to 100, each checked against the caller's scope first and one out of reach refuses the batch; one statement, an audit row each. Go tests (scopes, batch refused whole) and spec 66
- [x] Bulk archive and delete of question categories, as of questions: Admin > Question categories ticks rows; `bulk_*` calls take kind `category` too (`core.BulkArchive`, `BulkDelete`, `BulkDeleteImpact` in internal/core/bulk.go, for questions and categories; a category goes with its questions). Go tests per scope, spec 66
- [x] Every archive and unarchive asks first, as delete does (static/js/archive.js, one dialog for both): how many records, what is hidden or comes back with them (an exam's schedules and submissions, a category's questions), what stays linked unchanged, and "Nothing is deleted"; refused while candidates are taking it. Bulk dialogs give the count and the questions and exams involved. The studio's certificate template delete says how many exams use it. Cypress `archiveDialog` / `answerArchive`; specs 35, 65, 66 answer it

## Answer review

Decided 2026-12-31: an exam can let candidates review their answers once their score is shown (off by default); a schedule can follow the exam or allow or refuse it for its own candidates. The review is its own page, reached from a third button on the result page: the questions at the left (scrolling on their own, filtered by result), the one picked at the right with its options, the candidate's answer, the correct one, explanations and marks; the result as figures in the page head. Mockup: `mockups/answer-review.html`.

- [x] Schema: `exams.allow_answer_review`, `schedules.answer_review` ('Exam Setting', 'Allow', 'Do Not Allow'); `ExamInput`, `ScheduleInput`, copy, export and import, the ops/MCP and REST exam and schedule fields. An exam that never shows the score cannot allow it
- [x] `core.AnswerReview` (internal/core/answer_review.go): only with a score that is shown, to the candidate and staff; `ResultView.AnswerReview` for the button. Go tests (core and web)
- [x] Page `/exam/:submission/review` (`templates/pages/exam_review.html`, `static/css/exam-review.css`, `static/js/exam-review.js`), sending a candidate back to the result page while it is not open to them; "Review answers" on the result page
- [x] Exam forms (`templates/partials/answer_review_setting.html`, Results section of the studio and admin forms) and the studio's schedule dialog; docs (exams, schedules, taking an exam). e2e: `67-answer-review.cy.js`; 20, 21 and 58 updated


## Trainings

Decided 2027-01-01: trainings are their own module, not an exam mode. A training is unscored: a deck of slides (rich text, a YouTube video, the pages of a PDF, or a statement to acknowledge), each of which may carry a mini quiz of up to five questions that must be answered correctly (or only answered, per training) before the learner moves on. Staff only (admins, and managers within their teams). PDFs are shown as page images drawn by Typst when uploaded, served only to those who may see the training. Learners are assigned by batch or by person with a due date, get reminder and overdue emails, resume where they left off, and may get a certificate; a completion can expire so the training is taken again. Existing Training exams are not converted: they stay exams (decided 2027-01-01, step 7).

- [x] Step 1. Schema (`trainings`, `training_slides`, `training_slide_quiz`; slides and questions keep their ids across edits so progress stays with them), `core.SaveTraining`, `GetTraining`, `Trainings`, `DuplicateTraining`; archive and delete kind `training`; audit entity. Drafts may hold incomplete slides, publishing checks them. Go tests
- [x] Step 2. Studio tab Trainings (`/studio/trainings`, staff only; `/api/trainingstudio`: `get_trainings`, `get_training`, `save_training`, `duplicate_training`): the list with its Archived view and menu (Settings, Duplicate, Copy link, Publish, Archive, Delete), the slides (add by kind, reorder, delete, what each lacks), the slide editor (title, least time, video link, rich text, up to five quiz questions with one or several right answers and an explanation) and its Preview; the whole training is saved at once. Web tests, e2e `68-trainings.cy.js`; 12 counts 7 studio tabs for staff
- [x] Step 3. PDF slides: `trainingstudio.upload_pdf` (up to 20 MB and 200 pages, 30 an hour each) stores the PDF and draws every page with Typst (the certificates' offline sandbox; the page count found by asking for pages, doubling then halving), re-encoded as 1400-pixel JPEGs. Files are named `tp<id>.pdf|jpg`, which `/uploads` refuses; `GET /api/trainingstudio/file/:name` serves a page privately to staff who may change a training that shows it, or who uploaded it. A PDF goes when no slide shows it (copies share files). `core.execTypst` is shared with certificates. Go tests (`testutil.PDF`), web tests, e2e
- [x] Step 4. Assignment and the learner player. Studio: Assign… (batches, people by email; unknown emails are reported, never created; an optional due date, the end of that day in the site zone) with the list of assignments, "Anyone signed in may take it from its link" (self enrolment), Preview as learner. Learners: `/my-trainings` (user menu; to do first, by due date, overdue marked) and the player `/training/:uuid`; `/api/training`: `my_trainings`, `open`, `record` (beat, pages, video, ack, answer). The server decides when a slide is done: time between beats (at most 15 s each), every PDF page seen, the video ended (YouTube player messages, or the learner's word when the player is silent, kept apart), the statement acknowledged (time and IP kept), each question answered or answered right; in order, a slide takes nothing until the ones before it are done. Answer keys reach the page only once earned. Staff who may change a training and are not assigned preview it, nothing kept. Learners keep a training they started after it is unassigned. A completion with `valid_for_days` runs out and the next open starts a new attempt. PDF pages to learners at `/training/:uuid/page/:slide/:n`. Go tests, web tests, e2e; 20 counts 7 studio tabs for staff
- [x] Step 5. Emails, progress and acknowledgement records. Three editable email templates (`training-assigned`, `training-reminder` three days before the due date, `training-overdue` once it has passed), sent by a job every five minutes (`jobs.RunTrainingNotices`, `core.SendTrainingNotices`): each is recorded in `training_notices` before it is queued, so it goes once; a reminder and an overdue notice are kept with their due date, so a new date brings new ones; newcomers to an assigned batch get the assigned email, and only that one when they join near or past the date; nothing goes to those whose completion stands, whose account is off, or about an archived or unpublished training. Studio: Progress… (counts, search, filter by status or overdue, each learner's slides, due and completed dates, when each statement was acknowledged and from where) and its CSV (`trainingstudio.get_progress`, `GET /api/trainingstudio/export_progress`; cells a spreadsheet would read as formulas are quoted; viewing is an access record). The player's queries are named queries now. Go tests, web tests, e2e
- [x] Step 6. Certificates of completion and recurrence. A certificate is an exam's or a training's (migration 9 makes exam, schedule and submission optional; schema.sql adds `training_id` and `training_enrolment_id` with a check that it is one or the other). A training with certificates on gives one on each completion, from its template or the default, mailed ("Congratulations on completing"), expiring with the completion; the certificate list, page and verification know them (verification says Training). Certificate values have `kind` ("exam" or "training"); the three stock templates print no score, marks or duration for a training, and unedited copies of them are brought up to date by digest. Recurrence: a completion with `valid_for_days` runs out, the next open starts a new attempt, and the learner gets a "take it again" email (`training-due-again`); a due date is met by the first completion, so it never makes a later attempt overdue or reminded. Delete impact of a training counts learners and certificates and is typed out when it has learners; a certificate template a training uses cannot be deleted; a stock template's reason comes first (54 no longer depends on 47 running before it). Go tests (with the stock templates drawn for a training), migration test, e2e
- [x] Step 7. The exam Training mode is gone; existing Training exams stay as exams, not converted. Migration 10 drops `exams.exam_mode` and `exams.disable_copy_paste` (only Training could allow paste): paste, cut and dropped text are refused on every exam, and every exam page has its tools column, fullscreen and tab-change warnings. The Mode field and the paste switch leave the studio and admin exam forms, the studio list badge, the exam page, the MCP `save_exam` fields, exports and the sample import file. Help text stays a per-question setting on any exam (the docs say that help after an answer tells the candidate whether they were right). Docs: the Exam or Training section is replaced by a link to a new Trainings page. Go tests (migration test), e2e 20 and 42
- [x] Trainings e2e gaps filled: self enrolment from the link with a PDF slide and a least time, the video fallback when the player is silent (YouTube stubbed), staff preview of a draft, and duplicate / archive / delete with the typed name and the certificate verified as a Training. They found two player bugs, fixed: PDF pages were watched before they were drawn, so none was ever seen and a PDF slide could not be completed; and the video fallback timer started only when the player loaded, so a blocked player never offered it. Checks of the completion banner and the quiz verdicts now look for visible text. Unrelated test fixes: 12-roles counts 14 admin links (Outbox), 11-admin-users clicks the visible Import CSV, 21-studio-schedules answers the overlap prompt when another running schedule overlaps, 49-seb clears the session before the start link (a signed-in browser is refused it since aa4001f, now checked)

# Invigil migration tasks

Port of exampro (Frappe) to a single-binary Go app. A box is ticked only when the code is committed and its tests pass.

## Phase 1: Skeleton

- [x] Go module, Makefile (`build`, `test`, `cover`), `.gitignore`
- [ ] Config loading (koanf: `config.toml` + `INVIGIL_*` env), `config.sample.toml`, `--new-config`
- [ ] stuffbin embedding of `static/`, `templates/`, `queries.sql`, `schema.sql`
- [x] `schema.sql` (full data model)
- [ ] `--install` (schema, first admin, default templates)
- [x] `queries.sql` loader; every named query prepared at startup
- [x] Test harness: `internal/testutil` (Postgres test DB per package, fake clock)
- [x] Core: users, roles, passwords, set/reset tokens, settings
- [ ] CI workflow (`go vet`, `make test` with Postgres service)
- [x] `internal/cache`: TTL cache and rate limiter
- [ ] Auth: bcrypt passwords, sessions in Postgres, CSRF, role middleware
- [ ] Auth: set/reset password tokens and emails
- [ ] Auth: OIDC login
- [x] Mailer: `email_outbox` + SMTP worker, editable email templates
- [ ] HTTP: Echo server, `{message}` envelope, error handling, form + JSON binding
- [ ] Templates: `base.html`, FuncMap, renderer
- [ ] Vendored frontend assets (pinned), Frappe website CSS, Inter fonts
- [ ] `static/js/invigil.js` (`frappe` shim: call, ready, alerts, session, realtime)
- [ ] Existing CSS copied unchanged into `static/css/`
- [ ] Pages: `/login`, `/forgot-password`, `/set-password`, `/profile`, `/logout`
- [ ] Page: `/dashboard` shell

## Phase 2: Content and Studio

- [ ] Users core (create, roles, allowed email domains)
- [ ] Partners core and tenant scope (`auth.Scope`)
- [ ] Question categories
- [ ] Questions (validation, help section, help quiz)
- [ ] Exams (validation, question picking, totals)
- [ ] Exam import/export JSON v1.0, duplicate
- [ ] Schedules (status, end time, conflicts, invite link)
- [ ] Schedule examiners and batch assignments
- [ ] Batches and batch users (bulk add, create users, CSV)
- [ ] Submission registration (add candidates, auto-assign from batches)
- [ ] Uploads (`/api/upload`, filesystem + s3 providers)
- [ ] AI: OpenRouter client, question / help text / image generation
- [ ] Studio drafts
- [ ] API group `studio`
- [ ] Page: `/exam-studio` (questions, exams, users, calendar tabs)
- [ ] Studio gaps: exam image, show_result, leaderboard, examiners, batch assignments, import/export

## Phase 3: Exam taking

- [ ] Submission state machine (start, end, terminate, expiry)
- [ ] Answers: prepare, get question, submit response, auto-grading
- [ ] Scoring (`evaluation_values`)
- [ ] Messages and warnings (auto-termination rules)
- [ ] Media: presigned video / screenshot upload, list, delete
- [ ] Tracking info and attention score
- [ ] Realtime SSE hub (`/api/events`)
- [ ] Sweeper job (auto-submit expired, Not Attempted)
- [ ] API group `submission`
- [ ] Pages: `/exam`, `/exam/:submission` (result)
- [ ] Pages: `/exam/invite/:code`, `/exams/register/:id`, `/open-exams`
- [ ] `/dashboard` candidate cards and completed exams

## Phase 4: Proctor and evaluate

- [ ] Examiner load balancing and reassignment
- [ ] API group `proctor`; page `/proctor`
- [ ] Page `/proctor-archive`
- [ ] API group `evaluate`; page `/evaluate`
- [ ] `/dashboard` proctor and evaluator cards

## Phase 5: Admin

- [ ] `/admin` shell and role gating
- [ ] Overview tab
- [ ] Schedules tab (live dashboard, bulk add, force terminate, recompute, exports)
- [ ] Submissions tab (detail, extra time, reassign, video, screenshots, gaze)
- [ ] Users tab
- [ ] Partners tab
- [ ] Certificates tab (templates, issued, verification log)
- [ ] Payments tab
- [ ] Settings tab
- [ ] Email templates tab

## Phase 6: Certificates, email, analytics, payments

- [ ] Certificate templates and rendering (`/certificate/:id`, optional PDF command)
- [ ] Certificate issue, email, download
- [ ] `/verify-certificate`
- [ ] Notification emails (exam assignment, certificate)
- [ ] Leaderboard
- [ ] API group `analytics`; page `/exam-analytics`
- [ ] Razorpay: order, verify, free registration

## Phase 7: Quick Quiz and partner pages

- [ ] Quiz core (join, answer, finish, results, leaderboard, host controls)
- [ ] API groups `quiz`, `quizstudio`
- [ ] Page `/quiz/:uuid` and `/quiz/:uuid/host`
- [ ] Studio Quick Quiz tab
- [ ] Pages `/partner/exam/:name`, `/partner/schedule/:name`

## Phase 8: Hardening and release

- [ ] Coverage gate green (80% on `internal/core`, `internal/auth`)
- [ ] Load test retargeted
- [ ] Dockerfile
- [ ] README and deployment notes

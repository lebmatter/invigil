# REST API (ERP & LMS)

Invigil has a REST API at `/api/v1` for integrations such as an ERP, an LMS
(Moodle, Canvas) or an HR system. An integration can push a course's roster
into an exam sitting, schedule sittings, and pull results and certificates
back into its gradebook or records.

The API is off until it is turned on in the configuration:

```toml
[api]
enabled = true
```

## Team tokens

An integration connects with a **team token**. A team token belongs to an
exam team, not to a person, so it keeps working when staff leave or change
their passwords.

1. An admin opens **Admin > Teams**, opens a team and, under **API access**,
   turns it on, ticks the permissions the team's tokens may hold, and picks
   how long a token may last at most (30, 90, 180 or 365 days).
2. The admin opens **Admin > API tokens**, clicks **New team token**, and
   picks the team, the permissions the integration needs (within the
   team's grant), and how long the token lasts.
3. The token (`inv_tok_...`) is shown **once**, with a first call to try.
   Invigil keeps only a fingerprint of it. Put it in the integration's
   settings as you would a password.

```sh
curl -H "Authorization: Bearer inv_tok_..." https://exams.example.com/api/v1/me
```

## Permissions

The same as [MCP access](/features/mcp#permissions), with these
differences:

| Permission | What the integration can do |
|---|---|
| `candidates:create` | Make candidate accounts for new emails during a roster sync. Without it, only people who already have an account are registered |
| `evaluations:*` | Not offered: a team token has no person to be given papers to mark |

An LMS usually needs `pii:read`, so that it can match candidates by email.
Without it, a candidate appears as a pseudonym (`cand-…`) that stays the same
for the life of the token.

The same rules hold as for MCP. A token works in its team only. Nothing can
be deleted or ended. Every call is checked again: the token must be live and
its team's API access on and still granting the permission. Narrowing or
turning off a team's API access, or revoking the token, takes effect at the
next call. What a token does is recorded in the [audit log](/features/audit-log),
channel *REST API*.

## Calls

Every path is under `/api/v1`. Ids go in the path URL-encoded: a schedule
named `Term 1` is `/schedules/Term%201`.

| Call | Permission | |
|---|---|---|
| `GET /me` | any | The token's team, permissions and expiry |
| `GET /categories`, `POST /categories` | questions | |
| `GET /categories/{category}/questions`, `PUT /categories/{category}/reading-time` | questions | |
| `GET /questions/{id}`, `PATCH /questions/{id}`, `POST /questions` | questions | Up to 50 questions at once |
| `GET /question-breakdown` | `questions:read` | Questions per category, type and mark |
| `GET /exams`, `GET /exams/{exam}`, `GET /exams/{exam}/questions` | `exams:read` | |
| `POST /exams`, `PATCH /exams/{exam}`, `POST /exams/{exam}/duplicate` | `exams:write` | |
| `GET /schedules?exam=`, `GET /schedules/{schedule}`, `GET /ongoing-schedules`, `GET /schedules/{schedule}/examiners` | `schedules:read` | |
| `POST /schedules`, `PATCH /schedules/{schedule}` | `schedules:write` | |
| `GET /schedules/{schedule}/candidates` | `users:read` | |
| `POST /schedules/{schedule}/candidates` | `users:write` | Roster sync |
| `GET /schedules/{schedule}/submissions`, `GET /submissions/{submission}` | `submissions:read` | |
| `PUT /submissions/{submission}/extra-time`, `PUT /submissions/{submission}/examiners` | `submissions:write` | |
| `GET /results`, `GET /certificates` | `results:read` | Feeds, for a gradebook |
| `GET /schedules/{schedule}/results`, `GET /exams/{exam}/analytics[/questions\|/incidents]` | `results:read` | |
| `GET /audit-log` | `audit:read` | The team's [audit log](/features/audit-log) |
| `GET /openapi.json` | any | The API described in OpenAPI 3.1 |

`/openapi.json` (sent with the token) describes every call, its arguments
and their limits. It can be imported into Postman or a client generator.

### Answers and errors

An answer is `{"data": ...}`. A failure is an HTTP error status with:

```json
{"error": {"code": "invalid_argument", "message": "limit must be at most 200"}}
```

The codes are `invalid_request`, `invalid_argument`, `unauthorized`,
`forbidden`, `not_found`, `method_not_allowed`, `conflict`, `too_large`,
`unsupported_media_type`, `idempotency_key_reused`, `rate_limited` and
`internal`.

Input is held to strict rules. An unknown query parameter or body field is
refused, not ignored. Each argument may come from one place only (path,
query or body). A `GET` takes no body. A body is a JSON object, sent with
`Content-Type: application/json`.

### Retries

Send an `Idempotency-Key` header (up to 100 letters, digits, `_ . : -`) with
a `POST`, `PUT` or `PATCH`. If the call is sent again with the same key
within a day, it is not done again: the first answer comes back, with
`Idempotent-Replayed: true`. The same key with a different request gets
422 `idempotency_key_reused`.

### Rate limit

A token may make `rate_per_minute` calls a minute (300 by default). Every
answer carries `X-RateLimit-Limit`, `X-RateLimit-Remaining` and
`X-RateLimit-Reset` (seconds). Past the limit the answer is 429, with
`Retry-After`.

## Recipe: sync a course roster

Register a course's learners for a sitting. Send the whole roster each time;
the result is the same however often it is sent.

```sh
curl -X POST https://exams.example.com/api/v1/schedules/Term%201%20final/candidates \
  -H "Authorization: Bearer inv_tok_..." \
  -H "Content-Type: application/json" \
  -H "Idempotency-Key: course-42-sync-2026-03-01" \
  -d '{
        "create_accounts": true,
        "candidates": [
          {"email": "asha@college.edu", "first_name": "Asha", "last_name": "Rao"},
          {"email": "ben@college.edu"}
        ]
      }'
```

```json
{"data": {
  "counts": {"registered": 1, "created": 1, "already": 0, "refused": 0},
  "rows": [
    {"email": "asha@college.edu", "outcome": "created"},
    {"email": "ben@college.edu", "outcome": "registered"}
  ]
}}
```

- **registered**: the person had an account and is now registered.
- **created**: a candidate account was made and registered, and emailed a
  link to set its password (valid for 7 days). This needs `create_accounts`
  and the `candidates:create` permission, and the email's domain must be
  allowed (**Admin > Settings**).
- **already**: the person was registered before.
- **refused**: not registered. The `reason` says why: an unknown email
  without `create_accounts`, an email given twice, a domain not allowed, or
  an account that cannot be registered. Staff and disabled accounts are
  refused alike, so the API cannot tell them apart.

An existing account is never changed: its name stays as it is. Up to 500
people per call. Candidates then sign in to Invigil themselves, with their
password or single sign-on, and find the exam there or through the
schedule's `invite_url`. Put that link in the LMS course.

## Recipe: pull results into a gradebook

`GET /results` lists every finished attempt of the team's exams: submitted,
ended, or not attempted. They come oldest change first, one row per
attempt.

```sh
curl "https://exams.example.com/api/v1/results?exam=python-basics&limit=200" \
  -H "Authorization: Bearer inv_tok_..."
```

```json
{"data": [
  {"submission": "k3h9x0a1b2", "schedule": "Term 1 final", "exam": "python-basics",
   "exam_title": "Python basics", "candidate": "asha@college.edu", "name": "Asha Rao",
   "status": "Submitted", "result": "Passed", "evaluation": "NA",
   "marks": 42, "out_of": 50, "started_at": "...", "submitted_at": "...",
   "certificate": "CERT-...", "updated_at": "2026-03-01T11:02:13.120394Z"}
 ],
 "next_cursor": "MTc0MDgyNz..."}
```

- **Paging**: while `next_cursor` is not `null`, ask again with
  `cursor=<next_cursor>`. Keep the last cursor and start from it next time,
  so each sync reads only what changed since.
- **Changes**: an attempt comes again when it changes. For example, an
  answer that needs marking has `evaluation: "Pending"` and no result yet.
  The attempt comes again with its result when the marking is finished.
  Update the gradebook row by `submission`.
- A change is listed once it is a few seconds old, so a page never skips
  one that was still being saved.
- `updated_since` (RFC 3339) starts from a time instead of a cursor. `exam`
  and `schedule` narrow the feed.

`GET /certificates` works the same way for issued certificates (with
`issued_since`). Each row has a `verify_url`, which anyone can open to check
the certificate.

## Not in the API

- Deleting anything, ending exams, and cancelling registrations.
- Roles, passwords, accounts other than new candidates, teams, partners and
  settings.
- Batches. They belong to no team, so register candidates by email.
- Recordings, screenshots and gaze data.
- Signing candidates in. The API never issues links that sign someone in:
  a token that could would let whoever holds it sit exams as any candidate.
  Candidates sign in to Invigil themselves. New accounts get their
  set-password link by email, to their own inbox.
- Webhooks. Poll the feeds instead.

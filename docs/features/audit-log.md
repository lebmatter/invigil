# Audit Log

The audit log records who changed what, for the history of a site's exams,
schedules, questions and people. Open it from **Audit log** in the sidebar
(`/audit`): admins find it in the Admin list, managers and partner users
under Calendar.

## What is recorded

| Kind | What |
|---|---|
| Change | Something was created, edited or deleted: exams, schedules, questions and categories, batches, quizzes, marks and evaluations, extra time, terminations, reassignments, users and roles, teams, partners, team access, tokens, settings and templates. |
| Access | Someone exported results, answers or incidents, downloaded an exam, read a schedule's results, watched a recording or downloaded the audit log. At most one entry per person, record and hour. |
| Token call | A call from an [AI agent](/features/mcp) or the [REST API](/features/api) that only read, or that was refused or failed. A token's successful changes are change entries, made by the token. |

Each entry says when, who (a person, a token, or the system for automatic
work such as closing exams whose time is up), from where (web, REST API, MCP
or system), the action, the record and whether it succeeded. Entries made by
the same request share a request id.

Each entry has a page of its own, `/audit/<id>`: its **Details**, the
**Changes** it made field by field, and the **Record's history**, every entry
about the same record. For an admin, **Open the record** goes to the record's
own page where it has one (exams, schedules, attempts, users, teams,
partners, certificates, templates, user imports).

A change keeps only the fields that changed, before and after. Creating a
record keeps its fields; deleting it keeps what it was.

**One action is one entry.** Adding 100 candidates to a batch, importing
users, syncing a roster or creating questions in bulk is one entry, with the
counts and the ids of the records touched (up to 1000), not one entry per
record.

Not recorded: looking at pages, logins, and what candidates do in their own
exam (proctoring warnings and the exam's own events cover that).

## Personal data and secrets

The log does not copy personal data. People are kept as ids and shown by
their current name and email. When an email or name changes, the entry says
the field was *changed*, without the values. Passwords, password hashes,
token secrets and settings secrets (SMTP, storage, payment and AI keys) are
never read into the log. A value over 4 KB, such as a long template, is kept
as its length and a fingerprint, not the text.

## Who sees what

The audit log follows the same visibility as the rest of the site
([Teams & Partners](/features/teams-partners)):

- **Admins** see everything, including addresses.
- **Managers** see their teams' entries, those of content of no team (unless
  they work in their teams only), and those of teams that share questions or
  results with them (only the shared kind).
- **Partner users** see their partner's entries.
- Everyone sees the entries of what they did themselves.
- Users, roles, settings, team access and tokens are admins' entries, except
  that a team or partner sees its own members being added or removed.
- **Tokens** with `audit:read` see their team's entries.

## The page

Search, or use **Add filter** to narrow by kind, record, channel, outcome,
dates (a range, or one end of it), team, token or person. The filters are in
the address, so a filtered view can be bookmarked or sent, and Back returns to
the one before. **Older** reads further back. Open an entry to
see what changed, field by field. **Download CSV** downloads up to 50,000
entries of the current view; the download is itself recorded.

An exam, schedule, attempt or user has a **History** button that opens its
entries. For a token's entries, open the team in **Admin > Teams**, then the token on
its **Tokens** tab.

## For agents and integrations

`get_audit_log` (MCP) and `GET /api/v1/audit-log` (REST) need the
`audit:read` permission, which a team's access does not include unless an
admin chooses it. A token sees its team's entries. Without `pii:read`, people
appear as pseudonyms and searching is refused, since a search would match
emails. Addresses are never returned. Pass a page's `next` as `cursor` for
the page after it.

## Retention

Changes are kept for 730 days; access entries and token calls for 90 days.
Older entries are deleted hourly. Set this in `config.toml`:

```toml
[audit]
change_days = 730
access_days = 90
```

## For developers

Entries are written in `internal/core` by the action itself, right after
the change succeeds (`internal/core/audit.go`). They are not in the change's
transaction, so a crash between the two can lose an entry, never a change.
Each record kind has a SQL snapshot (`to_jsonb`) with its secrets removed,
and `audit_diff()` in `schema.sql` compares two snapshots. Bulk actions run on
a muted view of the core and record one entry at the end. The web and token
servers pass the person or token, channel, address and request id with
`Core.As`.

# AI Agents (MCP)

Invigil can be driven by AI agents such as Claude over the
[Model Context Protocol](https://modelcontextprotocol.io). An agent can, for
example, write a category of questions, build an exam from it, schedule it,
register candidates and summarise the results, all inside one exam team.

MCP is off until it is turned on in the configuration:

```toml
[mcp]
enabled = true
```

## Who can use it

1. An admin opens **Admin > Teams**, opens a team and, on the **MCP access** tab,
   turns it on, ticks the permissions the team may give its tokens, and picks
   how long a token may last at most (7, 30 or 90 days).
2. A manager of that team (or an admin) opens **Profile > API tokens**, makes
   a token for the team, and ticks the permissions it needs, within the
   team's grant.
3. The token is shown **once**, with the command to add Invigil to Claude
   Code and the settings for other MCP clients. Invigil keeps only a
   fingerprint of it.

```sh
claude mcp add --transport http invigil https://exams.example.com/mcp \
  --header "Authorization: Bearer inv_pat_..."
```

## Permissions

| Permission | What the agent can do |
|---|---|
| `questions:read` | List categories and questions; count questions per category |
| `questions:write` | Create categories; add (up to 50 at once) and edit questions |
| `exams:read` | Read exams and their question selection |
| `exams:write` | Create, edit and duplicate exams |
| `schedules:read` | Read schedules and their examiners |
| `schedules:write` | Create and edit schedules |
| `users:read` | Read the candidates registered for a schedule |
| `users:write` | Register existing candidate accounts for a schedule |
| `submissions:read` | Read attempts: times, marks, warnings |
| `submissions:write` | Grant extra time (up to 60 minutes); reassign proctor or evaluator |
| `results:read` | Results per schedule; summary, question and incident analytics |
| `evaluations:read` | Papers assigned to you for marking, and their answers |
| `evaluations:write` | Mark answers and finish an evaluation |
| `pii:read` | See candidates' names and emails |
| `audit:read` | Read the team's [audit log](/features/audit-log) |

A write permission includes its read.

## What a token can never do

- **Leave its team.** A token works in one team only. Content of no team and
  content other teams share are out of its reach, whoever its owner is (an
  admin's token too).
- **Delete or end anything.** Questions, categories, exams, schedules and
  batches cannot be deleted; exams and schedules cannot be terminated.
- **Change people.** No roles, passwords, accounts, teams, partners or site
  settings; examiners and batches are set in the studio.
- **See recordings.** Webcam video, screenshots and gaze data are not served.
- **Make or revoke tokens**, or change MCP access.

Without `pii:read`, a candidate appears as a pseudonym (`cand-…`) that stays
the same for the life of the token, and without a name.

## Checked on every call

Each request is checked again: the token must be unrevoked and unexpired, its
owner enabled and still a manager of the team (or an admin), and the team's
MCP access on. The token's permissions count only as far as the team's grant
still allows. So narrowing or turning off a team's access, taking a manager
off the team, disabling the user or revoking the token takes effect at the
next call. Changing a password revokes all of that user's tokens.

A token makes at most `rate_per_minute` requests a minute (120 by default).
A user holds at most 10 live tokens.

Integrations such as an ERP or an LMS use the [REST API](/features/api)
with team tokens instead. A personal token works over MCP only, and a team
token over the REST API only.

## Audit log

The **Tokens** tab of a team (**Admin > Teams**) lists its tokens, with revoke.
What a token did is in
the [audit log](/features/audit-log): each change it made (by the token,
channel *MCP*), each call that only read or was refused or failed, and every
token made or revoked and every grant changed. What an agent sent is not kept.

Everything a tool returns goes to the agent's model provider. Give tokens only
the permissions the work needs, and leave `pii:read` off unless candidates'
identities are needed.

## For developers

`/mcp` is a stateless server on the Streamable HTTP transport: one JSON-RPC
message per `POST`, answered with JSON (no sessions or event streams). It
serves `initialize`, `ping`, `tools/list` and `tools/call` for protocol
versions 2025-06-18, 2025-03-26 and 2024-11-05. Requests from a browser page
of another site (an `Origin` other than `root_url`) are refused. The code is
in `internal/mcp`, and the tools in `internal/ops`, which the REST API
shares. Tokens and grants are in `internal/core/tokens.go`, the audit log in
`internal/core/audit.go`.

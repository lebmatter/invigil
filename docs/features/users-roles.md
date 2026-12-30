# Users & Roles

Accounts are managed in **Admin > Users**.

## Roles

A user can hold several roles. Without one, a user is a candidate.

| Role | Reaches |
|---|---|
| candidate | My exams: their exams, results and certificates. |
| proctor | `/proctor`, for the schedules they are assigned to, and the Studio overview of their candidates. |
| evaluator | `/evaluate`, for the papers they are assigned, and the Studio overview of their papers. |
| partner | The Studio and analytics, limited to their own partner's content. |
| manager | The Studio and analytics, within their exam teams. |
| admin | Everything, including `/admin`. |

Proctors and evaluators are named per schedule; see
[Schedules & Candidates](/exams/schedules#examiners). Managers and partners are
covered in [Teams & Partners](/features/teams-partners).

## Adding users

**+ New user** takes an email, a name and roles. Tick **Email a link to set a
password** and the user gets a link valid for 7 days.

Each user has a page of their own, `/admin/users/<id>` (their number, never
their email), with a tab each for their **Details** (names, whether the
account is enabled, a new password link), **Roles** and **Submissions** (every
attempt of theirs, each linking to its own page).

### Importing a CSV

**Import CSV** takes a file whose first row names the columns (the dialog
links a template):

```csv
email,first_name,last_name,roles
asha@example.com,Asha,Rao,
ravi@example.com,Ravi,Nair,proctor evaluator
```

- `email` is required; the rest are optional.
- Separate several roles with a space.
- Up to 20,000 users at a time. Accounts that already exist are left alone.
- The import runs in the background; rows that failed are listed with a reason.

To create candidates straight into a group, import them into a
[batch](/exams/schedules#batches) instead. An LMS or an ERP can register its
roster for a schedule through the [REST API](/features/api#recipe-sync-a-course-roster);
the candidate accounts it makes are emailed a set-password link the same way.

## Passwords

- Users set their first password from an emailed link.
- `/forgot-password` mails a reset link, valid for 1 hour.
- **Send password link** on a user sends a fresh one.
- Unticking **Account enabled** blocks a user from signing in.
- A new password revokes the user's personal API tokens
  ([AI Agents](/features/mcp)).

## Restricting who can join

**Admin > Settings > Allowed email domains** limits new accounts to the
domains you list. **Sign-up** lets people make their own candidate account; see
[Public & Paid Exams](/features/public-exams#letting-people-sign-up).

## Single sign-on

Invigil can sign users in through any OpenID Connect provider, next to
password login. Set it in **Admin > Settings > Single sign-on** or in the
config:

```toml
[oidc]
enabled = true
provider_url = "https://idp.example.com"
client_id = "invigil"
provider_name = "SSO"       # label on the login button
auto_create = false         # create a candidate on first sign-in
```

Set the secret with `INVIGIL_OIDC__CLIENT_SECRET`. Register
`<root_url>/auth/oidc/callback` as the redirect URL at your provider.

With `auto_create` off, only users that already exist can sign in with SSO.

## Audit log

Changes to users and roles are in the [audit log](/features/audit-log),
which only admins see for these. An email or name change is recorded as
*changed*, without the values.

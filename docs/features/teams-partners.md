# Teams & Partners

Two ways to divide a site's content. Use **teams** for departments inside your
organisation, and **partners** for outside organisations that run their own
exams on your site.

## Exam teams

An admin makes teams in **Admin > Teams** and names each team's managers. A
manager can belong to several teams. Each team has a page of its own,
`/admin/teams/<name>`, with a tab each for its details, sharing, managers, MCP
access, API access and tokens.

- A team owns exams (with their schedules, submissions, results and
  certificates) and question categories (with their questions). What a manager
  creates goes to their team.
- A manager sees and changes only their teams' content.
- Content of no team is open to every manager, so a site without teams works
  as before.
- Admins see everything.

### Sharing between teams

Per team, the admin sets who else can see its **questions** and its
**results**:

| Visibility | Who sees it |
|---|---|
| This team only | The default. |
| All teams | Every manager. |
| Selected teams | The teams you name. |

Shared questions can be read and used in the other team's exams. Shared
results cover the candidate list, scores, the results export and analytics.
Shared content is never editable, and sharing results does not show the
questions.

A team can also be given MCP access, so its managers can let AI agents work
in it (see [AI Agents (MCP)](/features/mcp)), and API access, so integrations
such as an LMS can work in it (see [REST API](/features/api)).

Batches and quick quizzes are not team-owned. A team that still owns exams or
categories cannot be deleted.

## Partners

A partner is an outside organisation with its own exams, questions and
batches. Make one in **Admin > Partners** with its name; its page,
`/admin/partners/<name>`, then has two tabs:

- **Details**: description, logo and **Active**, which turns the partner on or
  off. The logo shows on the partner's certificates.
- **Members** get the partner role and manage only this partner's content.

To hand an exam to a partner, choose it on the exam's **Partner** tab. Tick
**Partner manages the questions** to let the partner pick the exam's questions
one by one instead of drawing them from categories.

Partner users work in the Studio, which shows them only their partner's
exams, schedules and question categories. There they:

- add candidates to a schedule (**+ Add** under Candidates),
- send certificates and download the results (CSV) from a schedule's menu
  once it is over,
- pick the questions of an exam that has **Partner manages the questions**
  ticked, from the exam's menu: **Questions**.

They follow their running exams in the **Live monitor**. They cannot create,
edit or copy exams or schedules, and they do not see proctoring data.

Only candidate accounts are added to schedules and groups, by partners and
staff alike: an email that belongs to staff, to a partner user or to a
disabled account is reported back like an unknown one, and nobody is added.
Staff who want to sit an exam join it with its invite link.

## Audit log

Managers and partner users see the [audit log](/features/audit-log) of their
own teams or partner, and the shared kind of teams that share with them.

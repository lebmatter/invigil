# Bulk imports

Four kinds of file can be imported. Each import dialog explains the format and
links a template to start from.

| Import | Where | Who | Template |
|---|---|---|---|
| Users | Admin > Users > **Import CSV** | Admins | `users.csv` |
| Users into a batch | Studio > Batches > **Import CSV** | Managers, partner users | `batch_users.csv` |
| Questions into a category | Studio > Questions > **Import CSV** | Anyone who may change the category | `questions.csv` |
| An exam (JSON export) | Studio > Exams > **Import** | Admins and managers | `exam.json` |

See [Users & Roles](/features/users-roles#importing-a-csv),
[Batches](/exams/schedules#batches) and [Questions](/exams/questions#importing-from-a-csv-file)
for each format.

## The Bulk imports page

**Bulk imports** in the sidebar lists the imports, newest first:

- when, the kind, what the file went into (a batch, a category, or the exam it
  made), the file's name and its status;
- the rows read, created, already there and failed.

Click an import to open its page, `/imports/<id>`: a **Summary** of what it
did, and **Failed rows**, each with its line and why. User imports run in the
background, and their progress shows in the table and on the import's page. The **Import** menu at the
top opens the same dialogs as the admin page and the Studio, with a batch or a
category to choose.

An admin sees every import on the site, with who ran it. Everyone else sees
the imports they ran.

Question and exam files are saved all at once or not at all. A refused file
is listed as *Failed* with its reason, so you can see what went wrong.

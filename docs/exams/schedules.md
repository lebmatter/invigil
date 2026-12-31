# Schedules & Candidates

A schedule is one sitting of an exam: a start time and the people who take it.
An exam can have many.

## Creating a schedule

In **Studio > Exams**, select an exam and press **+ New** under *Schedules*.

| Setting | Notes |
|---|---|
| Schedule name | Kept as created; it cannot be renamed later. |
| Start date and time | The studio warns when other exams are scheduled at that time. |
| Schedule type | Fixed or Flexible, see below. |
| Badge | An optional label shown on the schedule. |
| Answer review | Whether its candidates can review their answers once their score is shown: as the exam says, or always or never for this schedule. |
| Examiners | Who proctors and who evaluates. |
| Batches | Whose members are registered for it. |

### Fixed or Flexible

| Type | When candidates sit it |
|---|---|
| Fixed | Everyone starts at the start time and has the exam's duration. |
| Flexible | Each candidate starts any time within *Expires in (days)* and still gets the full duration. |

### Examiners

Add users and tick **Proctor**, **Evaluate** or both. Candidates are spread
evenly across the examiners. Proctors work in `/proctor`, evaluators in
`/evaluate`; neither needs access to the Studio.

## Adding candidates

Select a schedule and press **+ Add** under *Candidates*:

- **Existing users**: search by name or email.
- **By email**: paste addresses separated by commas. Only existing users are added.
- **By batch**: everyone in the batch.

The exam then shows in each candidate's **My exams**. You can also send people a
link: the schedule's menu has **Copy invite link**, and whoever opens it, logs
in and accepts is registered.

An LMS or an ERP can register a course's roster for a schedule through the
[REST API](/features/api#recipe-sync-a-course-roster).

## Batches

A batch is a named group of candidates, managed in **Studio > Batches**.

- **+ New batch**, then add existing users or create new ones.
- New users can be typed one at a time, or imported with **Import CSV** from a
  file with the columns `email`, `first_name`, `last_name` (the dialog links a
  template). New accounts get a welcome email with a
  link to set their password.
- Attach a batch to a schedule to register all its members. Tick **Also
  register people added to these batches later** to keep the schedule in step.

## The calendar

**Calendar**, in the sidebar below Studio, shows every schedule by date.

## While a schedule runs

**Live monitor**, in the sidebar, lists the exams running now. Open one (or
click its card on the Studio overview) to follow it at
`/monitor/<schedule>`. It refreshes every 15 seconds and shows:

- the time left, and where the candidates are: sitting, submitted, not
  started, terminated;
- proctoring: warnings so far and by kind, candidates flagged now (a
  warning, or attention under 60), and the average attention, away and
  distracted time of those sitting;
- results so far: pass rate, passed and failed, average, highest and lowest
  score, the spread of scores, and papers still to be marked;
- every candidate with their progress through the paper, time left or when
  they finished, marks, result and proctoring figures, with filters
  (sitting, flagged, finished, not started) and a search.

Admins, managers and partners see the schedules of their scope. Partners
see no proctoring figures.

**Admin > Schedules** holds the admin's tools for a schedule, below. Each
schedule opens as a page of its own, at `/admin/schedules/<name>`: the
**Candidates** tab lists who is registered and how they are doing, the
**Actions** tab (`/admin/schedules/<name>/actions`) has the rest.

| Action | Tab | What it does |
|---|---|---|
| Add candidates | Candidates | Register latecomers. |
| Copy invite link | Actions | The link described above. |
| Force terminate | Actions | Ends every exam of the schedule that is registered or under way. Cannot be undone. |

A single attempt is handled on its own page in **Admin > Submissions** (a
candidate's row on the schedule's page leads there): give **extra time**,
change the assigned proctor or evaluator, or terminate that one exam.

## Candidate statuses

| Status | Meaning |
|---|---|
| Registered | Added, not started. |
| Started | Sitting the exam now. |
| Submitted | Finished, by hand or when time ran out. |
| Terminated | Ended by a proctor, an admin or the proctoring rules. |
| Not Attempted | The schedule closed before they started. |
| Registration Cancelled | Removed from the schedule. |

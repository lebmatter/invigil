# Analytics & Leaderboards

## Exam analytics

Open analytics from the Studio: **Analyse exam** in an exam's menu for all its
schedules, or **Analyse schedule** for one.

| Tab | What it shows |
|---|---|
| Questions | Per question: attempts, success rate and discrimination index. |
| Summary | Submitted, pass rate, average score and time, score distribution. |
| Schedules | Pass rate and average score compared across schedules. |
| Incidents | Proctoring warnings by type and by candidate, with a CSV export. |

### Reading the D-index

The discrimination index says how well a question separates strong candidates
from weak ones.

| D-index | Reading |
|---|---|
| 0.3 or more | Good. |
| 0.1 to 0.3 | Fair. |
| Below 0.1 | Poor. Check the wording and the answer key. |

A question most people get wrong with a poor D-index is usually a faulty
question, not a hard one. Fix it, then **Recompute results** in
**Admin > Schedules**.

The Schedules tab needs at least two completed schedules with submissions.

## Studio overview

`/studio` opens on the **Overview**, the home page of everyone who runs,
proctors or marks exams. It has:

- **Live now**, shown while a schedule is open: each running exam with how
  many candidates are sitting, have submitted, have not started or were
  terminated, and the warnings raised so far.
- A section for each role the user holds: **Proctoring** (their sessions
  now and in the next seven days), **Evaluation** (papers waiting for them)
  and **Exam authoring** (Exams, Quick quiz, Batches and Question bank).
  Admins have no section of their own: the sidebar's admin links carry the
  site-wide counts (exams, upcoming schedules, submissions awaiting
  evaluation, partners, teams and active users).
- **Activity** for the last 24 hours, 7 days, 30 days or all time: exams
  held, candidates who started, exams done, the pass rate and papers awaiting
  evaluation, with a chart of exams started (by hour, day or month, in UTC).

Every number is limited to what the user may see: the whole site for admins,
their teams (and exams of no team) for managers, their own partner's exams
for partner users. A proctor or evaluator who holds none of those roles sees
only the candidates assigned to them. `/dashboard` remains as an address: it
sends candidates to My exams and everyone else here.

## Leaderboards

Set on the exam's **Results** tab:

| Leaderboard | Ranks candidates |
|---|---|
| No leaderboard | Not at all. |
| Across all schedules of the exam | Against everyone who sat the exam. |
| Per schedule | Against their own sitting. |

**Leaderboard rows** limits how many places are shown. Candidates open it from
their completed exam and see their rank, score, the average and the highest
score, and the pass rate.

## Exports

- **Export results (CSV)** and **Export answers (CSV)** per schedule, in
  **Admin > Schedules**.
- **Export JSON** of a whole exam, from its menu in the Studio.

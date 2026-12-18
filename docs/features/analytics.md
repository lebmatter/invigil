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

## The dashboard

`/dashboard` shows staff what is running now, exams started over the last 14
days and the latest submissions: the whole site for admins, their teams for
managers, their own content for partners.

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

# Analytics & Leaderboards

## Analysis page

**Analyse** in the sidebar opens `/analyse`, for admins, managers and partner
users. A row of three lists picks what to look at:

| Exam | Schedule | Candidate | Shows |
|---|---|---|---|
| All exams | | | Every exam you may read, over the last 24 hours, 7 days, 30 days or all time. |
| An exam | All schedules | | That exam across its schedules. |
| An exam | A schedule | All candidates | That sitting and everyone in it. |
| An exam | A schedule | A candidate | One candidate's attempt. |

The choice is kept in the address (`/analyse?exam=…&schedule=…&candidate=…`),
so a view can be bookmarked or shared with someone who may read it. The
Studio's **Analyse exam** and **Analyse schedule**, the calendar and the live
monitor link here. The old `/exam-analytics` address sends you here too.

The cards, all the same width:

- **All exams**: headline counts, attempts started by outcome, drop-off from
  registration to pass, the busiest exams, the hardest and easiest exams (at
  least five papers with a result), candidates scheduled for the next 14
  days, and the evaluation backlog.
- **An exam**: headline numbers, how the papers came out, drop-off, score
  distribution (in tenths of the total, with the pass mark), schedules
  compared, time taken, the hardest questions, questions to review, every
  question's statistics, success by category, and tagged against actual
  difficulty.
- **A schedule**: the exam's cards for that sitting, plus a ranking of its
  candidates and when they started and submitted.
- **A candidate**: their result with rank and percentile, where they stand in
  the score distribution, each answer right, wrong, skipped or waiting for
  marks, success by category against the sitting, and timing against the
  median.

Clicking an exam, schedule or candidate in a card opens it.

What each person sees:

- **Admins** see every exam. They also get the load by hour of day and the
  attempts by partner and team.
- **Managers** see the exams of their teams, exams of no team, and the
  results other teams share with them.
- **Partner users** see their partner's exams.
- **Proctoring figures** are for admins and managers, as in the live monitor:
  warnings by type, the noisiest sessions, the most flagged candidates,
  attention against score, warnings over time, proctors' and evaluators'
  workloads, and a candidate's attention, gaze and proctor log. The most
  flagged candidates card links the incidents CSV.
- **Question cards** follow question sharing. A team that shares only its
  results shows the other team no question statistics.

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
- **Analysis** for the last 24 hours, 7 days, 30 days or all time: exams
  held, candidates who started, exams done, the pass rate and papers awaiting
  evaluation. The charts are on the analysis page.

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

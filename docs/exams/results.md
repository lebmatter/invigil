# Evaluation & Results

## Scoring

Choices questions are marked when the paper is submitted. An answer earns the
question's full mark only when it names exactly the correct options; there are
no part marks and no negative marks.

A candidate passes when their total reaches the exam's pass percentage.

## Evaluation

Exams with User Input questions need a person to mark them.

1. Name evaluators on the [schedule](/exams/schedules#examiners) with
   **Evaluate** ticked. Papers are spread across them.
2. Each evaluator opens `/evaluate` and sees the papers assigned to them.
   Papers are marked blind: the candidate is not named.
3. For each written answer they give a mark, up to the question's maximum, and
   optional feedback. Choices answers are already marked.
4. **Finish Evaluation** closes the paper. The total and the result are then
   final.

**Evaluation ends in (days)** on the exam sets the deadline. Until a paper is
evaluated, the candidate sees *Result Pending*.

## What candidates see

When the exam's [show-result rule](/exams/exams#results) allows it, the
candidate's result page shows the score, pass or fail, a link to the
certificate and buttons to share on LinkedIn and X. The share text is set in
**Admin > Settings**.

## Closing out a schedule

**Admin > Schedules** opens each schedule as a page of its own. Its
**Actions** tab has the actions for a finished schedule:

| Action | What it does |
|---|---|
| Export results (CSV) | One row per candidate with status, marks and result. |
| Export answers (CSV) | Every answer of every candidate. |
| Recompute results | Scores the schedule again, for example after correcting a question. |
| Send certificates | Issues and emails certificates to everyone who passed. |
| Proctor archive | Replays the [recordings](/exams/proctoring#after-the-exam). |

The Studio's schedule menu has the results export and **Send certificates**
too.

## Looking at one attempt

**Admin > Submissions** lists every attempt across all schedules. Each opens as
a page of its own, with tabs: **Overview** (marks, result, evaluation status,
start and submit times, extra time and examiners), **Messages** (messages and
warnings), **Gaze** (gaze metrics) and **Recordings**. Every tab has its own
address, such as `/admin/submissions/<id>/recordings`, to share with another
admin.

## Next

- [Certificates](/features/certificates)
- [Analytics & Leaderboards](/features/analytics)

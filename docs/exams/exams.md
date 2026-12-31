# Exams

An exam is the paper and its rules: which questions, how long, how it is
proctored and when results show. It is sat through one or more
[schedules](/exams/schedules).

Create one in **Studio > Exams > + New exam**. An exam's menu also has
**Edit**, **Duplicate**, **Export JSON** and **Analyse exam**.

## Exam or Training

| Mode | Use it for |
|---|---|
| Exam | A timed, scored paper. Proctoring, chat and the calculator are available. |
| Training | Guided practice. No proctoring tools; questions can show their [help text](/exams/questions#help-text). |

## Details

| Setting | Notes |
|---|---|
| Title, description | The description shows on exam cards and the registration page. |
| Duration | In minutes. The paper is submitted automatically when time runs out. |
| Pass percentage | The share of total marks needed to pass. |
| Question type | Choices, User Input or Mixed. Anything but Choices needs [evaluation](/exams/results#evaluation). |
| Instructions | Shown before the candidate starts. |
| Team | Keeps the exam inside an [exam team](/features/teams-partners). |

## Questions

Add one row per category: how many questions to draw and the mark of each. The
exam's total questions and marks follow from these rows.

**Randomize question order** gives each candidate a different order.

## Proctoring

These apply to Exam mode only.

| Setting | What it does |
|---|---|
| Video proctoring | Records the webcam and shows it live to the proctor. Needs [recordings storage](/deployment#recordings-storage). |
| Screen recording | The candidate shares their whole screen; screenshots are kept. |
| Chat with the proctor | A chat box on the exam page. |
| Calculator | An on-screen calculator. |
| End the exam on its own when | Which warnings end the exam, and when. See [automatic termination](/exams/proctoring#automatic-termination). |

Copying, selecting and right-clicking on the exam page are blocked on every exam. Paste, cut and dragging text into a written answer are always blocked in Exam mode; a Training exam has a **Block paste into written answers** switch, on by default.

See [Proctoring](/exams/proctoring) for what the proctor sees.

## Results

| Show result | The candidate sees their score |
|---|---|
| After the schedule is completed | Once the schedule has closed. |
| Right after submission | At once. |
| After a specific date | From the date you set. |
| Do not show the score | Never. |

**Let candidates review their answers** (off by default) adds a **Review
answers** button to the result page. It opens the candidate's paper: each
question as they got it, with their answer, the correct one, any explanation
written for those options and the marks. It opens with the score, never
before, so it cannot be on with **Do not show the score**. With **Right after
submission** the form warns that a candidate who finishes early would see the
answers while others are still sitting the exam. A schedule can turn it on or
off for its own candidates (see [Schedules](/exams/schedules)).

For exams that need evaluation, **Evaluation ends in** sets how many days
evaluators have after the schedule.

A **leaderboard** can rank candidates across all schedules of the exam or per
schedule. See [Analytics & Leaderboards](/features/analytics).

## Certificate

Tick **Issue a certificate to candidates who pass**, choose a template and how
many years it is valid for (0 for no expiry). See
[Certificates](/features/certificates).

## Payment and partner

- **Public exam**, the switch in the editor's header, lists the exam on the
  open exams page. **Require payment**, on the Payment tab of a public exam,
  charges a fee to register. See [Public & Paid Exams](/features/public-exams).
- **Partner** hands the exam to an outside organisation. See
  [Teams & Partners](/features/teams-partners).

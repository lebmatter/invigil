# Proctoring

Proctoring is set per exam, under its **Proctoring** tab, and applies to exams
in Exam mode. See [Exams](/exams/exams#proctoring) for the switches.

## What you need

- A proctor: a user named as an examiner with **Proctor** ticked on the
  [schedule](/exams/schedules#examiners).
- For video proctoring or screen recording, somewhere to keep recordings: a
  directory on the server (the default), Garage, Amazon S3 or Cloudflare R2.
  See [Deployment](/deployment#recordings-storage) and test it in
  **Admin > Settings > Storage**.

Recordings go from the candidate's browser to Invigil, which stores them.
No browser reaches the store itself: proctors watch recordings through
Invigil, which checks on every request that they may.

## The proctor dashboard

Proctors open `/proctor`. It lists the candidates assigned to them in three
tabs: **Live**, **Pending** (registered, not started) and **Terminated**.

- **Video grid**: every live candidate side by side, each with a warning count
  and an attention score.
- **Messages**: candidates' chat messages. Open one to reply privately.
- **Playback**: pause a feed, step back through recorded clips, jump to live.
- **Screenshots** and **gaze metrics** for the selected candidate.
- **Terminate Exam** ends that candidate's exam.

## Warnings

The exam page reports these to the proctor as they happen:

| Warning | Raised when |
|---|---|
| Tab change | The candidate leaves the exam tab. |
| Fullscreen exit | They leave fullscreen. |
| Monitor change | A display is added or removed. |
| No webcam | The camera is disconnected. |
| No face | No face has been visible to the camera for 5 seconds, for example because the camera is covered. |
| Screen capture lost | Screen sharing stops. |

## Automatic termination

An exam ends on its own when:

- tab changes reach the exam's limit (always on);
- screen sharing is not restored within 60 seconds.

Under **Proctoring > End the exam on its own when**, each exam also chooses
whether these end it:

| Rule | Counted as | Default |
|---|---|---|
| A display is added or removed | times, 1 to 100 | Off (3 times) |
| The candidate leaves fullscreen | times, 1 to 100 | Off (5 times) |
| The webcam is disconnected | seconds in a row, 10 to 600 | On, 60 seconds |
| No face is seen | seconds in a row, 10 to 600 | On, 60 seconds |

The webcam and face rules need video proctoring. The fullscreen rule is not
offered with Safe Exam Browser, which is fullscreen anyway. A warning whose
rule is off is still reported to the proctor.

When the webcam or face is lost, the candidate sees a banner that counts down
the seconds left, and the countdown stops if the face comes back. A camera
plugged back in reopens itself, or the candidate can press **Reconnect
camera**. A covered or blacked-out camera counts as no face: there is no
separate brightness check. If the candidate's computer cannot run face
tracking, faces are not timed.

The candidate is told the reason, and it shows on their result page.

## Attention score

With video proctoring on, the candidate's browser tracks where they look and
scores their attention from 0 to 100. Time spent looking away, distracted or
with no face in view lowers it. The video is analysed in the browser.

Treat the score as a pointer to which recording to review, not as proof.

## After the exam

- **Admin > Schedules > Proctor archive** replays a finished schedule: video,
  screenshots, gaze metrics and the chat history of each candidate.
- **Admin > Submissions** shows one attempt's messages, warnings and recordings.
- The **Incidents** tab of [analytics](/features/analytics) counts warnings by
  type and by candidate.

::: warning Recordings are personal data
They are deleted a year after the attempt unless you change it in
**Admin > Settings > Storage > Retention**. Deleted recordings cannot be
brought back.
:::

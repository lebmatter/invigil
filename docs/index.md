# Welcome to Invigil

<div class="iv-hero">
  <svg class="iv-logo" xmlns="http://www.w3.org/2000/svg" viewBox="-4 -4.87 283.06 123.9" role="img" aria-label="Invigil"><text x="0" y="92" font-family="Inter, sans-serif" font-weight="800" font-size="96" letter-spacing="-1.9" fill="#1B1A3A">ınvıgıl</text><g fill="#5B5BF0"><circle cx="12.65" cy="24.8" r="8.16"/><circle cx="152.38" cy="24.8" r="8.16"/><circle cx="237.12" cy="24.8" r="8.16"/></g></svg>
  <img src="/paper.svg" alt="">
</div>

Invigil runs online exams and quizzes on your own server: question banks, timed
exams, live proctoring, evaluation, certificates and Kahoot-style live quizzes.
It is one Go binary and a PostgreSQL database.

<div class="iv-cards">
  <a href="/exams/exams"><strong>Exams</strong>Timed papers with live proctoring and automatic grading.</a>
  <a href="/features/quizzes"><strong>Quick quizzes</strong>Share a link or PIN; people answer at their own pace.</a>
  <a href="/features/quizzes#live-quizzes"><strong>Live quizzes</strong>A host, timed questions and a live leaderboard.</a>
  <a href="/features/trainings"><strong>Trainings</strong>Slides, videos and PDFs with mini quizzes, assigned with due dates.</a>
</div>

## Get Started

- [Installation](/installation): run it with containers or build the binary
- [Configuration](/configuration): the config file, environment variables and integrations
- [Deployment](/deployment): reverse proxy, recordings storage, backups and upgrades
- [Your first exam](/first-exam): from an empty site to a submitted paper in ten minutes

## Exam Management

- [Questions](/exams/questions): categories, question types, help text and images
- [Exams](/exams/exams): the paper, its duration, proctoring and result settings
- [Schedules & Candidates](/exams/schedules): sittings, batches, invitations and examiners
- [Proctoring](/exams/proctoring): the live dashboard, warnings and recordings
- [Evaluation & Results](/exams/results): marking written answers, exports and closing a schedule
- [Taking an Exam](/exams/taking-an-exam): what a candidate sees

## Features

- [Quick & Live Quizzes](/features/quizzes): short quizzes by link or PIN, with a hosted live mode
- [AI Generation](/features/ai): draft questions and images from a topic or a reference file
- [Certificates](/features/certificates): templates, issuing, PDF attachments and verification
- [Public & Paid Exams](/features/public-exams): open registration, sign-up and Razorpay
- [Analytics & Leaderboards](/features/analytics): per-question statistics, trends and rankings
- [Users & Roles](/features/users-roles): accounts, CSV import, single sign-on
- [Teams & Partners](/features/teams-partners): keep content inside a department or an outside organisation
- [AI Agents (MCP)](/features/mcp): let Claude and other agents work in a team, with personal tokens
- [REST API (ERP & LMS)](/features/api): roster sync, schedules and gradebook results, with team tokens

## Try it

A demo runs at [demo.invigil.app](https://demo.invigil.app); you can also
[run your own](/deployment#a-demo-site). On your own site,
**Admin > Settings** can import ready-made demo exams and quizzes.

## License

Invigil is free and open source. The code is on
[GitHub](https://github.com/lebmatter/invigil).

# Questions

Questions live in **Studio > Exam Questions**, grouped into categories. An exam
draws its paper from one or more categories.

## Categories

**+ New category** makes one. A category can belong to an
[exam team](/features/teams-partners), in which case only that team's managers
and admins see it, unless the team shares its questions.

## Question types

| Type | The candidate | Marked |
|---|---|---|
| Choices | Picks one option, or several when more than one is ticked correct. | Automatically. Full marks only for exactly the correct options. |
| User Input | Types an answer. | By an [evaluator](/exams/results#evaluation). You can record possible answers for them. |

A question has up to four options. Each option can carry an explanation of why
it is right or wrong.

## Writing a question

Select a category and press **+ New**. A question has three tabs:

- **Question**: the text, difficulty, mark, type and the options.
- **Help text**: optional reading shown with the question (see below).
- **Images**: an image for the question and for each option. Upload one or
  generate it with AI.

## Importing from a CSV file

Select a category and press **Import CSV** in the *Approved* panel. The dialog
links a template with three sample questions; only the `question` column is
required.

```csv
question,type,mark,difficulty,option_1,option_2,option_3,option_4,correct,explanation_1,...,answer_1,...,help_show,help_type,help_text,help_link
What is the capital of France?,Choices,1,Simple,Berlin,Paris,Madrid,Rome,2,...
Which of these are prime numbers?,Choices,2,Medium,2,4,7,9,"1,3",...
What is the chemical symbol for water?,User Input,1,Simple,,,,,,...,H2O,...
```

- `type` is `Choices` (the default) or `User Input`.
- A choice question needs `option_1` and `option_2`, up to `option_4`, and
  `correct` naming the right ones: `2`, or `1,3` for several (`B` or `A,C` work
  too). `explanation_1` to `explanation_4` go with the options.
- A User Input question lists its accepted answers in `answer_1` to `answer_4`.
- `difficulty`, `help_show` and `help_type` take the values the editor offers.
- Up to 2,000 questions at a time. Every row is checked first: if any is wrong,
  nothing is imported and the dialog lists each row to fix with its line
  number, so the corrected file can be imported again without duplicates.
- Images and help quizzes are added in the editor afterwards.

## Help text

Help turns a question into a small lesson. Help shown after an answer tells
the candidate whether they were right, so keep it to practice exams.

| Show help | When |
|---|---|
| Do not show | Never. |
| Before question | The candidate reads it first. |
| After wrong answer | Only when they get it wrong. |
| After any answer | Always, after answering. |

Help is a text, a YouTube video or a Google Slides deck. It can end with a
quick quiz of up to three short questions to check the reading.

## Generating with AI

**+ Generate** drafts questions from a topic, with an optional `.txt` or `.csv`
reference file. Drafts wait under *Generated*; only the ones you **Approve**
join the category. See [AI Generation](/features/ai).

## Marks and difficulty

An exam asks a category for a number of questions *of a given mark*, so keep
the marks in a category consistent. Difficulty is used in analytics.

## Moving questions between sites

An exam's menu has **Export JSON**; **Import** in the Studio brings the exam,
its category and its questions into another Invigil site. The import dialog
links a small sample export to show the format.

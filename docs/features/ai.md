# AI Generation

The Studio can draft questions, help text and images with an AI model. It is
off until an API key is set, and nothing is saved without your approval.

::: warning What leaves your server
Prompts and any reference file a studio user attaches are sent to the provider
you configure. Turn this on only if that is acceptable for your question
content.
:::

## Turning it on

In **Admin > Settings > AI generation**, choose a provider, paste its API key
and name the models:

- OpenAI
- OpenRouter
- GitHub Copilot
- Hugging Face
- Any custom OpenAI-compatible endpoint, by base URL

Set a **text model** for questions and, if you want illustrations, an **image
model**.

The same can be set in the config file or the environment:

```toml
[ai]
base_url = "https://openrouter.ai/api/v1"
text_model = ""
image_model = ""
```

Set the key with `INVIGIL_AI__API_KEY`.

## Generating exam questions

In **Studio > Exam Questions**, select a category and press **+ Generate**.

| Field | Notes |
|---|---|
| Number of questions, marks | Applied to every draft. |
| Difficulty, question type | Choices or User Input. |
| Topic and instructions | What to ask about, and how. |
| Source file | Optional `.txt` or `.csv` to base the questions on. |

Drafts appear under *Generated*. Open one to edit it, **Regenerate** it or
**Remove** it. **Approve** moves it into the category; **Approve all** takes
the lot.

## Help text and images

Inside a question:

- **Help text > Generate** writes the help text and its quick quiz.
- **Images > Generate** draws an illustration from the question text.

## Quiz questions

In **Studio > Quick Quiz**, **+ Add > AI generate** drafts quiz questions from
a topic, in a fun or serious tone.

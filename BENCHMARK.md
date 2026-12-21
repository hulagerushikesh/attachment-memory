# Benchmark: recalling what was only in a screenshot

**Result (18 December 2026, one run):** a brand-new Claude Code session gave
back **20 of 20** details that had appeared only inside earlier screenshots.
Without Attachment Memory it gave back **0 of 20**. With 10 notes stored, the
plugin added about **1,250 input tokens** to a plain message.

| | With Attachment Memory | Without |
|---|---|---|
| Notes written for 10 screenshots | 10 of 10 | none |
| Details recalled in a new session | **20 of 20** | 0 of 20 |
| Input tokens for "Say OK." | 18,835 | 17,585 |

Raw answers: [docs/benchmark/2026-12-18.json](docs/benchmark/2026-12-18.json).

## How it works

`make benchmark` (code in [e2e/bench_test.go](e2e/bench_test.go)) drives the
real Claude Code program on the smallest model (Haiku), in temporary folders,
with no person involved:

1. **Ten screenshots, ten sessions.** Each made-up screenshot (a payment
   error, an invoice, a crash report, a DNS change and so on) is pasted into
   its own session with a message that states **only a decision**, for
   example "switch to the backup gateway tonight". The exact codes, numbers
   and names are only in the picture.
2. **Twenty questions, new sessions.** For each screenshot a brand-new session
   is asked for two details that appeared only in the picture, such as the
   error code and the retry window. The screenshot is not sent again.
3. **The same questions without the plugin**, in a folder with no hooks and
   no note tools.
4. **Scoring is exact:** a detail counts only if the answer contains it
   character for character, for example `PG-3318` or `7,940.50`.
5. **Context cost:** the same plain message ("Say OK.") is sent with and
   without the plugin, and the input tokens the model read are compared. This
   includes the note list (10 notes) and the note tools' descriptions.

## What it doesn't show

- **One run, one model, ten cases.** Larger models may write fuller notes;
  results can vary between runs.
- **The screenshots are clean text.** Busy real screenshots, charts and small
  print are harder to read in the first place.
- **The questions name the screenshot.** Vaguer questions, or many similar
  notes, would make finding the right note harder.
- **Details the note left out can't be recalled.** Here every detail asked
  about was copied into its note. In real use the assistant may skip one.
- **Without the plugin, the correct answer is unknowable.** The 0 of 20 shows
  that the questions can't be guessed. It doesn't compare against other
  memory tools.
- Claude Code version 2.1.352 on macOS. Codex was not benchmarked.

## Decisions (21 Dec 2026)

Six decisions were agreed in real Claude Code sessions (smallest model):
a choice, a proposal followed by "agreed", something ruled out, a plan, a
parked question and a discussion followed by "right, … it is". Then a
brand-new session was asked about each, with and without the plugin.

| | With Attachment Memory | Without |
|---|---|---|
| Decisions recorded | **6 of 6** | none |
| Facts right in a new session | **14 of 14** | 0 of 14 |
| Ideas nobody agreed to, saved as decisions | **0 of 4** | n/a |
| A changed decision replaced the old one | **yes**, and the new session gave the new choice and its reason | n/a |

The "without" column scored 2 of 14 by substring, but both were the
question's own words in "I can't find any decision about …", so in substance
it was 0. Raw results: [docs/benchmark/decisions-2026-12-21.json](docs/benchmark/decisions-2026-12-21.json).

**Limits.** One run, one model, six decisions stated clearly. Real
conversations are vaguer. In 7 replies the assistant mentioned that it had
saved a decision (never asking the user). Cross-tool recall was checked
separately, once each way: a decision agreed in Claude Code was given
correctly by a new Codex chat, and one agreed in Codex by a new Claude Code
session.

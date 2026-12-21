# Decision memory: design note

Draft, 21 Dec 2026. Not built yet.

## The problem

You agree a plan with an assistant in one chat: "use Postgres, not
SQLite", "drop the export feature", "ship on Friday after the
migration". Weeks later you open the same folder in a new chat, maybe with
another model or tool. The code is there, but the decisions behind it are
not. The new assistant either asks again or, worse, quietly undoes
something you had ruled out.

Attachment Memory already solves this for things you *share*. Decision
memory solves it for things you *agree*.

## What counts as a decision

Something the user and the assistant settled about this project, that the
code alone does not show:

- **A choice:** "we use Postgres". The *why* is often what gets lost.
- **Something ruled out:** "no Redis; ops won't run it".
- **A plan or order:** "migrate first, then the new API".
- **An open question parked on purpose:** "pricing: decide after the beta".

Not decisions: facts visible in the code, the user's general preferences
(those belong in CLAUDE.md or AGENTS.md), and a passing idea nobody agreed
to.

## Rules

1. **Never ask the user anything.** The assistant records decisions on
   its own. The user never sees a prompt, a question or a reminder about
   it. (This is the lesson of 0.3.3.)
2. **Only what was actually agreed.** If the user didn't say yes, it isn't
   saved. A wrong "decision" is worse than a missing one.
3. **Local and private, as today.** Same notes file, same secret check,
   nothing leaves the computer.
4. **Small at recall.** A new session gets a short list, never the history.

## How it works

**Saving.** A new note tool, `decision_save`, with: the decision in one
line, exact details (names, numbers, versions), why, status (*agreed*,
*ruled out*, *open*) and, if it replaces an earlier decision, that
decision's id. A decision is never deleted when it changes: the old one
is marked *replaced* and points to the new one, so "why did we change
this?" can be answered.

**When it is saved.** Two moments, both silent:

- *As it happens:* the session-start message tells the assistant to save a
  decision when one is clearly agreed. No reminder on every reply.
- *Before compaction:* the moment details are about to be lost, the
  assistant is asked once to save any agreed decisions not yet saved.
  This is the safety net.

**Recall.** At session start, after the attachment list: the project's
current decisions, newest first, at most 10 lines, *replaced* ones left
out. The assistant opens one in full when it needs the reasons.

**Other tools and models.** Any MCP client can use the decision tools
(the server is already a plain MCP server). For tools without MCP or
plugins, an optional `DECISIONS.md` in the project folder, kept up to date
by the plugin. Any model reads a file. Off by default, because it writes
into your project and may get committed.

**Storage.** The existing notes file. A decision is a note with its own
kind, linked to the project folder, searchable like other notes. Decisions
don't expire after 90 days like attachment notes; they stay until replaced
or deleted.

## How we'd know it works

A benchmark in the style of BENCHMARK.md:

- **Recall:** make 10 decisions in Claude Code sessions, then ask about
  each in a brand-new Codex session, and the reverse. Score exact answers,
  with and without the plugin.
- **False decisions:** conversations full of ideas nobody agreed to.
  Count how many get saved anyway. The goal is close to zero.
- **Changes:** a decision that is later replaced. The new session must
  give the current one, and know it changed.
- **Irritation:** prompts shown to the user. Must be zero.

## Not in this version

Syncing between computers, sharing with a team, summarising whole chats,
and pulling decisions out of old chats after the fact.

## Open questions for you

1. Should `DECISIONS.md` be offered at all, or stay a manual export?
2. Is "at most 10 decisions at session start" the right size?
3. Keep the name Attachment Memory, or describe it later as "memory for
   what you share and what you decide"?

## Rough size

New tool, a new note kind, two small changes to the session-start and
before-compaction messages, an export command and the benchmark. About one
release. The riskiest part is rule 2: saving only what was truly agreed.
The benchmark's false-decision test is there to catch that.

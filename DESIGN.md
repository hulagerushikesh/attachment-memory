# Attachment Memory — product design

Status on 28 Nov 2026: release 0.3 adds Codex through the same plugin
listing. The full proof passes against real Claude Code through both the
plugin route and the settings route. In Codex the assistant often does not
write the note when asked after its reply (asking again after the reply
failed in every real run), so the program drafts the note itself from the
user's message and the assistant's answer. Text that is only inside a picture
is therefore not kept in Codex unless the answer repeats it. The week of real
use continues, with the capture-rate report due after 5 Dec 2026.

## 1. The product in one paragraph

**Attachment Memory is a free, open-source tool that anyone can install so
their AI coding assistant stops forgetting what they pasted.** When you paste
a screenshot, document or link, it keeps a short written note of what it
showed and what was done with it. The note survives the session being
shortened, closed or replaced, and it is shared across tools: paste in Claude
Code today, and Codex can read the note tomorrow. Everything stays on the
user's own computer. There is no account, no cloud and no usage tracking, and
the original file is never kept.

## 2. Who it is for

People who use AI coding assistants daily and paste screenshots, error
pictures, design mock-ups, PDFs and links into them. First on Claude Code,
then Codex, then the others.

## 3. Does this already exist?

Checked on 28 Nov 2026. Short answer: **no product does this, but the public
demand signal is small.** Both halves matter.

| Product | What it remembers | Pasted screenshots? | Where data lives |
|---|---|---|---|
| claude-mem (120,000 stars) | Tool activity, prompts, session summaries | Not covered. Keeps the assistant's own screenshots only | Local, cloud optional, usage tracking on by default |
| agentmemory (30,000 stars) | Session and tool events | Unclear | Local |
| mem0 (70,000 stars) | Facts taken from chats | Can turn a picture into text, but only when a developer calls it | Library or cloud |
| Supermemory, Letta | Conversation and profile | Not covered | Cloud by default |
| Basic Memory | Notes the assistant chooses to write | Not covered | Local, paid cloud |
| Built-in memory in Claude Code, Codex, Cursor | Preferences and project facts | Not covered | Local |

- **The gap is real.** Nothing keeps a note per pasted attachment, recognises
  the same file again, and captures it automatically.
- **The closest rival is claude-mem.** It has the same kind of machinery and
  could add this feature. Our answer is to be narrower and more private: one
  job, no tracking, nothing but notes, and working across tools.
- **Demand is unproven.** The clearest public request, asking Claude Code to
  expose pasted pictures to add-ons, has 15 votes. Other requests have almost
  none. Your own numbers (530 pastes, 639 shortenings in three months) show
  the problem is real for a heavy user. They do not show that many people
  will install a tool for it.
- **The platform may close the gap.** If Anthropic makes pictures survive
  shortening, the Claude Code half of the value shrinks. Notes that outlive
  the session and cross between tools would still be ours.

## 4. What is proven so far

Checked on this laptop, with no manual testing.

| The design needs this to be true | Result |
|---|---|
| A pasted picture is in the saved session record by the end of the reply | Yes, in a live VS Code session and in one I drove myself. 350 older desktop-app messages show the same |
| The add-on is told nothing about the picture when the user presses send | Confirmed. Spotting must read the session record |
| The assistant can be sent back at the end of a reply to do one more thing | Yes, proven in a real session |
| Text given at session start comes back after shortening | Yes, 586 times in past records |
| The whole test can run with no person involved | Yes. One run used about a third of a US cent of allowance |

Things learned that shaped the design:

1. Large screenshots are shrunk before saving, so the fingerprint is taken
   from the saved copy.
2. Sessions often start in a parent folder and move into a project later, so
   a note is filed by the folder in use when the attachment arrived.
3. The documentation warns the session record can lag slightly, so the
   spotter looks at every opportunity and never assumes one look is enough.
4. The session record's layout is not an official, stable format. This is the
   largest long-term risk (section 15).

## 5. How it works for a user

1. **Install once**, one line per tool.
2. **Paste as usual.** Nothing to remember, no command to run.
3. **At the end of the reply** the tool notices the new attachment and has the
   assistant write a short note while the picture is still in view.
4. **Later**, in a new session, after shortening, or in a different tool, the
   assistant is handed a short list of that folder's notes and opens the ones
   it needs.
5. **Any time**, the user can list, search, pin, export or delete notes.

## 6. The parts

| Part | What it does |
|---|---|
| **Store** | One file on the user's computer holding every note, searchable by any word. Shared by all tools |
| **Spotter** | Reads the tool's session record and registers every new attachment. Does not depend on the assistant |
| **Note tools** | What the assistant uses to save, update, fetch and search notes. Built to the standard plug-in format (MCP), which every tool in section 9 accepts |
| **Command** | What the user runs: list, show, search, pin, export, delete, numbers, health check, pause |
| **Adapters** | One thin layer per AI tool. Only this part differs between tools |

**All of it ships as one small program file per operating system.** Nothing
else has to be installed. This is a deliberate product choice: neither Node
nor Python is guaranteed on a user's machine, and add-ons that depend on them
break in ways users cannot fix. It is written in Go, which produces such a
file for macOS, Linux and Windows from one codebase and starts fast enough to
run on every reply without being felt.

## 7. What a note holds

| Field | Example |
|---|---|
| Id | `A-0042` |
| Kind, name, size | picture, PNG, 417 KB |
| Fingerprint | of the saved copy's contents |
| What it showed | "VS Code window, Claude panel, red error box bottom right" |
| Exact details | `e.startsWith is not a function`, extension 2.1.332, 12:41 PM |
| Why it was shared | "To ask whether the error came from the new add-on" |
| What was decided or done | "Old extension fault, unrelated. Dismissed" |
| Folder, session, tool | project folder, session id, which assistant |
| Dates and flags | first seen, last updated, last used, pinned, times seen |

Exact details have their own field because they are what a later session
needs and what a summary loses first.

**What counts as an attachment:** a picture, document or file from outside the
project that the user pastes, drops or points to, and any web or video address
the user types. **What does not:** screenshots the assistant takes itself,
files already in the project, pages the assistant looks up on its own. A video
note records what was taken from it and says plainly that it was not watched.

## 8. The rules

- **Same file again:** same fingerprint, so the existing note is updated.
- **One hold per reply**, and at most two tries per attachment. After that it
  is counted as missed. No nagging.
- **Kept current:** off by default since 0.3.3, because requests on replies
  without an attachment annoyed real use. When switched on, a note untouched
  for 8 replies while work continues gets one request to update its outcome.
- **Current message only:** only what came with the user's current message is
  asked about. Anything older is kept on record and never brought up.
- **Returning list:** at most 15 lines and 2,000 characters, for the current
  folder and the folders inside it. Everything else is reachable by search.
- **Lifetime:** a note unused for 90 days is deleted. Pinned notes stay. The
  store is capped at 20 MB. All three are settings the user can change.
- **Pause and exclude:** the user can pause capture, or exclude a folder
  entirely, for work that must leave no trace.

## 9. Which tools, in which order

Researched on 28 Nov 2026 from each tool's own documentation. "Fully
automatic" means the tool lets us spot, hold and return notes with no help
from the assistant.

| Tool | Spot | Hold | Return notes | Status |
|---|---|---|---|---|
| **Claude Code** (app, VS Code, terminal) | Yes | Yes | Yes, also after shortening | Proven on this laptop |
| **Codex** (terminal, editor, app) | Yes, pictures are in its session record | Yes | At session start and on each message | Released in 0.3. Notes often drafted from the conversation; picture-only text not kept |
| **GitHub Copilot** (VS Code, terminal) | Likely. Picture storage not confirmed | Yes | At session start only | Documented in part |
| **Gemini CLI** | Likely. Picture storage not confirmed | Yes | Yes, on every prompt | Documented in part. Google is moving free users to a successor |
| **Devin Desktop** (was Windsurf) | Not confirmed | Yes | Yes | Documented in part |
| **Cursor** | Not confirmed | Partly | At session start only | Weakest fit today |
| **Cline** | No | No | Partly | Instruction file only |

Good news for the product: most of these tools copied Claude Code's way of
running add-on steps, and several read Claude Code's settings directly. One
design covers them with small differences.

Where a tool cannot spot or hold, its adapter falls back to an instruction
file asking the assistant to save notes. Capture will be lower there, and the
product will say so honestly instead of claiming support. **No tool is listed
as supported until the full proof in section 13 has passed on it.**

## 10. Installing and removing

| Tool | Install |
|---|---|
| Claude Code | One line inside Claude Code, from our own listing on GitHub. No approval from Anthropic is needed |
| Any tool | One line with Homebrew, or a download, then `attachment-memory setup <tool>` |

- Setup shows exactly what it will change and takes a backup first.
- `attachment-memory remove <tool>` reverses it. Notes are kept unless the
  user asks to delete them.
- The store lives in the user's home folder, outside every project, so notes
  are never committed to git by accident and survive reinstalling any tool.
- A listing in Anthropic's community directory is a later, optional step. It
  needs a paid Claude plan to submit.

## 11. Privacy and trust

This is the product's main promise, so it is designed to be checkable.

- **No network use at all** after install. No account, no usage tracking, no
  update pings. The closest rival tracks usage by default; we do not.
- **The original is never copied.** Only fingerprint, type and size.
- **Secrets:** the assistant is instructed not to write them, and every note
  is checked on the way in. Anything shaped like a key, token, password line
  or private-key block becomes `[secret removed]`, and the removed text is not
  kept.
- **Stated limit:** a password with no label and an ordinary shape cannot be
  recognised by a check. The instruction is the first guard, the check the
  second.
- **Open source** under the Apache 2.0 licence, with published checksums for
  every release so a download can be verified.
- **Delete means delete:** the note, its fingerprint and its history.

## 12. The numbers

Counted on the user's own machine and shown only to them:

- **Capture rate** = attachments with a note ÷ attachments spotted. Target 90%.
- Time from paste to note. Notes updated after arrival.
- Notes opened in a later session, which shows the tool is useful and not
  merely running.

Because nothing is tracked, we will not know how many people use it. Stars,
downloads and issues on GitHub are the only public signal. That is the price
of the privacy promise and it is accepted.

## 13. Proof and quality

**The proof, per tool, run by script with pictures it draws itself:**

| Test | Passes when |
|---|---|
| Recall. A picture of a made-up error is sent, the session ends, a brand-new session is asked what it was and what was done | The new session gives the exact error number and outcome, with no picture sent |
| Shortening | Same answer after the session is shortened |
| Twice | The same picture sent twice gives one note |
| Secret | A picture of a made-up key gives a note without the key |
| Other folder | Not in that folder's list, found by search |
| Cross-tool | A note made in one tool is read in another |

**Quality for a public release:**

- Automatic tests on macOS, Linux and Windows for every change.
- A library of sample session records per tool version, so a format change is
  caught by a failing test and not by a user.
- A health check command that tells a user in plain words what is wrong.
- If a record cannot be read, the tool goes quiet. It must never break a
  user's session.

## 14. Releases

| Release | Contents | Gate |
|---|---|---|
| 0.1 | Claude Code, on this laptop only. Private | Proof passes. One week of real use, capture rate reported |
| 0.2 | **First public release.** Claude Code on macOS, Linux and Windows. Public GitHub page, install line, readme with a short demo, privacy statement | Proof passes on all three systems |
| 0.3 | Codex, with cross-tool recall | Proof passes on Codex |
| 0.4 | GitHub Copilot | Proof passes |
| Later | Gemini CLI, Devin Desktop, Cursor | One at a time, each proven |

Build order inside 0.1, each step ending in passing tests and a commit:
store and secret check → spotter → note tools, hold and returning list →
user command → install and remove → the week of real use. All but the last
are done.

Two things changed while building, both for the better:

- The note tools are approved by our own step, limited to our own tools,
  instead of by editing the user's permission rules. Deleting a note is
  left out, so it always follows the user's normal permission rules.
- If the note tools are not loaded in a session, for example one that was
  already open at install time, the assistant is told how to save the note
  through the command instead, so the note is not lost.

One thing is still unknown: whether the desktop app loads the note tools the
same way VS Code and the terminal do. The fallback above covers it either
way, and the week of real use will show which path is taken.

How 0.2 reaches people, as built:

- **Plugin.** The repository is its own plugin listing. The plugin holds no
  program file. On first use a small launcher downloads the one program file
  for the computer from the GitHub release, checks it against the published
  checksums, and keeps it in the plugin's data folder. The proof runs this
  route for real against a release-shaped folder, and checks that a tampered
  file is refused.
- **Installers** for macOS and Linux, and for Windows, do the same download
  and check, then run setup.
- **Windows:** setup writes the program path and its arguments separately,
  so Claude Code starts it directly whatever shell is present. The plugin
  route needs a Unix shell, so on Windows the installer is the supported way.
- **No double running:** when the plugin is on, steps left by an earlier
  setup stay silent, and setup declines to add any.
- **Automatic checks** on macOS, Linux and Windows for every change, and a
  release job that builds six program files with checksums when a version
  tag is pushed.

The gate "proof passes on all three systems" is partly met. The full proof
needs a signed-in Claude Code, so it runs on macOS here. Linux and Windows
run the fast tests and the launcher and installer checks in the automatic
checks.

## 15. Risks

| Risk | Answer |
|---|---|
| Few people want it | Release 0.2 is cheap to reach and tests demand before more tools are added |
| claude-mem adds the feature | Stay narrow and private. No tracking, notes only, cross-tool |
| The platform solves it | Cross-session and cross-tool notes remain. Watch the open request on Claude Code |
| A tool changes its session-record layout | Sample library, health check, quiet failure, quick fix release |
| The hold annoys users | One per reply, two tries, and a setting to turn the refresh off |
| The assistant writes vague notes | Exact details have their own field, and the proof checks for an exact number |
| A user's secret lands in a note | Two guards, plus list and delete. Limit stated openly |

## 16. Decisions taken, and one that is yours

Taken, because they follow from the goals: free and open source, Apache 2.0,
no tracking, one program file, the working name `attachment-memory` (free on
GitHub and the package registries today).

Yours, and now the only thing release 0.2 waits on: publishing the code on a
public GitHub page under your account, and pushing the first release tag.

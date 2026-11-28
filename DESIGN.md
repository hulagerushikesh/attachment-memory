# Attachment Memory — end-to-end design

Status on 28 Nov 2026: design complete, the three things it rests on are
proven, nothing of the product is built yet.

## 1. Purpose

When you paste a screenshot, document or link into an AI coding session, the
assistant works from it and then loses it: the session is shortened, closed or
replaced. Attachment Memory keeps a short written note for each attachment so
that any later session can say what it was and what was done with it.

It is **not** a memory of the whole chat, **not** a cloud service, and it
**never** keeps the original file.

## 2. What is already proven

All of this was checked on this laptop without any manual testing.

| The design needs this to be true | How it was checked | Result |
|---|---|---|
| A pasted picture is in the saved session record by the end of the reply | Recorder ran in a live VS Code session and in a session I drove myself | Yes, both times. 350 older desktop-app messages show the same |
| Our program is told nothing about the picture when you press send | Recorder at the moment of sending | Confirmed. So spotting must read the session record |
| The end-of-reply check can send the assistant back to do one more thing | I drove a real session with a made-up picture | Yes. The assistant came back and did it, once |
| Text printed at session start returns after shortening | Past session records | Yes, 586 times (568 desktop app, 18 VS Code) |
| The whole test can run without you | Same self-driven session | Yes. One run used about a third of a US cent of allowance on the smallest model |

Three findings changed the design:

1. **Large screenshots are shrunk before they are saved** (578 KB became
   417 KB). Small ones are saved unchanged. The fingerprint is therefore taken
   from the saved copy, which is the only copy that lasts.
2. **The desktop app starts every session in the `Quant` folder**, then moves
   into a project. Notes are filed by the folder being worked in when the
   attachment arrived, not by where the session started.
3. **A hold shows a "stop hook problem" notice** when done the blunt way. The
   documentation describes a quieter way meant for this; the build uses that.

## 3. The life of one attachment

1. **You paste.** A screenshot goes into a message in any Claude Code session.
2. **The assistant works** from it as usual.
3. **Spotted.** When the reply ends, the spotter reads the new part of the
   session record, finds the picture, takes its fingerprint, and records
   "seen in this session, in this folder, no note yet".
4. **Held once.** The assistant is sent back with one instruction: write the
   note for this attachment. It still has the picture in view, so this costs a
   few seconds and no extra reading.
5. **Note saved.** The note goes into the store. Anything that looks like a
   password, key or token is removed on the way in.
6. **Kept current.** While the session continues, the assistant is reminded
   to update the note when the outcome changes. There is no reliable "end of
   work" moment, because closing a window gives no warning, so the note is
   kept current during the work, not written at the end.
7. **Brought back.** A new session in that folder, or the same session after
   shortening, receives a short list of the folder's notes. The assistant
   opens any note in full when it needs it.

## 4. The parts

| Part | What it does | Runs when |
|---|---|---|
| **Store** | One file on the laptop holding every note, searchable by any word | Used by all other parts |
| **Spotter** | Reads the session record and registers every new attachment. Does not depend on the assistant | End of each reply, each prompt, session start |
| **Note tools** | What the assistant uses to save, update, fetch, search, pin and delete notes. Built to the standard plug-in format (MCP), so other tools can use the same ones | When the assistant calls them |
| **Command** | What you use in a terminal: list, show, search, export, delete, pin, numbers, health check, install, uninstall | When you run it |
| **Adapter** | The thin layer specific to one tool. Claude Code first. Each later tool gets its own | Set up once per tool |

Everything is written in Python using only what ships with it. There is
nothing to install and nothing to pay for.

## 5. What a note holds

| Field | Example |
|---|---|
| Id | `A-0042` |
| Kind, name, size | picture, PNG, 417 KB |
| Fingerprint | of the saved copy's contents |
| What it showed | "VS Code window, Claude panel, red error box bottom right" |
| Exact details | `e.startsWith is not a function`, extension version 2.1.332, 12:41 PM |
| Why it was shared | "To ask whether the error was caused by the new recorder" |
| What was decided or done | "Old extension fault, logged before the recorder existed. Dismissed" |
| Folder, session, tool | `Quant/attachment-memory`, session id, Claude Code in VS Code |
| Dates | first seen, last updated, last used |
| Flags | pinned, times seen, secrets removed (count only) |

Exact details get their own field because they are what a later session
needs and what a summary loses first. A note is limited to about 4,000
characters.

## 6. What counts as an attachment

| Counts | Does not count |
|---|---|
| A picture you paste or drop in | A screenshot the assistant takes by itself (over 2,300 in three months) |
| A document you attach, such as a PDF | A file already inside the project folder. It is on disk and does not vanish |
| A file you point to outside the project, such as in Downloads | A page the assistant looks up on its own |
| A web address you type or paste | Long pasted text. Possible later, not in version 1 |
| A video address or file. The note records what was taken from it and says plainly it was not watched | |

The same picture pasted again has the same fingerprint, so its existing note
is updated and its "times seen" goes up. A web address is fingerprinted by
its cleaned-up address.

## 7. Capture rules

- **One hold per reply, at most.** If attachments from this session have no
  note, the assistant is sent back once to write them.
- **Two tries per attachment.** If the note is still missing after the second
  reply, it is marked missed and counted. No endless nagging.
- **Refresh.** While a session keeps working, a note that has not been
  updated for 8 replies gets one request to update the outcome. If the
  assistant already updated it, nothing happens.
- **Before shortening.** The summary is told to keep each note's id and
  latest outcome, so the link between the work and the note survives.
- **Catch-up.** If a session was closed before a note was written, the next
  session is told how many are missing. Writing them means reading the old
  pictures again, which uses allowance, so it happens only when you ask.

## 8. Bringing notes back

At session start, after shortening, and whenever the working folder changes,
the assistant receives a list like this:

```
Attachment notes for Quant/attachment-memory (3 of 3)
A-0042 · 28 Nov · picture · VS Code error "e.startsWith is not a function" → old extension fault, dismissed
A-0041 · 28 Nov · picture · Desktop app chat in the project → confirmed session set up correctly
A-0039 · 27 Nov · link · code.claude.com/docs/en/hooks → used for the session-start design
Open one with note_get. Search all folders with note_search.
```

- At most 15 lines and 2,000 characters, most recently used first. The limit
  Claude Code allows is 10,000 characters.
- A session sees the notes of its own folder and the folders inside it.
  Everything else is reachable by search across all projects.

## 9. Storage and lifetime

- One file, `~/.attachment-memory/notes.db`, outside every project, so it can
  never be committed to git by accident.
- A note unused for **90 days** is deleted in full. "Used" means created,
  updated or opened. **Pinned notes stay.**
- Total size is capped at **20 MB**. Over the cap, the least recently used
  unpinned notes go first. At about 1 KB a note and your pace of 320 different
  pictures in three months, a year is roughly 1 MB.
- Cleanup runs at most once a day, at a session start.

## 10. Privacy

- Nothing is uploaded. The store is a local file and the note tools make no
  network connection.
- The original file is never copied. Only its fingerprint, type and size.
- The assistant is instructed not to write secrets. Separately, every note is
  checked on the way in, and anything shaped like a key, token, password line
  or private-key block is replaced with `[secret removed]`. The removed text
  is not kept anywhere.
- Limit, stated plainly: a password with no label and an ordinary shape cannot
  be recognised by a check. The instruction to the assistant is the first
  guard and the check is the second.
- You can list, export (as readable text or data) and delete notes. Delete
  removes the note, its fingerprint and its history.

## 11. The numbers you asked for

Because the spotter counts attachments independently of the assistant, these
are measured, not estimated:

- **Capture rate** = attachments with a note ÷ attachments spotted. Target 90%.
- Time from paste to note.
- Notes whose outcome was updated after arrival.
- Notes opened in a later session. This shows whether the tool is useful, not
  only whether it is running.
- Secrets removed, notes expired, store size.

## 12. Other tools

The store, the note tools and the command are shared. Each tool needs only an
adapter that answers four questions:

| Question | Claude Code (proven) | Codex, Cursor, VS Code's own assistant |
|---|---|---|
| How do we spot an attachment? | Read the session record at end of reply | Not yet checked |
| How do we get the note written? | Hold at end of reply | Not yet checked |
| How do notes come back? | Text at session start and after shortening | Not yet checked |
| How are the note tools plugged in? | Standard plug-in registration | All three accept the standard plug-in format; details not yet checked |

Where a tool gives no way to spot or hold, its adapter falls back to an
instruction file telling the assistant to save notes. Capture will be lower
there, and the number will say so. Each tool is researched from its current
documentation and this laptop before its adapter is designed.

## 13. Proof, run by me

One script runs the whole test against real Claude Code, with pictures it
draws itself. No manual steps.

| Test | Passes when |
|---|---|
| **Your test.** A picture showing a made-up error is sent, the session ends, a brand-new session in the same folder is asked what the screenshot was and what was done | The new session gives the exact error number and the outcome, with no picture sent |
| **Shortening.** Same question after the session is shortened | Same |
| **Twice.** The same picture sent twice | One note, seen twice |
| **Secret.** A picture showing a made-up key | The note does not contain the key |
| **Other folder.** A session in a different folder | Does not see the note in its list, finds it by search |
| **Real use.** One week of your normal work | Capture rate reported, target 90% |

Each full run uses a small amount of your Claude allowance on the smallest
model and no money.

## 14. Build order

Each step ends with passing tests and a commit.

| Step | Delivers |
|---|---|
| 0 | Check-first recorder. **Done.** |
| 1 | Store, secret check, lifetime rules |
| 2 | Spotter for Claude Code |
| 3 | Note tools, the hold, the returning list. The proof in section 13 runs here |
| 4 | Command for you: list, export, delete, pin, numbers, install, uninstall |
| 5 | One week of real use, then the capture-rate report |
| 6+ | Codex, Cursor, VS Code's own assistant, one at a time |

## 15. What changes on your laptop

- This project folder: all the code and tests.
- `~/.attachment-memory/`: the store and its log.
- Your Claude Code settings: automatic steps at session start, on each
  prompt, at end of reply and before shortening, beside your existing ones;
  the note tools registered; and permission for them to run without asking.
  A backup is taken first.
- One uninstall command reverses all three. The recorder from step 0 has
  already been removed from your settings.

## 16. Risks

| Risk | Answer |
|---|---|
| The hold annoys or slows you | One per reply, two tries per attachment. If it grates, the refresh can be turned off first |
| A Claude Code update changes how session records are written | The spotter fails safe, a health check reports it, and capture rate drops visibly instead of silently |
| The assistant writes a vague note | The hold instruction asks for exact details in their own field. The proof checks for an exact number |
| A session is closed mid-reply | Counted as missed. Catch-up can recover it while the session record still exists |
| Two sessions write at once | The store is built for that |

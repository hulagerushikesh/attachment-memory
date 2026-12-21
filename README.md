# Attachment Memory

**Your AI coding assistant forgets what you paste. This fixes that.**

![A screenshot is pasted in one Claude Code session, and a brand-new session still answers with the exact error and the decision](docs/demo/demo.gif)

<sub>Recorded from real Claude Code sessions; the answers are shown as written. The screenshot is made up.</sub>

You paste a screenshot of an error into Claude Code, work through it, and
decide what to do. Then the session is shortened, closed or replaced, and the
picture is gone. Next time the assistant has no idea what the error said or
what you agreed.

Attachment Memory keeps a short written note for every screenshot, file and
link you paste: what it showed, the exact details in it, why you shared it and
what was decided. New sessions, and the same session after it is shortened,
get those notes back automatically.

- **Private.** Everything stays in one file on your computer. No account, no
  cloud, no usage tracking. See [PRIVACY.md](PRIVACY.md).
- **Small.** It keeps notes, never your original files.
- **Automatic.** You paste as usual. There is nothing to remember.
- **Built on MCP.** Notes are read and written through a local
  [MCP server](#the-mcp-server) with six note tools.
- **Free and open source** under the Apache 2.0 licence.

## What it looks like

You paste a screenshot of a failed upload and say you'll raise the quota.
Right after its answer, the assistant saves a note:

```
A-0001  Storage upload error: disk quota exceeded on vol-7
showed   Upload dialog with a red error banner
details  ERROR 4471: disk quota exceeded on vol-7. Requested 62 GB, limit 40 GB.
         2026-11-28 14:03 UTC, node stg-eu-2
why      The upload failed and the user wanted to know why
outcome  Decided to raise the quota on vol-7 to 80 GB
```

A week later, in a brand-new session:

> **You:** What was that storage error last week, and what did we decide?
>
> **Claude:** ERROR 4471 on vol-7, a disk quota problem: 62 GB requested
> against a 40 GB limit. You decided to raise vol-7's quota to 80 GB.

You didn't paste anything again. The note came back by itself.

## How it compares

Other tools solve nearby problems in different ways. This is how they differ
for things you paste, as each project describes itself (checked December 2026).

| | Attachment Memory | [Context Attachment Manager](https://github.com/chipfighter/context-attachment-manager) | [claude-mem](https://github.com/thedotmack/claude-mem) | Built-in memory in Claude Code and Codex |
|---|---|---|---|---|
| What it keeps | A short note per screenshot, file or link | The original images, fetched back by ID | Compressed summaries of whole sessions | Your corrections and preferences |
| Works after the original is deleted | Yes | No, it needs the original | Only what the summary kept | Only if it was written down |
| Exact detail from a picture | Only if the note copied it | Yes, the model sees the picture again | Not aimed at pictures | Not aimed at pictures |
| Sits between you and the AI service | No | Yes, a local proxy that can read requests | No | No |
| Usage tracking | None | Not stated | Anonymous, on by default | Not applicable |
| Added to each new session | At most 15 lines | Short image placeholders | Relevant context | Up to 200 lines (Claude Code) |
| Tools | Claude Code, Codex | Claude Code, Codex and more | Claude Code, Codex and more | Each in its own tool |

Pick Context Attachment Manager if you need the model to look at the exact
pixels again. Pick Attachment Memory if you want a small, private record that
outlives the file and is shared between Claude Code and Codex. They can be
used together.

## Install

### Claude Code plugin (macOS and Linux)

Inside Claude Code, run:

```
/plugin install attachment-memory --marketplace hulagerushikesh/attachment-memory
```

On older Claude Code versions use two steps instead:

```
/plugin marketplace add hulagerushikesh/attachment-memory
/plugin install attachment-memory@attachment-memory
```

Then start a new session. The first time it runs, the plugin downloads one
small program file for your computer from this project's releases and checks
it against a checksum written into the plugin itself. After that it never uses
the network.

### Codex plugin (macOS and Linux)

In the Codex app, open **Plugins**, add the marketplace
`hulagerushikesh/attachment-memory` and install **Attachment Memory**. From
the Codex command line it's two commands:

```bash
codex plugin marketplace add hulagerushikesh/attachment-memory
codex plugin add attachment-memory@attachment-memory
```

Then two one-time steps:

1. **Approve its automatic steps.** Codex asks you to review hooks that come
   with a plugin before they run. Type `/hooks` in Codex and trust the ones
   from Attachment Memory.
2. **Start a new chat** in a project Codex trusts.

Notes are shared between Claude Code and Codex: something you paste in one
is known in the other.

To update later, refresh the marketplace and add the plugin again
(`codex plugin marketplace upgrade`, then the `codex plugin add` line above).
Then quit Codex fully and reopen it, and check `/hooks` that Attachment
Memory's steps are still on. Until then, new chats keep running the old
version's steps, or none.

### Installer (macOS, Linux and Windows)

macOS or Linux:

```bash
curl -fsSL https://raw.githubusercontent.com/hulagerushikesh/attachment-memory/main/install.sh | sh
```

Windows (PowerShell):

```powershell
irm https://raw.githubusercontent.com/hulagerushikesh/attachment-memory/main/install.ps1 | iex
```

The installer puts the program in `~/.attachment-memory/bin` and connects it
to Claude Code. Your settings file is backed up first. Use either the plugin
or the installer, not both. If both are present, the plugin does the work and
the installer's steps stay quiet.

### Remove

- Plugin: `/plugin uninstall attachment-memory@attachment-memory`
- Installer: `~/.attachment-memory/bin/attachment-memory remove claude-code`,
  which puts your settings back exactly as they were.

Your notes are kept either way. To delete them too, run
`attachment-memory delete --everything`.

## Using your notes

Paste as usual. To look at or manage your notes, run the program with one of
these commands. With the plugin, you can also just ask the assistant to
"list my attachment notes".

| Command | What it does |
|---|---|
| `list` | Notes for the current project (`--all` for every project) |
| `show A-0042` | One note in full |
| `search WORDS` | Notes containing all the words (`--all` for every project) |
| `pin A-0042` / `unpin` | Keep a note from expiring |
| `delete A-0042` | Delete a note, its fingerprint and its history |
| `delete --everything` | Delete every note |
| `export` | Write notes out as text (`--json` for data, `--out FILE`) |
| `stats` | Capture rate and other numbers, on your machine only |
| `doctor` | Check that everything is connected, in plain words |
| `pause` / `resume` | Stop or restart capturing |
| `exclude DIR` / `include DIR` | Never capture in a folder, or allow it again |

## Decisions

Attachment Memory also keeps the **decisions** you agree with your
assistant: a choice ("Postgres, not SQLite"), something ruled out, a plan, or
a question parked on purpose. The assistant records them itself and never
asks you about it. A new session, in Claude Code, Codex or any other tool that
uses the note server, starts with the project's current decisions (at most
10 lines). A changed decision replaces the old one, which is kept with a link
to its successor.

| Command | What it does |
|---|---|
| `decisions` | Current decisions for this project (`--all`, `--history`) |
| `decisions show D-0007` | One decision in full, with its reasons |
| `decisions delete D-0007` | Delete a decision |
| `decisions file on` | Keep a `DECISIONS.md` in this project, which any AI tool can read. Off unless you turn it on |

Decisions never expire. `export` and `delete` include them.

## How it works

- **Spotting.** At the end of each reply, it reads the new part of Claude
  Code's own session record and finds what you pasted: pictures, PDFs and
  documents. Links and videos come from your message text. Each attachment is
  recognised by a fingerprint of its content, so pasting the same thing again
  updates its note instead of making a second one.
- **Writing the note.** If an attachment has no note yet, the assistant is
  asked, once, to write one with its note tool. It's told to copy exact
  numbers, error text, names and dates word for word, and never to copy
  passwords, keys or tokens. Every note is also checked for secret-looking
  text on the way in.
- **Bringing it back.** When a session starts or is shortened, the assistant
  gets a short list of that project's recent notes (at most 15 lines) and
  opens any note in full when it needs it.
- **Housekeeping.** Notes belong to the project folder they came from. Other
  projects find them only when you search all projects. Notes unused for 90
  days expire, pinned notes stay, and the store is capped at 20 MB.

## The MCP server

The note store is a local [Model Context Protocol](https://modelcontextprotocol.io)
(MCP) server. `attachment-memory mcp` speaks MCP over stdio, written in Go
with no SDK, and offers six tools:

| Tool | What it does |
|---|---|
| `note_save` | Write or update one note, or several in one call |
| `note_get` | Read one note in full |
| `note_search` | Find notes containing all the given words |
| `note_list` | List notes, most recently used first |
| `note_pin` | Keep a note from expiring, or unpin it |
| `note_delete` | Delete a note and its history |

The Claude Code and Codex plugins start this server for you. Any other MCP
client can run it too. After using the installer, add it like this, with
your own home folder in the path:

```json
{
  "mcpServers": {
    "attachment-memory": {
      "command": "/Users/you/.attachment-memory/bin/attachment-memory",
      "args": ["mcp"]
    }
  }
}
```

On its own, the server only stores and finds notes. Noticing what you paste
and asking for a note is done by the plugin's hooks, which only Claude Code
and Codex have today.

## What it notes

| What you share | Noted? |
|---|---|
| Screenshots and images pasted into the chat | Yes, proven in real sessions |
| PDFs and documents attached to a message | Yes, proven in real sessions |
| Files you name from outside the project, like `@~/Downloads/deploy.log` | Yes, proven in real sessions |
| Links you type or paste | Yes, proven in real sessions |
| Video links (YouTube, Loom, Vimeo, video files) | Yes, noted as a video. The video itself is never watched |
| Files inside your project, like `@src/config.json` | No. They stay on disk for later sessions to read |
| Long text pasted straight into the chat | No. Claude Code keeps it as ordinary message text |
| Screenshots the assistant takes itself | No. They aren't something you shared |

A PDF named with `@` is always noted, but whether the assistant can read its
text depends on Claude Code. If it couldn't, the note says so plainly.

## Supported tools

| Tool | Status |
|---|---|
| Claude Code on macOS and Linux (terminal and VS Code) | Supported, proven by the automated proof |
| Claude Code on Windows | Through the installer; fast tests pass, full proof not yet run there |
| Claude Code in the Claude desktop app (macOS) | Supported, confirmed in real use: a picture noted in Codex was recognised, updated and recalled by a new session |
| OpenAI Codex (app and command line) on macOS and Linux | Supported through the plugin, with one limit (see Limits) |
| GitHub Copilot, Gemini CLI, Cursor | Later, one at a time |

## The proof

**Benchmark:** across 10 made-up screenshots, brand-new Claude Code sessions
recalled **20 of 20** details that appeared only inside the pictures, against
0 of 20 without the plugin. With 10 notes stored, a message cost about 1,250
more input tokens. Method and limits: [BENCHMARK.md](BENCHMARK.md).

`make proof` drives the real Claude Code program with pictures the test draws
itself. No person is involved. It checks that:

1. a brand-new session states the exact error number and decision from a
   picture it was never shown,
2. the same works after the session is shortened,
3. the same picture pasted twice gives one note,
4. a made-up key visible in a picture never reaches the store,
5. another project doesn't see the note but finds it by search,
6. a PDF attached to a message, and a log file named from outside the
   project, are each recalled by a brand-new session, the log even after the
   original file is deleted.

`make proof-codex` runs a screenshot and a YouTube link through real Codex
sessions with the plugin. It checks that a new session recalls the order and
the decision from the screenshot, and the video's link and decision. It uses
a little of the signed-in person's Codex allowance.

`make proof-plugin` runs the check through the plugin route, including the
download and checksum check, and confirms a tampered download is refused.

`make test` runs the fast tests, which need nothing external.

## Building from source

Needs Go 1.24 or later.

```bash
make test       # fast tests
make install    # build, place in ~/.attachment-memory/bin, connect to Claude Code
make dist       # one program file per system, plus checksums
make pin        # write those checksums into the plugin's launcher (once per release)
```

The release build is reproducible: built with the same Go version, the files
match the checksums pinned in the launcher, and the release is refused if
they don't.

## Limits, stated plainly

- A note keeps only what was written into it. The original file is not kept,
  so a detail the note left out can't be recalled later.

- A password with no label and an ordinary shape cannot be recognised by a
  check. The instruction to the assistant is the first guard, the check is
  the second.
- It reads Claude Code's session record, whose layout isn't a published
  format. If a Claude Code update changes it, capture stops quietly until a
  fixed release. It never breaks your session.
- After a reply that involved a paste, you may see one short extra line such
  as "Saved note A-0003".
- In Codex, the assistant often doesn't write the note itself. When that
  happens, Attachment Memory writes it from your message and the assistant's
  answer. Everything you said and everything the answer mentioned is kept,
  but text that appears only inside a picture, such as an error number the
  answer didn't repeat, is not. Links and videos are not affected.

## Licence

Apache 2.0. See [LICENSE](LICENSE).

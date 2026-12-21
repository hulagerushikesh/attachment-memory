# Changes

## 0.4.0

- **Decisions.** The assistant now keeps the decisions you agree about a
  project (a choice, something ruled out, a plan, a question parked on
  purpose) and a new session, in any tool, starts with them. It never asks
  you about it. New note tools `decision_save`, `decision_get`,
  `decision_list` and `decision_delete`, and a `decisions` command.
- **DECISIONS.md, if you want it.** `attachment-memory decisions file on`
  keeps a readable list in the project for AI tools without the plugin.
- Tested in real sessions: decisions agreed in Claude Code were recalled in
  Codex and the reverse; see BENCHMARK.md.

After updating in Codex, check `/hooks`: Codex asks you to approve a plugin's
steps again when its files change.

## 0.3.6

Three safety changes, asked for by a plugin directory's reviewer:

- **The plugin trusts only checksums written into it.** It used to download
  the program and its checksum list from the same place. Now the expected
  checksum of each program file is part of the plugin itself, and the
  download address can't be changed by a setting. The release is built
  reproducibly and refused if its files differ from those checksums.
- **Only this plugin's own note tools run without asking.** The rule that
  lets the note tools run without a prompt named them loosely enough to cover
  another program's tools called "notes". It now names this plugin exactly.
  In Codex the note tools are renamed to match.
- **Your instructions come first.** The reminder to save a note no longer
  says it applies even when you asked for nothing to be run. If you tell the
  assistant not to use any tools, it won't save the note.

After updating in Codex, check `/hooks`: Codex asks you to approve a plugin's
steps again when its files change.

## 0.3.5

- **The developer is named** in the plugin's details, in Claude Code and Codex.
- **The Codex app shows the plugin's icon and description.** These details
  are also required by Codex plugin catalogues.
- The README opens with a short demo recorded from real Claude Code sessions
  and compares Attachment Memory with similar tools.
- Note-taking itself is unchanged.

After updating in Codex, check `/hooks`: Codex asks you to approve a plugin's
steps again when its files change.

## 0.3.4

- **The plugin starts its note tools directly.** It used a line of shell
  script, which security scanners flag. Claude Code and Codex now each have
  a plain entry naming the plugin's own program, with no script in it.
- In Codex, the note tools learn the current project from the chat they are
  used in. If it isn't known, they ask for it and never guess.
- **A first-run fault is fixed.** On a new computer, two parts of the plugin
  could create the notes file at the same moment and one of them gave up, so
  the first session could start without its note tools or miss a step.
- The plugin folder has its own README, licence and security policy.

After updating in Codex, check `/hooks`: Codex asks you to approve a plugin's
steps again when its files change.

## 0.3.3

- **A plain question no longer leads to notes.** The assistant is asked only
  about what came with your current message. Coming back to an old session
  no longer brings up everything that was shared in it before.
- **Files you didn't share are left alone.** Claude Code attaches files it was
  working on by itself when a long session is shortened. These were noted as
  if you had shared them. Now a file counts only when you name it with `@`.
- **One step instead of many.** Several attachments are saved in one call.
- **No more reminders to update old notes** during long sessions. Set
  `refresh` to `true` in the settings file to have them back.
- Nothing is saved for an attachment the assistant can no longer see.

## 0.3.2

- **Codex drafts get a proper note later.** When a picture that so far has
  only an automatic Codex draft is shared again in Claude Code, the
  assistant is asked to write the whole note, not just update what was
  decided. The vague draft title and wording are replaced.
- The plugin has an icon for plugin directories.
- Confirmed in real use in the Claude desktop app.

## 0.3.1

- **Clean-up never holds up a new session.** Expiring old notes used to slow
  down sharply as the store grew: in a test with a million notes, one session
  start was held up for more than five minutes. Clean-up now works in short
  steps of at most about a third of a second, and carries on at the next
  start when there is more to do.
- **Faster lists with very large stores.** Finding a project's notes now uses
  the store's index. With a million notes, starting a session takes about
  0.03 seconds instead of about 1 second.
- **Clearer notes in Codex.** When a note is drafted from the conversation,
  its title now comes from the assistant's answer, for example "Error 7342
  means the PDF renderer ran out of memory" instead of "Shared in Codex:
  picture". The file list Codex adds in front of your message, with
  temporary file locations, is no longer copied into the note.

## 0.3.0 — Codex

- **Works in Codex** (the Codex app and the Codex command line), through the
  same plugin listing. Pictures and links you share in Codex are noted, and
  a brand-new Codex session recalls them. Notes are shared between Claude
  Code and Codex.
- In Codex, when the assistant doesn't write a note itself, one is written
  from your message and the assistant's answer. Text that is only inside a
  picture is not kept in that case.
- The note tools now start correctly in Codex, which doesn't tell plugin
  tool servers where the plugin lives.
- The program file is kept in one shared place, `~/.attachment-memory/bin`,
  for both tools.
- New proof in real Codex sessions: a screenshot and a YouTube link are each
  noted and recalled by a new session.

## 0.2.1

- **Files you name from outside your project are now noted**, for example
  `@~/Downloads/deploy.log` or `@~/Desktop/contract.pdf`. Files inside the
  project are left alone, since they stay on disk for later sessions.
- New proof in real Claude Code sessions for documents: a PDF attached to a
  message and a log file named from outside the project are each noted and
  recalled by a brand-new session, even after the original file is deleted.
- Project folders are matched correctly on Windows.

## 0.2.0 — first public release

- **Claude Code plugin.** Install with one line inside Claude Code. On first
  use the plugin downloads the program file for your computer and checks it
  against the published checksum. A tampered download is refused.
- **Installers** for macOS and Linux (`install.sh`) and Windows
  (`install.ps1`), with checksum verification and a settings backup.
- **Windows support.** On Windows, the steps are written so that Claude Code
  starts the program directly, without depending on a particular shell.
- If both the plugin and the installer are present, the plugin does the work
  and the installer's steps stay quiet, so nothing runs twice.
- Ready-made program files for macOS, Linux and Windows on Intel and ARM.

## 0.1.0 — private

- Notes for pasted pictures, PDFs, documents, links and videos in Claude Code.
- Notes return when a session starts or is shortened.
- Same content pasted twice gives one note. Secrets are removed on the way in.
- List, show, search, pin, export, delete, stats, doctor, pause, exclude.
- Full proof against real Claude Code, run by script.

# Privacy

Attachment Memory is built so that you can check these promises yourself in
the source code.

## What it stores

One file on your computer: `~/.attachment-memory/notes.db`. For each
attachment you paste, it holds:

- a fingerprint of the content (a SHA-256 hash), its type, size and, for
  pictures, its dimensions,
- the short note the assistant writes: title, what it showed, exact details,
  why it was shared, and what was decided,
- which project folder and session it came from, and when.

It never stores the original picture, document or file.

## What leaves your computer

Nothing. After install, the program makes no network connections at all: no
account, no usage tracking, no crash reports, no update checks.

Two moments use the network, both only to install:

- The **plugin** downloads its program file once, from this project's GitHub
  releases, and checks it against a checksum written into the plugin itself.
- The **installer** downloads it the same way when you run it, and checks it
  against the release's published checksum.

Your notes are part of your Claude Code conversation when the assistant
writes or reads them, like anything else in that conversation. Attachment
Memory adds nothing to that.

## Secrets

- The assistant is told never to copy passwords, keys or tokens into a note,
  even when they're visible in a screenshot.
- Every note is checked on the way in. Anything shaped like an API key,
  access token, private-key block, password line or credential in a link is
  replaced with `[secret removed]`, and the removed text is not kept.
- Limit: a password with no label and an ordinary shape cannot be recognised
  by a check. That's why the instruction comes first and the check second.

## Your control

- `list`, `show`, `search` and `export` show you everything that is stored.
- `delete A-0042`, `delete --folder DIR` and `delete --everything` remove
  notes, their fingerprints and their history. The store is set to overwrite
  deleted data.
- `pause` stops capturing everywhere. `exclude DIR` stops it in one folder.
- Notes unused for 90 days are deleted automatically unless pinned.

## Reporting a problem

If you find a way that a secret or a note could leave your computer, please
open an issue on GitHub without including the secret itself.

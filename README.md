# Attachment Memory

Your AI coding assistant forgets what you paste. This fixes that.

When you paste a screenshot, a document or a link into an AI coding session,
Attachment Memory keeps a short written note of what it showed and what was
done with it. A later session, or the same session after it has been
shortened, gets that note back without you pasting anything again.

- **Private.** Everything stays on your computer. No account, no cloud, no
  usage tracking, no network connection.
- **Small.** It keeps notes, never the original files.
- **Automatic.** You paste as usual. Nothing to remember.

Status: release 0.1, Claude Code only, not yet published. See
[DESIGN.md](DESIGN.md) for the full design and what comes next.

## Install (from this folder)

Needs Go 1.24 or later to build.

```bash
make install
```

This builds one program, places it in `~/.attachment-memory/bin/`, and
connects it to Claude Code. Your settings are backed up first. To undo:

```bash
make uninstall
```

## Use

Paste as usual. To look at your notes, run `~/.attachment-memory/bin/attachment-memory`
with one of:

| Command | What it does |
|---|---|
| `list` | Notes for the current project (`--all` for every project) |
| `show A-0042` | One note in full |
| `search WORDS` | Notes containing all the words |
| `pin A-0042` | Keep a note from expiring |
| `delete A-0042` | Delete a note, its fingerprint and its history |
| `export` | Write notes out as text (`--json` for data) |
| `stats` | Capture rate and other numbers |
| `doctor` | Check that everything is connected |
| `pause` / `resume` | Stop or restart capturing |
| `exclude DIR` | Never capture in a folder |

Notes unused for 90 days are deleted. Pinned notes stay. The store is capped
at 20 MB.

## Check it yourself

```bash
make test    # fast tests, nothing external
make proof   # the full test against real Claude Code
```

The proof sends a picture of a made-up error to a real session, closes it,
opens a brand-new session, and checks that the new session can state the
exact error number and what was decided, without being shown the picture.

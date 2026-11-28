# Changes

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

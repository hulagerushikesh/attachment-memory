#!/bin/sh
# Installs Attachment Memory on macOS or Linux without the Claude Code plugin.
#
#   curl -fsSL https://raw.githubusercontent.com/hulagerushikesh/attachment-memory/main/install.sh | sh
#
# It downloads one program file for this computer from the project's GitHub
# releases, checks it against the published checksum, puts it in
# ~/.attachment-memory/bin, and connects it to Claude Code (your settings are
# backed up first). Undo with: ~/.attachment-memory/bin/attachment-memory remove claude-code
set -eu

VERSION="0.3.0"
REPO="hulagerushikesh/attachment-memory"

say() { printf '%s\n' "$*"; }
die() { say "attachment-memory install: $*" >&2; exit 1; }

case "$(uname -s)" in
Darwin) os=darwin ;;
Linux) os=linux ;;
*) die "this script is for macOS and Linux. On Windows use install.ps1" ;;
esac
case "$(uname -m)" in
x86_64 | amd64) arch=amd64 ;;
arm64 | aarch64) arch=arm64 ;;
*) die "no ready-made program file for this processor ($(uname -m))" ;;
esac

asset="attachment-memory_${VERSION}_${os}_${arch}"
base="${AM_DOWNLOAD_BASE:-https://github.com/$REPO/releases/download/v$VERSION}"
dir="${AM_HOME:-$HOME/.attachment-memory}/bin"
mkdir -p "$dir"
tmp="$dir/.install-$$"
trap 'rm -f "$tmp" "$tmp.sums"' EXIT

fetch() {
	if command -v curl >/dev/null 2>&1; then
		curl -fsSL --retry 2 -o "$2" "$1"
	elif command -v wget >/dev/null 2>&1; then
		wget -q -O "$2" "$1"
	else
		die "neither curl nor wget is installed"
	fi
}

say "Downloading Attachment Memory $VERSION for $os/$arch..."
fetch "$base/$asset" "$tmp" || die "could not download $base/$asset"
fetch "$base/checksums.txt" "$tmp.sums" || die "could not download the checksums"

want="$(awk -v f="$asset" '$2 == f || $2 == "*" f { print $1 }' "$tmp.sums")"
if command -v sha256sum >/dev/null 2>&1; then
	got="$(sha256sum "$tmp" | awk '{ print $1 }')"
else
	got="$(shasum -a 256 "$tmp" | awk '{ print $1 }')"
fi
[ -n "$want" ] && [ "$want" = "$got" ] || die "the download did not match its published checksum, so it was thrown away"
say "Checksum matches."

chmod 755 "$tmp"
mv -f "$tmp" "$dir/attachment-memory"
"$dir/attachment-memory" setup claude-code
say ""
say "Installed to $dir/attachment-memory"
say "Check it any time with: $dir/attachment-memory doctor"

#!/bin/sh
# Writes the SHA-256 of each release file into the plugin's launcher, so the
# launcher trusts only those exact files. With --check it changes nothing and
# fails if the launcher's pins differ from the given checksums.
#
#   scripts/pin-launcher.sh [--check] dist/checksums.txt plugin/scripts/attachment-memory
set -eu

check=""
if [ "${1:-}" = "--check" ]; then
	check=1
	shift
fi
sums="$1"
launcher="$2"
version="$(sed -n 's/^VERSION="\(.*\)"/\1/p' "$launcher")"
[ -n "$version" ] || { echo "no VERSION in $launcher" >&2; exit 1; }

block="$(mktemp)"
trap 'rm -f "$block" "$block.new"' EXIT
{
	echo 'case "$os/$arch" in'
	for target in darwin/amd64 darwin/arm64 linux/amd64 linux/arm64 windows/amd64 windows/arm64; do
		os="${target%/*}"
		arch="${target#*/}"
		ext=""
		[ "$os" = windows ] && ext=".exe"
		asset="attachment-memory_${version}_${os}_${arch}${ext}"
		sum="$(awk -v f="$asset" '$2 == f || $2 == "*" f { print $1 }' "$sums")"
		printf '%s\n' "$sum" | grep -Eq '^[0-9a-f]{64}$' || { echo "no checksum for $asset in $sums" >&2; exit 1; }
		echo "$target) want=\"$sum\" ;;"
	done
	echo 'esac'
} >"$block"

awk -v block="$block" '
	/^# BEGIN PINS$/ { print; while ((getline line < block) > 0) print line; skip = 1; next }
	/^# END PINS$/ { skip = 0 }
	!skip { print }
' "$launcher" >"$block.new"

if [ -n "$check" ]; then
	if cmp -s "$launcher" "$block.new"; then
		echo "launcher pins match $sums"
	else
		echo "launcher pins differ from $sums:" >&2
		diff "$launcher" "$block.new" >&2 || true
		exit 1
	fi
else
	cat "$block.new" >"$launcher"
	echo "pinned $launcher to $sums"
fi

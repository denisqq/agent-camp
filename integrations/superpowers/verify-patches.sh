#!/usr/bin/env bash
# Apply and test the patch series in a disposable copy of the exact source pin.
set -euo pipefail
[ $# -eq 1 ] || { echo 'usage: verify-patches.sh SUPERPOWERS_CHECKOUT' >&2; exit 2; }
here=$(cd "$(dirname "$0")" && pwd)
camp_source=$(cd "$here/../.." && pwd)
baseline=22f0b463e7a5e579904dd6211a520321035526f7
git -C "$1" cat-file -e "$baseline^{commit}"
tmp=$(mktemp -d);trap 'rm -rf "$tmp"' EXIT
git -C "$1" archive "$baseline" | tar -x -C "$tmp"
git -C "$tmp" init -q
git -C "$tmp" add .
for patch in "$here"/patches/*.patch; do
  git -C "$tmp" apply --check "$patch"
  git -C "$tmp" apply "$patch"
done
git -C "$tmp" add -N .
git -C "$tmp" diff --check
export CAMP_SOURCE="$camp_source"
cd "$tmp"
for test in tests/workspace/*.sh; do bash "$test"; done
bash tests/hooks/test-session-start.sh

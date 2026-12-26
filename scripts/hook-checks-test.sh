#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
# SPDX-License-Identifier: AGPL-3.0-or-later
#
# Checks that the git hooks run in full on every branch, wip/* included
# (NFR-013): the commit runs the tests of the changed packages, the push
# runs check.sh without tests, a secret blocks. Runs the real hooks in a throwaway
# repository with stand-ins for go, gofmt, npx and check.sh that only
# record their calls.
set -euo pipefail
src=$(cd "$(dirname "$0")/.." && pwd)
fails=0
expect() { # what, want, got
  [ "$2" = "$3" ] || { echo "$1: want [$2], got [$3]" >&2; fails=$((fails + 1)); }
}

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE GIT_OBJECT_DIRECTORY GIT_ALTERNATE_OBJECT_DIRECTORIES GIT_COMMON_DIR GIT_PREFIX
export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1
repo=$tmp/repo log=$tmp/calls
mkdir -p "$repo/scripts" "$repo/.githooks" "$repo/web/node_modules/.bin" "$repo/internal/a" "$tmp/bin"
cp "$src/scripts/check-changed.sh" "$src/scripts/check-secrets.sh" \
  "$src/scripts/check-git-config.sh" "$repo/scripts/"
cp "$src/.githooks/pre-push" "$repo/.githooks/"
printf '#!/bin/sh\necho "check.sh $*" >>"%s"\n' "$log" > "$repo/scripts/check.sh"
for tool in go gofmt; do
  printf '#!/bin/sh\necho "%s $*" >>"%s"\n' "$tool" "$log" > "$tmp/bin/$tool"
done
printf '#!/bin/sh\necho "npx $*" >>"%s"\n' "$log" > "$repo/web/node_modules/.bin/npx"
cp "$repo/web/node_modules/.bin/npx" "$tmp/bin/npx"
chmod +x "$repo/scripts/"*.sh "$repo/.githooks/pre-push" "$tmp/bin/"* "$repo/web/node_modules/.bin/npx"
export PATH="$tmp/bin:$PATH"

git -C "$repo" init -q -b main
git -C "$repo" config user.name test
git -C "$repo" config user.email test@example.invalid
# The fixed values the pre-push hook checks first.
git -C "$repo" config remote.origin.url https://github.com/NightDragon1/rconductor.git
git -C "$repo" config remote.origin.fetch '+refs/heads/*:refs/remotes/origin/*'
git -C "$repo" config core.hooksPath .githooks
echo "package a" > "$repo/internal/a/a.go"
echo "export const b = 1;" > "$repo/web/b.ts"
git -C "$repo" add -A
git -C "$repo" commit -qm base

commit_hook() { # branch: runs the pre-commit check on a staged change
  git -C "$repo" checkout -q -B "$1"
  echo "// $1" >> "$repo/internal/a/a.go"
  echo "// $1" >> "$repo/web/b.ts"
  git -C "$repo" add -A
  : > "$log"
  (cd "$repo" && scripts/check-changed.sh >/dev/null 2>&1) || echo "check-changed failed on $1" >> "$log"
}
push_hook() { # refs line(s) on stdin of the pre-push hook
  : > "$log"
  (cd "$repo" && printf '%s\n' "$@" | .githooks/pre-push >/dev/null 2>&1) || echo "pre-push failed" >> "$log"
}

# A secret blocks the commit on every branch, wip/* too.
for b in wip/2026-01-02 feat/y; do
  git -C "$repo" checkout -q -B "$b"
  printf 'RCD_SMTP_PASSWORD=%s\n' "hunter2hunter2" > "$repo/deploy.env"
  git -C "$repo" add deploy.env
  if (cd "$repo" && scripts/check-changed.sh >/dev/null 2>&1); then
    echo "a staged secret passed on $b" >&2
    fails=$((fails + 1))
  fi
  git -C "$repo" rm -q --cached deploy.env && rm "$repo/deploy.env"
done

for b in wip/2026-01-01 feat/x; do
  commit_hook "$b"
  expect "$b commit: go test runs" 1 "$(grep -c '^go test -race' "$log")"
  expect "$b commit: vitest runs" 1 "$(grep -c 'vitest related' "$log")"
  git -C "$repo" commit -qam "change on $b"
  push_hook "refs/heads/$b a refs/heads/$b b"
  expect "$b push: check.sh without tests" 1 "$(grep -c '^check.sh --no-tests' "$log")"
done

[ "$fails" -eq 0 ] || exit 1
echo "hook checks ok"

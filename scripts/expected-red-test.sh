#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
# SPDX-License-Identifier: AGPL-3.0-or-later
#
# Checks "red test first" (D-269): the pre-commit hook only lints; the
# commit-msg hook runs the tests, skips them for the trailer Expected-Red
# with test files only and stops the trailer with other files; the CI check
# of a pull request (expected-red.sh range) refuses a red commit with other
# files or without a fix after it. Runs the real hooks in a throwaway
# repository with a stand-in for check-changed.sh that records its calls.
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
export GIT_AUTHOR_NAME=test GIT_AUTHOR_EMAIL=test@example.invalid GIT_COMMITTER_NAME=test GIT_COMMITTER_EMAIL=test@example.invalid
repo=$tmp/repo log=$tmp/calls
mkdir -p "$repo/scripts" "$repo/.githooks" "$repo/internal/a" "$repo/web/src" "$repo/web/e2e" "$repo/acceptance"
cp "$src/scripts/expected-red.sh" "$src/scripts/check-guard.sh" "$repo/scripts/"
cp "$src/.githooks/pre-commit" "$src/.githooks/commit-msg" "$repo/.githooks/"
printf '#!/bin/sh\necho "check-changed $*" >>"%s"\n' "$log" > "$repo/scripts/check-changed.sh"
chmod +x "$repo/scripts/"*.sh "$repo/.githooks/"*

git -C "$repo" init -q -b main
echo "package a" > "$repo/internal/a/a.go"
echo "export const b = 1;" > "$repo/web/src/b.ts"
git -C "$repo" add -A
git -C "$repo" commit -qm base
git -C "$repo" config core.hooksPath .githooks

# commit stages the files given after the message and commits through the
# hooks; it prints the exit code.
commit() { # message, files…
  local msg=$1 f
  shift
  for f in "$@"; do
    mkdir -p "$(dirname "$repo/$f")"
    echo "// $RANDOM" >> "$repo/$f"
    git -C "$repo" add "$f"
  done
  : > "$log"
  local rc=0
  git -C "$repo" commit -q -m "$msg" >"$tmp/out" 2>&1 || rc=$?
  echo "$rc"
}
red=$'test(a): x\n\nExpected-Red: FB-21'

expect "plain commit" 0 "$(commit 'feat(a): x (CMD-004)' internal/a/a.go)"
expect "plain commit: pre-commit lints" 1 "$(grep -c '^check-changed lint$' "$log")"
expect "plain commit: commit-msg tests" 1 "$(grep -c '^check-changed test$' "$log")"

for f in internal/a/a_test.go web/src/b.test.ts web/src/c.test.tsx web/e2e/d.spec.ts acceptance/e_test.go acceptance/SHA256SUMS; do
  expect "red commit of $f" 0 "$(commit "$red" "$f")"
  expect "red commit of $f: no tests" 0 "$(grep -c '^check-changed test' "$log")"
  expect "red commit of $f: message" 1 "$(grep -c '^expected red, tests skipped$' "$tmp/out")"
done
expect "red commit with a requirement ID" 0 "$(commit $'test(a): y\n\nExpected-Red: ROLE-014' internal/a/a_test.go)"

before=$(git -C "$repo" rev-parse HEAD)
expect "red commit with code" 1 "$(commit "$red" internal/a/a_test.go internal/a/a.go)"
expect "red commit with code: no tests" 0 "$(grep -c '^check-changed test' "$log")"
expect "red commit with code: nothing committed" "$before" "$(git -C "$repo" rev-parse HEAD)"
git -C "$repo" reset -q
expect "malformed trailer" 1 "$(commit $'test(a): z\n\nExpected-Red: soon' internal/a/a_test.go)"
git -C "$repo" reset -q
expect "trailer word in the body only" 0 "$(commit $'test(a): w\n\nExpected-Red: FB-1 comes later\n\nSigned-off-by: x <x@example.invalid>' internal/a/a_test.go)"
expect "trailer word in the body only: tests run" 1 "$(grep -c '^check-changed test$' "$log")"

# The guard runs for an expected red commit too.
git -C "$repo" reset -q --hard
before=$(git -C "$repo" rev-parse HEAD)
git -C "$repo" rm -q internal/a/a_test.go
expect "red commit deleting a test" 1 "$(commit "$red")"
expect "red commit deleting a test: guard" 1 "$(grep -c '^guard: red test-deleted internal/a/a_test.go:1$' "$tmp/out")"
expect "red commit deleting a test: nothing committed" "$before" "$(git -C "$repo" rev-parse HEAD)"

# The CI check over a pull request.
range() { (cd "$repo" && scripts/expected-red.sh range "$1" HEAD >/dev/null 2>&1) && echo 0 || echo 1; }
git -C "$repo" reset -q --hard
git -C "$repo" checkout -q -b pr main
base=$(git -C "$repo" rev-parse HEAD)
git -C "$repo" commit -q --no-verify --allow-empty -m "chore: start"
echo "// t" >> "$repo/internal/a/a_test.go"; git -C "$repo" add internal/a/a_test.go
git -C "$repo" commit -q --no-verify -m "$red"
expect "range: red commit last" 1 "$(range "$base")"
echo "// f" >> "$repo/internal/a/a.go"; git -C "$repo" add -A
git -C "$repo" commit -q --no-verify -m "fix(a): x (FB-21)"
expect "range: red commit, then fix" 0 "$(range "$base")"
echo "// g" >> "$repo/internal/a/a.go"; echo "// g" >> "$repo/internal/a/a_test.go"; git -C "$repo" add -A
git -C "$repo" commit -q --no-verify -m "$red"
echo "// h" >> "$repo/internal/a/a.go"; git -C "$repo" add -A
git -C "$repo" commit -q --no-verify -m "fix(a): y (FB-21)"
expect "range: red commit with code" 1 "$(range "$base")"
expect "range: without red commits" 0 "$(range HEAD~1)"

# The proof that a red commit had a red run: curl is a stand-in that answers
# with the file of the asked commit.
mkdir -p "$tmp/bin" "$tmp/runs"
cat >"$tmp/bin/curl" <<'SH'
#!/bin/sh
for a in "$@"; do case $a in */check-runs*) sha=${a%/check-runs*}; exec cat "$RUNS/${sha##*/}" ;; esac; done
exit 1
SH
chmod +x "$tmp/bin/curl"
proof() { (cd "$repo" && PATH="$tmp/bin:$PATH" RUNS="$tmp/runs" REPO=o/r scripts/expected-red.sh proof "$1" HEAD >"$tmp/out" 2>&1) && echo 0 || echo $?; }
git -C "$repo" checkout -q -b proof main
base=$(git -C "$repo" rev-parse HEAD)
echo "// p" >> "$repo/internal/a/a_test.go"; git -C "$repo" add internal/a/a_test.go
git -C "$repo" commit -q --no-verify -m "$red"
sha=$(git -C "$repo" rev-parse HEAD)
echo "// p" >> "$repo/internal/a/a.go"; git -C "$repo" add -A
git -C "$repo" commit -q --no-verify -m "fix(a): z (FB-21)"
expect "proof: runs unknown" 2 "$(proof "$base")"
run() { printf '{"check_runs":[{"name":"%s","conclusion":%s}]}' "$1" "$2" >"$tmp/runs/$sha"; }
run "Go test shard 2" '"failure"'
expect "proof: a test job failed" 0 "$(proof "$base")"
run "Fitness functions" '"failure"'
expect "proof: only the fitness job failed" 1 "$(proof "$base")"
run "Go test shard 2" '"success"'
expect "proof: the tests were green" 1 "$(proof "$base")"
run "Go test shard 2" '"cancelled"'
expect "proof: the run was cancelled" 1 "$(proof "$base")"
run "Go test shard 2" null
expect "proof: the run has not ended" 1 "$(proof "$base")"
expect "proof: without red commits" 0 "$(proof HEAD~1)"

[ "$fails" -eq 0 ] || exit 1
echo "expected red ok"

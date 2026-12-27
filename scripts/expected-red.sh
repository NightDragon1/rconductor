#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
# SPDX-License-Identifier: AGPL-3.0-or-later
#
# "Red test first" (D-269): a commit whose message carries the trailer
#   Expected-Red: FB-<n>   or   Expected-Red: <requirement ID>, e.g. CMD-004
# adds a test that fails before the fix. It may change test files only:
# *_test.go, web/**/*.test.ts(x), web/e2e/**, acceptance/**.
#
#   expected-red.sh staged <message file>
#       commit-msg hook: exit 0 with "expected red, tests skipped" when the
#       trailer stands and only test files are staged; exit 1 when the
#       trailer is malformed or other files are staged; exit 3 without the
#       trailer (the tests run).
#   expected-red.sh range <base> <head>
#       CI: every commit in base..head with the trailer changes test files
#       only, and a later commit (the fix) follows it.
#   expected-red.sh proof <base> <head>
#       CI: every commit in base..head with the trailer has a run of its own
#       in which a test job failed. Push the red commit alone and wait for
#       its run; later merge main into the branch, a rebase would give the
#       commit a new hash without a run. Needs REPO, API and TOKEN.
set -euo pipefail

is_test() {
  case "$1" in
    *_test.go | acceptance/* | web/e2e/* | web/*.test.ts | web/*.test.tsx) return 0 ;;
  esac
  return 1
}

# The jobs of ci.yml that run tests; Fitness functions is red on every
# expected red commit, as the fix is still missing.
test_jobs='^(Go test shard|Web lint, test and build|E2E shard|Acceptance tests)'

valid='^(FB-[0-9]+|[A-Z]+-[0-9]+)$'

# values prints the values of the trailer Expected-Red of a message on stdin.
values() {
  git interpret-trailers --parse | sed -n 's/^Expected-Red: *//p'
}

# check names every value that is malformed and every file that is no test
# file; it fails if there is one.
check() { # what, values, files
  local what=$1 bad=0 v f
  while IFS= read -r v; do
    [[ -z "$v" || "$v" =~ $valid ]] || { echo "$what: Expected-Red \"$v\" is neither FB-<n> nor a requirement ID" >&2; bad=1; }
  done <<<"$2"
  while IFS= read -r f; do
    [[ -z "$f" ]] || is_test "$f" || { echo "$what: Expected-Red, but $f is no test file" >&2; bad=1; }
  done <<<"$3"
  return "$bad"
}

# Sourced (scripts/check-guard.sh reads is_test): only the definitions.
[ "${BASH_SOURCE[0]}" = "$0" ] || return 0

case "${1:-}" in
  staged)
    vals=$(values <"$2")
    [[ -n "$vals" ]] || exit 3
    files=$(git diff --cached --name-only --diff-filter=ACMRD)
    check "commit" "$vals" "$files" || exit 1
    echo "expected red, tests skipped"
    ;;
  range)
    head=$(git rev-parse "$3")
    fails=0
    for c in $(git rev-list --reverse "$2..$3"); do
      vals=$(git log -1 --format=%B "$c" | values)
      [[ -n "$vals" ]] || continue
      files=$(git diff-tree --no-commit-id --name-only -r -m --root "$c")
      check "$(git log -1 --format='%h %s' "$c")" "$vals" "$files" || fails=1
      if [[ "$c" == "$head" ]]; then
        echo "$(git log -1 --format=%h "$c"): Expected-Red is the last commit; the fix must follow it" >&2
        fails=1
      fi
    done
    exit "$fails"
    ;;
  proof)
    fails=0
    for c in $(git rev-list --reverse "$2..$3"); do
      vals=$(git log -1 --format=%B "$c" | values)
      [[ -n "$vals" ]] || continue
      what=$(git log -1 --format='%h %s' "$c")
      runs=$(curl -fsS --max-time 20 --retry 3 ${TOKEN:+-H "Authorization: Bearer $TOKEN"} \
        "${API:-https://api.github.com}/repos/${REPO:?}/commits/$c/check-runs?per_page=100&filter=all") ||
        { echo "$what: its check runs could not be read" >&2; exit 2; }
      red=$(jq -r --arg jobs "$test_jobs" \
        '[.check_runs[] | select(.conclusion == "failure" and (.name | test($jobs))) | .name] | unique | join(", ")' <<<"$runs")
      if [[ -n "$red" ]]; then
        echo "$what: red in $red"
      else
        echo "$what: Expected-Red, but no test job of its own run failed; push the red commit alone and let its run end" >&2
        fails=1
      fi
    done
    exit "$fails"
    ;;
  *)
    echo "usage: expected-red.sh staged <message file> | range <base> <head> | proof <base> <head>" >&2
    exit 2
    ;;
esac

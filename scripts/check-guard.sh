#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
# SPDX-License-Identifier: AGPL-3.0-or-later
#
# Stops a change that weakens the checks (make guard, part of make check).
# Compares the staged changes; in the CI on a pull request (GITHUB_BASE_REF)
# the pull request against its merge base. With --base REF (make guard BASE=REF)
# it compares everything up to the staged changes with REF, such as the last
# release; only the argument selects this, so hook and CI keep their own base.
# Rules:
#   test-deleted       a test file is gone or no longer counts as one (is_test
#                      in expected-red.sh, the only list of test files)
#   test-skipped       a test file skips a test it ran before
#   linter-silenced    a linter is switched off without a reason after it on
#                      the same line (not in *.md and *.txt)
#   assertion-removed  warning only: a check line left a test file that stays
# Exception: the trailer "Guard-Allow: <reason>" in the commit that makes the
# change. It allows that commit's findings and each one is listed. On a pull
# request a missing trailer means: revert, then commit again with it.
# Exit 0 clean, warnings or exceptions only; 1 a finding; 2 the guard could not
# run, which never counts as clean. Prints rule and file:line, never the line.
# The commit-msg hook passes GUARD_MESSAGE (file of the commit message) and
# GUARD_INDEX (index of the commit, git commit -a uses one of its own). With a
# message it is always about the staged changes, also inside a CI job.
set -euo pipefail
verdict='' tmp=''
finish() {
  [ -z "$tmp" ] || rm -rf "$tmp"
  [ -n "$verdict" ] || { echo "guard: could not run, nothing is checked" >&2; exit 2; }
  exit "$verdict"
}
trap finish EXIT
ref=''
case $# in
  0) ;;
  2) [ "$1" = --base ] && [ -n "$2" ] || exit 2; ref=$2 ;;
  *) exit 2 ;;
esac
tmp=$(mktemp -d)
cd "$(git rev-parse --show-toplevel)"
# shellcheck source=scripts/expected-red.sh
source scripts/expected-red.sh
declare -F is_test >/dev/null
[ -z "${GUARD_INDEX:-}" ] || export GIT_INDEX_FILE=$GUARD_INDEX

# Reads a diff without context, prints rule, file, line and the line without
# blanks (only for comparing). A line that moves within its file, or replaces
# one with the same finding in the same hunk, is not new.
cat >"$tmp/lines.awk" <<'AWK'
function reason(r) { gsub(/\*\/|-->/, "", r); return r ~ /[A-Za-z][A-Za-z][A-Za-z]/ }
function bare(t,   r) {
  if (match(t, /\/[\/*][ \t]*nolint/)) {
    r = substr(t, RSTART + RLENGTH)
    if (r !~ /^[A-Za-z0-9_-]/) {
      sub(/^:[ \t]*[A-Za-z0-9_-]+([ \t]*,[ \t]*[A-Za-z0-9_-]+)*/, "", r)
      if (!reason(r)) return 1
    }
  }
  if (match(t, /(\/\/|\/\*|<!--)[ \t]*eslint-disable/)) {
    r = substr(t, RSTART + RLENGTH); gsub(/-->/, "", r)
    if (!match(r, /[ \t]--/) || !reason(substr(r, RSTART + RLENGTH))) return 1
  }
  if (match(t, /\/[\/*][ \t]*@ts-(ignore|nocheck)/) && !reason(substr(t, RSTART + RLENGTH))) return 1
  if (match(t, /#[ \t]*[Nn][Oo][Qq][Aa]/)) {
    r = substr(t, RSTART + RLENGTH)
    sub(/^:[ \t]*[A-Za-z]+[0-9]+([ \t,]+[A-Za-z]+[0-9]+)*/, "", r)
    if (!reason(r)) return 1
  }
  if (match(t, /#[ \t]*type:[ \t]*ignore/)) {
    r = substr(t, RSTART + RLENGTH); sub(/^\[[^]]*\]/, "", r)
    if (!reason(r)) return 1
  }
  if (match(t, /#[ \t]*shellcheck[ \t]([^#]*[ \t])?disable=/)) {
    r = substr(t, RSTART + RLENGTH)
    if (!match(r, /#/) || !reason(substr(r, RSTART + 1))) return 1
  }
  return 0
}
function skips(t) { return t ~ /(^|[^A-Za-z0-9_])t\.Skip\(|\.skip\(|(^|[^A-Za-z0-9_.])(xit|xdescribe)\(|@pytest\.mark\.skip/ }
function checks(t) { return t ~ /(^|[^A-Za-z0-9_])([Aa]ssert[A-Za-z_]*|expect|require)([^A-Za-z0-9_]|$)/ }
function path(s) {
  sub(/\t$/, "", s)
  if (s ~ /^"/) { s = substr(s, 2, length(s) - 2); gsub(/\\"/, "\"", s) }
  return substr(s, 3)
}
function flush(   i, k) {
  for (i = 1; i <= n; i++) {
    k = key[i]
    # A deleted test file is one finding, not one more per check line.
    if (rule[i] == "assertion-removed") { if (gone) continue; if (added[k] > 0) { added[k]--; continue } }
    else if (removed[k] > 0) { removed[k]--; continue }
    print rule[i] "\t" (rule[i] == "assertion-removed" ? old : new) "\t" line[i] "\t" k
  }
  n = 0; split("", removed); split("", added); old = new = ""; gone = 0
}
function note(r, l, k) { n++; rule[n] = r; line[n] = l; key[n] = k }
{ sub(/\r$/, "") }
del > 0 && /^-/ {
  t = substr($0, 2); k = t; gsub(/[ \t]/, "", k); del--; removed[k]++
  if (skips(t)) paired["s"]++
  if (bare(t)) paired["b"]++
  if (checks(t)) note("assertion-removed", o, k)
  o++; next
}
add > 0 && /^\+/ {
  t = substr($0, 2); k = t; gsub(/[ \t]/, "", k); add--; added[k]++
  if (skips(t)) { if (paired["s"] > 0) paired["s"]--; else note("test-skipped", p, k) }
  if (bare(t)) { if (paired["b"] > 0) paired["b"]--; else note("linter-silenced", p, k) }
  p++; next
}
/^diff --git / { flush(); next }
/^--- / { old = path(substr($0, 5)); next }
/^\+\+\+ / { gone = ($0 == "+++ /dev/null"); new = path(substr($0, 5)); next }
/^@@ / {
  split($2, a, ","); split($3, b, ","); split("", paired)
  o = substr(a[1], 2); del = ($2 ~ /,/) ? a[2] : 1
  p = substr(b[1], 2); add = ($3 ~ /,/) ? b[2] : 1
}
END { flush() }
AWK

# findings OUT DIFF-ARGUMENTS...: one line per finding: rule, file, line, key.
findings() {
  local out=$1 st a b rule file line key
  shift
  local opts=(--no-ext-diff --no-textconv --no-color --find-renames --src-prefix=a/ --dst-prefix=b/)
  git -c core.quotePath=false diff "${opts[@]}" --name-status -z "$@" >"$tmp/names"
  git -c core.quotePath=false diff "${opts[@]}" --unified=0 "$@" >"$tmp/diff"
  LC_ALL=C awk -f "$tmp/lines.awk" "$tmp/diff" >"$tmp/lines"
  : >"$out"
  while IFS= read -r -d '' st; do
    IFS= read -r -d '' a
    b=''
    case $st in R* | C*) IFS= read -r -d '' b ;; esac
    case $st in D | R*) ;; *) continue ;; esac
    if is_test "$a" && { [ -z "$b" ] || ! is_test "$b"; }; then
      a=${a//[[:cntrl:]]/?}
      printf 'test-deleted\t%s\t1\t-\n' "$a" >>"$out"
    fi
  done <"$tmp/names"
  while IFS=$'\t' read -r rule file line key; do
    case $rule in
      linter-silenced) case $file in *.md | *.txt) continue ;; esac ;;
      *) is_test "$file" || continue ;;
    esac
    printf '%s\t%s\t%s\t%s\n' "$rule" "$file" "$line" "$key" >>"$out"
  done <"$tmp/lines"
}

# The reasons of a commit message on stdin, on one line; empty without a trailer.
reasons() { git interpret-trailers --parse | sed -n 's/^[Gg]uard-[Aa]llow:[ \t]*\(.*[^ \t].*\)$/\1/p' | paste -sd ';' -; }

declare -A allow=() why=()
# exceptions BASE: what the commits since BASE allow with their trailers.
exceptions() {
  local c r rule file key k
  git rev-list --no-merges "$1..HEAD" >"$tmp/commits"
  while IFS= read -r c; do
    git show -s --format=%B "$c" >"$tmp/message"
    r=$(reasons <"$tmp/message")
    [ -n "$r" ] || continue
    findings "$tmp/part" "$c^" "$c"
    while IFS=$'\t' read -r rule file _ key; do
      k="$rule $file $key"
      allow[$k]=$((${allow[$k]:-0} + 1)) why[$k]=$r
    done <"$tmp/part"
  done <"$tmp/commits"
}

if [ -n "$ref" ]; then
  base=$(git rev-parse --verify --quiet --end-of-options "$ref^{commit}")
  what="everything against ${base:0:12}"
  findings "$tmp/found" --cached "$base"
  exceptions "$base"
elif [ "${GITHUB_EVENT_NAME:-}" = pull_request ] && [ -z "${GUARD_MESSAGE:-}" ]; then
  base=$(git merge-base "origin/${GITHUB_BASE_REF:?}" HEAD)
  what="pull request against ${base:0:12}"
  findings "$tmp/found" "$base" HEAD
  exceptions "$base"
else
  what="staged changes"
  findings "$tmp/found" --cached
  # A merge commit: what one side already had was checked in its own commits.
  heads=$(git rev-parse --git-path MERGE_HEAD)
  if [ -e "$heads" ]; then
    while IFS= read -r c; do
      findings "$tmp/part" --cached "$c"
      LC_ALL=C awk -F '\t' 'NR == FNR { has[$1, $2, $4]; next } ($1, $2, $4) in has' "$tmp/part" "$tmp/found" >"$tmp/both"
      mv "$tmp/both" "$tmp/found"
    done <"$heads"
  fi
  r=''
  [ -z "${GUARD_MESSAGE:-}" ] || r=$(reasons <"$GUARD_MESSAGE")
  if [ -n "$r" ]; then
    while IFS=$'\t' read -r rule file _ key; do
      k="$rule $file $key"
      allow[$k]=$((${allow[$k]:-0} + 1)) why[$k]=$r
    done <"$tmp/found"
  fi
  [ -s "$tmp/found" ] || ! git diff --cached --quiet || what="nothing staged and no pull request, nothing compared"
fi

red=0 allowed=0 warned=0
while IFS=$'\t' read -r rule file line key; do
  k="$rule $file $key"
  if [ "$rule" = assertion-removed ]; then
    echo "guard: warning $rule $file:$line"; warned=$((warned + 1))
  elif [ "${allow[$k]:-0}" -gt 0 ]; then
    allow[$k]=$((${allow[$k]} - 1))
    echo "guard: allowed $rule $file:$line - ${why[$k]}"; allowed=$((allowed + 1))
  else
    echo "guard: red $rule $file:$line" >&2; red=$((red + 1))
  fi
done <"$tmp/found"
echo "guard: $red red, $allowed allowed, $warned warnings ($what)"
verdict=0
[ "$red" -eq 0 ] || verdict=1

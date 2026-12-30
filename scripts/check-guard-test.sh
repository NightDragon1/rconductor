#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
# SPDX-License-Identifier: AGPL-3.0-or-later
#
# Tests scripts/check-guard.sh in a throwaway repository: per rule a violation
# and a clean control, then the exception, pull requests, merges and exit 2.
# Run it after every change of check-guard.sh. The directives are put together
# from two parts, otherwise the guard would stop this file.
set -euo pipefail
root=$(cd "$(dirname "$0")/.." && pwd)
while IFS= read -r v; do unset "$v"; done < <(env | awk -F= '/^(GIT|GITHUB|GUARD)_/ { print $1 }')
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
export HOME=$tmp GIT_CONFIG_NOSYSTEM=1 GIT_AUTHOR_NAME=t GIT_AUTHOR_EMAIL=t@example.invalid \
  GIT_COMMITTER_NAME=t GIT_COMMITTER_EMAIL=t@example.invalid
r="$tmp/a repo"
git init -q -b main "$r"
cd "$r"
mkdir scripts tests src web
cp "$root/scripts/expected-red.sh" "$root/scripts/check-guard.sh" scripts/
no=no sk=sk dis=dis ig=ig
printf '%s\n' 'func TestA(t *testing.T) {' '  require.NoError(t, secretvalue)' '  assert.Equal(t, 1, one())' '}' >tests/a_test.go
printf '%s\n' 'it("a", () => {' '  expect(a).toBe(1)' '})' >"web/b c.test.ts"
printf 'one()\ntwo() //%slint\na()\nb()\nc()\n' "$no" >src/old.go
git add -A
git commit -qm "chore: start"

fails=0
args=()
guard() { # exit code, text the output must hold (- for none), name; args for the guard
  local rc=0
  bash scripts/check-guard.sh "${args[@]}" >"$tmp/log" 2>&1 || rc=$?
  if [ "$rc" = "$1" ] && { [ "$2" = - ] || grep -qF -- "$2" "$tmp/log"; } && ! grep -q secretvalue "$tmp/log"; then
    echo "ok   $3"
  else
    echo "FAIL $3: exit $rc, wanted $1 and \"$2\""; cat "$tmp/log"; fails=1
  fi
}
staged() { # the same for the staged changes, which it then drops
  git add -A
  guard "$@"
  git reset -q --hard && git clean -qfd
}

guard 0 "nothing compared" "nothing staged"
echo 'three()' >>src/old.go; staged 0 "0 red, 0 allowed, 0 warnings" "ordinary change"

git rm -q tests/a_test.go; staged 1 "red test-deleted tests/a_test.go:1" "test file deleted"
git rm -q src/old.go; staged 0 - "other file deleted"
git mv tests/a_test.go src/a.go; staged 1 "red test-deleted tests/a_test.go:1" "test file renamed away"
git mv tests/a_test.go tests/z_test.go; staged 0 - "test file renamed to a test file"

for s in "t.${sk^}ip(\"secretvalue\")" "it.${sk}ip('x', f)" "x${no/no/it}('x', f)" "x${dis/dis/describe}('x', f)" "@pytest.mark.${sk}ip"; do
  printf '%s\n' "$s" >>tests/a_test.go; staged 1 "red test-skipped tests/a_test.go:5" "skipped: ${s:0:9}"
done
printf 'x.%sip(1)\nexit(1)\n' "$sk" >>src/old.go; staged 0 - "skip( outside a test file"
printf 'exit(1)\nt.Run("a", f)\n' >>tests/a_test.go; staged 0 - "no skip in a test file"

i=0
while IFS='|' read -r file bare why; do
  i=$((i + 1))
  printf 'secretvalue %s\n' "$bare" >"src/$file"; staged 1 "red linter-silenced src/$file:1" "silenced without a reason $i"
  printf 'x %s\n' "$why" >"src/$file"; staged 0 - "silenced with a reason $i"
done <<LIST
n.go|//${no}lint|//${no}lint // generated upstream
n.go|//${no}lint:gosec,errcheck|//${no}lint:gosec // fixed input
n.ts|// eslint-${dis}able-next-line no-console, no-alert|// eslint-${dis}able-next-line no-console -- command line output
n.ts|/* eslint-${dis}able */|/* eslint-${dis}able -- generated client */
n.ts|// @ts-${ig}nore|// @ts-${ig}nore wrong types in lib 2
n.ts|// @ts-${ig}nore|// @ts-${ig}nore: missing types
n.ts|// @ts-${no}check|// @ts-${no}check generated client
n.py|# ${no}qa|# ${no}qa import order matters
n.py|# ${no}qa: E501, F401|# ${no}qa: E501 long address
n.py|# type: ${ig}nore|# type: ${ig}nore  # no stubs
n.py|# type: ${ig}nore[attr-defined]|# type: ${ig}nore[attr-defined]  # added at run time
n.sh|# shellcheck ${dis}able=SC2016|# shellcheck ${dis}able=SC2016 # expands later
LIST
echo "Use //${no}lint" >notes.md; staged 0 - "directive in a document"
sed -i '2s/two()/zwei()/' src/old.go; staged 0 - "line with an old directive changed"
# shellcheck disable=SC2016 # a sed script, nothing to expand
sed -i -e '2{h;d}' -e '${p;x}' src/old.go; staged 0 - "line with an old directive moved"

sed -i 3d tests/a_test.go; staged 0 "warning assertion-removed tests/a_test.go:3" "check line removed"
sed -i 2d "web/b c.test.ts"; staged 0 "warning assertion-removed web/b c.test.ts:2" "check line removed, blank in the name"
sed -i '2s/^  /    /' tests/a_test.go; staged 0 "0 warnings" "check line indented"

# Exception on a commit.
printf 'test: x\n\nGuard-Allow: covered by b\n' >"$tmp/m"
export GUARD_MESSAGE=$tmp/m
git rm -q tests/a_test.go; staged 0 "allowed test-deleted tests/a_test.go:1 - covered by b" "exception is listed"
printf 'test: x\n\nGuard-Allow:\n' >"$tmp/m"
git rm -q tests/a_test.go; staged 1 - "exception without a reason"
printf 'test: x\n\nGuard-Allow: covered by b\n\nMore text.\n' >"$tmp/m"
git rm -q tests/a_test.go; staged 1 - "exception outside the trailer"
unset GUARD_MESSAGE

# Pull request: merge base against HEAD, with the trailers of its commits.
git update-ref refs/remotes/origin/main main
git checkout -qb pr
export GITHUB_EVENT_NAME=pull_request GITHUB_BASE_REF=main
echo 'four()' >>src/old.go; git commit -qam "feat: four"
guard 0 "0 red" "pull request, clean"
git rm -q tests/a_test.go; git commit -qm "test: drop a"
guard 1 "red test-deleted tests/a_test.go:1" "pull request, test file deleted"
git revert --no-edit HEAD >/dev/null
git rm -q tests/a_test.go; git commit -qm "test: drop a" -m "Guard-Allow: covered by b"
guard 0 "allowed test-deleted tests/a_test.go:1 - covered by b" "pull request, exception is listed"
git rm -q "web/b c.test.ts"; git commit -qm "test: drop b"
guard 1 "red test-deleted web/b c.test.ts:1" "pull request, exception covers its own commit only"
GITHUB_BASE_REF=gone guard 2 "could not run" "exit 2: no base"
GITHUB_BASE_REF=gone GUARD_MESSAGE=$tmp/m guard 0 "nothing compared" "commit inside a CI job: the staged changes"
unset GITHUB_EVENT_NAME GITHUB_BASE_REF

# A base of one's own: everything up to the staged changes.
git tag start main
args=(--base start)
guard 1 "red test-deleted web/b c.test.ts:1" "base, test file deleted since"
guard 1 "allowed test-deleted tests/a_test.go:1 - covered by b" "base, exception of a commit is listed"
args=(--base HEAD); guard 0 "0 red, 0 allowed" "base is the present commit"
printf 'x //%slint\n' "$no" >src/new.go; staged 1 "red linter-silenced src/new.go:1" "base, staged change counts"
args=(--base gone); guard 2 "could not run" "exit 2: no such base"
args=(--base ''); guard 2 "could not run" "exit 2: empty base"
args=(--base); guard 2 "could not run" "exit 2: base missing"
args=(start); guard 2 "could not run" "exit 2: unknown argument"
args=()
BASE=start GUARD_BASE=start guard 0 "nothing compared" "the environment selects no base"

# Merge commit: only what neither side had.
git checkout -q main
echo 'five()' >src/five.go; git add -A; git commit -qm "feat: five"
git merge -q --no-commit --no-ff pr >/dev/null 2>&1
guard 0 "0 red" "merge, deleted on the other side"
printf 'x //%slint\n' "$no" >src/five.go; git add -A
guard 1 "red linter-silenced src/five.go:1" "merge, new finding"
git merge --abort

mv scripts/expected-red.sh "$tmp/"; guard 2 "could not run" "exit 2: list of test files missing"
sed 's/^is_test()/is_other()/' "$tmp/expected-red.sh" >scripts/expected-red.sh; guard 2 "could not run" "exit 2: is_test missing"
git reset -q --hard
echo garbage >.git/index; guard 2 "could not run" "exit 2: git fails"
exit "$fails"

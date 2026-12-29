#!/bin/sh
# SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
# SPDX-License-Identifier: AGPL-3.0-or-later
#
# Checks scripts/ci-scope.sh (NFR-013) against a throwaway repository: each
# changed path counts with its real name, a moved file with both paths, and
# a path the script does not know turns every stage on. CI_SCOPE names
# another version of the script to check.
set -eu
cd "$(dirname "$0")/.."
scope=$(realpath "${CI_SCOPE:-scripts/ci-scope.sh}")
fails=0
expect() { # what, want, got
  [ "$2" = "$3" ] || { echo "$1: want [$2], got [$3]" >&2; fails=$((fails + 1)); }
}

repo=$(mktemp -d)
trap 'rm -rf "$repo"' EXIT
# No global or system configuration: the defaults of git count, with
# rename detection on as in a plain git diff.
GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1
export GIT_CONFIG_GLOBAL GIT_CONFIG_NOSYSTEM
# Run from a git hook, these point at the calling repository; the
# throwaway repository must not touch it.
unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE GIT_OBJECT_DIRECTORY GIT_ALTERNATE_OBJECT_DIRECTORIES GIT_COMMON_DIR GIT_PREFIX
git -C "$repo" init -q
git -C "$repo" config user.name test
git -C "$repo" config user.email test@example.invalid
git -C "$repo" config diff.renames true
mkdir -p "$repo/web/src" "$repo/internal/rcon" "$repo/docs"
echo "export const a = 1;" >"$repo/web/src/a.ts"
echo "package rcon" >"$repo/internal/rcon/rcon.go"
echo "docs" >"$repo/docs/index.md"
git -C "$repo" add -A
git -C "$repo" commit -qm base
base=$(git -C "$repo" rev-parse HEAD)

# change NAME: a commit on top of the base, made by the commands that
# follow on standard input in the repository.
change() {
  git -C "$repo" checkout -q --detach "$base"
  (cd "$repo" && sh -eu)
  git -C "$repo" add -A
  git -C "$repo" commit -qm "$1"
}
field() { # name of the output
  (cd "$repo" && EVENT=pull_request REF=refs/pull/1/merge BASE=$base sh "$scope") | sed -n "s/^$1=//p"
}

change "docs only" <<'EOF'
echo more >>docs/index.md
EOF
expect "a docs change: e2e" false "$(field e2e)"
expect "a docs change: minecraft" false "$(field minecraft)"
expect "a docs change: sqlc" false "$(field sqlc)"
expect "a docs change: code" false "$(field code)"

change "docs and assets only" <<'EOF'
mkdir -p assets/other .github/ISSUE_TEMPLATE
echo svg >assets/other/a.svg
echo t >.github/ISSUE_TEMPLATE/bug.md
echo l >LICENSE
echo c >>CHANGELOG.md
EOF
expect "docs, assets, licence, issue template: code" false "$(field code)"
expect "docs, assets, licence, issue template: e2e" false "$(field e2e)"

for f in README.md docs/user/configuration.md docs/user/technical.md assets/logo/rconductor-mark.svg deploy/dockerhub/overview-panel.md; do
  change "tested doc $f" <<EOF
mkdir -p docs/user assets/logo deploy/dockerhub
echo x >>$f
EOF
  expect "a doc that tests read ($f): code" true "$(field code)"
done

for d in fixtures testdata; do
  change "document below $d" <<EOF
mkdir -p docs/$d
echo x >docs/$d/a.md
EOF
  expect "a document below $d/: code" true "$(field code)"
done

change "go.mod" <<'EOF'
echo "module x" >go.mod
EOF
expect "go.mod: code" true "$(field code)"

change "code with docs" <<'EOF'
echo "export const d = 4;" >>web/src/a.ts
echo x >web/README.md
EOF
expect "code with docs: code" true "$(field code)"

change "ascii web" <<'EOF'
echo "export const b = 2;" >>web/src/a.ts
EOF
expect "an ASCII path under web/: e2e" true "$(field e2e)"
expect "an ASCII path under web/: minecraft" false "$(field minecraft)"

change "non-ascii web" <<'EOF'
echo "export const c = 3;" >"web/src/$(printf '\303\244').ts"
EOF
expect "C26: a non-ASCII path under web/: e2e" true "$(field e2e)"

change "newline rcon" <<'EOF'
echo "package rcon" >"internal/rcon/$(printf 'a\nb').go"
EOF
expect "C26: a newline in a name under internal/rcon/: minecraft" true "$(field minecraft)"
expect "C26: a newline in a name under internal/rcon/: e2e" true "$(field e2e)"

change "move out of web" <<'EOF'
git mv web/src/a.ts docs/a.ts
EOF
expect "C26: a file moved out of web/: e2e" true "$(field e2e)"

change "unknown top level" <<'EOF'
mkdir newtop
echo new >newtop/file.txt
EOF
expect "C26: an unknown path: e2e" true "$(field e2e)"
expect "C26: an unknown path: minecraft" true "$(field minecraft)"
expect "C26: an unknown path: sqlc" true "$(field sqlc)"
expect "an unknown path: code" true "$(field code)"

change "acceptance only" <<'EOF'
mkdir -p acceptance && echo "package acceptance" >acceptance/a_test.go
EOF
expect "acceptance only: e2e" false "$(field e2e)"
expect "acceptance only: code" true "$(field code)"

# The tier by event (PRJ-005): a pull request runs the PR gates only.
tier() { # event, ref, output
  (cd "$repo" && EVENT=$1 REF=$2 BASE=$base sh "$scope") | sed -n "s/^$3=//p"
}
expect "pull request: stage2" false "$(tier pull_request refs/pull/1/merge stage2)"
expect "pull request: stage3" false "$(tier pull_request refs/pull/1/merge stage3)"
expect "push to main: stage2" true "$(tier push refs/heads/main stage2)"
expect "push to main: stage3" false "$(tier push refs/heads/main stage3)"
expect "push to a branch: stage2" false "$(tier push refs/heads/x stage2)"
expect "nightly: stage3" true "$(tier schedule refs/heads/main stage3)"
expect "tag: stage2" true "$(tier push refs/tags/v1.4 stage2)"
expect "push to maint: stage2" true "$(tier push refs/heads/maint/1.4.1 stage2)"
expect "push to maint: stage3" true "$(tier push refs/heads/maint/1.4.1 stage3)"
# A maintenance run runs in full: a docs change there is code all the same.
expect "push to maint: code" true "$(tier push refs/heads/maint/1.4.1 code)"
expect "push to maint: maintenance" 1 "$(tier push refs/heads/maint/1.4.1 maintenance)"
expect "tag X.Y.Z: maintenance" 1 "$(tier push refs/tags/v1.4.1 maintenance)"
expect "tag X.Y: no maintenance" "" "$(tier push refs/tags/v1.4 maintenance)"
expect "release candidate: no maintenance" "" "$(tier push refs/tags/v1.5-rc1 maintenance)"
expect "push to main: no maintenance" "" "$(tier push refs/heads/main maintenance)"
expect "pull request: no maintenance" "" "$(tier pull_request refs/pull/1/merge maintenance)"
expect "pull request from maint: maintenance" 1 "$(HEAD_REF=maint/1.4.1 tier pull_request refs/pull/1/merge maintenance)"

# A documentation push to main ends early only on a green commit. A stub of
# curl answers with the file $stub/answer, or fails without it.
stub=$(mktemp -d)
trap 'rm -rf "$repo" "$stub"' EXIT
mkdir "$stub/bin"
printf '#!/bin/sh\nexec cat "%s/answer"\n' "$stub" >"$stub/bin/curl"
chmod 755 "$stub/bin/curl"
main() { # event, ref, output
  (cd "$repo" && PATH="$stub/bin:$PATH" REPO=o/r EVENT=$1 REF=$2 BASE=$base sh "$scope" 2>/dev/null) | sed -n "s/^$3=//p"
}
runs() { printf '{"total_count":%s,"check_runs":[%s]}' "$1" "$2" >"$stub/answer"; }
ok='{"conclusion":"success"},{"conclusion":"skipped"}'
change "docs on main" <<'EOF'
echo more >>docs/index.md
EOF
runs 2 "$ok"
expect "docs on a green main: code" false "$(main push refs/heads/main code)"
runs 3 "$ok,{\"conclusion\":\"failure\"}"
for o in code e2e minecraft sqlc; do
  expect "docs on a red main: $o" true "$(main push refs/heads/main "$o")"
done
expect "docs in a pull request, red base: code" false "$(main pull_request refs/pull/1/merge code)"
runs 3 "$ok,{\"conclusion\":null}"
expect "docs on an unfinished main: code" true "$(main push refs/heads/main code)"
runs 3 "$ok,{\"conclusion\":\"cancelled\"}"
expect "docs on a cancelled main: code" true "$(main push refs/heads/main code)"
runs 0 ""
expect "docs on main without checks: code" true "$(main push refs/heads/main code)"
runs 101 "$ok"
expect "docs on main, checks beyond one page: code" true "$(main push refs/heads/main code)"
rm "$stub/answer"
expect "docs on main, no answer: code" true "$(main push refs/heads/main code)"

[ "$fails" -eq 0 ] || exit 1
echo "ci scope ok"

#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
# SPDX-License-Identifier: AGPL-3.0-or-later
#
# Tests maintenance-check.sh in a throwaway repository with fake curl (the
# forge), grype and docker. Never calls a server.
# Backticks and $ in single quotes are literal Markdown and shell text.
# shellcheck disable=SC2016
set -euo pipefail
# No git setting of the caller reaches the test repository.
while IFS= read -r v; do unset "$v"; done < <(env | awk -F= '/^GIT_/ { print $1 }')
script=$(cd "$(dirname "$0")" && pwd)/maintenance-check.sh
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
export FAKE=$tmp/fake GITHUB_SERVER_URL=https://forge.example GITHUB_REPOSITORY=example/demo TOKEN=t
unset CI GITHUB_ACTIONS
mkdir -p "$tmp/bin" "$tmp/repo" "$FAKE"

cat >"$tmp/bin/curl" <<'SH'
#!/usr/bin/env bash
method=GET url='' head=false
while [ $# -gt 0 ]; do
  case $1 in
    -X) method=$2; shift ;;
    -H | --retry | --data-binary) shift ;;
    -fsSI) head=true ;;
    http*) url=$1 ;;
  esac
  shift
done
if $head; then echo "location: https://github.com/x/y/releases/tag/$(cat "$FAKE/latest")"; exit 0; fi
if [[ "$url" == *api.github.com*'type='* ]]; then echo '[]'; exit 0; fi   # GitHub: an unknown issue type
if [ "$method" != GET ]; then printf '%s %s %s\n' "$method" "${url##*/repos/example/demo/}" "$(jq -c .)" >>"$FAKE/writes"; exit 0; fi
case $url in
  */releases\?*) cat "$FAKE/releases" ;;
  *'/issues?'*page=1) cat "$FAKE/issues" ;;
  *'/pulls?'*page=1) cat "$FAKE/pulls" ;;
  */issues/7) echo '{"body":"old"}' ;;
  # Forgejo lists a scheduled run with event=push: event=schedule finds nothing there.
  */actions/*event=schedule*) if [[ "$url" == *api.github.com* ]]; then echo '{"workflow_runs":[{"status":"success","html_url":"gh"}]}'
    else echo '{"workflow_runs":[]}'; fi ;;
  */actions/*) echo '{"workflow_runs":[{"status":"success","html_url":"u"}]}' ;;
  *) echo '[]' ;;
esac
SH
cat >"$tmp/bin/grype" <<'SH'
#!/bin/sh
for target; do :; done
case $target in dir:*) find "${target#dir:}" -type l >>"$FAKE/links" ;; esac
cat "$FAKE/grype"
echo CVE-STDERR >&2
SH
# docker pull records the image; $FAKE/unpullable names one that is not there.
cat >"$tmp/bin/docker" <<'SH'
#!/bin/sh
for ref; do :; done
echo "$ref" >>"$FAKE/pulled"
[ -f "$FAKE/unpullable" ] || exit 0
case $ref in *"$(cat "$FAKE/unpullable")"*) echo 'not found' >&2; exit 1 ;; esac
SH
chmod +x "$tmp/bin/"*
export PATH=$tmp/bin:$PATH

cd "$tmp/repo"
git init -q .
mkdir -p .github/workflows
ln -s /etc outside
printf '          # renovate: datasource=github-release-attachments depName=x/y\n          VERSION: v1.0.0\n' \
  >.github/workflows/ci.yml
git add -A
git -c user.name=test -c user.email=test@example.org -c commit.gpgsign=false commit -qm test
git -c tag.gpgsign=false -c tag.forceSignAnnotated=false tag v1.4
fails=0

match() { jq -n --arg n "$1" --arg s "$2" --arg id "$3" \
  '{artifact: {name: $n, version: "1.0"}, vulnerability: {id: $id, severity: "High",
    fix: {state: $s, versions: (if $s == "fixed" then ["1.1"] else [] end)}}}'; }
# world: a released v1.4, nothing due, one vulnerability without a fix.
world() {
  echo '[{"tag_name":"v1.4","published_at":"2026-01-10T12:00:00+01:00"},{"tag_name":"v1.5-rc1","prerelease":true}]' >"$FAKE/releases"
  echo '[]' >"$FAKE/issues"
  echo '[]' >"$FAKE/pulls"
  echo v1.0.0 >"$FAKE/latest"
  match nofixpkg not-fixed CVE-NOFIX | jq -s '{matches: .}' >"$FAKE/grype"
  : >"$FAKE/writes"
  : >"$FAKE/pulled"
  : >"$FAKE/links"
  rm -f "$FAKE/unpullable"
}
check() { # NAME CONDITION...
  local name=$1; shift
  if "$@"; then echo "ok   $name"; else echo "FAIL $name"; printf '%s\n' "$out" | sed 's/^/  /'; sed 's/^/  write: /' "$FAKE/writes"; fails=$((fails + 1)); fi
}
run() { out=$(CI=true "$script" "$@" 2>&1) || out="$out
exit $?"; }
has() { grep -qF -- "$1" <<<"$out"; }
hasnt() { ! grep -qF -- "$1" <<<"$out" && ! grep -qF -- "$1" "$FAKE/writes"; }
wrote() { grep -qF -- "$1" "$FAKE/writes"; }
no_writes() { [ ! -s "$FAKE/writes" ]; }
issue='[{"number":7,"title":"Maintenance: updates due"}]'

world; echo '[{"tag_name":"v0.4-rc1","prerelease":true}]' >"$FAKE/releases"
run --issue
check no-release has 'no final release yet'
check no-release-writes-nothing no_writes

world; echo '[{"tag_name":"v0.3","prerelease":true,"published_at":"2026-01-10T12:00:00Z"},
  {"tag_name":"v0.4-rc1","prerelease":true}]' >"$FAKE/releases"
git -c tag.gpgsign=false -c tag.forceSignAnnotated=false tag v0.3
run --issue
check zerover-is-final has 'last final release: v0.3 '

world; run --issue
check nothing-due has 'nothing due for v1.4'
check nothing-due-no-issue no_writes
world; echo "$issue" >"$FAKE/issues"; run --issue
check nothing-due-closes wrote 'PATCH issues/7 {"state":"closed"}'

world
{ match nofixpkg not-fixed CVE-NOFIX; match fixpkg fixed CVE-FIXED; } | jq -s '{matches: .}' >"$FAKE/grype"
echo v1.1.0 >"$FAKE/latest"
jq -n '[{state: "open", title: "Update dep", head: {ref: "renovate/dep"}, labels: [],
    body: "| [@scope/dep](u) | minor | `1.0` -> `1.2` |"},
  {state: "closed", title: "Update merged", head: {ref: "refs/pull/3/head", label: "renovate/m"}, labels: [],
    merged_at: "2026-01-10T11:30:00Z", body: ""},
  {state: "closed", title: "Update old", head: {ref: "renovate/o"}, labels: [],
    merged_at: "2026-01-10T10:30:00Z", body: ""},
  {state: "open", title: "a feature", head: {ref: "feat/x"}, labels: []}]' >"$FAKE/pulls"
run --issue
check due-opens-issue wrote 'POST issues {"title":"Maintenance: updates due"'
check due-scan wrote '| `fixpkg` | `1.0` | `1.1` |'
check due-renovate-row wrote '| `@scope/dep` | `1.0` | `1.2` |'
check due-merged-since-release wrote 'Update merged'
check due-pinned-tool wrote '| `x/y` | `v1.0.0` | `v1.1.0` |'
check merged-before-release hasnt 'Update old'
check other-pull-requests hasnt 'a feature'
check unfixed-not-in-issue-or-log hasnt nofixpkg
check no-vulnerability-ids hasnt CVE-
: >"$FAKE/writes"; echo "$issue" >"$FAKE/issues"; run --issue
check due-updates-the-open-issue wrote 'PATCH issues/7 {"body"'
check never-a-second-issue hasnt 'POST issues '

# Major updates: of open pull requests and pinned tools, never due on their own.
majors() {
  world
  echo v2.0.0 >"$FAKE/latest"
  jq -n '[{state: "open", title: "Update table", head: {ref: "renovate/a"}, labels: [],
      body: "| [bigdep](u) | [`v4` → `v5`](u) |"},
    {state: "open", title: "Update titledep to v7", head: {ref: "renovate/b"}, labels: [], body: ""}]' >"$FAKE/pulls"
}
majors; run --issue
check major-only-no-issue no_writes
check major-only-nothing-due has 'nothing due for v1.4'
majors; echo "$issue" >"$FAKE/issues"; run --issue
check major-only-closes wrote 'PATCH issues/7 {"state":"closed"}'
majors; out=$("$script" 2>&1)
check major-only-shown-locally has '| `bigdep` | `v4` | `v5` |'
check major-title-only has '| `Update titledep to v7` |'
check major-pinned-tool has '| `x/y` | `v1.0.0` | `v2.0.0` |'
majors
match fixpkg fixed CVE-FIXED | jq -s '{matches: .}' >"$FAKE/grype"
jq '. + [{state: "open", title: "Update small", head: {ref: "renovate/c"}, labels: [],
  body: "| [smalldep](u) | `1.0` -> `1.1` |"}]' "$FAKE/pulls" >"$FAKE/p" && mv "$FAKE/p" "$FAKE/pulls"
run --issue
section() { sed -n 's/^POST issues //p' "$FAKE/writes" | jq -r .body | awk -v m="$1" '/^## Major/ { on = 1 } on == m' | grep -qF -- "$2"; }
check due-section-has-minor section 0 '`smalldep`'
check due-section-has-fix section 0 '`fixpkg`'
check major-section-heading wrote '## Major updates (not due)'
check major-section-has-major section 1 '`bigdep`'
check major-section-has-tool section 1 '`x/y`'
not() { ! "$@"; }
check major-not-in-due-section not section 0 '`bigdep`'

# Both images of the release, from Docker Hub, else from ghcr.io.
world; run
pulled() { grep -qxF -- "$1" "$FAKE/pulled"; }
check pulls-the-panel pulled docker.io/nightdragon1/rconductor-panel:1.4
check pulls-the-agent pulled docker.io/nightdragon1/rconductor-agent:1.4
check no-link-in-the-scanned-tree test ! -s "$FAKE/links"
world; echo docker.io/nightdragon1/rconductor-agent >"$FAKE/unpullable"; run
check falls-back-to-ghcr pulled ghcr.io/nightdragon1/rconductor-agent:1.4
world; echo rconductor-agent >"$FAKE/unpullable"; echo "$issue" >"$FAKE/issues"; run --issue
check missing-image-is-reported has 'image rconductor-agent of v1.4 is not readable'
check missing-image-keeps-the-issue no_writes

# Digest updates (same version, new or first pinned digest): open or merged,
# never due on their own. Rows as Renovate writes them.
# pr STATE TITLE BODY; merged pull requests were merged after the release.
pr() { jq -n --arg s "$1" --arg t "$2" --arg b "$3" '{state: $s, title: $t, body: $b, labels: [],
  head: {ref: "renovate/x"}, merged_at: (if $s == "closed" then "2026-01-10T11:30:00Z" else null end)}'; }
prs() { jq -s . >"$FAKE/pulls"; }
digest_row='| [node](u) | stage | digest | `e6bedef` → `a74d637` |'
pin_rows='| [actions/pinned](u) | action | pinDigest |  → `3d3c42e` |
| [actions/tagged](u) | action | pinDigest | `v4` → `b4ffde6` |'
digits_row='| [digitdep](u) | final | digest | `1234567` → `7654321` |'
# The table of merge-confidence has no column for the kind of update.
plain_row='| [golang.org/x/exp](u) | [`2336eda` → `af1bfc2`](u) | x | x |'
due_section() { sed -n 's/^POST issues //p' "$FAKE/writes" | jq -r .body | awk '/^## / { off = 1 } !off'; }
digest_section() { sed -n 's/^POST issues //p' "$FAKE/writes" | jq -r .body | awk '/^## / { on = 0 } /^## Digest updates \(not due\)/ { on = 1 } on'; }
in_due() { due_section | grep -qF -- "$1"; }
in_digest() { digest_section | grep -qF -- "$1"; }

for state in open closed; do
  world
  { pr $state "Update base images" "$digest_row
$pin_rows
$digits_row"; pr $state "Update Go modules" "$plain_row"; } | prs
  run --issue
  check "digest-only-$state-no-issue" no_writes
  check "digest-only-$state-nothing-due" has 'nothing due for v1.4'
  out=$("$script" 2>&1)
  check "digest-only-$state-section" has '## Digest updates (not due)'
  for row in '| `node` | `e6bedef` | `a74d637` |' '| `actions/pinned` | `-` | `3d3c42e` |' \
    '| `actions/tagged` | `v4` | `b4ffde6` |' '| `digitdep` | `1234567` | `7654321` |' \
    '| `golang.org/x/exp` | `2336eda` | `af1bfc2` |'; do
    check "digest-only-$state-lists $row" has "$row"
  done
  check "digest-only-$state-no-major" hasnt '## Major'
done

world
pr open "Update base images" "$digest_row
| [smalldep](u) | stage | minor | \`1.0\` → \`1.1\` |" | prs
run --issue
check digest-and-minor-due in_due '`smalldep`'
check digest-and-minor-digest-apart in_digest '`node`'
check digest-and-minor-not-due not in_due '`node`'

# Version and digest change together: counts as the version update it is.
world
pr open "Update base images" '| [bothdep](u) | stage | patch | `1.27.4-trixie` → `1.27.5-trixie` |
| [bigdep](u) | action | major | `v4` → `v5` |' | prs
match fixpkg fixed CVE-FIXED | jq -s '{matches: .}' >"$FAKE/grype"
run --issue
check version-and-digest-due in_due '`bothdep`'
check version-and-digest-major wrote '## Major updates (not due)'
check version-and-digest-no-digest-section hasnt '## Digest'

# A fixed vulnerability stays due, whatever the digest does.
world
pr open "Update base images" "$digest_row" | prs
match fixpkg fixed CVE-FIXED | jq -s '{matches: .}' >"$FAKE/grype"
run --issue
check digest-and-fix-due in_due '`fixpkg`'

# Without a table only the title tells.
for state in open closed; do
  world
  { pr $state "chore(deps): update golang:1.27.3-trixie docker digest to af1bfc2" ""
    pr $state "chore(deps): update node.js to e6bedef [security]" ""
    pr $state "chore(deps): pin actions/checkout action to 1234567" ""; } | prs
  run --issue
  check "digest-title-only-$state-no-issue" no_writes
  out=$("$script" 2>&1)
  check "digest-title-only-$state-section" has '## Digest updates (not due)'
  check "digest-title-only-$state-digits" has 'action to 1234567'
  check "digest-title-only-$state-no-major" hasnt '## Major'
done

world; echo "$issue" >"$FAKE/issues"
pr closed "Update base images" "$digest_row" | prs
run --issue
check digest-only-closes wrote 'PATCH issues/7 {"state":"closed"}'

world; run
check forgejo-finds-the-nightly-run has 'last nightly run: success u'
world; GITHUB_SERVER_URL=https://github.com run
check github-nightly-by-schedule has 'last nightly run: success gh'

world
out=$("$script" 2>&1)
check local-run-shows-unfixed has CVE-NOFIX
check local-run-writes-nothing no_writes

world; run close 1.5
check close-without-issue no_writes
world; echo "$issue" >"$FAKE/issues"; run close 1.5
check close-comments wrote 'POST issues/7/comments {"body":"Released 1.5."}'
check close-closes wrote 'PATCH issues/7 {"state":"closed"}'

world; echo "$issue" >"$FAKE/issues"; GITHUB_SERVER_URL=https://github.com run close 1.5
check github-finds-the-issue wrote 'PATCH issues/7 {"state":"closed"}'

[ "$fails" = 0 ] || { echo "$fails failed"; exit 1; }

#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
# SPDX-License-Identifier: AGPL-3.0-or-later
#
# Tests maintenance-check.sh in a throwaway repository with fake curl (the
# forge), grype and docker. Never calls a server.
# shellcheck disable=SC2016 # backticks and $ in single quotes are literal Markdown and shell text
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
method=GET url='' head=false out=''
while [ $# -gt 0 ]; do
  case $1 in
    -X) method=$2; shift ;;
    -H | --retry | --data-binary) shift ;;
    -o) out=$2; shift ;;
    -fsSI) head=true ;;
    http*) url=$1 ;;
  esac
  shift
done
if [ -n "$out" ]; then exec >"$out"; fi
if $head; then echo "location: https://github.com/x/y/releases/tag/$(cat "$FAKE/latest")"; exit 0; fi
if [[ "$url" == *api.github.com*'type='* ]]; then echo '[]'; exit 0; fi   # GitHub: an unknown issue type
if [ -f "$FAKE/refused" ] && [ "$method ${url##*/repos/example/demo/}" = "$(cat "$FAKE/refused")" ]; then exit 22; fi
if [ "$method" = DELETE ]; then echo "DELETE ${url##*/repos/example/demo/}" >>"$FAKE/writes"; exit 0; fi
if [ "$method" != GET ]; then printf '%s %s %s\n' "$method" "${url##*/repos/example/demo/}" "$(jq -c .)" >>"$FAKE/writes"; exit 0; fi
case $url in
  */releases\?*) cat "$FAKE/releases" ;;
  *'/issues?'*page=1) cat "$FAKE/issues" ;;
  *'/pulls?'*page=1) cat "$FAKE/pulls" ;;
  */issues/7) if [ -f "$FAKE/body" ]; then jq -n --rawfile b "$FAKE/body" '{body: $b}'; else echo '{"body":"old"}'; fi ;;
  https://endoflife.date/api/v1/products/*) name=${url%/}; cat "$FAKE/eol-${name##*/}" 2>/dev/null || exit 22 ;;
  */issues/9) cat "$FAKE/dashboard" ;;
  */issues/12) echo '{"state":"open"}' ;;
  */issues/14) echo '{"state":"closed"}' ;;
  */issues/15) echo '{"state":"open","pull_request":{}}' ;;
  */branches/maint/*) [ -f "$FAKE/head" ] || exit 22; jq -n --arg s "$(cat "$FAKE/head")" '{commit: {id: $s}}' ;;
  */git/ref/heads/maint/*) [ -f "$FAKE/head" ] || exit 22; jq -n --arg s "$(cat "$FAKE/head")" '{object: {sha: $s}}' ;;
  # Forgejo lists a scheduled run with event=push: event=schedule finds nothing there.
  */actions/*event=schedule*) if [[ "$url" == *api.github.com* ]]; then echo '{"workflow_runs":[{"status":"success","html_url":"gh"}]}'
    else echo '{"workflow_runs":[]}'; fi ;;
  */actions/*) echo '{"workflow_runs":[{"status":"success","html_url":"u"}]}' ;;
  *) echo '[]' ;;
esac
SH
cat >"$tmp/bin/grype" <<'SH'
#!/bin/sh
[ ! -f "$FAKE/grype-fails" ] || exit 1
for target; do :; done
# The release before (v1.3) has its own findings, if there is a file for them.
case $target in *v1.3 | *:1.3) [ ! -f "$FAKE/grype-older" ] || { cat "$FAKE/grype-older"; exit 0; } ;; esac
case $target in
  dir:*) find "${target#dir:}" -type l >>"$FAKE/links" ;;
  *) [ ! -f "$FAKE/grype-image" ] || { cat "$FAKE/grype-image"; exit 0; } ;;
esac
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
# devtool only for development; shared also in the second lock file, there shipped.
mkdir -p web tool
jq -n '{lockfileVersion: 3, packages: {"": {}, "node_modules/devtool": {dev: true}, "node_modules/@scope/devlib": {dev: true},
  "node_modules/shipped": {}, "node_modules/shipped/node_modules/devtwice": {}, "node_modules/devtwice": {dev: true},
  "node_modules/shared": {dev: true}, "node_modules/maybe": {devOptional: true}}}' >web/package-lock.json
jq -n '{lockfileVersion: 3, packages: {"": {}, "node_modules/shared": {}}}' >tool/package-lock.json
git add -A
git -c user.name=test -c user.email=test@example.org -c commit.gpgsign=false commit -qm test
git -c tag.gpgsign=false -c tag.forceSignAnnotated=false tag v1.4
git -c tag.gpgsign=false -c tag.forceSignAnnotated=false tag v1.3
fails=0

match() { jq -n --arg n "$1" --arg s "$2" --arg id "$3" --arg type "${4:-go-module}" \
  '{artifact: {name: $n, version: "1.0", type: $type}, vulnerability: {id: $id, severity: "High",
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
  rm -f "$FAKE/unpullable" "$FAKE/grype-image" "$FAKE/grype-older" "$FAKE/grype-fails" "$FAKE/body" "$FAKE/head" "$FAKE/refused" "$FAKE"/eol-*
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
section() { grep -qF -- "$2" < <(sed -n 's/^POST issues //p' "$FAKE/writes" | jq -r .body | awk -v m="$1" '/^## Major/ { on = 1 } on == m'); }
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
due_section() { sed -n 's/^POST issues //p' "$FAKE/writes" | jq -r .body | awk '/^## / { off = /not due/ } !off'; }
digest_section() { sed -n 's/^POST issues //p' "$FAKE/writes" | jq -r .body | awk '/^## / { on = 0 } /^## Digest updates \(not due\)/ { on = 1 } on'; }
in_due() { grep -qF -- "$1" < <(due_section); }
in_digest() { grep -qF -- "$1" < <(digest_section); }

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

# npm packages only for development: never due, with or without a vulnerability.
# Rows with the type or the link of npm; names as in the lock files of the tag.
npm_row() { echo "| [$1](u) | [\`$2\` → \`$3\`](https://renovatebot.com/diffs/npm/x/1/2) | ![age](u) |"; }
of() { grep -qF -- "$2" < <(sed -n 's/^POST issues //p' "$FAKE/writes" | jq -r .body |
  awk -v h="## $1 (not due)" '/^## / { on = ($0 == h) } on'); }
dev='Development packages' dev_low='development packages'
for state in open closed; do
  world
  { pr $state "Update web dependencies" "$(npm_row devtool 1.0 1.1)
| [@scope/devlib](u) | devDependencies | major | \`1.0\` → \`2.0\` |"
    pr $state "Update dependency devtool to v1.2 [security]" "$(npm_row devtool 1.0 1.2)"; } | prs
  run --issue
  check "dev-only-$state-no-issue" no_writes
  check "dev-only-$state-nothing-due" has 'nothing due for v1.4'
  check "dev-only-$state-section" has "## $dev (not due)"
  check "dev-only-$state-update" has '| `devtool` | `1.0` | `1.1` |'
  check "dev-only-$state-security" has '| `devtool` | `1.0` | `1.2` |'
  check "dev-only-$state-major" has '| `@scope/devlib` | `1.0` | `2.0` |'
  check "dev-only-$state-one-section" hasnt '## Major'
done
world; echo "$issue" >"$FAKE/issues"; pr open "Update web dependencies" "$(npm_row devtool 1.0 1.1)" | prs
run --issue
check dev-only-closes wrote 'PATCH issues/7 {"state":"closed"}'

# In doubt due: shipped, in one lock file shipped, unknown, or not from npm.
world
{ pr open "Update web dependencies" "$(for p in devtool shipped devtwice shared maybe unknown; do npm_row $p 1.0 1.1; done)"
  pr open "Update base images" '| [devtool](u) | stage | minor | `3.0` → `3.1` |'
  pr open "Update dependency devtool to v1.3" ""; } | prs
run --issue
check dev-beside-due of "$dev" '| `devtool` | `1.0` | `1.1` |'
check dev-not-in-due not in_due '| `devtool` | `1.0`'
for p in shipped devtwice shared maybe unknown; do check "in-doubt-due $p" in_due "| \`$p\` |"; done
check in-doubt-due-other-source in_due '| `devtool` | `3.0` | `3.1` |'
check in-doubt-due-title-only in_due 'Update dependency devtool to v1.3'

# The scan of the sources: a development package only as type npm. The images
# have no findings here; what an image holds stays due.
world; echo '{"matches":[]}' >"$FAKE/grype-image"
{ match devtool fixed CVE-DEV npm; match @scope/devlib fixed CVE-DEV go-module; match shipped fixed CVE-S npm; } |
  jq -s '{matches: .}' >"$FAKE/grype"
run --issue
check dev-scan-hint of "Vulnerabilities of $dev_low" '| `devtool` | `1.0` | `1.1` |'
check dev-scan-not-due not in_due '`devtool`'
check dev-scan-other-type-due in_due '`@scope/devlib`'
check dev-scan-shipped-due in_due '`shipped`'
world; match devtool fixed CVE-DEV npm | jq -s '{matches: .}' >"$FAKE/grype-image"; run --issue
check dev-package-in-the-image-due in_due '| `devtool` | `1.0` | `1.1` |'

# Held back by Renovate, in the waiting time or by the schedule: only its
# dashboard knows these updates.
# dashboard LOGIN: the issue of Renovate with updates of each kind.
dashboard() {
  jq -n --arg by "$1" '[{number: 9, title: "Dependency Dashboard", user: {login: $by}}]' >"$FAKE/issues"
  jq -n '{body: "## Awaiting Schedule\n\nText.\n\n - [ ] <!-- unschedule-branch=renovate/s -->Update scheduled to v2.1
 - [ ] <!-- unschedule-branch=renovate/y -->chore(deps): update dependency x/y to v1.3.0
 - [ ] <!-- unschedule-branch=renovate/q -->[Update opened to v3.2](../pull/4)
 - [ ] <!-- create-all-awaiting-schedule-prs -->Create all at once\n
## Pending Status Checks\n\nText.\n\n - [ ] <!-- unpend-branch=renovate/x -->chore(deps): update dependency x/y to v1.1.0
 - [ ] <!-- unpend-branch=renovate/g -->Update group (`@scope/a`, `b`)
 - [ ] <!-- unpend-branch=renovate/o -->[Update opened to v3.1](../pull/3)\n\n## Open\n\n - [ ] <!-- rebase-branch=renovate/p -->Update later"}' >"$FAKE/dashboard"
}
waiting='Updates in the waiting time of Renovate'
scheduled='Updates awaiting their schedule in Renovate'
for by in renovate 'renovate[bot]'; do
  world; dashboard "$by"; echo v1.1.0 >"$FAKE/latest"; run --issue
  check "waiting-no-issue $by" no_writes
  check "waiting-section $by" has "## $waiting (not due)"
  check "waiting-pinned-tool $by" has '| `chore(deps): update dependency x/y to v1.1.0` | `-` | `-` |'
  check "waiting-pinned-tool-once $by" hasnt '| `x/y` |'
  check "waiting-group $by" has '| `Update group (@scope/a, b)` |'
  check "scheduled-section $by" has "## $scheduled (not due)"
  check "scheduled-update $by" has '| `Update scheduled to v2.1` | `-` | `-` |'
  for other in opened later 'at once'; do check "held-back-only $other $by" hasnt "$other"; done
  world; dashboard "$by"; echo v1.3.0 >"$FAKE/latest"; run --issue
  check "scheduled-no-issue $by" no_writes
  check "scheduled-pinned-tool $by" has '| `chore(deps): update dependency x/y to v1.3.0` | `-` | `-` |'
  check "scheduled-pinned-tool-once $by" hasnt '| `x/y` |'
done
world; dashboard renovate; echo v1.1.01 >"$FAKE/latest"; run --issue
check waiting-other-version-due in_due '| `x/y` | `v1.0.0` | `v1.1.01` |'
check waiting-beside-due of "$waiting" 'Update group'
check scheduled-beside-due of "$scheduled" 'Update scheduled to v2.1'
check scheduled-not-waiting not of "$waiting" 'Update scheduled to v2.1'
world; dashboard somebody; echo v1.1.0 >"$FAKE/latest"; run --issue
check waiting-only-from-renovate in_due '| `x/y` | `v1.0.0` | `v1.1.0` |'
check waiting-nothing-from-others hasnt 'Update group'
check scheduled-nothing-from-others hasnt 'Update scheduled'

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
check close-comments-with-the-release wrote \
  'POST issues/7/comments {"body":"Released in [1.5](https://forge.example/example/demo/releases/tag/v1.5)."}'
check close-closes wrote 'PATCH issues/7 {"state":"closed"}'
check close-final-touches-no-branch hasnt 'maint/'

# A release of the older series closes the issue too, unless the weekly part is open.
weekly_part() { printf 'What is due\n\n<!-- weekly part: %s -->\n' "$1" >"$FAKE/body"; echo "$issue" >"$FAKE/issues"; }
world; weekly_part ''; NEWEST=false run close 1.3.1
check close-older-closes wrote 'PATCH issues/7 {"state":"closed"}'
world; weekly_part open; NEWEST=false run close 1.3.1
check close-older-weekly-open-comments wrote 'POST issues/7/comments {"body":"Released in [1.3.1]('
check close-older-weekly-open-stays hasnt '"state":"closed"'
world; weekly_part open; NEWEST=true run close 1.4.1
check close-newest-weekly-open-closes wrote 'PATCH issues/7 {"state":"closed"}'
world; echo "$issue" >"$FAKE/issues"; echo 'POST issues/7/comments' >"$FAKE/refused"; run close 1.5
check close-without-the-comment-stays hasnt '"state":"closed"'
check close-refused-is-a-failure has 'exit 1'

# Issues that the section of the version names as fixed; no others.
printf '%s\n' '## 1.5' '- Other (fixes #16).' '## 1.4.1' '- One (fixes #12, #14). See #17.' '- Two (Fixes #15).' >CHANGELOG.md
world; run close 1.4.1
check fixes-comments wrote 'POST issues/12/comments {"body":"Fixed in [1.4.1]('
check fixes-closes wrote 'PATCH issues/12 {"state":"closed"}'
for n in 14 15 16 17; do check "fixes-leaves-$n" hasnt "issues/$n"; done
rm CHANGELOG.md

# The branch goes only with the released commit as its head.
world; git rev-parse HEAD >"$FAKE/head"; run close 1.4.1
check branch-deleted wrote 'DELETE branches/maint/1.4.1'
world; git rev-parse HEAD >"$FAKE/head"; GITHUB_SERVER_URL=https://github.com run close 1.4.1
check branch-deleted-github wrote 'DELETE git/refs/heads/maint/1.4.1'
world; echo 0123456789012345678901234567890123456789 >"$FAKE/head"; run close 1.4.1
check branch-with-more-commits-stays hasnt 'DELETE'
check branch-with-more-commits-told has 'other commits than the release'
world; run close 1.4.1
check branch-missing-told has 'branch maint/1.4.1 not found'
world; echo "$issue" >"$FAKE/issues"; git rev-parse HEAD >"$FAKE/head"; echo 'DELETE branches/maint/1.4.1' >"$FAKE/refused"; run close 1.4.1
check branch-refused-told has 'branch maint/1.4.1 not deleted'
check branch-refused-issue-closed wrote 'PATCH issues/7 {"state":"closed"}'

world; echo "$issue" >"$FAKE/issues"; GITHUB_SERVER_URL=https://github.com run close 1.5
check github-finds-the-issue wrote 'PATCH issues/7 {"state":"closed"}'

# Two maintained releases: in the older one only high and critical findings are due.
found() { match "$1" fixed CVE-FIXED | jq --arg s "$2" '.vulnerability.severity = $s'; }
two() {
  world
  echo '[{"tag_name":"v1.4","published_at":"2026-01-10T12:00:00Z"},{"tag_name":"v1.3","published_at":"2026-01-01T12:00:00Z"},
    {"tag_name":"v1.2","published_at":"2025-01-01T12:00:00Z"}]' >"$FAKE/releases"
}
two; found oldhigh High | jq -s '{matches: .}' >"$FAKE/grype-older"
run --daily
check older-named has 'release of the series before: v1.3'
check older-high-due in_due '| `oldhigh` | `1.0` | `1.1` | 1.3 | High |'
check older-no-comment hasnt '/comments'
two; { found oldlow Medium; found oldcrit Critical; } | jq -s '{matches: .}' >"$FAKE/grype-older"
run --daily
check older-medium-not-due not in_due '`oldlow`'
check older-medium-listed of 'Vulnerabilities below high in 1.3' '`oldlow`'
two; found oldlow Medium | jq -s '{matches: .}' >"$FAKE/grype-older"; run --daily
check older-medium-only-no-issue no_writes
two; found newlow Low | jq -s '{matches: .}' >"$FAKE/grype"; echo '{"matches":[]}' >"$FAKE/grype-older"; run --daily
check newest-low-due in_due '| `newlow` | `1.0` | `1.1` | 1.4 | Low |'

# No scan, no all-clear: the run is red, and an open issue stays.
for m in --daily --issue; do
  two; : >"$FAKE/grype-fails"; run "$m"
  check "$m, no scan: red" has 'exit 1'
  check "$m, no scan: no all-clear" hasnt ' due for v1.4'
  two; echo "$issue" >"$FAKE/issues"; : >"$FAKE/grype-fails"; run "$m"
  check "$m, no scan: the issue stays open" hasnt '"state":"closed"'
done

# Daily: vulnerabilities only; the weekly part stays word for word.
weekly_body() { printf 'What is due\n\n## Vulnerabilities with a fix\n\n| `gone` |\n\n<!-- weekly part: %s -->\n## Updates\n\n| `kept` |\n' "$1" >"$FAKE/body"; echo "$issue" >"$FAKE/issues"; }
world; echo v1.1.0 >"$FAKE/latest"; run --daily
check daily-no-weekly-sources no_writes
world; weekly_body open; run --daily
check daily-keeps-weekly-part wrote '<!-- weekly part: open -->\n## Updates\n\n| `kept` |"'
check daily-drops-fixed-findings hasnt '`gone`'
check daily-keeps-the-issue-open hasnt '"state":"closed"'
world; weekly_body ''; run --daily
check daily-closes-without-any-reason wrote 'PATCH issues/7 {"state":"closed"}'
# Told once: a critical finding that the issue did not name yet.
world; weekly_body open; found crit Critical | jq -s '{matches: .}' >"$FAKE/grype"; run --daily
check critical-tells-the-owner wrote 'POST issues/7/comments {"body":"@example critical vulnerability'
sed -n 's/^PATCH issues.7 //p' "$FAKE/writes" | jq -r '.body // empty' >"$FAKE/body"; : >"$FAKE/writes"; run --daily
check critical-told-once no_writes
world; weekly_body open; found high High | jq -s '{matches: .}' >"$FAKE/grype"; run --daily
check high-comes-without-a-comment hasnt '/comments'

# Ordinary updates: due only once the release is over 30 days old.
fresh() { jq -n --arg d "$(date -u -d "$1 days ago" +%Y-%m-%dT%H:%M:%SZ)" '[{tag_name: "v1.4", published_at: $d}]' >"$FAKE/releases"; }
for days in 5 40; do
  world; fresh $days; pr open "Update small" '| [smalldep](u) | `1.0` -> `1.1` |' | prs; run --issue
  if [ $days = 5 ]; then
    check update-fresh-release-no-issue no_writes
    check update-fresh-release-listed has '## Updates that go along with the next release (not due)'
  else check update-old-release-due in_due '`smalldep`'; fi
done
world; fresh 5; pr open "Update dependency x to v1.1 [security]" '| [secdep](u) | `1.0` -> `1.1` |' | prs; run --issue
check security-pull-request-due-at-once in_due '`secdep`'
world; echo "$issue" >"$FAKE/issues"; pr open "Update small" '| [smalldep](u) | `1.0` -> `1.1` |' | prs; run --issue
check weekly-tells-the-owner wrote 'POST issues/7/comments {"body":"@example the weekly check is done: a maintenance release is due."}'

# Failed weekly jobs keep the issue open, but are no reason for a release.
world; echo "$issue" >"$FAKE/issues"; CHECKS='release-check=failure secrets=success' RUN_URL=https://run run --issue
check failed-check-listed wrote '- release-check: failure\nhttps://run'
check passed-check-not-listed hasnt 'secrets: success'
check failed-check-no-release wrote 'a check failed, no release needed'
check failed-check-nothing-due has 'nothing due for v1.4'

# End of support of the base images and languages of the release tag.
mkdir -p docker
printf '%s\n' 'FROM --platform=$BUILDPLATFORM golang:1.27.5-trixie@sha256:00 AS build' 'FROM build AS again' 'ARG BASE' \
  'FROM $BASE' 'FROM node:26-trixie-slim' 'FROM gcr.io/distroless/static-debian12:nonroot' 'FROM quay.io/some/thing:1' >docker/Dockerfile
printf 'module x\n\ngo 1.27.5\n' >go.mod
git add -A
git -c user.name=test -c user.email=test@example.org -c commit.gpgsign=false commit -qm docker
git -c tag.gpgsign=false -c tag.forceSignAnnotated=false tag v1.6
eol() { # PRODUCT NAME CODENAME ENDED FROM
  jq -n --arg n "$2" --arg c "$3" --argjson e "$4" --arg f "$5" '{result: {releases: [{name: "1", isEol: true, eolFrom: "2000-01-01"},
    {name: $n, codename: (if $c == "" then null else $c end), isEol: $e, eolFrom: (if $f == "" then null else $f end)}]}}' >"$FAKE/eol-$1"
}
supported() {
  world
  echo '[{"tag_name":"v1.6","published_at":"2026-01-10T12:00:00Z"}]' >"$FAKE/releases"
  eol go 1.27 '' false ''; eol nodejs 26 '' false 2099-04-30; eol debian 13 Trixie false 2099-06-30
  jq '.result.releases += [{name: "12", codename: "Bookworm", isEol: false, eolFrom: "2099-06-30"}]' "$FAKE/eol-debian" >"$FAKE/e" && mv "$FAKE/e" "$FAKE/eol-debian"
}
supported; run --issue
check support-all-fine no_writes
check support-unknown-image-named has 'end of support not known: quay.io/some/thing:1'
check support-stage-is-no-image hasnt 'not known: build'
supported; eol go 1.27 '' true 2026-08-01; run --issue
check support-ended-due in_due '| `Go` | `1.27` | `2026-08-01` |'
supported; eol debian 13 Trixie true 2026-08-01; run --issue
check support-by-code-name in_due '| `Debian` | `13` | `2026-08-01` |'
supported; eol nodejs 26 '' false "$(date -u -d '30 days' +%F)"; run --issue
check support-ends-soon-no-issue no_writes
check support-ends-soon-listed has '## End of support within 90 days (not due)'
supported; rm "$FAKE/eol-go"; echo "$issue" >"$FAKE/issues"; run --issue
check support-source-down has 'endoflife.date does not answer for go'
check support-source-down-keeps-the-issue no_writes
supported; eol go 1.27 '' true 2026-08-01; run --daily
check support-not-in-the-daily-run no_writes

# Security updates of Renovate count only for what the release ships: a Go
# module in a go.mod (npm: a lock file) outside testdata/ and tools/.
mkdir -p lib/testdata/reference tools
printf 'module x\n\ngo 1.27.5\n\nrequire (\n\tgo.example/shipped v1.0.0\n\tgo.example/both v1.0.0\n)\n' >go.mod
printf 'module ref\n\ngo 1.27.5\n\nrequire (\n\tgo.example/reference v1.0.0\n\tgo.example/both v1.0.0\n)\n' >lib/testdata/reference/go.mod
printf 'module tools\n\ngo 1.27.5\n\nrequire go.example/linter v1.0.0 // indirect\n' >tools/go.mod
jq -n '{lockfileVersion: 3, packages: {"": {}, "node_modules/rig": {}}}' >lib/testdata/reference/package-lock.json
git add -A
git -c user.name=test -c user.email=test@example.org -c commit.gpgsign=false commit -qm modules
git -c tag.gpgsign=false -c tag.forceSignAnnotated=false tag v1.7
modules() { supported; echo '[{"tag_name":"v1.7","published_at":"2026-01-10T12:00:00+01:00"}]' >"$FAKE/releases"; }
sec_row() { echo "| [$2]($3) | \`v1.0.0\` → \`v1.0.1\` | ![age](https://developer.mend.io/api/mc/badges/age/$1/x/v1.0.1?slim=true) |"; }
sec_pr() { pr "$1" "chore(deps): update module $3 to v1.0.1 [security]" "$(sec_row "$2" "$3" u)"; }
for state in open closed; do
  modules; sec_pr $state go go.example/elsewhere | prs; run --issue
  check "origin-$state-not-in-the-tag" no_writes
  check "origin-$state-not-in-the-tag-not-listed" hasnt 'go.example/elsewhere'
  modules; sec_pr $state go go.example/reference | prs; run --issue
  check "origin-$state-testdata-no-issue" no_writes
  check "origin-$state-testdata-listed" has "## $dev (not due)"
  check "origin-$state-testdata-row" has '| `go.example/reference` | `v1.0.0` | `v1.0.1` |'
  modules; sec_pr $state go go.example/linter | prs; run --issue
  check "origin-$state-tools-no-issue" no_writes
  check "origin-$state-tools-row" has '| `go.example/linter` | `v1.0.0` | `v1.0.1` |'
  for p in shipped both; do
    modules; sec_pr $state go go.example/$p | prs; run --issue
    check "origin-$state-$p-due" in_due "| \`go.example/$p\` |"
  done
done
modules; { sec_pr open npm gone; sec_pr open npm rig; sec_pr open npm shipped; } | prs; run --issue
check origin-npm-not-in-the-tag hasnt '`gone`'
check origin-npm-testdata of "$dev" '`rig`'
check origin-npm-shipped-due in_due '`shipped`'
# In doubt due: another or no kind of package, a title only, a name that only
# begins like one of the tag, a release whose sources are not here.
modules; { pr open "Update a [security]" '| [go.example/unknown](u) | `v1.0.0` → `v1.0.1` |'
  sec_pr open docker go.example/picture; pr open "chore(deps): update module go.example/title to v1.0.1 [security]" ""; } | prs; run --issue
for p in unknown picture title; do check "origin-in-doubt-$p-due" in_due "go.example/$p"; done
modules; sec_pr open go go.example/ship | prs; run --issue
check origin-whole-name hasnt '`go.example/ship`'
modules; echo '[{"tag_name":"v1.8","published_at":"2026-01-10T12:00:00Z"}]' >"$FAKE/releases"
sec_pr open go go.example/elsewhere | prs; run --issue
check origin-no-sources-due has '| `go.example/elsewhere` |'
# The release before counts as well.
modules; echo '[{"tag_name":"v1.7","published_at":"2026-01-10T12:00:00+01:00"},{"tag_name":"v1.6","published_at":"2026-01-01T12:00:00Z"}]' >"$FAKE/releases"
sec_pr open go go.example/shipped | prs; run --issue
check origin-two-releases-due in_due '`go.example/shipped`'

# The scan of the sources says where a package is from; the images stay as they are.
from() { match "$1" fixed CVE-F | jq --arg p "$2" '.artifact.locations = ($p | split(" ") | map({path: .}))'; }
modules; echo '{"matches":[]}' >"$FAKE/grype-image"
{ from go.example/reference /lib/testdata/reference/go.mod; from go.example/linter /tools/go.mod; from go.example/shipped /go.mod
  from go.example/both '/go.mod /lib/testdata/reference/go.mod'; from go.example/near /mytools/go.mod; match nowhere fixed CVE-N; } |
  jq -s '{matches: .}' >"$FAKE/grype"
run --daily
for p in reference linter; do
  check "scan-$p-listed" of "Vulnerabilities of $dev_low" "| \`go.example/$p\` |"
  check "scan-$p-not-due" not in_due "| \`go.example/$p\` |"
done
for p in go.example/shipped go.example/both go.example/near nowhere; do check "scan-$p-due" in_due "| \`$p\` |"; done
modules; from go.example/reference /lib/testdata/reference/go.mod | jq -s '{matches: .}' >"$FAKE/grype-image"; run --daily
check scan-image-stays-due in_due '| `go.example/reference` |'

# By hand, server and repository come from origin: the token never goes to a host from there.
world; git remote add origin https://elsewhere.example/example/demo.git
GITHUB_SERVER_URL='' run
check token-not-to-the-host-of-origin has 'TOKEN is set'
check stops-before-any-request hasnt 'nothing due'
TOKEN='' GITHUB_SERVER_URL='' run
check by-hand-without-token has 'nothing due for v1.4'
git remote set-url origin https://me:hidden-word@elsewhere.example
TOKEN='' GITHUB_SERVER_URL='' run
check unreadable-origin has 'cannot read server and repository from origin'
check no-login-in-the-message hasnt 'hidden-word'

[ "$fails" = 0 ] || { echo "$fails failed"; exit 1; }

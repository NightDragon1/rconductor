#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
# SPDX-License-Identifier: AGPL-3.0-or-later
#
# What is due for the two maintained releases (not main): the newest final release and
# the newest one of the series before it?
#   maintenance-check.sh            report only; reads, changes nothing
#   maintenance-check.sh --daily    every night: vulnerabilities only, in the one issue
#                                   "Maintenance: updates due"
#   maintenance-check.sh --issue    every Friday, after the other weekly jobs: everything
#   maintenance-check.sh close VER  release workflows, after a final release: closes that
#                                   issue and those that the CHANGELOG section names as
#                                   "(fixes #12)", each with a link to the release, and
#                                   deletes the branch maint/VER. NEWEST=false (a release of
#                                   the older series): an open weekly part keeps the issue
#                                   open, it gets the comment only
# Due, a reason for a maintenance release:
#   - vulnerabilities with a fixed version (Grype) in the dependencies of the release tag
#     and in the published images of panel and agent; in the older release only high and critical ones
#   - end of support of the languages and base images of the newest release (endoflife.date)
#   - all other updates of the newest release together, once it is over UPDATE_DAYS old:
#     open and since the release merged Renovate pull requests and newer releases of the
#     tools pinned in the workflows of the tag. Before that they are listed and go along.
# The issue has a daily and a weekly part; the daily run leaves the weekly part as it is.
# A new critical vulnerability and due updates on Friday bring a comment that names the
# owner of the repository. CHECKS ("name=result ...", from the workflow) adds weekly jobs
# that failed; they are no reason for a release, but keep the issue open.
# A release that could not be scanned: exit 1 after the issue is written, no all-clear.
# The last CI and nightly run are reported, not due. Major updates of open pull requests
# and of pinned tools are not due either: a release may leave one out on purpose.
# Nor are digest updates (same version, only a new or first pinned digest) of
# open and merged pull requests. Both are listed beside due updates (fixed
# vulnerabilities stay due, also when the fix is a major or a new digest).
# Listed the same way: updates of npm packages that are only for development,
# with or without a vulnerability (a package that the build bundles belongs in
# dependencies, not in devDependencies; make shipped checks it), and updates that
# Renovate holds back without a pull request: in the waiting time
# (minimumReleaseAge) or awaiting their schedule.
# What only a module below testdata/ or tools/ needs is not shipped: a finding there
# and a security update of Renovate for it are listed as development packages, and a
# security update for a package that no maintained release has is left out. When it
# is not clear where a package is from, it stays due.
# The issue and CI logs are public:
# vulnerabilities without a fix appear only in a local run by hand.
# Needs curl, jq, git with the release tags, and for the scans grype and docker.
# TOKEN (the job token; needed to write) is read from the environment. Server
# and repository come from GITHUB_SERVER_URL and GITHUB_REPOSITORY, by hand
# and without TOKEN also from the remote origin.
set -euo pipefail
title="Maintenance: updates due"
ns=nightdragon1
images="rconductor-panel rconductor-agent"
die() { echo "::error::$*" >&2; exit 1; }
incomplete=0
unscanned=0 # 1: a release was not scanned; the run ends red
missed() { echo "::warning::maintenance check: $*"; incomplete=1; }
no_scan() { missed "$@"; unscanned=1; }

update_days=30 # the monthly net for ordinary updates
mode=${1:-report}
case $mode in
  report | --daily | --issue) ;;
  close) [ $# -eq 2 ] || die "usage: maintenance-check.sh close VERSION" ;;
  *) die "usage: maintenance-check.sh [--daily | --issue | close VERSION]" ;;
esac
server=${GITHUB_SERVER_URL:-} repo=${GITHUB_REPOSITORY:-}
if [ -z "$server" ] || [ -z "$repo" ]; then
  [ -z "${TOKEN:-}" ] || die "TOKEN is set: name its server in GITHUB_SERVER_URL and the repository in GITHUB_REPOSITORY"
  url=$(git remote get-url origin | sed -E 's#^(ssh://)?git@([^:/]+)[:/]#https://\2/#; s#\.git$##')
  [[ "$url" =~ ^(https?://[^/]+)/(.+)$ ]] || die "cannot read server and repository from origin"
  server=${BASH_REMATCH[1]} repo=${BASH_REMATCH[2]}
fi
if [ "$server" = https://github.com ]; then forge=github api=https://api.github.com/repos/$repo
else forge=forgejo api=${server%/}/api/v1/repos/$repo; fi
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
(umask 077; : >"$tmp/auth")
[ -z "${TOKEN:-}" ] || echo "Authorization: token $TOKEN" >"$tmp/auth"

get() { curl -fsS --retry 2 -H @"$tmp/auth" "$api/$1"; }
send() { curl -fsS -X "$1" -H @"$tmp/auth" -H 'Content-Type: application/json' --data-binary @- "$api/$2" >/dev/null; }

# Number of the open issue with this title, empty if there is none.
find_issue() { # title, login of the author (regular expression, default anybody)
  local page=1 list query='issues?state=open&per_page=100'
  # Forgejo only: on GitHub type= selects an issue type and would hide the issue.
  [ $forge = github ] || query='issues?state=open&type=issues&limit=50'
  while :; do
    list=$(get "$query&page=$page") || return 1
    [ "$(jq length <<<"$list")" != 0 ] || return 0
    number=$(jq -r --arg t "$1" --arg by "${2:-}" '[.[] | select(.title == $t and .pull_request == null and
      ((.user.login // "") | test($by))) | .number] | min // empty' <<<"$list")
    if [ -n "$number" ]; then echo "$number"; return 0; fi
    page=$((page + 1))
  done
}
close_issue() { # number, comment
  jq -n --arg b "$2" '{body: $b}' | send POST "issues/$1/comments" &&
    echo '{"state":"closed"}' | send PATCH "issues/$1"
}

mark='<!-- weekly part'

# Every step on its own: one that fails is a warning and does not stop the others.
if [ "$mode" = close ]; then
  ver=$2
  link="[$ver]($server/$repo/releases/tag/v$ver)"
  if ! issue=$(find_issue "$title"); then missed "cannot read the issues"
  elif [ -z "$issue" ]; then echo "no open issue '$title'"
  elif ! body=$(get "issues/$issue" | jq -r '.body // ""'); then missed "cannot read issue $issue"
  elif [ "${NEWEST:-true}" != true ] && grep -qF "$mark: open -->" <<<"$body"; then
    if jq -n --arg b "Released in $link. The rest stays open." '{body: $b}' | send POST "issues/$issue/comments"
    then echo "issue $issue: comment, the weekly part is open"; else missed "no comment on issue $issue"; fi
  elif close_issue "$issue" "Released in $link."; then echo "closed issue $issue"
  else missed "issue $issue not closed"; fi

  section=$(awk -v h="## $ver" '$0 == h { f = 1; next } /^## / { if (f) exit } f' CHANGELOG.md 2>/dev/null) || section=
  while read -r n; do
    if ! state=$(get "issues/$n" | jq -r 'if .pull_request then "pull request" else .state end'); then missed "cannot read issue $n"
    elif [ "$state" != open ]; then echo "issue $n: $state, left as it is"
    elif close_issue "$n" "Fixed in $link."; then echo "closed issue $n"
    else missed "issue $n not closed"; fi
  done < <(grep -oiE '\(fixes #[0-9]+(, #[0-9]+)*\)' <<<"$section" | grep -oE '[0-9]+' | sort -un)

  # Only a branch that holds nothing but the release: its head is the released commit.
  if [[ "$ver" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
    if [ $forge = github ]; then ref=git/ref/heads/maint/$ver del=git/refs/heads/maint/$ver field=.object.sha
    else ref=branches/maint/$ver del=$ref field=.commit.id; fi
    if ! head=$(get "$ref" | jq -er "$field"); then missed "branch maint/$ver not found"
    elif [ "$head" != "$(git rev-parse HEAD)" ]; then missed "branch maint/$ver has other commits than the release, not deleted"
    elif curl -fsS -X DELETE -H @"$tmp/auth" "$api/$del" >/dev/null; then echo "deleted branch maint/$ver"
    else missed "branch maint/$ver not deleted"; fi
  fi
  exit "$incomplete"
fi

# Last final release: published, tag X.Y or X.Y.Z, never -rcN. The pre-release
# flag does not count: every 0.x release carries it.
releases=$(get "releases?per_page=100&limit=50") || die "cannot read the releases"
finals=$(jq -r '.[] | select(.draft | not) | .tag_name' <<<"$releases" |
  grep -E '^v[0-9]+\.[0-9]+(\.[1-9][0-9]*)?$' | sort -V || true)
tag=$(tail -n 1 <<<"$finals")
if [ -z "$tag" ]; then echo "no final release yet, nothing to check"; exit 0; fi
since=$(jq -r --arg t "$tag" '.[] | select(.tag_name == $t) | .published_at // .created_at' <<<"$releases")
echo "last final release: $tag ($since)"
series_of() { grep -oE '^v[0-9]+\.[0-9]+' <<<"$1"; }
older=$(while read -r t; do [ "$(series_of "$t")" = "$(series_of "$tag")" ] || echo "$t"; done <<<"$finals" | tail -n 1)
[ -z "$older" ] || echo "release of the series before: $older"
old_enough=false
if [ $(($(date +%s) - $(date -d "$since" +%s))) -gt $((update_days * 86400)) ]; then old_enough=true; fi
# rows: kind (security, update, major, digest, dev, waiting, scheduled, eol, eolsoon),
# package, current, target. vulns: kind (due, low, dev), package, installed, fixed
# version, release, severity.
rows=$tmp/rows vulns=$tmp/vulns unfixed=$tmp/unfixed dev=$tmp/dev-names held=$tmp/held
: >"$rows"; : >"$vulns"; : >"$unfixed"; : >"$dev"; : >"$held"
major_of() { sed -nE 's/^[v^~>=< ]*([0-9]+)(\.[0-9]+)*([-+].*)?$/\1/p' <<<"$1"; }

# npm packages only for development: every entry of the name in the lock files
# of the tag is marked "dev". In doubt (another lock file or format) none is.
dev_names() { # directory
  local other
  other=$(find "$1" -type f \( -name yarn.lock -o -name pnpm-lock.yaml -o -name 'bun.lock*' -o -name npm-shrinkwrap.json \))
  [ -z "$other" ] || return 0
  find "$1" -type f -name package-lock.json -exec cat {} + | jq -rs '
    if all(.[]; .packages) then
      [.[].packages | to_entries[] | select(.key | contains("node_modules/")) | .value as $v
       | (.key | sub(".*node_modules/"; "")), ($v.name // empty) | {name: ., dev: ($v.dev == true)}]
      | group_by(.name)[] | select(all(.[]; .dev)) | .[0].name
    else empty end' >"$dev" 2>/dev/null || : >"$dev"
}

# Where the maintained releases have a package: shipped, aside (only in modules below
# testdata/ or tools/) or gone. Without all the sources or a known format: shipped.
origin() { # go or npm, package
  local t dir f names found=gone modules=0
  for t in "$tag" $older; do
    dir=$tmp/src-$t
    [ -d "$dir" ] || { echo shipped; return; }
    case $1 in
      go) set -- "$1" "$2" go.mod ;;
      npm)
        [ -z "$(find "$dir" -type f \( -name yarn.lock -o -name pnpm-lock.yaml -o -name 'bun.lock*' -o -name npm-shrinkwrap.json \))" ] ||
          { echo shipped; return; }
        set -- "$1" "$2" package-lock.json ;;
      *) echo shipped; return ;;
    esac
    while IFS= read -r f; do
      if [ "$1" = go ]; then names=$(tr -s ' \t"' '\n' <"$f")
      elif ! names=$(jq -er '.packages | to_entries[] | (.key | sub(".*node_modules/"; "")), (.value.name // empty)' "$f" 2>/dev/null); then
        echo shipped; return
      fi
      case /${f#"$dir"/} in */testdata/* | */tools/*) ;; *) modules=1 ;; esac
      grep -qxF -- "$2" <<<"$names" || continue
      case /${f#"$dir"/} in
        */testdata/* | */tools/*) found=aside ;;
        *) echo shipped; return ;;
      esac
    done < <(find "$dir" -type f -name "$3" -not -path '*/node_modules/*')
  done
  if [ $modules = 1 ]; then echo $found; else echo shipped; fi
}

# Updates that Renovate holds back, from its dashboard issue: kind and title, one
# per line. An entry with a pull request is judged by that pull request.
held_updates() {
  local board
  board=$(find_issue "Dependency Dashboard" '^renovate(\[bot\])?$') || return 0
  [ -n "$board" ] || return 0
  get "issues/$board" | jq -r '.body // ""' | tr -d '\r`' | awk '
    /^## / { kind = $0 == "## Pending Status Checks" ? "waiting" : $0 == "## Awaiting Schedule" ? "scheduled" : ""; next }
    kind != "" && sub(/^ *- \[.\] *<!-- (unpend|unschedule)-branch=[^>]*-->/, "") && !/^\[/ { print kind "\t" $0 }' >"$held" || : >"$held"
}
is_held() { # package, version
  local line
  while IFS= read -r line; do [[ " ${line#*$'\t'} " != *" $1 to v${2#v} "* ]] || return 0; done <"$held"
  return 1
}

# scan TARGET TAG: the findings with a fix go to $vulns, the rest to $unfixed.
# Only a finding in the sources can be a development package, by name or because every
# place it is from is below testdata/ or tools/: what the image holds is shipped.
scan() {
  if ! command -v grype >/dev/null; then no_scan "grype is not installed, $1 not scanned"; return; fi
  # No stderr: a public log gets nothing from the scanner itself.
  if ! grype -q -o json "$1" >"$tmp/scan.json" 2>/dev/null; then no_scan "grype failed on the release $2"; return; fi
  jq -r --arg target "$1" --arg v "${2#v}" --argjson all "$([ "$2" = "$tag" ] && echo true || echo false)" \
    --rawfile dev "$dev" '($dev | split("\n")) as $dev |
    .matches[] | select(.vulnerability.fix.state == "fixed") |
    [if ($target | startswith("dir:")) and
        ((.artifact.type == "npm" and (.artifact.name | IN($dev[]))) or
         ([.artifact.locations[]?.path // ""] | length > 0 and all(.[]; test("(^|/)(testdata|tools)/")))) then "dev"
     elif $all or (.vulnerability.severity | IN("High", "Critical")) then "due" else "low" end,
     .artifact.name, .artifact.version, (.vulnerability.fix.versions | join(" or ")), $v, .vulnerability.severity] | @tsv' \
    "$tmp/scan.json" >>"$vulns"
  jq -r --arg v "${2#v}" '.matches[] | select(.vulnerability.fix.state != "fixed") |
    [$v, .artifact.name, .artifact.version, .vulnerability.id, .vulnerability.severity] | @tsv' "$tmp/scan.json" >>"$unfixed"
}

# scan_release TAG: its sources, and its published images from Docker Hub, else from ghcr.io.
scan_release() {
  local src=$tmp/src-$1 name pulled denied ref out
  if git rev-parse -q --verify "$1^{commit}" >/dev/null; then
    mkdir "$src"
    git archive "$1" | tar -x -C "$src"
    # A link in an old tag could lead the scan out of the extracted tree.
    find "$src" -type l -delete
    dev_names "$src"
    scan "dir:$src" "$1"
  else
    no_scan "tag $1 is not in this clone (git fetch --tags)"
  fi
  for name in $images; do
    pulled='' denied=1
    for ref in "docker.io/$ns/$name:${1#v}" "ghcr.io/$ns/$name:${1#v}"; do
      if out=$(docker pull -q "$ref" 2>&1); then pulled=$ref; break; fi
      grep -qiE 'unauthorized|denied|not found|unknown|no basic auth' <<<"$out" || denied=0
    done
    if [ -n "$pulled" ]; then scan "docker:$pulled" "$1"
    elif [ "$denied" = 1 ]; then missed "image $name of $1 is not readable"
    else missed "cannot pull the image $name of $1"; fi
  done
}

# End of support, from endoflife.date (free, no login). support NAME PRODUCT VERSION:
# VERSION is a number (its longest known prefix counts: 1.27.5 is 1.27) or a code name.
support() {
  local json=$tmp/eol-$2 row
  [ -s "$json" ] || curl -fsS --retry 2 -o "$json" "https://endoflife.date/api/v1/products/$2/" ||
    { missed "endoflife.date does not answer for $2"; return 0; }
  row=$(jq -r --arg v "$3" '[.result.releases[] | select(.name as $n | $v == $n or ($v | startswith($n + ".")) or
      ((.codename // "") | ascii_downcase | split(" ")[0]) == $v)] | max_by(.name | length) // empty |
    [.name, (.isEol | tostring), (.eolFrom // "-")] | @tsv' "$json" 2>/dev/null) || row=
  if [ -z "$row" ]; then echo "end of support not known: $1 $3"; return 0; fi
  local name ended from kind=
  IFS=$'\t' read -r name ended from <<<"$row"
  if [ "$ended" = true ]; then kind=eol
  elif [ "$from" != - ] && [ $(($(date -d "$from" +%s) - $(date +%s))) -lt $((90 * 86400)) ]; then kind=eolsoon; fi
  [ -z "$kind" ] || printf '%s\t%s\t%s\t%s\n' "$kind" "$1" "$name" "$from" >>"$rows"
}
support_of_base() { # image reference of a FROM line
  local ref=${1%%@*} name version part
  if [[ $ref == *'$'* ]] || [ "$ref" = scratch ]; then return 0; fi
  name=${ref##*/} version=
  if [[ $name == *:* ]]; then version=${name#*:} name=${name%%:*}; fi
  case $name in
    golang) support Go go "${version%%-*}" ;;
    node) support Node.js nodejs "${version%%-*}" ;;
    postgres) support PostgreSQL postgresql "${version%%-*}" ;;
    python | php | ruby | nginx | redis | mariadb | mysql | debian | ubuntu) support "$name" "$name" "${version%%-*}" ;;
    alpine) support Alpine alpine-linux "$version" ;;
    *-debian[0-9]*) support Debian debian "${name##*-debian}" ;;   # distroless
    *) echo "end of support not known: ${ref}" ;;
  esac
  # The system below a language image: -trixie, -slim-bookworm, -alpine3.22.
  for part in ${version//-/ }; do
    case $part in
      alpine[0-9]*) support Alpine alpine-linux "${part#alpine}" ;;
      bullseye | bookworm | trixie | forky) [ "$name" = debian ] || support Debian debian "$part" ;;
    esac
  done
}
support_check() { # directory
  local f stages line go
  while IFS= read -r f; do
    stages=' '
    while read -r line; do
      # shellcheck disable=SC2086 # the words of the line
      set -- $line
      shift; while [[ ${1:-} == --* ]]; do shift; done
      [ -n "${1:-}" ] || continue
      [[ $stages == *" ${1,,} "* ]] || support_of_base "$1"
      if [ "${2:-}" = AS ] || [ "${2:-}" = as ]; then stages="$stages${3,,} "; fi
    done < <(grep -iE '^FROM[[:space:]]' "$f")
  done < <(find "$1" -type f -iname 'Dockerfile*' -not -name '*.sh' -not -path '*/node_modules/*')
  while IFS= read -r f; do
    go=$(sed -nE 's/^toolchain go([0-9.]+).*/\1/p; s/^go ([0-9.]+).*/\1/p' "$f" | sort -V | tail -n 1)
    [ -z "$go" ] || support Go go "$go"
  done < <(find "$1" -type f -name go.mod -not -path '*/testdata/*')
}

[ -z "$older" ] || scan_release "$older"
: >"$dev"
scan_release "$tag"
src=$tmp/src-$tag

if [ "$mode" != --daily ]; then # up to "fi # not --daily"
held_updates
sed 's/$/\t-\t-/' "$held" >>"$rows"
if [ -d "$src" ]; then
  support_check "$src"
  # Tools pinned in the workflows of the release tag (comments for Renovate).
  for f in "$src"/.github/workflows/*.yml "$src"/.forgejo/workflows/*.yml; do
    [ -f "$f" ] || continue
    awk '/# renovate: datasource=github-release/ { sub(/.*depName=/, ""); dep = $1; next }
      dep != "" && $1 == "VERSION:" { print dep, $2; dep = "" }' "$f"
  done | sort -u >"$tmp/pins"
  while read -r dep current; do
    latest=$(curl -fsSI "https://github.com/$dep/releases/latest" | tr -d '\r' |
      sed -n 's#^[Ll]ocation:.*/releases/tag/##p') || latest=
    if [ -z "$latest" ]; then missed "no latest release of $dep"; continue; fi
    if [ "$latest" != "$current" ] && [ "$(printf '%s\n' "$current" "$latest" | sort -V | tail -n 1)" = "$latest" ]; then
      ! is_held "$dep" "$latest" || continue   # already listed as held back
      kind=update
      [ "$(major_of "$current")" = "$(major_of "$latest")" ] || kind=major
      printf '%s\t%s\t%s\t%s\n' "$kind" "$dep" "$current" "$latest" >>"$rows"
    fi
  done <"$tmp/pins"
fi

# Renovate pull requests: open, or merged since the release.
: >"$tmp/pr-rows"
page=1
while :; do
  if ! prs=$(get "pulls?state=all&per_page=100&limit=50&page=$page"); then missed "cannot read the pull requests"; break; fi
  [ "$(jq length <<<"$prs")" != 0 ] || break
  # One line per row "| name ... | `old` -> `new` |" of the Renovate table, else the
  # title. Digest: the table says so; without that column both sides are digests,
  # without a table the title ends in one. Open and major (another first number,
  # or without a table a title such as "... to v5" or "... (major)"): marked major.
  # Development package: a row about npm (type or link) with a name from $dev.
  jq -r --arg since "$since" --rawfile dev "$dev" '($dev | split("\n")) as $dev |
    def first: (capture("^[v^~>=< ]*(?<n>[0-9]+)(\\.[0-9]+)*([-+].*)?$") | .n) // null;
    def hex: test("^([0-9a-f]{7}|[0-9a-f]{40}|(sha256:)?[0-9a-f]{64})$");
    def when: sub("\\.[0-9]+"; "") |
      capture("^(?<t>[^Z+]{19})(Z|(?<s>[+-])(?<h>[0-9]{2}):(?<m>[0-9]{2}))$") |
      (.t + "Z" | fromdateiso8601) -
      (if .s then ((.h | tonumber) * 3600 + (.m | tonumber) * 60) * (if .s == "+" then 1 else -1 end) else 0 end);
    .[] | select((.head.ref | startswith("renovate/")) or ((.head.label // "") | test("(^|:)renovate/")) or
                 any(.labels[]?; .name == "dependencies"))
    | select(.state == "open" or (.merged_at != null and (.merged_at | when) > ($since | when)))
    | . as $pr | (.title | test("\\[security\\]")) as $security
    | [(.body // "") | split("\n")[]
       | . as $line
       | capture("^\\| *\\[?(?<p>[^]|( ]+).*(->|→) *`(?<b>[^`]+)`")
       | .a = (($line | capture("`(?<a>[^`]+)` *(->|→)") | .a) // "-")
       | .from = ($line | if test("/(age|confidence|diffs)/go/") then "go"
                          elif test("/(age|confidence|diffs)/npm/") then "npm" else "-" end)
       | .dev = (($line | test("/npm/|\\| *devDependencies *\\|")) and (.p | IN($dev[])))
       | .digest = (($line | test("\\| *(digest|pinDigest) *\\|")) or
                    (.b | hex) and (($line | test("\\| *pin *\\|")) or (.a | hex)))] as $rows
    | if ($rows | length) > 0
      then $rows[] | [if .dev then "dev"
                      elif .digest then "digest"
                      elif (.a | first) as $a | (.b | first) as $b | $a != null and $b != null and $a != $b then "major"
                      elif $security then "security"
                      else "update" end, .p, .a, .b, .from]
      else [if $pr.title | test("( digest to [0-9a-f]+| to [0-9a-f]{7})( \\[security\\])?$") then "digest"
            elif $pr.title | test("\\(major\\)| to v?[0-9]+( \\[security\\])?$") then "major"
            elif $security then "security"
            else "update" end, $pr.title, "-", "-", "-"] end
    | .[0] = (if .[0] == "major" and $pr.state != "open" then "update" else .[0] end)
    | @tsv' <<<"$prs" >>"$tmp/pr-rows"
  page=$((page + 1))
done
while IFS=$'\t' read -r kind name current target from; do
  if [ "$kind" = security ]; then
    case $(origin "$from" "$name") in aside) kind=dev ;; gone) continue ;; esac
  fi
  printf '%s\t%s\t%s\t%s\n' "$kind" "$name" "$current" "$target" >>"$rows"
done <"$tmp/pr-rows"

# Last run of CI (push) and nightly: reported only.
# Forgejo lists a scheduled run with event=push, so its nightly is not filtered.
for wf in ci nightly; do
  event=push; [ $wf = ci ] || event=schedule
  if [ $forge = github ]; then q="actions/workflows/$wf.yml/runs?event=$event&per_page=1"
  elif [ $wf = ci ]; then q="actions/runs?workflow_id=$wf.yml&event=$event&limit=1"
  else q="actions/runs?workflow_id=$wf.yml&limit=1"; fi
  if run=$(get "$q"); then
    echo "last $wf run: $(jq -r '.workflow_runs[0] | if . == null then "none" else "\(.conclusion // .status) \(.html_url)" end' <<<"$run")"
  else
    echo "last $wf run: not readable"
  fi
done

fi # not --daily

# table KIND [HEAD]: its rows, empty without any.
# Backticks: package names such as @scope/name must not mention anybody.
table() {
  sort -u "$rows" | awk -F'\t' -v kind="$1" -v head="${2:-Package | Current | Target}" '$1 != kind { next }
    !n++ { print "| " head " |\n|---|---|---|" }
    { gsub(/[|`]/, " "); printf "| `%s` | `%s` | `%s` |\n", $2, $3, $4 }'
}
vuln_table() { # KIND
  sort -u "$vulns" | awk -F'\t' -v kind="$1" '$1 != kind { next }
    !n++ { print "| Package | Current | Target | Release | Severity |\n|---|---|---|---|---|" }
    { gsub(/[|`]/, " "); printf "| `%s` | `%s` | `%s` | %s | %s |\n", $2, $3, $4, $5, $6 }'
}
text=
part() { # HEADING TEXT: adds a section, nothing without text
  if [ -n "$2" ]; then text="$text## $1"$'\n\n'"$2"$'\n\n'; fi
}

part "Vulnerabilities with a fix" "$(vuln_table due)"
daily_due=${text:+true}
part "Vulnerabilities below high in ${older#v} (not due)" "$(vuln_table low)"
part "Vulnerabilities of development packages (not due)" "$(vuln_table dev)"
daily=$text

text=
part "End of support" "$(table eol "Part | Version | Supported until")"
part "Security updates of Renovate" "$(table security)"
[ "$old_enough" = false ] || part "Updates, $tag is over $update_days days old" "$(table update)"
weekly_due=${text:+true}
failed=
for c in ${CHECKS:-}; do
  case ${c#*=} in success | skipped) ;; *) failed="$failed- ${c%%=*}: ${c#*=}"$'\n' ;; esac
done
part "Weekly checks that failed (no release needed)" "$failed${failed:+${RUN_URL:-}}"
weekly_open=${text:+true}
part "End of support within 90 days (not due)" "$(table eolsoon "Part | Version | Supported until")"
[ "$old_enough" = true ] || part "Updates that go along with the next release (not due)" "$(table update)"
while IFS='|' read -r kind heading; do
  part "$heading (not due)" "$(table "$kind")"
done <<'KINDS'
major|Major updates
digest|Digest updates
dev|Development packages
waiting|Updates in the waiting time of Renovate
scheduled|Updates awaiting their schedule in Renovate
KINDS
weekly=$text

if [ -n "$daily_due$weekly_due" ]; then echo "due"
elif [ "$unscanned" = 1 ]; then echo "::error::maintenance check: a release was not scanned (warning above)"
elif [ "$mode" = --daily ]; then echo "no vulnerability due for $tag${older:+ and $older}"
else echo "nothing due for $tag"; fi
printf '\n%s%s' "$daily" "$weekly"
# Only for a person at a terminal, never in a public log or the issue.
if [ "$mode" = report ] && [ -z "${CI:-}${GITHUB_ACTIONS:-}" ] && [ -s "$unfixed" ]; then
  echo; echo "Vulnerabilities without a fix (shown only here):"
  sort -u "$unfixed"
fi

[ "$mode" != report ] || exit "$unscanned"
[ -n "${TOKEN:-}" ] || die "TOKEN is not set"
issue=$(find_issue "$title") || die "cannot read the issues"
old=
[ -z "$issue" ] || old=$(get "issues/$issue" | jq -r '.body // ""' | tr -d '\r') || die "cannot read the issue"
if [ "$mode" = --daily ]; then
  weekly=$(awk -v m="$mark" 'on; index($0, m) == 1 { on = 1 }' <<<"$old")
  weekly=${weekly:+$weekly$'\n'}
  if grep -qF "$mark: open -->" <<<"$old"; then weekly_open=true; fi
fi
if [ -n "$daily_due$weekly_open" ]; then
  body="What is due for the maintained releases ${tag#v}${older:+ and ${older#v}}. Details: run \`scripts/maintenance-check.sh\` locally.

$daily$mark: ${weekly_open:+open} -->
$weekly"
  if [ "$incomplete" = 1 ] && ! grep -qF 'could not be read' <<<"$weekly"; then
    body="${body%$'\n'}
Some sources could not be read, the list may be incomplete."
  fi
  while [[ $body == *$'\n' ]]; do body=${body%$'\n'}; done
  # Who is told: a comment reaches the owner by mail, a changed text does not.
  owner=${repo%%/*} news=
  while IFS= read -r line; do
    grep -qxF -- "$line" <<<"$old" || news="$news$line"$'\n'
  done < <(vuln_table due | grep '| Critical |$' || true)
  if [ -n "$news" ]; then
    news="@$owner critical vulnerability with a fix:"$'\n\n'"| Package | Current | Target | Release | Severity |"$'\n'"|---|---|---|---|---|"$'\n'"$news"
  elif [ "$mode" = --issue ] && [ "$old" != "$body" ]; then
    news="@$owner the weekly check is done: a check failed, no release needed."
    [ -z "$daily_due$weekly_due" ] || news="@$owner the weekly check is done: a maintenance release is due."
  fi
  if [ -z "$issue" ]; then
    issue=$(jq -n --arg t "$title" --arg b "$body" '{title: $t, body: $b}' |
      curl -fsS -X POST -H @"$tmp/auth" -H 'Content-Type: application/json' --data-binary @- "$api/issues" | jq -r '.number // empty')
    echo "issue opened"
  elif [ "$old" != "$body" ]; then
    jq -n --arg b "$body" '{body: $b}' | send PATCH "issues/$issue"
    echo "issue $issue updated"
  fi
  if [ -n "$news" ] && [ -n "$issue" ]; then jq -n --arg b "$news" '{body: $b}' | send POST "issues/$issue/comments"; fi
elif [ -n "$issue" ] && [ "$incomplete" = 0 ]; then
  close_issue "$issue" "Nothing due for $tag${older:+ and $older}."
  echo "issue $issue closed"
fi
exit "$unscanned"

#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
# SPDX-License-Identifier: AGPL-3.0-or-later
#
# What is due for the last final release (not main)?
#   maintenance-check.sh            report only; reads, changes nothing
#   maintenance-check.sh --issue    nightly: also keeps the one issue
#                                   "Maintenance: updates due" up to date
#   maintenance-check.sh close VER  release workflows: closes that issue
# Due: dependencies of the release tag and of the published images of panel and
# agent with a fixed version (Grype), open and since the release merged Renovate pull requests,
# and newer releases of the tools pinned in the workflows of the tag. The last
# CI and nightly run are reported, not due. Major updates of open pull requests
# and of pinned tools are not due either: a release may leave one out on purpose.
# Nor are digest updates (same version, only a new or first pinned digest) of
# open and merged pull requests. Both are listed beside due updates (fixed
# vulnerabilities stay due, also when the fix is a major or a new digest).
# Listed the same way: updates of npm packages that are only for development,
# with or without a vulnerability (a package that the build bundles belongs in
# dependencies, not in devDependencies; make shipped checks it), and updates that
# Renovate holds back without a pull request: in the waiting time
# (minimumReleaseAge) or awaiting their schedule.
# The issue and CI logs are public:
# vulnerabilities without a fix appear only in a local run by hand.
# Needs curl, jq, git with the release tags, and for the scans grype and docker.
# TOKEN (the job token; needed to write) is read from the environment. Server
# and repository come from GITHUB_SERVER_URL and GITHUB_REPOSITORY, by hand
# from the remote origin.
set -euo pipefail
title="Maintenance: updates due"
ns=nightdragon1
images="rconductor-panel rconductor-agent"
die() { echo "::error::$*" >&2; exit 1; }
incomplete=0
missed() { echo "::warning::maintenance check: $*"; incomplete=1; }

mode=${1:-report}
case $mode in
  report | --issue) ;;
  close) [ $# -eq 2 ] || die "usage: maintenance-check.sh close VERSION" ;;
  *) die "usage: maintenance-check.sh [--issue | close VERSION]" ;;
esac
server=${GITHUB_SERVER_URL:-} repo=${GITHUB_REPOSITORY:-}
if [ -z "$server" ] || [ -z "$repo" ]; then
  url=$(git remote get-url origin | sed -E 's#^(ssh://)?git@([^:/]+)[:/]#https://\2/#; s#\.git$##')
  [[ "$url" =~ ^(https?://[^/]+)/(.+)$ ]] || die "cannot read server and repository from origin: $url"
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
  jq -n --arg b "$2" '{body: $b}' | send POST "issues/$1/comments"
  echo '{"state":"closed"}' | send PATCH "issues/$1"
}

if [ "$mode" = close ]; then
  issue=$(find_issue "$title") || die "cannot read the issues"
  if [ -z "$issue" ]; then echo "no open issue '$title'"; exit 0; fi
  close_issue "$issue" "Released $2."
  echo "closed issue $issue"
  exit 0
fi

# Last final release: published, tag X.Y or X.Y.Z, never -rcN. The pre-release
# flag does not count: every 0.x release carries it.
releases=$(get "releases?per_page=100&limit=50") || die "cannot read the releases"
tag=$(jq -r '.[] | select(.draft | not) | .tag_name' <<<"$releases" |
  grep -E '^v[0-9]+\.[0-9]+(\.[1-9][0-9]*)?$' | sort -V | tail -n 1 || true)
if [ -z "$tag" ]; then echo "no final release yet, nothing to check"; exit 0; fi
since=$(jq -r --arg t "$tag" '.[] | select(.tag_name == $t) | .published_at // .created_at' <<<"$releases")
echo "last final release: $tag ($since)"
# rows: kind (due, major, digest, dev, waiting, scheduled), package, current, target.
rows=$tmp/rows unfixed=$tmp/unfixed dev=$tmp/dev-names held=$tmp/held
: >"$rows"; : >"$unfixed"; : >"$dev"; : >"$held"
major_of() { sed -nE 's/^[v^~>=< ]*([0-9]+)(\.[0-9]+)*([-+].*)?$/\1/p' <<<"$1"; }

# npm packages only for development: every entry of the name in the lock files
# of the tag is marked "dev". In doubt (another lock file or format) none is.
dev_names() {
  local other
  other=$(find "$tmp/src" -type f \( -name yarn.lock -o -name pnpm-lock.yaml -o -name 'bun.lock*' -o -name npm-shrinkwrap.json \))
  [ -z "$other" ] || return 0
  find "$tmp/src" -type f -name package-lock.json -exec cat {} + | jq -rs '
    if all(.[]; .packages) then
      [.[].packages | to_entries[] | select(.key | contains("node_modules/")) | .value as $v
       | (.key | sub(".*node_modules/"; "")), ($v.name // empty) | {name: ., dev: ($v.dev == true)}]
      | group_by(.name)[] | select(all(.[]; .dev)) | .[0].name
    else empty end' >"$dev" 2>/dev/null || : >"$dev"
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

# scan TARGET: package, installed, fixed version; the rest goes to $unfixed.
# Only a finding in the sources can be a development package: what the image
# holds is shipped.
scan() {
  if ! command -v grype >/dev/null; then missed "grype is not installed, $1 not scanned"; return; fi
  # No stderr: a public log gets nothing from the scanner itself.
  if ! grype -q -o json "$1" >"$tmp/scan.json" 2>/dev/null; then missed "grype failed on $1"; return; fi
  jq -r --arg target "$1" --rawfile dev "$dev" '($dev | split("\n")) as $dev |
    .matches[] | select(.vulnerability.fix.state == "fixed") |
    [if ($target | startswith("dir:")) and .artifact.type == "npm" and (.artifact.name | IN($dev[])) then "dev" else "due" end,
     .artifact.name, .artifact.version, (.vulnerability.fix.versions | join(" or "))] | @tsv' "$tmp/scan.json" >>"$rows"
  jq -r '.matches[] | select(.vulnerability.fix.state != "fixed") |
    [.artifact.name, .artifact.version, .vulnerability.id, .vulnerability.severity] | @tsv' "$tmp/scan.json" >>"$unfixed"
}

held_updates
sed 's/$/\t-\t-/' "$held" >>"$rows"
if git rev-parse -q --verify "$tag^{commit}" >/dev/null; then
  mkdir "$tmp/src"
  git archive "$tag" | tar -x -C "$tmp/src"
  # A link in an old tag could lead the scan out of the extracted tree.
  find "$tmp/src" -type l -delete
  dev_names
  scan "dir:$tmp/src"
  # Tools pinned in the workflows of the release tag (comments for Renovate).
  for f in "$tmp"/src/.github/workflows/*.yml "$tmp"/src/.forgejo/workflows/*.yml; do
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
      kind=due
      [ "$(major_of "$current")" = "$(major_of "$latest")" ] || kind=major
      printf '%s\t%s\t%s\t%s\n' "$kind" "$dep" "$current" "$latest" >>"$rows"
    fi
  done <"$tmp/pins"
else
  missed "tag $tag is not in this clone (git fetch --tags)"
fi

# Published images of the release: Docker Hub, else ghcr.io.
for name in $images; do
  pulled='' denied=1
  for ref in "docker.io/$ns/$name:${tag#v}" "ghcr.io/$ns/$name:${tag#v}"; do
    if out=$(docker pull -q "$ref" 2>&1); then pulled=$ref; break; fi
    grep -qiE 'unauthorized|denied|not found|unknown|no basic auth' <<<"$out" || denied=0
  done
  if [ -n "$pulled" ]; then scan "docker:$pulled"
  elif [ "$denied" = 1 ]; then missed "image $name of $tag is not readable"
  else missed "cannot pull the image $name of $tag"; fi
done

# Renovate pull requests: open, or merged since the release.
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
    | . as $pr
    | [(.body // "") | split("\n")[]
       | . as $line
       | capture("^\\| *\\[?(?<p>[^]|( ]+).*(->|→) *`(?<b>[^`]+)`")
       | .a = (($line | capture("`(?<a>[^`]+)` *(->|→)") | .a) // "-")
       | .dev = (($line | test("/npm/|\\| *devDependencies *\\|")) and (.p | IN($dev[])))
       | .digest = (($line | test("\\| *(digest|pinDigest) *\\|")) or
                    (.b | hex) and (($line | test("\\| *pin *\\|")) or (.a | hex)))] as $rows
    | if ($rows | length) > 0
      then $rows[] | [if .dev then "dev"
                      elif .digest then "digest"
                      elif (.a | first) as $a | (.b | first) as $b | $a != null and $b != null and $a != $b then "major"
                      else "due" end, .p, .a, .b]
      else [if $pr.title | test("( digest to [0-9a-f]+| to [0-9a-f]{7})( \\[security\\])?$") then "digest"
            elif $pr.title | test("\\(major\\)| to v?[0-9]+( \\[security\\])?$") then "major"
            else "due" end, $pr.title, "-", "-"] end
    | .[0] = (if .[0] == "major" and $pr.state != "open" then "due" else .[0] end)
    | @tsv' <<<"$prs" >>"$rows"
  page=$((page + 1))
done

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

# table KIND: its rows, empty without any.
# Backticks: package names such as @scope/name must not mention anybody.
table() {
  sort -u "$rows" | awk -F'\t' -v kind="$1" '$1 != kind { next }
    !n++ { print "| Package | Current | Target |\n|---|---|---|" }
    { gsub(/[|`]/, " "); printf "| `%s` | `%s` | `%s` |\n", $2, $3, $4 }'
}
updates=$(table due)
others=
while IFS='|' read -r kind heading; do
  list=$(table "$kind")
  [ -z "$list" ] || others=$others${others:+$'\n\n'}"## $heading (not due)"$'\n\n'$list
done <<'KINDS'
major|Major updates
digest|Digest updates
dev|Development packages
waiting|Updates in the waiting time of Renovate
scheduled|Updates awaiting their schedule in Renovate
KINDS
if [ -n "$updates" ]; then
  body="Updates due for the last final release $tag.

$updates${others:+

$others}

Details: run \`scripts/maintenance-check.sh\` locally."
  [ "$incomplete" = 0 ] || body="$body
Some sources could not be read, the list may be incomplete."
  echo "$body"
else
  body=
  echo "nothing due for $tag"
  [ -z "$others" ] || printf '\n%s\n' "$others"
fi
# Only for a person at a terminal, never in a public log or the issue.
if [ "$mode" = report ] && [ -z "${CI:-}${GITHUB_ACTIONS:-}" ] && [ -s "$unfixed" ]; then
  echo; echo "Vulnerabilities without a fix (shown only here):"
  sort -u "$unfixed"
fi

[ "$mode" = --issue ] || exit 0
[ -n "${TOKEN:-}" ] || die "TOKEN is not set"
issue=$(find_issue "$title") || die "cannot read the issues"
if [ -n "$body" ]; then
  if [ -z "$issue" ]; then
    jq -n --arg t "$title" --arg b "$body" '{title: $t, body: $b}' | send POST issues
    echo "issue opened"
  elif [ "$(get "issues/$issue" | jq -r .body)" != "$body" ]; then
    jq -n --arg b "$body" '{body: $b}' | send PATCH "issues/$issue"
    echo "issue $issue updated"
  fi
elif [ -n "$issue" ] && [ "$incomplete" = 0 ]; then
  close_issue "$issue" "Nothing due for $tag."
  echo "issue $issue closed"
fi

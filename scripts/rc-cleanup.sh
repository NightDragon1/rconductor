#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
# SPDX-License-Identifier: AGPL-3.0-or-later
#
# Removes the release candidates of this project whose version is final, and on ghcr.io
# the orphans, parts that no tagged image needs:
#   rc-cleanup.sh list|delete        (list changes nothing)
# Called by the workflow rc-cleanup.yml on GitHub and Forgejo.
# Rule: X.Y-rcN goes only if the release vX.Y exists with its files (a release without
# them is still running or broke off; without an image the signature, uploaded last), and an image X.Y-rcN only if the
# image X.Y exists in the same repository too. 1.5-rc1 stays while there is no 1.5.
# Deleted are the release vX.Y-rcN with its files and the image tags X.Y-rcN; with an
# image its signature tags (sha256-<digest>) and on ghcr.io its untagged parts, only if
# no image that stays refers to them. Git tags stay, and so do drafts, final versions,
# moving tags, and an RC tag on the same image as a tag that stays.
# Orphans on ghcr.io: untagged versions and signature tags that no tagged image reaches
# and that are attached to none (subject), last changed over a day ago; a release pushes its images untagged first. Docker Hub
# does not list untagged parts.
# A registry that cannot be read completely is left out; exit 1.
# Environment:
#   API, TOKEN, GITHUB_REPOSITORY  API of the forge, token of the job, owner/name
#   IMAGES     image names, separated by spaces; none if .image is none
#   GHCR       true: ghcr.io/<owner>/<image>, login with TOKEN
#   HUB_NS     set: docker.io/<HUB_NS>/<image>, login HUB_USER and HUB_TOKEN
#              (Docker Hub token with Read, Write, Delete)
#   On ghcr.io the repository needs the role Admin on each package to delete
#   (package settings, Manage Actions access).
#   REGISTRY   set: https://<REGISTRY>/<owner>/<image>, login REGISTRY_USER and
#              REGISTRY_PASSWORD (an account that may pull and delete)
# Tests: rc-cleanup-test.sh; the *_URL variables below exist only for it.
# list works without the logins of public registries. Its space the local registry
# frees only with a garbage collection on its host.
set -euo pipefail

mode=${1:-}
[ $# -eq 1 ] && [[ $mode =~ ^(list|delete)$ ]] || { echo "usage: rc-cleanup.sh list|delete" >&2; exit 2; }
: "${API:?}" "${TOKEN:?}" "${GITHUB_REPOSITORY:?}"
owner=${GITHUB_REPOSITORY%%/*}
hub_api=${HUB_API_URL:-https://hub.docker.com}
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
problems=0
items=() # "target<TAB>repository<TAB>name<TAB>id"
kept=()
problem() { echo "::error::$*"; problems=$((problems + 1)); }
add() { items+=("$1"$'\t'"$2"$'\t'"$3"$'\t'"$4"); }

rcs() { # done|open: names on stdin; prints the RCs whose final version is (not) among them
  awk -v want="$1" '
    { name[NR] = $0; have[$0] }
    END {
      for (i = 1; i <= NR; i++) {
        if (name[i] !~ /^v?[0-9]+\.[0-9]+-rc[0-9]+$/) continue
        base = name[i]; sub(/-rc[0-9]+$/, "", base)
        if ((base in have) == (want == "done")) print name[i]
      }
    }'
}

# --- HTTP: the login is a curl config on a pipe, never an argument ---

cfg=
code=
accept='application/vnd.oci.image.index.v1+json, application/vnd.docker.distribution.manifest.list.v2+json, application/vnd.oci.image.manifest.v1+json, application/vnd.docker.distribution.manifest.v2+json, application/json'
quoted() { local s=${1//\\/\\\\}; printf '"%s"' "${s//\"/\\\"}"; }
bearer() { printf 'header = %s' "$(quoted "Authorization: Bearer $1")"; }
http() { # method url [json]: sets code; $work/body, $work/head
  local -a how=(-X "$1")
  if [ "$1" = HEAD ]; then how=(-I); fi
  case $1 in GET | HEAD) how+=(--retry 2 --retry-delay 1) ;; esac
  if [ $# -ge 3 ]; then how+=(-H 'Content-Type: application/json' --data-binary @-); fi
  : >"$work/body"
  : >"$work/head"
  code=$(printf '%s' "${3:-}" | curl -sS --max-time 60 "${how[@]}" -K <(printf '%s\n' "$cfg") -H "Accept: $accept" \
    -D "$work/head" -o "$work/body" -w '%{http_code}' "$2") || code=000
}
header() { tr -d '\r' <"$work/head" | awk -v h="$1" 'tolower($1) == h ":" { sub(/^[^:]*: */, ""); v = $0 } END { print v }'; }

forge_list() { # path jq-filter: every page (Forgejo: limit, GitHub: per_page)
  local p=1
  cfg="header = $(quoted "Authorization: token $TOKEN")"
  while :; do
    http GET "$API$1?per_page=50&limit=50&page=$p"
    [ "$code" = 200 ] || return 1
    jq -e 'length > 0' "$work/body" >/dev/null || return 0
    jq -r "$2" "$work/body" || return 1
    p=$((p + 1))
  done
}

# --- Registries (OCI distribution API) ---

login() { # target scope: sets cfg to a token for this scope, from the token service the registry names
  local auth realm service user='' pw=''
  case $target in
    ghcr) user=$owner pw=$TOKEN ;;
    dockerhub) user=${HUB_USER:-} pw=${HUB_TOKEN:-} ;;
    registry) user=${REGISTRY_USER:-} pw=${REGISTRY_PASSWORD:-} ;;
  esac
  cfg=
  http GET "$base/v2/"
  if [ "$code" = 200 ]; then return 0; fi # no login needed
  auth=$(header www-authenticate)
  realm=$(sed -nE 's/.*realm="([^"]+)".*/\1/p' <<<"$auth")
  service=$(sed -nE 's/.*service="([^"]+)".*/\1/p' <<<"$auth" | jq -sRr 'rtrimstr("\n") | @uri')
  [ "$code" = 401 ] && [ -n "$realm" ] || return 1
  # Never send a login without TLS (http only in the test, on this machine).
  [[ $realm =~ ^(https://|http://127\.0\.0\.1[:/]) ]] || return 1
  if [ -n "$pw" ]; then cfg="user = $(quoted "$user:$pw")"; fi
  http GET "$realm?service=$service&scope=repository:$repo:$1"
  [ "$code" = 200 ] || return 1
  auth=$(jq -er '.token // .access_token' "$work/body") || return 1
  cfg=$(bearer "$auth")
}
tag_list() { # every page, following Link: rel="next" on the same registry only
  local next="/v2/$repo/tags/list?n=1000"
  while [ -n "$next" ]; do
    http GET "$base$next"
    [ "$code" = 200 ] || return 1
    jq -r '.tags[]?' "$work/body" || return 1
    next=$(header link | sed -nE 's/^<([^>]+)>.*rel="?next"?.*$/\1/p')
    next=${next#"$base"}
    [ -z "$next" ] || [[ $next == /* ]] || return 1
  done
}
digest_of() { # tag
  http HEAD "$base/v2/$repo/manifests/$1"
  [ "$code" = 200 ] || return 1
  header docker-content-digest | grep -xE 'sha256:[0-9a-f]{64}'
}
children() { # tag or digest: the manifests an index lists; nothing for a single image
  http GET "$base/v2/$repo/manifests/$1"
  [ "$code" = 200 ] || return 1
  jq -r '.manifests[]?.digest' "$work/body"
}
sig_tags='^sha256-[0-9a-f]{64}'
closure() { # digests on stdin: all they need: platforms, signatures, and what these need in turn
  local d t c
  local -a todo
  local -A seen=()
  mapfile -t todo
  while [ "${#todo[@]}" -gt 0 ]; do
    d=${todo[-1]}
    unset 'todo[-1]'
    if [ -n "${seen[$d]:-}" ]; then continue; fi
    seen[$d]=1
    echo "$d"
    c=$(children "$d") || return 1
    for t in $c; do todo+=("$t"); done
    while read -r t; do
      c=$(digest_of "$t") || return 1
      todo+=("$c")
    done < <(grep -E "^sha256-${d#sha256:}(\.[a-z]+)?\$" "$work/tags" || true)
  done
}

scan() { # target base repo: adds what goes; 1 if anything is unreadable
  local target=$1 base=$2 repo=$3 t d id age tags open n
  login pull || return 1
  tag_list >"$work/tags" || return 1
  open=$(rcs open <"$work/tags" | paste -sd ' ')
  if [ -n "$open" ]; then kept+=("$target $repo: $open (no image of the final version)"); fi
  : >"$work/rc"
  while read -r t; do
    if grep -qxF "v${t%-rc*}" "$work/final"; then echo "$t" >>"$work/rc"; else kept+=("$target $repo: $t (no release v${t%-rc*} with files)"); fi
  done < <(rcs "done" <"$work/tags")
  [ -s "$work/rc" ] || [ "$target" = ghcr ] || return 0

  # Every tag that stays, with its digest. Signature tags belong to an image: closure.
  : >"$work/stay"
  while read -r t; do
    d=$(digest_of "$t") || return 1
    echo "$d $t" >>"$work/stay"
  done < <(grep -vxFf "$work/rc" "$work/tags" | grep -vE "$sig_tags" || true)
  : >"$work/go"
  while read -r t; do
    d=$(digest_of "$t") || return 1
    if grep -q "^$d " "$work/stay"; then
      kept+=("$target $repo: $t (same image as $(awk -v d="$d" '$1 == d && !n++ { print $2 }' "$work/stay"))")
    else
      echo "$d $t" >>"$work/go"
    fi
  done <"$work/rc"
  [ -s "$work/go" ] || [ "$target" = ghcr ] || return 0
  cut -d' ' -f2 "$work/go" >"$work/gotags"

  # What only the RCs refer to; needed only where parts would be left behind.
  if [ "$target" = ghcr ] || grep -qE "$sig_tags" "$work/tags"; then
    cut -d' ' -f1 "$work/stay" | sort -u | closure >"$work/a" || return 1
    cut -d' ' -f1 "$work/go" | sort -u | closure >"$work/b" || return 1
    sort -u "$work/a" >"$work/stay.all"
    sort -u "$work/b" | comm -23 - "$work/stay.all" >"$work/only"
    while read -r t; do
      if grep -qx "sha256:${t:7:64}" "$work/only"; then echo "$t" >>"$work/gotags"; fi
    done < <(grep -E "$sig_tags" "$work/tags" || true)
  fi

  case $target in
    dockerhub)
      while read -r t; do add dockerhub "$repo" "$t" "$t"; done <"$work/gotags" ;;
    registry) # deletes by digest, so all tags of one digest in one step
      while read -r t; do
        d=$(digest_of "$t") || return 1
        echo "$d $t"
      done <"$work/gotags" >"$work/reg"
      while read -r d; do
        add registry "$repo" "$(awk -v d="$d" '$1 == d { print $2 }' "$work/reg" | paste -sd ' ')" "$d"
      done < <(awk '!seen[$1]++ { print $1 }' "$work/reg") ;;
    ghcr) # a version is one digest with all its tags: it goes only if every tag goes
      forge_list "/users/$owner/packages/container/${repo#*/}/versions" \
        '.[] | [.id, .name, (if (.updated_at | fromdateiso8601) < now - 86400 then "old" else "new" end),
          (.metadata.container.tags | join(" "))] | join("\t")' >"$work/versions" || return 1
      # A signature can hang on an image by its field subject only, without any tag.
      login pull || return 1 # the list above used the login of the forge
      while IFS=$'\t' read -r id d age tags; do
        if grep -qx "$d" "$work/stay.all" || grep -qx "$d" "$work/only"; then continue; fi
        http GET "$base/v2/$repo/manifests/$d"
        [ "$code" = 200 ] || return 1
        t=$(jq -r '.subject.digest // empty' "$work/body") || return 1
        if [ -n "$t" ]; then echo "$t $d"; fi
      done <"$work/versions" >"$work/subjects"
      n=-1
      while [ "$n" != "$(wc -l <"$work/stay.all")" ]; do # a signature may be signed itself
        n=$(wc -l <"$work/stay.all")
        awk 'NR == FNR { stay[$1]; next } $1 in stay { print $2 }' "$work/stay.all" "$work/subjects" | closure >"$work/a" || return 1
        sort -u -o "$work/stay.all" "$work/stay.all" "$work/a"
      done
      # Tagged versions first: an index before its parts.
      while IFS=$'\t' read -r id d age tags; do
        if ! grep -qx "$d" "$work/only"; then
          if grep -qx "$d" "$work/stay.all"; then continue; fi
          for t in $tags; do
            [[ $t =~ $sig_tags ]] || continue 2 # a tag set since the tags were read
          done
          if [ "$age" = old ]; then
            add ghcr "$repo" "orphan ${tags:-${d:0:19}}" "$id"
          else
            kept+=("ghcr $repo: orphan ${tags:-${d:0:19}} (changed less than a day ago)")
          fi
          continue
        fi
        for t in $tags; do
          grep -qxF -- "$t" "$work/gotags" || { kept+=("ghcr $repo: $d (also tagged $t)"); continue 2; }
        done
        add ghcr "$repo" "${tags:-untagged part ${d:0:19}}" "$id"
      done < <(awk -F'\t' '$4 != ""' "$work/versions"; awk -F'\t' '$4 == ""' "$work/versions") ;;
  esac
}
scan_repo() { # target base repo: all or nothing per image repository
  local n=${#items[@]}
  if ! scan "$@"; then
    items=("${items[@]:0:n}")
    problem "$1 $3: not completely readable (last answer HTTP $code); left out"
  fi
}

delete() { # url: sets code; 0 if deleted or already gone
  http DELETE "$1"
  case $code in 200 | 202 | 204) return 0 ;; esac
  [ "$code" = 404 ] || return 1
  # GitHub also answers 404 when the right to delete is missing: look whether it is gone.
  http GET "$1"
  if [ "$code" = 404 ]; then return 0; fi
  code="404, still there: is the right to delete missing?"
  return 1
}
remove() { # target repository id: sets code; 0 if deleted or already gone
  local target=$1 repo=$2 base
  case $target in
    release)
      cfg="header = $(quoted "Authorization: token $TOKEN")"
      delete "$API/repos/$repo/releases/$3" ;;
    ghcr)
      cfg="header = $(quoted "Authorization: token $TOKEN")"
      delete "$API/users/$owner/packages/container/${repo#*/}/versions/$3" ;;
    dockerhub) # the login lasts only minutes: a new one per tag
      cfg=
      http POST "$hub_api/v2/auth/token" "$(HUB_USER=${HUB_USER:-} HUB_TOKEN=${HUB_TOKEN:-} jq -n '{identifier: env.HUB_USER, secret: env.HUB_TOKEN}')"
      [ "$code" = 200 ] || return 1
      cfg=$(bearer "$(jq -r .access_token "$work/body")")
      delete "$hub_api/v2/repositories/$repo/tags/$3/" ;;
    registry)
      base=https://$REGISTRY
      if [[ $REGISTRY == 127.0.0.1:* ]]; then base=http://$REGISTRY; fi
      login pull,delete || return 1
      delete "$base/v2/$repo/manifests/$3" ;;
  esac
}

# --- Read ---

if [ -f .image ] && [ "$(cat .image)" = none ]; then
  IMAGES=
  finished='any(.assets[]?; .name == "SHA256SUMS.sigstore.json")'
else
  finished='(.assets // []) != []'
fi
forge_list "/repos/$GITHUB_REPOSITORY/releases" ".[] | select(.draft | not) |
  select((.tag_name | test(\"-rc[0-9]+\$\")) or ($finished)) | [.tag_name, .id] | @tsv" >"$work/rel" ||
  { echo "::error::releases of $GITHUB_REPOSITORY: HTTP $code; nothing changed"; exit 1; }
cut -f1 "$work/rel" >"$work/names"
{ grep -vE -- '-rc[0-9]+$' "$work/names" || true; } >"$work/final"
for image in ${IMAGES:-}; do
  image=${image,,}
  if [ "${GHCR:-}" = true ]; then scan_repo ghcr "${GHCR_URL:-https://ghcr.io}" "${owner,,}/$image"; fi
  if [ -n "${HUB_NS:-}" ]; then scan_repo dockerhub "${HUB_REGISTRY_URL:-https://registry-1.docker.io}" "${HUB_NS,,}/$image"; fi
  if [ -n "${REGISTRY:-}" ]; then
    url=https://$REGISTRY
    if [[ $REGISTRY == 127.0.0.1:* ]]; then url=http://$REGISTRY; fi
    scan_repo registry "$url" "${owner,,}/$image"
  fi
done
# Releases last: they go after their images.
open=$(rcs open <"$work/names" | paste -sd ' ')
if [ -n "$open" ]; then kept+=("release $GITHUB_REPOSITORY: $open (no final release with files)"); fi
while read -r t; do
  add release "$GITHUB_REPOSITORY" "$t" "$(awk -F'\t' -v t="$t" '$1 == t && !n++ { print $2 }' "$work/rel")"
done < <(rcs "done" <"$work/names")

# --- List, or delete ---

{
  if [ "$mode" = list ]; then echo "## To delete: ${#items[@]}"; else echo "## Deleting: ${#items[@]}"; fi
  for i in "${items[@]}"; do
    IFS=$'\t' read -r target repo name id <<<"$i"
    if [ "$mode" = list ]; then
      echo "- $target $repo: $name"
    elif remove "$target" "$repo" "$id"; then
      echo "- OK $target $repo: $name"
    else
      echo "- **FAIL** $target $repo: $name (HTTP $code)"
    fi
  done
  if [ "${#kept[@]}" -gt 0 ]; then
    echo "## Stays"
    printf -- '- %s\n' "${kept[@]}"
  fi
  if [ "$mode" = list ]; then echo "Nothing changed."; fi
} | sed -E 's/(sha256-[0-9a-f]{12})[0-9a-f]{52}/signature \1/g' >"$work/report"
cat "$work/report"
failed=$(grep -c '^- \*\*FAIL\*\*' "$work/report" || true)
if [ -n "${GITHUB_STEP_SUMMARY:-}" ]; then cat "$work/report" >>"$GITHUB_STEP_SUMMARY"; fi
if [ "$failed" -gt 0 ]; then echo "::error::$failed of ${#items[@]} not deleted"; fi
[ "$failed" -eq 0 ] && [ "$problems" -eq 0 ]

#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
# SPDX-License-Identifier: AGPL-3.0-or-later
#
# Do the moving image tags point to the right release?  image-tags.sh IMAGE...
# IMAGE is registry/namespace/name without a tag. For every final release from 1.0 on
# (v* tags of the work tree, fetch-depth: 0): X.Y.x is the highest X.Y.Z, X.x and X
# the highest X.Y.Z of X, latest the highest of all (scripts/release-version.sh). Only
# versions whose image exists count: a release may still run or have failed.
# A tag on another image is an error, a missing one a warning: releases before this
# rule have none. Changes nothing. Needs docker buildx; reads anonymously or with the
# login of docker. Exit 1 if a tag is wrong or a registry cannot be read.
set -euo pipefail
[ $# -ge 1 ] || { echo "usage: image-tags.sh IMAGE..." >&2; exit 2; }
wait=${IMAGE_TAGS_WAIT:-5} # seconds between attempts; only the test sets it
finals=$(git tag -l 'v*' | sed -nE 's/^v([1-9][0-9]*\.[0-9]+(\.[1-9][0-9]*)?)$/\1/p' | sort -rV)
bad=0
digest() { # ref: its digest; empty if there is no such tag; 1 if the registry cannot be read
  local out err
  err=$(mktemp)
  if out=$(docker buildx imagetools inspect --raw "$1" 2>"$err" | sha256sum); then
    rm -f "$err"; echo "${out%% *}"; return 0
  fi
  if grep -qiE 'not found|manifest unknown|name unknown' "$err"; then rm -f "$err"; return 0; fi
  echo "::error::$1: $(head -c 200 "$err" | tr '\n' ' ')" >&2
  rm -f "$err"; return 1
}
for repo in "$@"; do
  declare -A of=() # version: digest
  found=()
  for v in $finals; do
    d=$(digest "$repo:$v") || { bad=1; continue 2; }
    if [ -n "$d" ]; then of[$v]=$d; found+=("$v"); fi
  done
  declare -A want=() # moving tag: version; the highest comes first and stays
  for v in "${found[@]}"; do
    IFS=. read -r x y _ <<<"$v"
    for t in "$x.$y.x" "$x.x" "$x" latest; do [ -n "${want[$t]:-}" ] || want[$t]=$v; done
  done
  while read -r t; do
    [ -n "$t" ] || continue
    v=${want[$t]}
    for i in 1 2 3; do # a release running right now sets its tags one after the other
      d=$(digest "$repo:$t") || { bad=1; continue 2; }
      if [ -z "$d" ] || [ "$d" = "${of[$v]}" ] || [ "$i" = 3 ]; then break; fi
      sleep "$wait"
    done
    if [ -z "$d" ]; then echo "::warning::$repo:$t is missing, it belongs on $v"
    elif [ "$d" = "${of[$v]}" ]; then echo "ok: $repo:$t is $v"
    else echo "::error::$repo:$t is not $v"; bad=1; fi
  done < <(printf '%s\n' "${!want[@]}" | sort -V)
  unset of want
done
exit "$bad"

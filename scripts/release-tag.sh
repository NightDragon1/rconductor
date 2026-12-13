#!/bin/sh
# SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
# SPDX-License-Identifier: AGPL-3.0-or-later
#
# Sets the tags of a release on an index that was pushed by digest, signed
# and verified (SEC-013 Rev 4): in both registries each tag becomes a copy
# of exactly that index, nothing is built or pushed again. A tag that ends
# up on another digest fails. Needs GHCR, HUB and docker with buildx.
set -eu
[ $# -eq 3 ] || { echo "usage: release-tag.sh TARGET INDEX 'TAG...'" >&2; exit 2; }
case "$1" in panel | agent) ;; *) echo "unknown target $1" >&2; exit 2 ;; esac
case "$2" in sha256:*) ;; *) echo "not a digest: $2" >&2; exit 2 ;; esac
[ -n "$3" ] || { echo "no tags" >&2; exit 2; }
for registry in "$GHCR" "$HUB"; do
  image=$registry/rconductor-$1
  for tag in $3; do
    docker buildx imagetools create --tag "$image:$tag" "$image@$2"
    got=$(docker buildx imagetools inspect --format '{{.Manifest.Digest}}' "$image:$tag")
    [ "$got" = "$2" ] || { echo "$image:$tag is $got, want $2" >&2; exit 1; }
  done
done

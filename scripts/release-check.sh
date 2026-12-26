#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
# SPDX-License-Identifier: AGPL-3.0-or-later
#
# Are the two maintained releases still usable? The newest final release and the
# newest one of the series before, by the v* tags of the work tree (fetch-depth: 0):
# images, signatures and SBOMs (scripts/release-verify.sh), both images start
# (scripts/smoke.sh of the release, or of this tree for a release without it), and
# the moving tags are right (scripts/image-tags.sh). Weekly job; changes nothing
# outside of this machine. Needs GHCR, HUB, cosign, docker with buildx and jq.
set -euo pipefail
: "${GHCR:?}" "${HUB:?}"
bad=0
fail() { echo "::error::$*"; bad=1; }
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
finals=$(git tag -l 'v*' | grep -E '^v[0-9]+\.[0-9]+(\.[1-9][0-9]*)?$' | sort -V || true)
[ -n "$finals" ] || { echo "no final release yet, nothing to check"; exit 0; }
maintained=$(awk -F. '{ top[$1 "." $2] = $0 } !seen[$1 "." $2]++ { order[++n] = $1 "." $2 }
  END { for (i = n; i > 0 && i > n - 2; i--) print top[order[i]] }' <<<"$finals")
for tag in $maintained; do
  scripts/release-verify.sh "$tag" || fail "release $tag: see the faults above"
  smoke=$tmp/smoke-$tag.sh
  git show "$tag:scripts/smoke.sh" >"$smoke" 2>/dev/null || cp scripts/smoke.sh "$smoke"
  sh "$smoke" "$HUB/rconductor-panel:${tag#v}" "$HUB/rconductor-agent:${tag#v}" || fail "release $tag does not start"
done
scripts/image-tags.sh "$GHCR/rconductor-panel" "$HUB/rconductor-panel" "$GHCR/rconductor-agent" "$HUB/rconductor-agent" || bad=1
exit "$bad"

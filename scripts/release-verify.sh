#!/bin/sh
# SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
# SPDX-License-Identifier: AGPL-3.0-or-later
#
# Checks a published release from the outside, so that T13 holds for every
# release (SEC-013): in both registries each image has the tag of the version,
# and a pre-release (release candidate or 0.x) is on no moving tag X.Y.x, X.x
# or latest (a release candidate also creates no tag X.Y). Whether the moving
# tags are on the right release checks scripts/image-tags.sh. The old tag "1", which
# no release sets any more, is not looked at. Index and each platform digest are signed and attested,
# and the SBOM of a platform lists only packages of that platform. Reports
# every fault and fails at the end. Needs GHCR, HUB, cosign, docker and jq.
#
# With --digest TARGET INDEX it checks only signatures, SBOMs and platforms
# of the untagged index in both registries: the release run does that after
# the push by digest and sets the tags only if it passes (SEC-013 Rev 4).
set -eu
digest_mode=
if [ "${1:-}" = --digest ]; then
  [ $# -eq 3 ] || { echo "usage: release-verify.sh --digest TARGET INDEX" >&2; exit 2; }
  case "$2" in panel | agent) ;; *) echo "unknown target $2" >&2; exit 2 ;; esac
  case "$3" in sha256:*) ;; *) echo "not a digest: $3" >&2; exit 2 ;; esac
  digest_mode=$2 digest_index=$3
  set -- v0.0
fi
[ $# -eq 1 ] || { echo "usage: release-verify.sh TAG" >&2; exit 2; }
# --form: also an older release can be checked, by hand and without all tags.
out=$(scripts/release-version.sh --form "$1")
tags=$(printf '%s\n' "$out" | sed -n 's/^tags=//p')
prerelease=$(printf '%s\n' "$out" | sed -n 's/^prerelease=//p')
rc=$(printf '%s\n' "$out" | sed -n 's/^rc=//p')
version=$(printf '%s\n' "$out" | sed -n 's/^version=//p')
base=${version%-rc*}
identity='^https://github\.com/NightDragon1/rconductor/\.github/workflows/release\.yml@refs/tags/'
issuer=https://token.actions.githubusercontent.com
fails=0
fault() { echo "FAULT: $*" >&2; fails=$((fails + 1)); }

digest_of() { docker buildx imagetools inspect --format '{{.Manifest.Digest}}' "$1"; }

# absent fails unless the registry says the tag does not exist.
absent() {
  if answer=$(digest_of "$1" 2>&1); then
    fault "$1 exists"
  elif ! printf '%s' "$answer" | grep -qiE 'not found|manifest unknown'; then
    fault "$1: no answer: $answer"
  fi
}

# not_on fails if the tag points to the index; a missing tag is fine.
not_on() { # ref index
  if answer=$(digest_of "$1" 2>&1); then
    [ "$answer" != "$2" ] || fault "$1 points to the pre-release"
  elif ! printf '%s' "$answer" | grep -qiE 'not found|manifest unknown'; then
    fault "$1: no answer: $answer"
  fi
}

signed() {
  cosign verify "$1" --certificate-identity-regexp "$identity" \
    --certificate-oidc-issuer "$issuer" >/dev/null 2>&1 || fault "$1: no valid signature"
}

# attested prints the SBOMs of an image, one JSON statement per line.
attested() {
  cosign verify-attestation "$1" --type spdxjson --certificate-identity-regexp "$identity" \
    --certificate-oidc-issuer "$issuer" 2>/dev/null
}

check_platform() { # image arch
  if ! sboms=$(attested "$1"); then
    fault "$1: no valid SBOM attestation"
    return 0
  fi
  packages=$(printf '%s\n' "$sboms" | jq -r '.payload | @base64d' | grep -oE 'arch=[a-z0-9]+' | sort -u)
  printf '%s\n' "$packages" | grep -qx "arch=$2" || fault "$1: SBOM lists no packages of $2"
  other=$(printf '%s\n' "$packages" | grep -vxE "arch=($2|all)" || true)
  [ -z "$other" ] || fault "$1: SBOM of $2 lists $(echo $other)"
}

# check_index checks signature, SBOMs and platforms of an index.
check_index() { # image index
  signed "$1@$2"
  attested "$1@$2" >/dev/null || fault "$1@$2: no valid SBOM attestation"
  platforms=$(scripts/release-digests.sh "$1@$2")
  [ "$(printf '%s\n' "$platforms" | cut -d' ' -f1 | sort | tr '\n' ' ')" = "amd64 arm64 " ] ||
    fault "$1: want amd64 and arm64, got: $(echo $platforms)"
  while read -r arch digest; do
    signed "$1@$digest"
    check_platform "$1@$digest" "$arch"
  done <<EOF
$platforms
EOF
}

if [ -n "$digest_mode" ]; then
  for registry in "$GHCR" "$HUB"; do
    check_index "$registry/rconductor-$digest_mode" "$digest_index"
  done
  [ "$fails" -eq 0 ] || { echo "$fails fault(s)" >&2; exit 1; }
  echo "$digest_mode@$digest_index verified"
  exit 0
fi

for registry in "$GHCR" "$HUB"; do
  for target in panel agent; do
    image=$registry/rconductor-$target
    index=
    for tag in $tags; do
      if ! digest=$(digest_of "$image:$tag" 2>/dev/null); then
        fault "$image:$tag missing"
        continue
      fi
      [ -z "$index" ] || [ "$index" = "$digest" ] || fault "$image:$tag is another image than $index"
      index=$digest
    done
    # A release candidate comes before its release: no tag X.Y yet.
    [ "$rc" = false ] || absent "$image:$base"
    if [ "$prerelease" = true ] && [ -n "$index" ]; then
      not_on "$image:$(printf '%s\n' "$base" | cut -d. -f1,2).x" "$index"
      not_on "$image:${base%%.*}.x" "$index"
      not_on "$image:latest" "$index"
    fi
    [ -n "$index" ] || continue
    check_index "$image" "$index"
  done
done
[ "$fails" -eq 0 ] || { echo "$fails fault(s)" >&2; exit 1; }
echo "release $1 verified"

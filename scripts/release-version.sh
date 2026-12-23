#!/bin/sh
# SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
# SPDX-License-Identifier: AGPL-3.0-or-later
#
# Turns a release tag into what the release needs, as GITHUB_OUTPUT lines.
# Versions: X.Y, the release candidate X.Y-rcN and the maintenance release
# X.Y.Z (Z >= 1). tags= names the image tags: the version itself, which is
# never moved, and for a final version from 1.0 on the moving tags X.Y.x and
# X.x. A test version 0.x and a release candidate v1.1-rc1 get only their
# version and are pre-releases; a release candidate also leaves the Docker
# Hub description alone (rc=true).
#
# A final version needs its section in CHANGELOG.md. X.Y.Z also needs its
# predecessor (X.Y or X.Y.Z-1) and no higher final release, or the moving
# tags would go back to an older state. Releases are the v* tags of the work
# tree: the checkout needs them all (fetch-depth: 0). --form skips these two
# checks, for callers that only ask what kind of version a released tag is.
set -eu
fail() { echo "$*" >&2; exit 1; }
form=false
if [ "${1:-}" = --form ]; then
  form=true
  shift
fi
[ $# -eq 1 ] || { echo "usage: release-version.sh [--form] TAG" >&2; exit 2; }
# One line only: grep checks line by line, a second line would pass unseen.
case $1 in *'
'*) fail "not a release tag: more than one line" ;; esac
printf '%s\n' "$1" | grep -qE '^v[0-9]+\.[0-9]+(\.[1-9][0-9]*|-rc[1-9][0-9]*)?$' ||
  fail "not a release tag: $1 (want v1.0, v1.1-rc1, v1.1.1, or v0.9 for a test version)"
version=${1#v}
major=${version%%.*}
rc=false
case $version in *-rc*) rc=true ;; esac
prerelease=$rc
[ "$major" != 0 ] || prerelease=true
# X.Y of the version: the line of its moving tag.
line=$(printf '%s\n' "$version" | grep -oE '^[0-9]+\.[0-9]+')
tags=$version
[ "$prerelease" = true ] || tags="$version $line.x $major.x"

if [ "$form" = false ] && [ "$rc" = false ]; then
  if [ "$major" != 0 ]; then
    grep -qxF "## $version" CHANGELOG.md || fail "no section '## $version' in CHANGELOG.md"
  fi
  case $version in
    *.*.*)
      z=${version##*.}
      previous=$line
      [ "$z" = 1 ] || previous=$line.$((z - 1))
      releases=$(git tag -l 'v*')
      printf '%s\n' "$releases" | grep -qxF "v$previous" || fail "$version: the predecessor v$previous is missing"
      # Final releases are X.Y and X.Y.Z, 0.x included.
      newest=$({
        printf '%s\n' "$releases" | sed -nE 's/^v([0-9]+\.[0-9]+(\.[1-9][0-9]*)?)$/\1/p'
        echo "$version"
      } | sort -V | tail -n 1)
      [ "$newest" = "$version" ] || fail "$version: the higher release v$newest exists"
      ;;
  esac
fi
echo "version=$version"
echo "tags=$tags"
echo "prerelease=$prerelease"
echo "rc=$rc"

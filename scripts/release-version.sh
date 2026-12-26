#!/bin/sh
# SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
# SPDX-License-Identifier: AGPL-3.0-or-later
#
# Turns a release tag into what the release needs, as GITHUB_OUTPUT lines.
# Versions: X.Y, the release candidate X.Y-rcN and the maintenance release
# X.Y.Z (Z >= 1). tags= names the image tags: the version itself, which is
# never moved, and for a final version from 1.0 on the moving tags: X.Y.x,
# X.x and its older short form X only without a higher final release in X, latest only without a higher
# one at all (newest=true). So 1.4.1 after 1.5 moves only 1.4.x. A test version 0.x and a release candidate v1.1-rc1 get only their
# version and are pre-releases; a release candidate also leaves the Docker
# Hub description alone (rc=true).
#
# A final version needs its section in CHANGELOG.md. X.Y.Z also needs its
# predecessor (X.Y or X.Y.Z-1), no higher release in X.Y, and X.Y must be one
# of the two newest series: older ones get no maintenance. From 1.0 on its section
# starts with why it exists: "Maintenance release for X.Y: ...", in the older series
# with "Please consider using the latest release." Without it the script fails; in the
# run of a tag, which nobody can set again, it only warns. Releases are the v*
# tags of the work tree: the checkout needs them all (fetch-depth: 0). --form
# skips all that, for callers that only ask what kind of version a released
# tag is: tags= then names only the version.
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

newest=false
if [ "$form" = false ] && [ "$rc" = false ]; then
  # Final releases are X.Y and X.Y.Z, 0.x included; the own version counts too.
  releases=$(git tag -l 'v*')
  finals=$({
    printf '%s\n' "$releases" | sed -nE 's/^v([0-9]+\.[0-9]+(\.[1-9][0-9]*)?)$/\1/p'
    echo "$version"
  } | sort -uV)
  highest() { printf '%s\n' "$finals" | grep -E "^$1" | tail -n 1; }
  escaped() { printf '%s' "$1" | sed 's/\./\\./g'; }
  [ "$(highest '')" != "$version" ] || newest=true
  if [ "$major" != 0 ]; then
    grep -qxF "## $version" CHANGELOG.md || fail "no section '## $version' in CHANGELOG.md"
  fi
  case $version in
    *.*.*)
      z=${version##*.}
      previous=$line
      [ "$z" = 1 ] || previous=$line.$((z - 1))
      printf '%s\n' "$releases" | grep -qxF "v$previous" || fail "$version: the predecessor v$previous is missing"
      top=$(highest "$(escaped "$line")(\\.|\$)")
      [ "$top" = "$version" ] || fail "$version: the higher release v$top exists"
      printf '%s\n' "$finals" | grep -oE '^[0-9]+\.[0-9]+' | sort -uV | tail -n 2 | grep -qxF "$line" ||
        fail "$version: only the two newest series get maintenance releases"
      if [ "$prerelease" = false ]; then
        # The first paragraph of the section, on one line.
        intro=$(awk -v h="## $version" '$0 == h { f = 1; next } !f { next } /^#/ { exit } NF { p = p $0 " "; next } p { exit } END { print p }' CHANGELOG.md)
        want=
        case $intro in "Maintenance release for $line: "?*) ;; *) want="Maintenance release for $line: <reason>." ;; esac
        hint="Please consider using the latest release."
        case $newest$intro in true* | *"$hint"*) ;; *) want="${want:+$want }$hint" ;; esac
        if [ -n "$want" ]; then
          want="CHANGELOG.md, section $version: the first paragraph lacks '$want'"
          [ "${GITHUB_REF_TYPE:-}" = tag ] || fail "$want"
          echo "::warning::$want" >&2
        fi
      fi
      ;;
  esac
  if [ "$prerelease" = false ]; then
    [ "$(highest "$(escaped "$line")(\\.|\$)")" != "$version" ] || tags="$tags $line.x"
    [ "$(highest "$major\\.")" != "$version" ] || tags="$tags $major.x $major"
    [ "$newest" = false ] || tags="$tags latest"
  fi
fi
echo "version=$version"
echo "tags=$tags"
echo "prerelease=$prerelease"
echo "rc=$rc"
echo "newest=$newest"

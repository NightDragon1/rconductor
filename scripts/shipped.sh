#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
# SPDX-License-Identifier: AGPL-3.0-or-later
#
# make shipped: red when the shipped bundle contains an npm package that is
# only for development ("dev" in package-lock.json: it comes only from
# devDependencies). scripts/maintenance-check.sh lists the vulnerabilities of
# such a package as not due, so a package the build bundles belongs in
# dependencies. From the Makefile:
#   SHIPPED       command that prints the modules of the bundle as the bundler
#                 names them, one file path per line (builds first if needed)
#   SHIPPED_LOCK  the lock file, default package-lock.json
#   SHIPPED_NA    or the reason why there is nothing to check
set -euo pipefail
die() { echo "::error::shipped: $*" >&2; exit 1; }
if [ -n "${SHIPPED_NA:-}" ]; then echo "shipped: not applicable: $SHIPPED_NA"; exit 0; fi
if [ -z "${SHIPPED:-}" ]; then
  if [ "${MAINTENANCE:-}" = 1 ]; then die "not configured"; fi
  echo "::warning::shipped: not configured"; exit 0
fi
lock=${SHIPPED_LOCK:-package-lock.json}
[ -f "$lock" ] || die "no lock file $lock"
modules=$(bash -c "$SHIPPED") || die "the command in SHIPPED failed"
[ -n "$modules" ] || die "the command in SHIPPED printed no module"
# The key of a package in the lock file is its folder, from the first node_modules/ on.
bad=$(jq -r --arg modules "$modules" '
  (.packages // error("lock file without packages")) as $lock
  | [$modules | split("\n")[] | capture("(^|/)(?<p>node_modules/.*)$").p
     | capture("^(?<p>(.*/)?node_modules/(@[^/]+/)?[^/?]+)").p] | unique[]
  | if $lock[.] == null then "\(.): not in the lock file"
    elif $lock[.].dev == true then "\(.): only in devDependencies"
    else empty end' "$lock") || die "cannot read $lock"
if [ -n "$bad" ]; then
  echo "$bad" >&2
  die "packages in the bundle that are not in dependencies (above)"
fi
echo "shipped: every bundled npm package comes from dependencies"

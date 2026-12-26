#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
# SPDX-License-Identifier: AGPL-3.0-or-later
#
# Tests shipped.sh with a small lock file and lists of bundled modules.
set -euo pipefail
script=$(cd "$(dirname "$0")" && pwd)/shipped.sh
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
cd "$tmp"
unset SHIPPED SHIPPED_NA SHIPPED_LOCK MAINTENANCE
jq -n '{lockfileVersion: 3, packages: {"": {}, "node_modules/lib": {}, "node_modules/@scope/lib": {},
  "node_modules/tool": {dev: true}, "node_modules/@scope/tool": {dev: true},
  "node_modules/tool/node_modules/lib": {dev: true}, "node_modules/lib/node_modules/tool": {}}}' >package-lock.json
fails=0
check() { # NAME EXIT TEXT [VARIABLE=VALUE...]
  local name=$1 want=$2 text=$3 rc=0 out
  shift 3
  out=$(env "$@" bash "$script" 2>&1) || rc=$?
  if [ "$rc" = "$want" ] && grep -qF -- "$text" <<<"$out"; then echo "ok   $name"
  else echo "FAIL $name: exit $rc: $out"; fails=$((fails + 1)); fi
}
clean='shipped: every bundled npm package comes from dependencies'
check not-applicable 0 'shipped: not applicable: no bundler' SHIPPED_NA='no bundler' MAINTENANCE=1
check not-configured 0 '::warning::shipped: not configured'
check not-configured-maintenance 1 'shipped: not configured' MAINTENANCE=1
check dependencies 0 "$clean" SHIPPED='printf "%s\n" src/main.ts /src/web/node_modules/lib/index.js node_modules/@scope/lib/a.js?module'
check own-code-only 0 "$clean" SHIPPED='echo src/main.ts'
check dev-package 1 'node_modules/tool: only in devDependencies' SHIPPED='echo /src/web/node_modules/tool/index.js'
check dev-package-scoped 1 'node_modules/@scope/tool: only in devDependencies' SHIPPED='echo node_modules/@scope/tool/index.js'
check dev-package-nested 1 'node_modules/tool/node_modules/lib: only in devDependencies' SHIPPED='echo node_modules/tool/node_modules/lib/index.js'
check shipped-copy-of-a-dev-name 0 "$clean" SHIPPED='echo node_modules/lib/node_modules/tool/index.js'
check unknown-package 1 'node_modules/other: not in the lock file' SHIPPED='echo node_modules/other/index.js'
check no-module 1 'printed no module' SHIPPED=true
check command-fails 1 'the command in SHIPPED failed' SHIPPED='echo node_modules/lib/a.js; false'
check no-lock-file 1 'no lock file web/package-lock.json' SHIPPED='echo a' SHIPPED_LOCK=web/package-lock.json
[ "$fails" = 0 ] || { echo "$fails failed"; exit 1; }

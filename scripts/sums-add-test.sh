#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
# SPDX-License-Identifier: AGPL-3.0-or-later
#
# Checks scripts/sums-add.sh (NFR-019) in a small copy of the layout: it adds new
# files, keeps the lines that are there and stops at a changed or removed file.
set -euo pipefail
src=$(cd "$(dirname "$0")/.." && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
mkdir -p "$tmp/scripts" "$tmp/acceptance/testdata"
cp "$src/scripts/sums-add.sh" "$src/scripts/check-acceptance-sums.sh" "$tmp/scripts/"
cd "$tmp"
fails=0
check() { # name, expected exit code, expected text, arguments; the listed names must be $want
  local name=$1 exit=$2 text=$3 rc=0 out got
  shift 3
  out=$(scripts/sums-add.sh "$@" 2>&1) || rc=$?
  got=$(cut -c67- acceptance/SHA256SUMS | paste -sd ' ' -)
  if [ "$rc" != "$exit" ] || ! grep -qF -- "$text" <<<"$out" || [ "$got" != "$want" ]; then
    echo "sums-add-test: $name: exit $rc, listed '$got': $out" >&2
    fails=$((fails + 1))
  fi
}
want=''
check "empty directory" 0 "0 added, 0 listed"
echo b >acceptance/b_test.go
echo m >acceptance/go.mod
echo r >acceptance/README.md
want='b_test.go go.mod'
check "new files" 0 "2 added, 2 listed"
check "again" 0 "0 added, 2 listed"
echo a >acceptance/a_test.go
echo t >acceptance/testdata/t.json
want='a_test.go b_test.go go.mod'
check "one named file" 0 "added: a_test.go" acceptance/a_test.go
check "missing file" 1 "no file" acceptance/x_test.go
check "outside" 1 "not allowed" ../scripts/sums-add.sh
want='a_test.go b_test.go go.mod testdata/t.json'
check "file in a directory" 0 "1 added, 4 listed"
scripts/check-acceptance-sums.sh >/dev/null || { echo "sums-add-test: the list does not pass the check" >&2; fails=$((fails + 1)); }
echo changed >acceptance/a_test.go
echo n >acceptance/n_test.go
check "changed file" 1 "up to the supervisor"
echo a >acceptance/a_test.go
rm acceptance/go.mod
check "removed file" 1 "up to the supervisor"
if [ "$fails" -ne 0 ]; then
  echo "sums-add-test: $fails failed" >&2
  exit 1
fi
echo "sums-add-test passed"

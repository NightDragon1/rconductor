#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
# SPDX-License-Identifier: AGPL-3.0-or-later
#
# Adds new files of acceptance/ to acceptance/SHA256SUMS (make sums-add, NFR-019).
#   sums-add.sh [<file>...]   names relative to acceptance/; default: every file but README.md
# It only adds lines. A listed file keeps its line: once it has changed or is gone,
# this script and check-acceptance-sums.sh fail until the supervisor has confirmed the
# change. .claude/settings.json keeps Claude Code from writing the list in any other way.
set -euo pipefail
cd "$(dirname "$0")/../acceptance"
list=SHA256SUMS
die() { echo "sums-add: $*" >&2; exit 1; }

touch "$list"
if [ -s "$list" ] && ! sha256sum --quiet --strict -c "$list"; then
  die "a listed file has changed or is gone; its checksum is up to the supervisor, nothing added"
fi
if [ $# -eq 0 ]; then
  mapfile -t files < <(find . -type f ! -name "$list" ! -name README.md | sed 's|^\./||' | LC_ALL=C sort)
  set -- "${files[@]}"
fi
n=0
for f in "$@"; do
  f=${f#acceptance/}
  f=${f#./}
  [ -f "$f" ] || die "no file acceptance/$f"
  [[ $f =~ ^[A-Za-z0-9_][A-Za-z0-9_./-]*$ && $f != *..* ]] || die "file name not allowed: $f"
  if ! grep -qxF -- "$f" <(cut -c67- "$list"); then
    sha256sum -- "$f" >>"$list"
    echo "added: $f"
    n=$((n + 1))
  fi
done
LC_ALL=C sort -k2 -o "$list" "$list"
echo "sums-add: $n added, $(wc -l <"$list") listed"

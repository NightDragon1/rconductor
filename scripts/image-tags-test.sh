#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
# SPDX-License-Identifier: AGPL-3.0-or-later
#
# Tests image-tags.sh with a fake docker: file $FAKE/<tag> holds the image of a tag.
set -euo pipefail
while IFS= read -r v; do unset "$v"; done < <(env | awk -F= '/^GIT_/ { print $1 }')
script=$(cd "$(dirname "$0")" && pwd)/image-tags.sh
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
export FAKE=$tmp/fake IMAGE_TAGS_WAIT=0
mkdir "$tmp/bin" "$FAKE"
cat >"$tmp/bin/docker" <<'SH'
#!/usr/bin/env bash
ref=${!#}
[ ! -e "$FAKE/down" ] || { echo "ERROR: connection refused" >&2; exit 1; }
[ -e "$FAKE/${ref##*:}" ] || { echo "ERROR: $ref: not found" >&2; exit 1; }
cat "$FAKE/${ref##*:}"
SH
chmod +x "$tmp/bin/docker"
export PATH=$tmp/bin:$PATH
mkdir "$tmp/repo"; cd "$tmp/repo"
git init -q .
git -c user.name=test -c user.email=test@example.org -c commit.gpgsign=false commit -q --allow-empty -m test
for t in v0.9 v1.4 v1.4.1 v1.5 v1.5.1 v1.6-rc1 v2.0; do git -c tag.gpgsign=false -c tag.forceSignAnnotated=false tag "$t"; done
fails=0
world() { # every tag right: tag=version
  rm -f "${FAKE:?}"/*
  local p
  for p in 1.4=1.4 1.4.1=1.4.1 1.5=1.5 1.5.1=1.5.1 2.0=2.0 1.4.x=1.4.1 1.5.x=1.5.1 1.x=1.5.1 1=1.5.1 2.0.x=2.0 2.x=2.0 2=2.0 latest=2.0; do
    echo "${p#*=}" >"$FAKE/${p%=*}"
  done
}
check() { # NAME EXIT TEXT
  local out rc=0
  out=$(bash "$script" registry.example/a/b 2>&1) || rc=$?
  if [ "$rc" = "$2" ] && grep -qF -- "$3" <<<"$out"; then echo "ok   $1"
  else echo "FAIL $1: exit $rc"; printf '  %s\n' "$out"; fails=$((fails + 1)); fi
}
world; check all-right 0 'latest is 2.0'
check series-of-the-older-one 0 '1.4.x is 1.4.1'
check major-stays-on-the-highest 0 '1.x is 1.5.1'
world; echo 1.4.1 >"$FAKE/1.x"; check major-went-back 1 '::error::registry.example/a/b:1.x is not 1.5.1'
world; echo 1.4.1 >"$FAKE/1"; check short-major-went-back 1 '::error::registry.example/a/b:1 is not 1.5.1'
world; echo 1.5.1 >"$FAKE/latest"; check latest-went-back 1 'latest is not 2.0'
world; echo 1.4 >"$FAKE/1.4.x"; check series-too-old 1 '1.4.x is not 1.4.1'
world; rm "$FAKE/latest"; check missing-is-a-warning 0 '::warning::registry.example/a/b:latest is missing'
world; rm "$FAKE/2.0"; echo 1.5.1 >"$FAKE/latest"; rm "$FAKE/2.x" "$FAKE/2" "$FAKE/2.0.x"
check version-without-image-does-not-count 0 'latest is 1.5.1'
world; touch "$FAKE/down"; check unreadable-registry 1 'connection refused'
rm -f "${FAKE:?}"/*; rc=0; bash "$script" registry.example/a/b >/dev/null 2>&1 || rc=$?
if [ "$rc" = 0 ]; then echo "ok   no-image-yet"; else echo "FAIL no-image-yet: $rc"; fails=$((fails + 1)); fi
[ "$fails" = 0 ] || { echo "$fails failed"; exit 1; }

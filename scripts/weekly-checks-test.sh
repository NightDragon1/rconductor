#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
# SPDX-License-Identifier: AGPL-3.0-or-later
#
# Tests release-check.sh and access-check.sh with stand-ins for docker and the scripts
# they call.
# Never calls a server.
set -euo pipefail
while IFS= read -r v; do unset "$v"; done < <(env | awk -F= '/^GIT_/ { print $1 }')
dir=$(cd "$(dirname "$0")" && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
export FAKE=$tmp/fake GHCR=ghcr.io/x HUB=docker.io/x
mkdir -p "$tmp/bin" "$tmp/repo/scripts" "$FAKE"
# docker login reads the password; "expired" fails.
cat >"$tmp/bin/docker" <<'SH'
#!/usr/bin/env bash
echo "docker $*" >>"$FAKE/calls"
[ "$1" != login ] || { read -r pw; [ "$pw" != expired ]; exit; }
SH
chmod +x "$tmp/bin/docker"
export PATH=$tmp/bin:$PATH
# Stand-ins for the scripts it calls: $FAKE/bad names the call that fails.
for name in release-verify image-tags smoke; do
  # shellcheck disable=SC2016 # for the fake script
  printf '#!/bin/sh\necho "%s $*" >>"$FAKE/calls"\n[ "%s $*" != "$(cat "$FAKE/bad")" ]\n' $name $name >"$tmp/repo/scripts/$name.sh"
done
cp "$dir/release-check.sh" "$tmp/repo/scripts/"
chmod +x "$tmp/repo/scripts/"*
cd "$tmp/repo"
git init -q .
git add -A
git -c user.name=test -c user.email=test@example.invalid -c commit.gpgsign=false commit -qm test
fails=0
run() { : >"$FAKE/calls"; echo "${1:-}" >"$FAKE/bad"; rc=0; out=$(scripts/release-check.sh 2>&1) || rc=$?; }
check() { # NAME EXIT [TEXT in output or calls]
  if [ "$rc" = "$2" ] && { [ -z "${3:-}" ] || grep -qF -- "$3" <<<"$out" || grep -qF -- "$3" "$FAKE/calls"; }; then echo "ok   $1"
  else echo "FAIL $1: exit $rc"; printf '  %s\n' "$out"; sed 's/^/  call: /' "$FAKE/calls"; fails=$((fails + 1)); fi
}
never() { if grep -qF -- "$2" "$FAKE/calls"; then echo "FAIL $1"; sed 's/^/  call: /' "$FAKE/calls"; fails=$((fails + 1)); else echo "ok   $1"; fi; }

run; check no-release-yet 0 'nothing to check'
for t in v0.9 v1.3 v1.4 v1.4.1 v1.5 v1.5.1 v1.6-rc1; do git -c tag.gpgsign=false -c tag.forceSignAnnotated=false tag "$t"; done
run; check newest-release 0 'release-verify v1.5.1'
check release-before 0 'release-verify v1.4.1'
check both-start 0 'smoke docker.io/x/rconductor-panel:1.4.1 docker.io/x/rconductor-agent:1.4.1'
check moving-tags 0 'image-tags ghcr.io/x/rconductor-panel docker.io/x/rconductor-panel ghcr.io/x/rconductor-agent docker.io/x/rconductor-agent'
never only-two-series 'release-verify v1.3'
run 'release-verify v1.4.1'; check bad-release 1 'release v1.4.1: see the faults above'
check goes-on-after-a-fault 1 'image-tags ghcr.io'
run 'smoke docker.io/x/rconductor-panel:1.5.1 docker.io/x/rconductor-agent:1.5.1'; check does-not-start 1 'release v1.5.1 does not start'
run 'image-tags ghcr.io/x/rconductor-panel docker.io/x/rconductor-panel ghcr.io/x/rconductor-agent docker.io/x/rconductor-agent'; check wrong-tag 1

access() { : >"$FAKE/bad"; : >"$FAKE/calls"; rc=0; out=$(env "$@" bash "$dir/access-check.sh" 2>&1) || rc=$?; }
access DOCKERHUB_PULL_USERNAME=u DOCKERHUB_PULL_TOKEN=good; check login-works 0 'ok: DOCKERHUB_PULL_TOKEN'
check login-not-set 0 'not set here: DOCKERHUB_TOKEN'
never login-not-in-the-arguments good
access DOCKERHUB_USERNAME=u DOCKERHUB_TOKEN=good DOCKERHUB_DESCRIBE_TOKEN=expired
check login-expired 1 '::error::DOCKERHUB_DESCRIBE_TOKEN: sign-in to docker.io fails'
access REGISTRY=registry.example REGISTRY_USER=u REGISTRY_PASSWORD=expired
check registry-expired 1 'REGISTRY_PASSWORD: sign-in to registry.example fails'
[ "$fails" = 0 ] || { echo "$fails failed"; exit 1; }

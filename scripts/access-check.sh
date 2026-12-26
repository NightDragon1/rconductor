#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
# SPDX-License-Identifier: AGPL-3.0-or-later
#
# Do the logins of the workflows still work? Weekly job. Signs in once with every login
# that is set and says which one fails; the expiry date of a token cannot be read.
# Environment, each pair optional: DOCKERHUB_PULL_USERNAME and _TOKEN,
# DOCKERHUB_USERNAME with DOCKERHUB_TOKEN and DOCKERHUB_DESCRIBE_TOKEN,
# REGISTRY (host:port) with REGISTRY_USER and REGISTRY_PASSWORD.
set -euo pipefail
bad=0
DOCKER_CONFIG=$(mktemp -d) # never the login of the caller
export DOCKER_CONFIG
trap 'rm -rf "$DOCKER_CONFIG"' EXIT
try() { # NAME REGISTRY USER PASSWORD
  if [ -z "$4" ]; then echo "not set here: $1"; return 0; fi
  if docker login "$2" -u "$3" --password-stdin <<<"$4" >/dev/null 2>&1; then echo "ok: $1"
  else echo "::error::$1: sign-in to $2 fails (expired, revoked or $2 is down)"; bad=1; fi
  rm -f "$DOCKER_CONFIG/config.json"
}
try DOCKERHUB_PULL_TOKEN docker.io "${DOCKERHUB_PULL_USERNAME:-}" "${DOCKERHUB_PULL_TOKEN:-}"
try DOCKERHUB_TOKEN docker.io "${DOCKERHUB_USERNAME:-}" "${DOCKERHUB_TOKEN:-}"
try DOCKERHUB_DESCRIBE_TOKEN docker.io "${DOCKERHUB_USERNAME:-}" "${DOCKERHUB_DESCRIBE_TOKEN:-}"
if [ -n "${REGISTRY:-}" ]; then try REGISTRY_PASSWORD "$REGISTRY" "${REGISTRY_USER:-}" "${REGISTRY_PASSWORD:-}"; fi
exit "$bad"

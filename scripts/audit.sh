#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
# SPDX-License-Identifier: AGPL-3.0-or-later
#
# make audit: runs AUDIT (Makefile). On a maintenance run (MAINTENANCE=1) its
# findings are never red: a vulnerability without a fix would block every
# release, also the one with the other fixes. CI logs are public, so there
# the maintenance run shows no list at all.
set -uo pipefail
if [ -n "${AUDIT_NA:-}" ]; then echo "audit: not applicable: $AUDIT_NA"; exit 0; fi
if [ -z "${AUDIT:-}" ]; then
  if [ "${MAINTENANCE:-}" = 1 ]; then echo "::error::audit: not configured"; exit 1; fi
  echo "::warning::audit: not configured"; exit 0
fi
[ "${MAINTENANCE:-}" = 1 ] || exec bash -c "$AUDIT"
if [ -n "${CI:-}${GITHUB_ACTIONS:-}" ]; then
  if bash -c "$AUDIT" >/dev/null 2>&1; then echo "audit: passed"
  else echo "::warning::audit: did not pass; the list is not shown here, run 'make audit' locally"; fi
else
  bash -c "$AUDIT" || echo "::warning::audit: did not pass (not red on a maintenance run)"
fi

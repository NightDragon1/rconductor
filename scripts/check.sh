#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
# SPDX-License-Identifier: AGPL-3.0-or-later
#
# Full gate: formatting, vet, lint, SPDX headers, generated code, Go tests
# with the race detector and the web checks. Stops at the first failure.
# Needs Go, Docker (sqlc image) and npm ci in web/. With --no-tests (the
# pre-push hook) the Go and web tests are left out; the CI runs them.
set -euo pipefail
cd "$(dirname "$0")/.."
tests=true
[ "${1:-}" = --no-tests ] && tests=false

step() { printf '== %s\n' "$*"; }

step gofmt
unformatted=$(gofmt -l cmd internal migrations)
if [[ -n "$unformatted" ]]; then
  echo "not formatted:"
  echo "$unformatted"
  exit 1
fi

step go vet
go vet ./...
# the control listener of the e2e stack exists only with the tag e2e
go vet -tags e2e ./internal/e2e/stack

step golangci-lint
go tool -modfile=tools/go.mod golangci-lint run ./...

step SPDX headers
scripts/check-spdx.sh

step guard
scripts/check-guard.sh

step release scripts
scripts/release-test.sh
scripts/third-party-go-test.sh

step CI scripts
scripts/ci-scope-test.sh
scripts/go-test-shard-test.sh
scripts/deny-rules-test.sh
scripts/claude-guard-test.sh
scripts/classify-test.sh
scripts/classify-size-test.sh
scripts/format-hook-test.sh
scripts/hook-checks-test.sh
scripts/expected-red-test.sh
scripts/check-guard-test.sh
scripts/check-secrets-test.sh
scripts/script-isolation-test.sh
scripts/pr-size-test.sh
scripts/check-acceptance-sums-test.sh
scripts/sums-add-test.sh
echo "acceptance checksums: not applicable: 1.3 has no acceptance/"
scripts/release-attest-test.sh
scripts/check-git-config-test.sh
scripts/lockfile-packages-test.sh
scripts/maintenance-check-test.sh
scripts/rc-cleanup-test.sh
scripts/image-tags-test.sh
scripts/weekly-checks-test.sh
scripts/shipped-test.sh
go -C tools tool golangci-lint run ./claudeguard
if $tests; then
  CGO_ENABLED=1 go -C tools test -race ./claudeguard
fi

step generated code
go generate ./...
docker run --rm -u "$(id -u):$(id -g)" -v "$PWD:/src" -w /src sqlc/sqlc:1.31.1@sha256:70f53171d27b2424e9358869975455a6e955a5aa8e58a998a270a6e34e525537 diff
(cd web && npm run -s gen:api >/dev/null && npx prettier --write src/api/schema.d.ts >/dev/null)
git diff --exit-code -- internal/api web/src/api
scripts/logo.sh --check

if $tests; then
  step go test
  # The race detector needs cgo; binaries stay without it.
  CGO_ENABLED=1 go test -race ./...
fi

step web
(cd web && npm run -s lint && npm run -s format:check)
make -s shipped
if $tests; then
  (cd web && npm run -s test)
fi

echo "check passed"

#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
# SPDX-License-Identifier: AGPL-3.0-or-later
#
# Gate of what is staged, Go tests with the race detector. The full gate
# is scripts/check.sh before each push.
#   check-changed.sh lint   formatting and lint (pre-commit hook)
#   check-changed.sh test   tests (commit-msg hook, D-269)
#   check-changed.sh        both
set -euo pipefail
mode=${1:-all}
case "$mode" in
  lint | test | all) ;;
  *)
    echo "usage: check-changed.sh [lint|test]" >&2
    exit 2
    ;;
esac
lint() { [[ "$mode" != test ]]; }
tests() { [[ "$mode" != lint ]]; }
cd "$(dirname "$0")/.."

staged=$(git diff --cached --name-only --diff-filter=ACMR)
# Git runs hooks with variables that point at this clone; tests must not
# inherit them (their own git calls would write here). From here on git
# finds the repository from the work tree.
unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE GIT_COMMON_DIR GIT_OBJECT_DIRECTORY GIT_PREFIX

# The secret check runs on every branch.
if lint; then scripts/check-secrets.sh; fi

# On a wip/* branch only formatting and the secret check run; the tests of
# work in progress come with the pull request that finishes it.
if [[ "$(scripts/hook-scope.sh commit)" == wip ]]; then
  if lint; then
    mapfile -t files <<<"$staged"
    scripts/check-format.sh "${files[@]}"
  fi
  echo "wip branch: tests left out"
  exit 0
fi
go_dirs=$(printf '%s\n' "$staged" | grep -E '\.go$' | grep -v '/testdata/' | xargs -r -n1 dirname | sort -u | sed 's|^|./|' || true)
web_files=$(printf '%s\n' "$staged" | grep -E '^web/.*\.(ts|tsx)$' | sed 's|^web/||' || true)

if [[ -n "$go_dirs" ]] && lint; then
  # shellcheck disable=SC2086
  unformatted=$(gofmt -l $go_dirs)
  if [[ -n "$unformatted" ]]; then
    echo "not formatted:"
    echo "$unformatted"
    exit 1
  fi
fi
if [[ -n "$go_dirs" ]]; then
  # Directories whose files are all excluded by build constraints, such as
  # scripts/loadtest (//go:build ignore), are no package for lint and test;
  # vet their files directly instead.
  pkg_dirs=""
  for d in $go_dirs; do
    # Packages of a nested module (tools/) are checked inside that module.
    mod=$(cd "$d" && go env GOMOD)
    # The acceptance tests need a running instance (scripts/acceptance-run.sh):
    # lint and vet them only.
    if [[ "$mod" == "$PWD/acceptance/go.mod" ]]; then
      if lint; then (cd acceptance && go tool -modfile=../tools/go.mod golangci-lint run ./... && go vet ./...); fi
      continue
    fi
    if [[ "$mod" != "$PWD/go.mod" ]]; then
      moddir=$(dirname "$mod")
      rel=./$(realpath --relative-to="$moddir" "$d")
      if lint; then (cd "$moddir" && go tool golangci-lint run "$rel"); fi
      if tests; then (cd "$moddir" && CGO_ENABLED=1 go test -race "$rel"); fi
      continue
    fi
    if [[ -n $(go list -e -f '{{if or .GoFiles .TestGoFiles .XTestGoFiles}}pkg{{end}}' "$d") ]]; then
      pkg_dirs+="$d "
    elif lint; then
      go vet "$d"/*.go
    fi
  done
  if [[ -n "$pkg_dirs" ]]; then
    # shellcheck disable=SC2086
    if lint; then go tool -modfile=tools/go.mod golangci-lint run $pkg_dirs; fi
    # shellcheck disable=SC2086
    if tests; then CGO_ENABLED=1 go test -race $pkg_dirs; fi
  fi
fi

if [[ -n "$web_files" ]]; then
  # shellcheck disable=SC2086
  if lint; then (cd web && npx eslint $web_files && npx prettier --check $web_files); fi
  # shellcheck disable=SC2086
  if tests; then (cd web && npx vitest related --run $web_files); fi
fi

echo "changed files passed"

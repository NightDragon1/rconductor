#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
# SPDX-License-Identifier: AGPL-3.0-or-later
#
# Checks the permission lists in .claude/settings.json (NFR-013, PRJ-005).
# It only reads the JSON: the required deny and ask patterns must be
# present, no pattern may use the legacy ":*" suffix, and a model of
# the wildcard matching must deny the listed forms and leave the allowed
# commands alone. The model: "*" matches any characters, a trailing " *"
# also matches nothing, and a legacy ":*" suffix is read as " *". No command
# is executed. Optional argument: path of the settings file to check.
set -euo pipefail
settings=${1:-"$(cd "$(dirname "$0")/.." && pwd)/.claude/settings.json"}
fail=0

# has <list> <pattern>: the list (deny or ask) contains the pattern.
has() {
  if jq -e --arg l "$1" --arg p "$2" '.permissions[$l] | index($p)' "$settings" >/dev/null; then
    echo "ok   $1 has $2"
  else
    echo "FAIL $1 lacks $2"
    fail=1
  fi
}

# matches <list> <command>: prints the patterns of the list that match the command.
matches() {
  jq -r --arg l "$1" --arg c "$2" '
    def esc: gsub("(?<m>[.^$|()\\[\\]{}+?\\\\])"; "\\\(.m)");
    .permissions[$l][]
    | select(startswith("Bash(") and endswith(")"))
    | . as $rule
    | .[5:-1]
    | (if endswith(":*") then (.[:-2] | rtrimstr(" ")) + " *" else . end)
    | (if endswith(" *") then {body: .[:-2], tail: "( .*)?"} else {body: ., tail: ""} end) as $p
    | ("^" + ($p.body | split("*") | map(esc) | join(".*")) + $p.tail + "$") as $re
    | select($c | test($re))
    | $rule' "$settings"
}

denied() {
  if [ -n "$(matches deny "$1")" ]; then
    echo "ok   denies: $1"
  else
    echo "FAIL does not deny: $1"
    fail=1
  fi
}

asked() {
  if [ -n "$(matches ask "$1")" ] && [ -z "$(matches deny "$1")" ]; then
    echo "ok   asks: $1"
  else
    echo "FAIL does not ask: $1"
    fail=1
  fi
}

allowed() {
  local m
  m=$(matches deny "$1")$(matches ask "$1")
  if [ -z "$m" ]; then
    echo "ok   allowed: $1"
  else
    echo "FAIL denied or asked by $(echo "$m" | tr '\n' ' '): $1"
    fail=1
  fi
}

legacy=$(jq -r '.permissions.deny[], .permissions.ask[] | select(endswith(":*)"))' "$settings")
if [ -z "$legacy" ]; then
  echo "ok   no pattern ends in the legacy :* suffix"
else
  echo "FAIL legacy :* suffix in: $legacy"
  fail=1
fi

# The common set of the project template.
for p in 'git push --force*' 'git push -f*' 'git push * --force*' 'git push * -f*' \
  'git push * --delete*' 'git push * :**' 'git push * +*' 'git push --mirror*' 'git commit * --no-verify*' \
  'git push * --no-verify*' 'gh auth token*' 'gh auth status --show-token*' 'gh repo delete *' \
  'gh release delete *' 'gh secret *' 'gh ruleset *' 'sudo *'; do
  has deny "Bash($p)"
done
for p in 'Read(./.env)' 'Read(./.env.*)' 'Read(~/.config/gh/**)' 'Read(~/.ssh/**)' \
  'Read(~/.docker/config.json)'; do
  has deny "$p"
done
for p in 'gh api -X *' 'git -c *' 'bash -c *' 'sh -c *'; do
  has ask "Bash($p)"
done
has deny 'Edit(./acceptance/SHA256SUMS)'
# Sub-agents only through the project definitions.
for a in fork general-purpose claude claude-code-guide Explore Plan statusline-setup web-fetch; do
  has deny "Agent($a)"
done
# Project additions: Renovate branches, writing gh calls, git configuration.
for p in 'git push *renovate/*' 'git push --prune*' 'git push * --prune*' 'gh pr update-branch *' \
  'gh api -f *' 'gh api * -f *' 'gh api -F *' 'gh api --field *' 'gh api --raw-field *' 'gh api --input *' \
  'gh api * -F *' 'gh api * --field *' 'gh api * --raw-field *' 'gh api * --input *' \
  'gh api graphql *' 'gh repo edit *' 'gh repo archive *' 'gh repo rename *' 'gh variable *' \
  'gh issue delete *' 'gh ssh-key add *' 'gh repo deploy-key add *'; do
  has deny "Bash($p)"
done
for p in 'Edit(//**/.git/**)' 'Edit(~/.gitconfig)' 'Edit(~/.config/git/**)'; do
  has deny "$p"
done
denied 'git push --force origin main'
denied 'git push -f origin main'
denied 'git push origin main --force-with-lease'
denied 'git push origin --delete feature'
denied 'git push --mirror origin'
denied 'git push --prune origin'
denied 'git push origin renovate/go-1.x'
denied 'git push -u origin HEAD:renovate/x'
denied 'git commit -m x --no-verify'
denied 'git push origin main --no-verify'
denied 'git push --no-verify origin main'
denied 'git push --delete origin feature'
denied 'git push -d origin feature'
denied 'git push origin -d feature'
denied 'git push origin :feature'
denied 'git push origin +main'
denied 'git push origin --mirror'
denied 'git commit --no-verify -m x'
denied 'git commit -n -m x'
denied 'git commit -m x -n'
denied 'git commit -nm x'
denied 'git commit -anm x'
denied 'git -C . push --force origin main'
denied 'git -C . push origin :feature'
denied 'git -C . commit -m x --no-verify'
denied 'rm -rf ../other'
denied 'docker system prune -af'
denied 'gh auth token'
denied 'gh auth status --show-token'
denied 'gh repo delete x/y --yes'
denied 'gh release delete v1.0'
denied 'gh secret set X'
denied 'gh ruleset list'
denied 'sudo rm -rf /x'
denied 'gh pr update-branch 12 --rebase'
denied 'gh api repos/x/y/issues -f title=t'
denied 'gh api repos/x/y/issues -F title=t'
denied 'gh api -f title=t repos/x/y/issues'
denied 'gh api repos/x/y/issues --field title=t'
denied 'gh api repos/x/y/issues --raw-field title=t'
denied 'gh api repos/x/y/issues --input body.json'
denied 'gh api graphql -f query=q'
denied 'gh repo edit --visibility public'
denied 'gh repo archive x/y'
denied 'gh repo rename z'
denied 'gh variable set X'
denied 'gh issue delete 1'
denied 'gh ssh-key add key.pub'
denied 'gh repo deploy-key add key.pub'

asked 'gh api -X DELETE repos/x/y'
asked 'git -c core.hooksPath=/dev/null commit -m x'
asked 'bash -c "git push"'
asked 'sh -c "git push"'

allowed 'git push'
allowed 'git push -u origin chore/claude-settings'
allowed 'git push origin feat/fix-deps'
allowed 'git push origin HEAD:refs/heads/topic'
allowed 'git push -n origin main'
allowed 'git commit -m msg'
allowed 'git commit --amend --no-edit'
allowed 'git -C . push origin feat/x'
allowed 'git -C . commit -m msg'
allowed 'make sums-add'
allowed 'rm -rf build'
allowed 'git config --get remote.origin.url'
allowed 'git config core.hooksPath .githooks'
allowed 'gh pr create --fill'
allowed 'gh pr merge 12 --auto --squash --delete-branch'
allowed 'gh pr checks 12'
allowed 'gh pr comment 12 --body text'
allowed 'gh issue create --title t --body b'
allowed 'gh issue comment 3 --body b'
allowed 'gh run watch 123 --exit-status'
allowed 'gh run view 123 --log-failed'
allowed 'gh api repos/x/y'
allowed 'gh api repos/x/y/pulls --paginate --jq .[].number'
allowed 'gh auth status'

allowed 'gh workflow run ci.yml --ref main'

exit "$fail"

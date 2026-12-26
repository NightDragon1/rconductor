#!/bin/sh
# SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
# SPDX-License-Identifier: AGPL-3.0-or-later
#
# Checks the release scripts (PRJ-003): which tag gives which image tags,
# that no pre-release gets a moving tag, and that a maintenance release takes no
# moving tag back.
set -eu
cd "$(dirname "$0")/.."
# No git setting of the caller reaches the throwaway repository below.
unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE GIT_OBJECT_DIRECTORY GIT_ALTERNATE_OBJECT_DIRECTORIES GIT_COMMON_DIR GIT_PREFIX
GHCR=ghcr.io/x HUB=docker.io/x
export GHCR HUB
fails=0
expect() { # what, want, got
  [ "$2" = "$3" ] || { echo "$1: want [$2], got [$3]" >&2; fails=$((fails + 1)); }
}
field() { scripts/release-version.sh --form "$1" | sed -n "s/^$2=//p"; }

expect "v1.0 tags" "1.0" "$(field v1.0 tags)"
expect "v1.12 tags" "1.12" "$(field v1.12 tags)"
expect "v2.0 tags" "2.0" "$(field v2.0 tags)"
expect "v1.4.1 tags" "1.4.1" "$(field v1.4.1 tags)"
expect "v1.4.12 tags" "1.4.12" "$(field v1.4.12 tags)"
expect "v1.4.1 version" 1.4.1 "$(field v1.4.1 version)"
expect "v1.4.1 prerelease" false "$(field v1.4.1 prerelease)"
expect "v1.0 prerelease" false "$(field v1.0 prerelease)"
expect "v0.9 tags" 0.9 "$(field v0.9 tags)"
expect "v0.9 prerelease" true "$(field v0.9 prerelease)"
expect "v0.9.1 tags" 0.9.1 "$(field v0.9.1 tags)"
expect "v0.10 tags" 0.10 "$(field v0.10 tags)"
expect "v1.1 rc" false "$(field v1.1 rc)"
expect "v1.1-rc1 tags" 1.1-rc1 "$(field v1.1-rc1 tags)"
expect "v1.1-rc1 prerelease" true "$(field v1.1-rc1 prerelease)"
expect "v1.1-rc1 rc" true "$(field v1.1-rc1 rc)"
expect "v1.10-rc12 tags" 1.10-rc12 "$(field v1.10-rc12 tags)"
expect "v1.10-rc12 version" 1.10-rc12 "$(field v1.10-rc12 version)"

for tag in v1.0.0 v1.0.01 v1.0.1.1 v1.0.1-rc1 1.0 v1 latest v0 v1.1-rc v1.1rc1 v1.1-rc1a v1.1-rc0 v1.1-RC1 v1.1-rc01 1.1-rc1; do
  if scripts/release-version.sh --form "$tag" >/dev/null 2>&1; then
    echo "$tag: must be refused" >&2
    fails=$((fails + 1))
  fi
done
# A tag over two lines is refused, also when its first line is valid.
if scripts/release-version.sh --form "$(printf 'v1.0\nlatest')" >/dev/null 2>&1; then
  echo "two-line tag: must be refused" >&2
  fails=$((fails + 1))
fi

# The checks of a final version, in a throwaway repository: its CHANGELOG
# section and, for X.Y.Z, its predecessor and no higher release.
rv=$PWD/scripts/release-version.sh
repo=$(mktemp -d)
git -C "$repo" init -q
git -C "$repo" -c user.name=test -c user.email=test@example.invalid -c commit.gpgsign=false \
  commit -q --allow-empty -m test
unset GITHUB_REF_TYPE # the CI of a release runs on a tag, where the script only warns
# Every maintenance release with its introduction, wrapped over two lines.
for v in 1.3.1 1.4 1.4.1 1.4.2 1.4.3 1.40 1.5 1.5.1 2.0; do
  printf '## %s\n\n' "$v"
  case $v in
    *.*.*) printf 'Maintenance release for %s: outdated libraries.\nPlease consider using the latest release.\n\n' "${v%.*}" ;;
  esac
  printf '### Changed\n- Something.\n\n'
done >"$repo/CHANGELOG.md"
# releases TAG...: exactly these tags exist.
releases() {
  git -C "$repo" tag -l | xargs -r git -C "$repo" tag -d >/dev/null
  for t in "$@"; do git -C "$repo" -c tag.gpgsign=false -c tag.forceSignAnnotated=false tag "$t"; done
}
final() { # tag, wanted text of the output
  out=$(cd "$repo" && "$rv" "$1" 2>&1) || out="refused: $out"
  case $out in
    *"$2"*) ;;
    *) echo "$1: want [$2], got [$out]" >&2; fails=$((fails + 1)) ;;
  esac
}
releases v1.4
final v1.4 'tags=1.4 1.4.x 1.x 1 latest'
final v1.4.1 'tags=1.4.1 1.4.x 1.x 1 latest'
final v1.4.1 'newest=true'
final v1.6 "refused: no section '## 1.6'"
final v1.6-rc1 'rc=true'
final v0.9 'tags=0.9'
releases
final v1.4.1 'predecessor v1.4 is missing'
releases v1.4
final v1.4.2 'predecessor v1.4.1 is missing'
releases v1.4 v1.4.1 v1.4.2 v1.5-rc1
final v1.4.2 'version=1.4.2' # the own tag and a candidate are no higher release
# The series before the newest: only its own moving tag.
releases v1.3 v1.4 v1.4.1 v1.5
final v1.4.2 'tags=1.4.2 1.4.x
'
final v1.4.2 'newest=false'
final v1.3.1 'only the two newest series'
final v1.4 'tags=1.4
'
releases v1.4 v1.4.1 v1.4.2 v1.4.3
final v1.4.2 'higher release v1.4.3'
releases v1.5 v2.0
final v1.5.1 'tags=1.5.1 1.5.x 1.x 1
'
final v2.0 'tags=2.0 2.0.x 2.x 2 latest'
releases v1.4 v1.5
final v1.5.1 'tags=1.5.1 1.5.x 1.x 1 latest'
releases v1.4 v1.40
final v1.4.1 'tags=1.4.1 1.4.x
'
# The introduction of a maintenance release.
section() { printf '## 1.4.1\n\n%s\n\n### Fixed\n- Maintenance release for 1.4: not here. Please consider using the latest release.\n' "$1" >"$repo/CHANGELOG.md"; }
releases v1.4
section 'Maintenance release for 1.4: security fixes.'
final v1.4.1 'newest=true'
for bad in '' 'Security fixes.' 'Maintenance release for 1.4:' 'Maintenance release for 1.3: security fixes.'; do
  section "$bad"
  final v1.4.1 "refused: CHANGELOG.md, section 1.4.1: the first paragraph lacks 'Maintenance release for 1.4: <reason>.'"
done
export GITHUB_REF_TYPE=tag
final v1.4.1 '::warning::CHANGELOG.md, section 1.4.1'
final v1.4.1 'tags=1.4.1 1.4.x 1.x 1 latest'
unset GITHUB_REF_TYPE
releases v1.4 v1.5
section 'Maintenance release for 1.4: security fixes.'
final v1.4.1 "lacks 'Please consider using the latest release.'"
section 'Maintenance release for 1.4: security fixes. Please consider using the latest release.'
final v1.4.1 'newest=false'
rm -rf "$repo"

images=$(scripts/release-images.sh panel "$(field v0.9 tags)" | grep -v EOF)
expect "v0.9 images" "ghcr.io/x/rconductor-panel:0.9 docker.io/x/rconductor-panel:0.9" "$(echo $images)"
images=$(scripts/release-images.sh agent "1.0 1.0.x 1.x" | grep -v EOF | wc -l)
expect "v1.0 image count" 6 "$(echo $images)"

expect "notes of a test version" "Testversion vor 1.0" "$(scripts/release-notes.sh 0.9 true | head -n 1)"
expect "known issues of a test version" "## Known issues" "$(scripts/release-notes.sh 0.9 true | sed -n 3p)"
if scripts/release-notes.sh 1.0 false | grep -q -e "Testversion vor 1.0" -e "To be settled before 1.0"; then
  echo "a real release must not carry the known issues of a test version" >&2
  fails=$((fails + 1))
fi
expect "notes of a release candidate" "Release candidate, not for production" "$(scripts/release-notes.sh 1.1-rc1 true | head -n 1)"
expect "a release candidate names its image tag" 2 "$(scripts/release-notes.sh 1.1-rc1 true | grep -c ':1.1-rc1`')"
if scripts/release-notes.sh 1.1-rc1 true | grep -q -e "Testversion vor 1.0" -e "^## 1"; then
  echo "a release candidate must carry neither test version notes nor a changelog section" >&2
  fails=$((fails + 1))
fi
expect "notes of 1.0" "First release." "$(scripts/release-notes.sh 1.0 false | sed -n 2p)"
if scripts/release-notes.sh 7.0 false >/dev/null 2>&1; then
  echo "a version without a changelog entry must be refused" >&2
  fails=$((fails + 1))
fi

# Docker Hub texts: the pre-release notice only before 1.0, short
# descriptions within the 100 characters Docker Hub allows.
hub() { scripts/dockerhub-overview.sh "$@"; }
expect "short panel 0.10" "RCONductor panel – web panel for RCON game servers. Pre-release (0.x): not for production use." "$(hub --short 0.10 panel)"
expect "short agent 1.0" "RCONductor agent – runs game containers for the panel." "$(hub --short 1.0 agent)"
for v in 0.10 1.0 12.34; do
  for kind in panel agent; do
    len=$(hub --short "$v" "$kind" | tr -d '\n' | wc -m)
    [ "$len" -le 100 ] || { echo "short $v $kind: $len characters, over 100" >&2; fails=$((fails + 1)); }
  done
done
expect "overview of a test version carries the notice" 1 "$(hub 0.10 agent | grep -c '^> \*\*Status: pre-release')"
for kind in panel agent; do
  expect "overview $kind of a test version has a quick start" 1 "$(hub 0.10 $kind | grep -c '^## Quick start')"
done
# The quick start is the one of README.md, with absolute links only, and
# the whole text fits into Docker Hub (PRJ-004).
section() { awk '/^## / { on = ($0 == "## Quick start") } on'; }
for v in 0.10 1.0; do
  expect "overview of $v has the quick start of the README" "$(section < README.md)" "$(hub "$v" panel | section)"
  expect "overview of $v has no marker left" 0 "$(hub "$v" agent | grep -c '<!--')"
  expect "overview of $v has only absolute links" 0 "$(hub "$v" panel | grep -o '](\([^)]*\))' | grep -vc '^](https://')"
  len=$(hub "$v" panel | wc -m)
  [ "$len" -le 25000 ] || { echo "overview $v: $len characters, over 25000" >&2; fails=$((fails + 1)); }
done
expect "a test version has no line of stable tags" 0 "$(hub 0.10 agent | grep -c '^Tags: ')"
expect "overview of 1.0 names the tags" 1 "$(hub 1.0 panel | grep -c '^Tags: `1.0` is exactly this release')"
if hub 1.0 panel | grep -qi -e pre-release -e '^>'; then
  echo "the overview of 1.0 must not carry the pre-release notice" >&2
  fails=$((fails + 1))
fi
# Each image has its own text with a quick start, the security note and the
# links; the panel takes the important variables of README.md, the agent
# names its own and the wiki page for a separate host (PRJ-004).
for kind in panel agent; do
  t=$(hub 1.1 $kind)
  for part in "## Quick start" "in your LAN or behind a VPN" "## Links" "https://github.com/NightDragon1/rconductor/wiki" "## Important variables" '`1.1` is exactly this release'; do
    printf '%s\n' "$t" | grep -qF "$part" || { echo "overview $kind 1.1 lacks: $part" >&2; fails=$((fails + 1)); }
  done
  expect "overview $kind has no placeholder left" 0 "$(printf '%s\n' "$t" | grep -c '{version}')"
  expect "overview $kind keeps the links" 4 "$(printf '%s\n' "$t" | sed -n '/^## Links/,$p' | grep -c '^- ')"
done
vars() { awk '/^## / { on = ($0 == "## Important variables") } on && /^\|/'; }
expect "panel overview has the variables of the README" "$(vars < README.md)" "$(hub 1.1 panel | vars)"
expect "agent overview points to the wiki page for a separate host" 1 "$(hub 1.1 agent | grep -c 'wiki/Agent-on-another-host')"
if [ "$(hub 1.1 panel)" = "$(hub 1.1 agent)" ]; then
  echo "panel and agent overviews must differ" >&2
  fails=$((fails + 1))
fi
# Every variable the agent text names is in the configuration guide.
for v in $(hub 1.1 agent | sed -n 's/^| `\(RCD_[A-Z_]*\|DOCKER_GID\)`.*/\1/p'); do
  grep -q "\`$v\`" docs/user/configuration.md || { echo "agent overview names $v, which docs/user/configuration.md lacks" >&2; fails=$((fails + 1)); }
done
expect "overview of 1.0 has no double blank line" 0 "$(hub 1.0 panel | awk 'p == "" && $0 == "" { n++ } { p = $0 } END { print n + 0 }')"
expect "short panel 1.4.1" "RCONductor panel – web panel for RCON game servers." "$(hub --short 1.4.1 panel)"
for bad in "1.0 web" "1.0.0 panel" "v1.0 panel" "latest agent"; do
  # shellcheck disable=SC2086 # split on purpose
  if hub $bad >/dev/null 2>&1; then
    echo "dockerhub-overview $bad: must be refused" >&2
    fails=$((fails + 1))
  fi
done

# release-verify.sh against stand-ins for docker and cosign. The stand-ins
# read what the registry holds from $WORLD.
world=$(mktemp -d)
trap 'rm -rf "$world"' EXIT
cat > "$world/docker" <<'STUB'
#!/bin/sh
for ref; do :; done
if [ "$4" = --raw ]; then
  printf '{"manifests":[{"platform":{"os":"linux","architecture":"amd64"},"digest":"sha256:a"},{"platform":{"os":"linux","architecture":"arm64"},"digest":"sha256:b"},{"platform":{"os":"unknown","architecture":"unknown"},"digest":"sha256:c"}]}'
  exit 0
fi
# A line "tag" holds the image sha256:i, a line "tag=digest" another one.
# Compared as strings: in the C locale awk takes 1.0 and 1 as equal numbers.
d=$(awk -v t="${ref##*:}" '$0 "" == t "" { print "sha256:i"; exit } index($0, t "=") == 1 { print substr($0, length(t) + 2); exit }' "$WORLD/tags")
if [ -n "$d" ]; then echo "$d"; exit 0; fi
echo "$ref: not found" >&2
exit 1
STUB
cat > "$world/cosign" <<'STUB'
#!/bin/sh
case "$2" in *@sha256:b) grep -qx bad-arm64 "$WORLD/faults" && exit 1 ;; esac
[ "$1" = verify ] && exit 0
arch=amd64
case "$2" in *@sha256:b) arch=arm64 ;; esac
grep -qx wrong-sbom "$WORLD/faults" && arch=amd64
printf '{"payload":"%s"}\n' "$(printf 'pkg:deb/x?arch=%s pkg:deb/y?arch=all' "$arch" | base64 -w0)"
STUB
chmod +x "$world/docker" "$world/cosign"
verify() { # tag, tags in the registry, faults
  printf '%s\n' $2 > "$world/tags"
  printf '%s\n' "$3" > "$world/faults"
  WORLD=$world PATH="$world:$PATH" scripts/release-verify.sh "$1" >/dev/null 2>&1
}
verify v0.10 0.10 "" || { echo "verify: a good test version failed" >&2; fails=$((fails + 1)); }
verify v1.0 "1.0 1.0.x 1.x latest" "" || { echo "verify: a good release failed" >&2; fails=$((fails + 1)); }
verify v1.4.1 "1.4.1 1.4.x 1.x 1.4=sha256:old 1=sha256:old" "" ||
  { echo "verify: a good maintenance release failed" >&2; fails=$((fails + 1)); }
verify v1.1-rc1 1.1-rc1 "" || { echo "verify: a good release candidate failed" >&2; fails=$((fails + 1)); }
# The usual case: an earlier release holds the moving tags, which stay.
verify v1.1-rc2 "1.1-rc2 1=sha256:old 1.x=sha256:old 1.0.x=sha256:old latest=sha256:old" "" ||
  { echo "verify: a release candidate next to an earlier release failed" >&2; fails=$((fails + 1)); }
verify v0.10 "0.10 1" "" || { echo "verify: the tag 1 is none of 0.x" >&2; fails=$((fails + 1)); }
for bad in "v1.1-rc1|1.1-rc1 1.1|" "v1.1-rc1|1.1-rc1 1.x|" "v1.1-rc1|1.1-rc1 1.1.x|" "v1.1-rc2|1.1-rc2 1.1=sha256:old|" "v1.1-rc1|1.1-rc1 latest|" "v1.1-rc1||" "v0.10|0.10 latest|" "v0.10|0.10 0.x|" "v0.10|0.10 0.10.x|" "v1.0|1.x latest|" "v1.1-rc1|1.1-rc1 1|" "v0.10|0.10|bad-arm64" "v0.10|0.10|wrong-sbom"; do
  tag=${bad%%|*} rest=${bad#*|}
  if verify "$tag" "${rest%%|*}" "${rest#*|}"; then
    echo "verify: must fail: $bad" >&2
    fails=$((fails + 1))
  fi
done

# SEC-013 Rev 4: release-verify.sh --digest checks an untagged index.
digest_verify() { # faults
  printf '\n' > "$world/tags"
  printf '%s\n' "$1" > "$world/faults"
  WORLD=$world PATH="$world:$PATH" scripts/release-verify.sh --digest panel sha256:i >/dev/null 2>&1
}
digest_verify "" || { echo "verify --digest: a good index failed" >&2; fails=$((fails + 1)); }
for bad in bad-arm64 wrong-sbom; do
  if digest_verify "$bad"; then
    echo "verify --digest: must fail: $bad" >&2
    fails=$((fails + 1))
  fi
done
for args in "--digest web sha256:i" "--digest panel latest" "--digest panel"; do
  # shellcheck disable=SC2086 # split on purpose
  if scripts/release-verify.sh $args >/dev/null 2>&1; then
    echo "verify $args: must be refused" >&2
    fails=$((fails + 1))
  fi
done

# release-tag.sh copies the verified index to each tag in both registries
# and fails when a tag ends up elsewhere. The stand-in for docker logs the
# copies and answers an inspect with $TAGGED.
tagger=$(mktemp -d)
cat > "$tagger/docker" <<'STUB'
#!/bin/sh
case "$3" in
create) echo "$5 <- $6" >> "$CALLS" ;;
inspect) echo "$TAGGED" ;;
esac
STUB
chmod +x "$tagger/docker"
tag() { # tagged digest, tags
  rm -f "$tagger/calls"
  CALLS=$tagger/calls TAGGED=$1 PATH="$tagger:$PATH" scripts/release-tag.sh panel sha256:i "$2" >/dev/null 2>&1
}
tag sha256:i "1.4 1" || { echo "tag: a good index failed" >&2; fails=$((fails + 1)); }
expect "tag: copies" "ghcr.io/x/rconductor-panel:1.4 <- ghcr.io/x/rconductor-panel@sha256:i ghcr.io/x/rconductor-panel:1 <- ghcr.io/x/rconductor-panel@sha256:i docker.io/x/rconductor-panel:1.4 <- docker.io/x/rconductor-panel@sha256:i docker.io/x/rconductor-panel:1 <- docker.io/x/rconductor-panel@sha256:i" "$(echo $(cat "$tagger/calls"))"
if tag sha256:other "1.4"; then
  echo "tag: a tag on another digest must fail" >&2
  fails=$((fails + 1))
fi
for args in "web sha256:i 1.4" "panel latest 1.4" "panel sha256:i"; do
  # shellcheck disable=SC2086 # split on purpose
  if CALLS=$tagger/calls PATH="$tagger:$PATH" scripts/release-tag.sh $args >/dev/null 2>&1; then
    echo "tag $args: must be refused" >&2
    fails=$((fails + 1))
  fi
done
rm -rf "$tagger"

# The release run pushes by digest only, then signs, verifies and tags, in
# this order and in one job, so a failed signature leaves no tag.
pub=$(sed -n '/^  publish:$/,/^  verify:$/p' .github/workflows/release.yml)
expect "publish pushes by digest" 2 "$(printf '%s\n' "$pub" | grep -c 'push-by-digest=true')"
expect "publish names no tag at the push" 0 "$(printf '%s\n' "$pub" | grep -cE '^ +tags:')"
expect "publish has no matrix" 0 "$(printf '%s\n' "$pub" | grep -c 'matrix')"
expect "publish order" "release-attest.sh release-verify.sh release-tag.sh" \
  "$(echo $(printf '%s\n' "$pub" | grep -oE 'scripts/release-(attest|verify|tag)\.sh' | sed 's|scripts/||' | uniq))"

# The Docker Hub step runs only for the newest final release: not for a release
# candidate, not for a maintenance release of the series before.
expect "describe only for the newest release" 1 "$(grep -c "if: github.event_name == 'push' && needs.version.outputs.newest == 'true'" .github/workflows/release.yml)"

# C4 (regression test): scripts/dockerhub-describe.sh, which the release run
# and the description workflow both call, stops before Docker Hub hears of
# anything (no login either) when an overview text fails or is empty. It runs
# against stand-ins for curl and the overview script.
for wf in release.yml dockerhub-describe.yml; do
  expect "C4: $wf calls the describe script" 1 "$(grep -c 'run: scripts/dockerhub-describe.sh "$VERSION"' .github/workflows/$wf)"
done
hubstep=$(mktemp -d)
mkdir -p "$hubstep/bin" "$hubstep/scripts"
cp scripts/dockerhub-describe.sh "$hubstep/scripts/"
cat > "$hubstep/bin/curl" <<'STUB'
#!/bin/sh
echo curl >> "$CALLS"
out=/dev/null
while [ $# -gt 0 ]; do
  case "$1" in -o) out=$2; shift ;; -X) echo "$2" >> "$CALLS" ;; esac
  shift
done
cat > /dev/null
echo '{"access_token":"t"}' > "$out"
printf 200
STUB
chmod +x "$hubstep/bin/curl"
describe() { # how the stand-in overview script behaves: fail, empty, agent-empty or ok
  case $1 in
    fail) printf '#!/bin/sh\necho broken >&2\nexit 1\n' ;;
    empty) printf '#!/bin/sh\nexit 0\n' ;;
    agent-empty) printf '#!/bin/sh\nfor a; do :; done\n[ "$a" = agent ] || echo text\n' ;;
    ok) printf '#!/bin/sh\necho text\n' ;;
  esac > "$hubstep/scripts/dockerhub-overview.sh"
  chmod +x "$hubstep/scripts/dockerhub-overview.sh"
  : > "$hubstep/calls"
  (CALLS=$hubstep/calls PATH="$hubstep/bin:$PATH" HUB=docker.io/x \
    DOCKERHUB_USERNAME=u DOCKERHUB_TOKEN=t "$hubstep/scripts/dockerhub-describe.sh" 1.1 >/dev/null 2>&1)
}
for mode in fail empty agent-empty; do
  if describe "$mode"; then
    echo "C4: the describe script went on with an overview that is $mode" >&2
    fails=$((fails + 1))
  fi
  expect "C4: no call to Docker Hub with an overview that is $mode" 0 "$(grep -c . "$hubstep/calls")"
done
# With working texts the script logs in once and sets both images.
describe ok || { echo "C4: the describe script failed with working texts" >&2; fails=$((fails + 1)); }
expect "C4: descriptions sent with working texts" 2 "$(grep -cx PATCH "$hubstep/calls")"
expect "C4: one login" 3 "$(grep -cx curl "$hubstep/calls")"
rm -rf "$hubstep"

[ "$fails" -eq 0 ] || exit 1
echo "release scripts ok"

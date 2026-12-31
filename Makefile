# SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
# SPDX-License-Identifier: AGPL-3.0-or-later

# A release tag (v1.0); without one a semantic dev version, so that panel
# and agent of one build share the major version (AGT-013).
VERSION ?= $(shell git describe --tags --dirty --match 'v[0-9]*' 2>/dev/null || echo 0.0.0-dev+$$(git rev-parse --short HEAD 2>/dev/null || echo unknown))
COMMIT ?= $(shell git rev-parse HEAD 2>/dev/null || echo unknown)
BUILD_DATE ?= $(shell TZ=UTC git log -1 --format=%cd --date=format-local:%Y-%m-%dT%H:%M:%SZ 2>/dev/null || echo unknown)
LDFLAGS := -s -w -X github.com/NightDragon1/rconductor/internal/buildinfo.Version=$(VERSION) \
	-X github.com/NightDragon1/rconductor/internal/buildinfo.Commit=$(COMMIT) \
	-X github.com/NightDragon1/rconductor/internal/buildinfo.BuildDate=$(BUILD_DATE)
GOFLAGS := -trimpath
SQLC_VERSION := 1.31.1
SQLC ?= sqlc
export CGO_ENABLED := 0

.PHONY: acceptance sums-add guard audit shipped image smoke upgrade scan all build web panel agent images test test-integration integration-tests test-minecraft test-e2e measure-login measure-panel lint vuln generate check check-push stubs

all: lint test web build

build: panel agent

# The UI build lands in internal/webui/dist and is embedded into the panel.
web:
	cd web && npm ci && npm run build

panel:
	go build $(GOFLAGS) -ldflags "$(LDFLAGS)" -o bin/panel ./cmd/panel

agent:
	go build $(GOFLAGS) -ldflags "$(LDFLAGS)" -o bin/agent ./cmd/agent

test:
	go test ./...

# Local images for the integration tests; CI builds multi-arch with buildx.
PANEL_IMAGE ?= rconductor-panel:dev
AGENT_IMAGE ?= rconductor-agent:dev

images:
	docker buildx build --load --target panel --build-arg VERSION=$(VERSION) --build-arg COMMIT=$(COMMIT) --build-arg BUILD_DATE=$(BUILD_DATE) -t $(PANEL_IMAGE) .
	docker buildx build --load --target agent --build-arg VERSION=$(VERSION) --build-arg COMMIT=$(COMMIT) --build-arg BUILD_DATE=$(BUILD_DATE) -t $(AGENT_IMAGE) .

# Targets of a maintenance run (maint/** and tags X.Y.Z, the CI sets
# MAINTENANCE=1), each for panel and agent. audit: findings are never red on a
# maintenance run and CI logs show no list (scripts/audit.sh). scan: never red,
# CI logs show only findings with a fix (scripts/scan.sh).
export MAINTENANCE
AUDIT = rc=0; go tool -modfile=tools/go.mod govulncheck -tags integration,minecraft ./... || rc=1; (cd web && npm audit --omit=dev) || rc=1; exit $$rc
export AUDIT

audit:
	@scripts/audit.sh

# No npm package only for development in the shipped UI (scripts/shipped.sh);
# needs npm ci in web/.
SHIPPED = cd web && node scripts/bundled-modules.ts
SHIPPED_LOCK = web/package-lock.json
export SHIPPED SHIPPED_LOCK

shipped:
	@scripts/shipped.sh

image: images

# Both images start: the panel answers, the agent prints its version.
smoke:
	scripts/smoke.sh $(PANEL_IMAGE) $(AGENT_IMAGE)

# The last final release (no tag that contains HEAD) with data, moved to the
# local images (test/upgrade/run.sh). On a maintenance run only releases this
# state comes from: 1.4.3 updates from 1.4.2, also when there is a 1.5.
UPGRADE_FROM ?= $(shell git tag -l 'v*' $(if $(filter 1,$(MAINTENANCE)),--merged HEAD) --no-contains HEAD 2>/dev/null | sed -nE 's/^v([0-9]+\.[0-9]+(\.[1-9][0-9]*)?)$$/\1/p' | sort -V | tail -n 1)
UPGRADE_REPO ?= docker.io/nightdragon1

upgrade:
	@test -n "$(UPGRADE_FROM)" || { echo "upgrade: no final release tag (git fetch --tags)" >&2; exit 1; }
	test/upgrade/run.sh $(UPGRADE_REPO)/rconductor-panel:$(UPGRADE_FROM) $(UPGRADE_REPO)/rconductor-agent:$(UPGRADE_FROM) $(PANEL_IMAGE) $(AGENT_IMAGE)

scan:
	@scripts/scan.sh $(PANEL_IMAGE) $(AGENT_IMAGE)

test-integration: images integration-tests

# The tests alone, for images that are already there (CI loads them).
integration-tests:
	witness=$$(mktemp) && \
	RCD_PANEL_IMAGE=$(PANEL_IMAGE) RCD_EVENT_WITNESS=$$witness go test -tags integration,eventlog -count=1 ./... && \
	RCD_EVENT_WITNESS=$$witness go test -tags eventcheck -count=1 -run TestEveryEventCode ./internal/logging

# Walking skeleton against a real Minecraft server (pinned version, JAR
# cached in .cache/minecraft).
test-minecraft:
	jar=$$(scripts/minecraft-server.sh .cache/minecraft) && RCD_MINECRAFT_JAR=$$jar go test -tags minecraft -count=1 -run TestMinecraft ./internal/app/

# End-to-end tests of the web interface with Playwright against the e2e
# stack (internal/e2e/stack); builds the UI first. Only the browser is
# downloaded (into the user's cache); CI installs its system libraries.
test-e2e:
	cd web && npm ci --no-audit --no-fund && npm run build && npx playwright install chromium && npx playwright test

# Load measurements of the login protection and the panel. They take
# minutes, so they are in no check; measure-login runs in CI stage 3.
measure-login:
	go test -tags measure -count=1 -v -timeout 30m -run TestMeasure ./internal/auth

# MODE=body, picture, read, all or hold, see scripts/measure-panel.sh.
measure-panel:
	scripts/measure-panel.sh $(MODE) $(SECONDS)

# Stops a change that weakens the checks (scripts/check-guard.sh); make guard
# BASE=v1.5 compares everything since that tag instead of the staged changes;
# only on the command line, not from the environment.
guard:
	scripts/check-guard.sh $(if $(findstring command,$(origin BASE)),--base '$(BASE)')

# The acceptance tests; needs the images of make images.
acceptance:
	scripts/acceptance-run.sh -v

# Lists new acceptance tests in acceptance/SHA256SUMS; a changed one is up to the supervisor.
sums-add:
	scripts/sums-add.sh $(FILES)

# Full gate by hand; the pre-push hook runs check-push.
check:
	scripts/check.sh

# The pre-push gate: everything of check but the tests.
check-push:
	scripts/check.sh --no-tests

# Handlers that are still stubs answering 501 (contract first); the gate
# review needs none.
stubs:
	RCD_REQUIRE_NO_STUBS=1 go test -count=1 -run TestNotImplementedHandlers -v ./internal/web/
	RCD_REQUIRE_NO_STUBS=1 go test -count=1 -run TestMatrixComplete -v ./internal/app/

lint:
	go tool -modfile=tools/go.mod golangci-lint run ./...

vuln:
	go tool -modfile=tools/go.mod govulncheck ./...

generate:
	$(SQLC) generate
	go generate ./...

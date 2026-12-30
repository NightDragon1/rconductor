# syntax=docker/dockerfile:1@sha256:572cebbc2b15e6f84c077742952674889cb63cd5e9b80abdffcbe587b6f19183
# SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
# SPDX-License-Identifier: AGPL-3.0-or-later
#
# Images for panel and agent (targets "panel" and "agent"). Build stages run
# on the build platform and cross-compile, so amd64 and arm64 come from one
# buildx call. Both images are distroless static as non-root (Technology 4).

FROM --platform=$BUILDPLATFORM node:26-trixie-slim@sha256:a74d637856659a6f5bb7e8e815a0c9c0be1901711ae0d0279c1e8a53e8d0c27e AS ui
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-audit --no-fund --ignore-scripts
COPY web/ ./
COPY scripts/web-build.sh /src/scripts/web-build.sh
COPY internal/webui/dist/.gitkeep /src/internal/webui/dist/.gitkeep
RUN sh /src/scripts/web-build.sh

# /licenses in each image (NFR-021): the license and the licenses of the
# linked Go modules, for the panel also those of the bundled UI. A stage of
# its own, so that the license tool never sees the built binaries; the build
# stage embeds the list of the panel's Go modules into the UI.
FROM --platform=$BUILDPLATFORM golang:1.27.5-trixie@sha256:0927a69e8e51ee2a7c8a9eebd81faf0dc9b363f3192a7e84f8c9b41635565f3c AS licenses
WORKDIR /src
COPY go.mod go.sum ./
COPY tools/go.mod tools/go.sum tools/
RUN go mod download \
 && go -C tools build -o /usr/local/bin/go-licenses github.com/google/go-licenses/v2
COPY . .
COPY --from=ui /src/internal/webui/dist/third-party-licenses.txt /tmp/third-party-ui.txt
ARG TARGETOS TARGETARCH
RUN mkdir -p /out/panel /out/agent /out/webui \
 && cp LICENSE /out/panel/LICENSE && cp LICENSE /out/agent/LICENSE \
 && export GOOS=$TARGETOS GOARCH=$TARGETARCH \
 && scripts/third-party-go.sh go-licenses ./cmd/panel > /out/webui/third-party-go.txt \
 && { cat /out/webui/third-party-go.txt && echo && cat /tmp/third-party-ui.txt; } > /out/panel/THIRD_PARTY \
 && scripts/third-party-go.sh go-licenses ./cmd/agent > /out/agent/THIRD_PARTY

FROM --platform=$BUILDPLATFORM golang:1.27.5-trixie@sha256:0927a69e8e51ee2a7c8a9eebd81faf0dc9b363f3192a7e84f8c9b41635565f3c AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=ui /src/internal/webui/dist/ internal/webui/dist/
# The licenses of the Go modules of the panel next to the UI, so that the
# About dialog lists them too (UI-024, NFR-021).
COPY --from=licenses /out/webui/third-party-go.txt internal/webui/dist/third-party-go.txt
ARG TARGETOS TARGETARCH
ARG VERSION=0.0.0-dev
ARG COMMIT=unknown
ARG BUILD_DATE=unknown
RUN ldflags="-s -w -X github.com/NightDragon1/rconductor/internal/buildinfo.Version=$VERSION \
      -X github.com/NightDragon1/rconductor/internal/buildinfo.Commit=$COMMIT \
      -X github.com/NightDragon1/rconductor/internal/buildinfo.BuildDate=$BUILD_DATE" \
 && CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags "$ldflags" \
      -o /out/panel ./cmd/panel \
 && CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags "$ldflags" \
      -o /out/agent ./cmd/agent
# Volume mount points owned by the non-root user, so named volumes start
# writable; /secrets is private to that user.
RUN mkdir -p /out/panel-root/data /out/panel-root/backups /out/agent-root \
 && install -d -m 0700 /out/panel-root/secrets /out/agent-root/secrets

FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5 AS panel
ARG VERSION=0.0.0-dev
ARG COMMIT=unknown
LABEL org.opencontainers.image.title="RCONductor panel" \
      org.opencontainers.image.source="https://github.com/NightDragon1/rconductor" \
      org.opencontainers.image.licenses="AGPL-3.0-or-later" \
      org.opencontainers.image.version="$VERSION" \
      org.opencontainers.image.revision="$COMMIT" \
      org.opencontainers.image.authors="NightDragon (ShadowGhost.NET)"
COPY --from=licenses /out/panel/ /licenses/
COPY --from=build --chown=65532:65532 /out/panel-root/ /
COPY --from=build /out/panel /usr/local/bin/rconductor-panel
USER 65532:65532
# Web port and agent port (D-032).
EXPOSE 8080 8443
VOLUME ["/data", "/secrets", "/backups"]
# NFR-020; the Compose files name it too.
HEALTHCHECK --interval=30s --timeout=5s --start-period=30s --retries=3 \
  CMD ["/usr/local/bin/rconductor-panel", "health"]
ENTRYPOINT ["/usr/local/bin/rconductor-panel"]

FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5 AS agent
ARG VERSION=0.0.0-dev
ARG COMMIT=unknown
LABEL org.opencontainers.image.title="RCONductor agent" \
      org.opencontainers.image.source="https://github.com/NightDragon1/rconductor" \
      org.opencontainers.image.licenses="AGPL-3.0-or-later" \
      org.opencontainers.image.version="$VERSION" \
      org.opencontainers.image.revision="$COMMIT" \
      org.opencontainers.image.authors="NightDragon (ShadowGhost.NET)"
COPY --from=licenses /out/agent/ /licenses/
COPY --from=build --chown=65532:65532 /out/agent-root/ /
COPY --from=build /out/agent /usr/local/bin/rconductor-agent
# Non-root; the Docker socket is reached through its group (group_add with
# the socket's GID) or a socket proxy (revision 2.3 candidate 7). The agent
# opens no port (AGT-011).
USER 65532:65532
VOLUME ["/secrets"]
# NFR-020; the Compose files name it too.
HEALTHCHECK --interval=30s --timeout=5s --start-period=30s --retries=3 \
  CMD ["/usr/local/bin/rconductor-agent", "health"]
ENTRYPOINT ["/usr/local/bin/rconductor-agent"]

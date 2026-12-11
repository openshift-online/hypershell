# syntax=docker/dockerfile:1
# HI pins: hi/nodejs builder (UI bundle), hi/go builder (BFF), hi/static runtime.
# BUILDARCH selects native toolchains (avoid qemu for vite/esbuild and the Go
# compiler); TARGETARCH selects the runtime and GOARCH. Bump amd64 and arm64
# tags together.
ARG BUILDARCH
ARG TARGETARCH

# Stamp the source commit into the binary (reported at /healthz and in the UI
# runtime config). Konflux passes the cloned commit; local builds default it.
ARG GIT_VERSION=unknown
ARG BUILD_TIME=unknown

# ---------------------------------------------------------------------------
# Stage 1 - build the React UI bundles: the dashboard (packages/fleet-dashboard-ui
# -> dist/) and the spec viewer it hosts at /specs/ (packages/spec-viewer-ui).
# The spec viewer bundle holds code only; it downloads the specs from GitHub at
# runtime, because the specs name fleet instances (firewall, §3.5).
# ---------------------------------------------------------------------------
FROM --platform=linux/amd64 registry.access.redhat.com/hi/nodejs:24.18.1-builder@sha256:7d3b87dbb6bbf8fc85c865f8a00c5355961dae0e0e4ead15d530af3c8d6e3ebe AS ui-build-amd64
FROM --platform=linux/arm64 registry.access.redhat.com/hi/nodejs:24.18.1-builder@sha256:5034714f7a4bdd7423231f880b0863b8e69c5aa9b8f5ab69ed1cd1e76760f0e0 AS ui-build-arm64
FROM --platform=linux/${BUILDARCH} ui-build-${BUILDARCH} AS ui-build

USER root
# Install the pinned pnpm CLI from the Hermeto-prefetched npm bootstrap
# (prefetch/pnpm). `npm ci --prefer-offline` resolves pnpm from the prefetched
# cache so the build is hermetic (no network); outside Hermeto it falls back to
# the registry. Replaces the networked scripts/bootstrap_pnpm.sh for the image
# build while CI keeps using that script.
COPY prefetch/pnpm/package.json prefetch/pnpm/package-lock.json /opt/pnpm-bootstrap/
RUN npm ci --prefix /opt/pnpm-bootstrap --prefer-offline --ignore-scripts --no-audit --no-fund --no-progress \
  && ln -sf /opt/pnpm-bootstrap/node_modules/.bin/pnpm /usr/local/bin/pnpm \
  && test "$(pnpm --version)" = "11.15.1"
USER ${CONTAINER_DEFAULT_USER}

WORKDIR /app

# Workspace manifests first for layer caching, then install, then sources.
# .npmrc carries Hermeto's injected registry redirect to the prefetched pnpm
# cache during hermetic builds; a benign committed copy keeps local builds working.
COPY --chown=${CONTAINER_DEFAULT_USER} package.json pnpm-lock.yaml pnpm-workspace.yaml .npmrc ./
COPY --chown=${CONTAINER_DEFAULT_USER} packages/fleet-dashboard-ui/package.json packages/fleet-dashboard-ui/package.json
COPY --chown=${CONTAINER_DEFAULT_USER} packages/spec-viewer-ui/package.json packages/spec-viewer-ui/package.json
# Hermetic-build registry alignment (see components/web-console/Dockerfile). In a
# Hermeto build, align pnpm-workspace.yaml's default registry with the injected
# file:// cache and trust the rewritten lockfile; no-op for local builds.
RUN if grep -qE '^registry=file:' .npmrc 2>/dev/null; then \
      reg="$(grep -E '^registry=file:' .npmrc | head -1 | cut -d= -f2-)"; \
      sed -i -E "s#^(  default: ).*#\\1${reg}#" pnpm-workspace.yaml; \
      sed -i -E "s#^(trustLockfile: ).*#\\1true#" pnpm-workspace.yaml; \
    fi
RUN pnpm install --frozen-lockfile \
  --filter @openshift-online/hypershell-fleet-dashboard-ui... \
  --filter @openshift-online/hypershell-spec-viewer-ui...

COPY --chown=${CONTAINER_DEFAULT_USER} packages/fleet-dashboard-ui packages/fleet-dashboard-ui
RUN pnpm --filter @openshift-online/hypershell-fleet-dashboard-ui run build

COPY --chown=${CONTAINER_DEFAULT_USER} packages/spec-viewer-ui packages/spec-viewer-ui
RUN pnpm --filter @openshift-online/hypershell-spec-viewer-ui run build

# ---------------------------------------------------------------------------
# Stage 2 - build the static Go BFF with the UI bundle embedded
# ---------------------------------------------------------------------------
FROM registry.access.redhat.com/hi/go:1.26.11@sha256:75c5e8cdcf343d2be2b08b5f3b6413478cd4eb15eb61e600297755de8de3b0e0 AS go-amd64
FROM registry.access.redhat.com/hi/go:1.26.11@sha256:f99d123cb78c9d5f8d8298ab8e5c604c0659785ef30640b1c4b5e3f46330a1a0 AS go-arm64
FROM go-${BUILDARCH} AS builder

WORKDIR /workspace

COPY components/fleet-dashboard/go.mod components/fleet-dashboard/go.sum ./
RUN go mod download

COPY components/fleet-dashboard/cmd/ cmd/
COPY components/fleet-dashboard/pkg/ pkg/
COPY components/fleet-dashboard/web/ web/

# Drop the built UI bundle into the embed root before compiling, so the binary
# is self-contained (single artifact, served with an SPA fallback).
COPY --from=ui-build /app/packages/fleet-dashboard-ui/dist/ web/dist/
COPY --from=ui-build /app/packages/spec-viewer-ui/dist/ web/dist/specs/

ARG GIT_VERSION
ARG BUILD_TIME
ARG TARGETARCH
# Konflux passes no build time, so stamp the compile time (UTC, RFC 3339) unless
# one was passed in. The UI shows it next to the commit (SDLC-VIS-07).
RUN build_time="${BUILD_TIME}"; \
  if [ -z "${build_time}" ] || [ "${build_time}" = "unknown" ]; then \
    build_time="$(date -u +%Y-%m-%dT%H:%M:%SZ)"; \
  fi; \
  CGO_ENABLED=0 GOOS=linux GOARCH="${TARGETARCH}" go build -mod=mod -ldflags="-s -w \
  -X github.com/openshift-online/hypershell/components/fleet-dashboard/pkg/version.Version=${GIT_VERSION} \
  -X 'github.com/openshift-online/hypershell/components/fleet-dashboard/pkg/version.BuildTime=${build_time}'" \
  -o fleet-dashboard ./cmd/fleet-dashboard

# ---------------------------------------------------------------------------
# Stage 3 - distroless static runtime (no shell, non-root)
# ---------------------------------------------------------------------------
FROM registry.access.redhat.com/hi/static:1787099997@sha256:3d43712a61ce01c7049e983e7f4c4609aaad7582c7bbd930b57372f82c446f98 AS static-amd64
FROM registry.access.redhat.com/hi/static:1787099997@sha256:2ccd532da5e8868a92f479a7268a2fce65279c1f7c8a8dd0880d399c04d6a356 AS static-arm64
FROM static-${TARGETARCH}

COPY --from=builder /workspace/fleet-dashboard /usr/local/bin/

# 8080 = HTTP (fronted by oauth-proxy in the pod); 9090 = /metrics.
EXPOSE 8080
EXPOSE 9090

ENTRYPOINT ["/usr/local/bin/fleet-dashboard"]

LABEL org.opencontainers.image.title="HyperShell Fleet Dashboard" \
      org.opencontainers.image.description="Read-only fleet operational dashboard (BFF + embedded UI)" \
      org.opencontainers.image.version="0.0.1"

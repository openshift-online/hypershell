# syntax=docker/dockerfile:1
# HI pins are the per-arch manifests from hi/go:1.26.11 and hi/static:1787099997.
# BUILDARCH selects a native Go toolchain; TARGETARCH selects the runtime and GOARCH.
# Bump amd64 and arm64 together when changing tags.
ARG BUILDARCH
ARG TARGETARCH

FROM registry.access.redhat.com/hi/go:1.26.11@sha256:75c5e8cdcf343d2be2b08b5f3b6413478cd4eb15eb61e600297755de8de3b0e0 AS go-amd64
FROM registry.access.redhat.com/hi/go:1.26.11@sha256:f99d123cb78c9d5f8d8298ab8e5c604c0659785ef30640b1c4b5e3f46330a1a0 AS go-arm64
FROM go-${BUILDARCH} AS builder

WORKDIR /workspace

COPY go.mod go.sum ./
RUN go mod edit -dropreplace github.com/openshift-online/rh-trex-ai/components/api-server && go mod download

COPY cmd/ cmd/
COPY pkg/ pkg/
COPY plugins/ plugins/
COPY openapi/ openapi/

# Embed the version and build time in the API binary.
ARG GIT_VERSION=unknown
ARG BUILD_TIME=unknown
ARG TARGETARCH
# GO_COVERAGE=true builds a coverage-instrumented binary for local Kind runs
# (KIND_COVERAGE=true, specs/platform/local-development.spec.md DEV-LOC-18).
# Release builds leave it off.
ARG GO_COVERAGE=false
RUN cover_flags=""; \
  if [ "${GO_COVERAGE}" = "true" ]; then \
    cover_flags="-cover -covermode=atomic -coverpkg=github.com/openshift-online/hypershell/components/api-server/..."; \
  fi; \
  build_time="${BUILD_TIME}"; \
  if [ -z "${build_time}" ] || [ "${build_time}" = "unknown" ]; then \
    build_time="$(date -u +%Y-%m-%dT%H:%M:%SZ)"; \
  fi; \
  CGO_ENABLED=0 GOOS=linux GOARCH="${TARGETARCH}" go build -mod=mod ${cover_flags} -ldflags="-s -w \
  -X github.com/openshift-online/hypershell/components/api-server/pkg/api.Version=${GIT_VERSION} \
  -X 'github.com/openshift-online/hypershell/components/api-server/pkg/api.BuildTime=${build_time}'" \
  -o hypershell ./cmd/hypershell

FROM registry.access.redhat.com/hi/static:1787099997@sha256:3d43712a61ce01c7049e983e7f4c4609aaad7582c7bbd930b57372f82c446f98 AS static-amd64
FROM registry.access.redhat.com/hi/static:1787099997@sha256:2ccd532da5e8868a92f479a7268a2fce65279c1f7c8a8dd0880d399c04d6a356 AS static-arm64
FROM static-${TARGETARCH}

COPY --from=builder /workspace/hypershell /usr/local/bin/

EXPOSE 8000
EXPOSE 9000

ENTRYPOINT ["/usr/local/bin/hypershell"]
CMD ["serve"]

LABEL org.opencontainers.image.title="HyperShell API Server" \
      org.opencontainers.image.description="REST + gRPC API server for HyperShell fleet management" \
      org.opencontainers.image.version="0.0.1"

# syntax=docker/dockerfile:1
# HI pins are the per-arch manifests from hi/go:1.26.11 and hi/static:1787099997.
# BUILDARCH selects a native Go toolchain; TARGETARCH selects the runtime and GOARCH.
# Bump amd64 and arm64 together when changing tags.
ARG BUILDARCH=amd64
ARG TARGETARCH=amd64

FROM registry.access.redhat.com/hi/go:1.26.11@sha256:75c5e8cdcf343d2be2b08b5f3b6413478cd4eb15eb61e600297755de8de3b0e0 AS go-amd64
FROM registry.access.redhat.com/hi/go:1.26.11@sha256:f99d123cb78c9d5f8d8298ab8e5c604c0659785ef30640b1c4b5e3f46330a1a0 AS go-arm64
FROM go-${BUILDARCH} AS builder

WORKDIR /workspace

COPY go.mod go.sum ./
RUN go mod download

COPY cmd/ cmd/
COPY pkg/ pkg/
COPY data/ data/

# All download targets travel in the same scanned image as the runnable CLI.
COPY build-release.sh ./
RUN sh build-release.sh
ARG TARGETARCH
RUN cp "dist/hsctl-linux-${TARGETARCH}" hsctl

FROM registry.access.redhat.com/hi/static:1787099997@sha256:3d43712a61ce01c7049e983e7f4c4609aaad7582c7bbd930b57372f82c446f98 AS static-amd64
FROM registry.access.redhat.com/hi/static:1787099997@sha256:2ccd532da5e8868a92f479a7268a2fce65279c1f7c8a8dd0880d399c04d6a356 AS static-arm64
FROM static-${TARGETARCH}

COPY --from=builder /workspace/hsctl /usr/local/bin/
COPY --from=builder /workspace/dist/ /releases/

ENTRYPOINT ["/usr/local/bin/hsctl"]

LABEL org.opencontainers.image.title="HyperShell CLI" \
      org.opencontainers.image.description="Command line tool for the HyperShell API server" \
      org.opencontainers.image.version="0.0.1"

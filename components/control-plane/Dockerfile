# syntax=docker/dockerfile:1
# HI pins are the per-arch manifests from hi/go:1.27.5 and hi/static:1787099997.
# BUILDARCH selects a native Go toolchain; TARGETARCH selects the runtime and GOARCH.
# Bump amd64 and arm64 together when changing tags.
ARG BUILDARCH
ARG TARGETARCH
# Lead-time build metadata (OBS-SLI-09): the source commit and build time stamped
# into the controller binary through linker flags. Konflux passes GIT_VERSION (the
# cloned commit); BUILD_TIME defaults to the image build time computed below when
# no explicit value is supplied, so a production image never reports "unknown".
ARG GIT_VERSION=unknown
ARG BUILD_TIME=unknown

FROM registry.access.redhat.com/hi/go:1.27.5@sha256:e067a7891a37f02ca140589a788a4880a12a5e06491582702d8ab37dbfe0b3e9 AS go-amd64
FROM registry.access.redhat.com/hi/go:1.27.5@sha256:49f223652a2f4c1f1b53463fe54f4b9311ed8c0c536bbf3d7617c0235a586251 AS go-arm64
FROM go-${BUILDARCH} AS builder

WORKDIR /workspace

# Build Helm from the pinned, Hermeto-prefetched tool module in
# components/control-plane/tools/helm. That module carries a Go `tool` directive
# on helm.sh/helm/v3/cmd/helm (v3.20.2, pinned in its go.mod) so Helm's full dependency tree is tracked
# in go.sum and resolved through Hermeto, letting this build run hermetically
# (no network `go install`). CGO_ENABLED=0 produces a static binary for the
# distroless runtime. Each Konflux build is native (BUILDARCH == TARGETARCH), so
# one build serves both chart packaging in this stage and the runtime copy.
ARG TARGETARCH
COPY components/control-plane/tools/helm/go.mod components/control-plane/tools/helm/go.sum components/control-plane/tools/helm/
RUN cd components/control-plane/tools/helm && \
    CGO_ENABLED=0 GOOS=linux GOARCH="${TARGETARCH}" go build -mod=mod -o /usr/local/bin/helm helm.sh/helm/v3/cmd/helm && \
    cp /usr/local/bin/helm /workspace/helm-runtime

COPY components/api-server/go.mod components/api-server/go.sum components/api-server/
COPY components/cli/go.mod components/cli/go.sum components/cli/
COPY components/control-plane/go.mod components/control-plane/go.sum components/control-plane/

RUN cd components/control-plane && GOPRIVATE=github.com/openshift-online/rh-trex-ai go mod download

COPY components/api-server/cmd/ components/api-server/cmd/
COPY components/api-server/pkg/ components/api-server/pkg/
COPY components/api-server/plugins/ components/api-server/plugins/
COPY components/api-server/openapi/ components/api-server/openapi/
COPY components/api-server/proto/ components/api-server/proto/
# The control plane imports components/cli/pkg/kustomize (the shared Kustomize
# renderer) via a `replace => ../cli`; kustomize.go imports no other cli packages.
COPY components/cli/pkg/kustomize/ components/cli/pkg/kustomize/
COPY components/control-plane/cmd/ components/control-plane/cmd/
COPY components/control-plane/internal/ components/control-plane/internal/
COPY components/control-plane/pkg/ components/control-plane/pkg/

ARG TARGETARCH
# Re-declare the build-metadata args in this stage so the go build below can stamp
# them into the binary through -ldflags -X (OBS-SLI-09).
ARG GIT_VERSION
ARG BUILD_TIME
# GO_COVERAGE=true builds a coverage-instrumented binary for local Kind runs
# (KIND_COVERAGE=true, specs/platform/local-development.spec.md DEV-LOC-18).
# Release builds leave it off.
ARG GO_COVERAGE=false
# Fail the build early if the supported OpenShell release was not supplied, so a
# controller image can never publish an empty app.hypershell.openshell.version
# label (specs/platform/openshell-image-auto-update.spec.md, CICD-IMG-05). The
# final distroless stage has no shell, so this build-time guard lives here.
ARG OPENSHELL_TAG
RUN test -n "${OPENSHELL_TAG}" || { \
    echo "ERROR: OPENSHELL_TAG build-arg is required (run make sync-openshell-version)" >&2; \
    exit 1; \
  }
RUN cover_flags=""; \
  if [ "${GO_COVERAGE}" = "true" ]; then \
    cover_flags="-cover -covermode=atomic -coverpkg=github.com/openshift-online/hypershell/components/control-plane/..."; \
  fi; \
  build_time="${BUILD_TIME}"; \
  if [ -z "${build_time}" ] || [ "${build_time}" = "unknown" ]; then \
    build_time="$(date -u +%Y-%m-%dT%H:%M:%SZ)"; \
  fi; \
  cd components/control-plane && CGO_ENABLED=0 GOOS=linux GOARCH="${TARGETARCH}" go build -mod=mod ${cover_flags} -ldflags="-s -w \
    -X github.com/openshift-online/hypershell/components/control-plane/pkg/version.Version=${GIT_VERSION} \
    -X 'github.com/openshift-online/hypershell/components/control-plane/pkg/version.BuildTime=${build_time}'" \
    -o /workspace/hypershell-controller ./cmd/hypershell-controller && \
  CGO_ENABLED=0 GOOS=linux GOARCH="${TARGETARCH}" go build -mod=mod ${cover_flags} -ldflags="-s -w \
    -X github.com/openshift-online/hypershell/components/control-plane/pkg/version.Version=${GIT_VERSION} \
    -X 'github.com/openshift-online/hypershell/components/control-plane/pkg/version.BuildTime=${build_time}'" \
    -o /workspace/hypershell-policy-interceptor ./cmd/hypershell-policy-interceptor

# Go's package action IDs cover the verifier's selected sources, embeds,
# toolchain, compile settings and imports. Record the complete native graph
# for each architecture, without linking unrelated controller packages.
RUN cd components/control-plane && \
    CGO_ENABLED=0 GOOS=linux GOARCH="${TARGETARCH}" go list -mod=mod -trimpath -deps -export \
      -f '{{if .BuildID}}{{.ImportPath}} {{.BuildID}}{{end}}' ./internal/appsverifier > /workspace/verifier.inputs && \
    test -s /workspace/verifier.inputs

# Package Helm chart from the vendored source tree in charts/openshell.
# The chart source is committed to the repository (no network access needed),
# which is required for Konflux hermetic builds. When bumping OPENSHELL_VERSION,
# update charts/openshell/ by extracting the chart from the new upstream tag.
#
# The committed Chart.yaml keeps upstream's 0.0.0 placeholders (it is replaced
# wholesale on every bump), so the build stamps the real version from
# OPENSHELL_TAG (OSG-HELM-07, CICD-IMG-07): version is the tag without its
# leading "v" plus "+hs" SemVer build metadata marking the HyperShell-local
# chart patches (v0.1.10-rhaiv.0 -> 0.1.10-rhaiv.0+hs); appVersion is the tag.
# The control plane sets every rendered image explicitly, so appVersion never
# becomes an image tag (OSG-HELM-07.02).
COPY charts/openshell /tmp/chart-source/openshell
RUN mkdir -p /workspace/charts && \
    helm package /tmp/chart-source/openshell \
      --version "${OPENSHELL_TAG#v}+hs" --app-version "${OPENSHELL_TAG}" \
      --destination /workspace/charts/ && \
    mv /workspace/charts/*.tgz /workspace/charts/openshell.tgz

FROM registry.access.redhat.com/hi/static:1787099997@sha256:3d43712a61ce01c7049e983e7f4c4609aaad7582c7bbd930b57372f82c446f98 AS static-amd64
FROM registry.access.redhat.com/hi/static:1787099997@sha256:2ccd532da5e8868a92f479a7268a2fce65279c1f7c8a8dd0880d399c04d6a356 AS static-arm64
FROM static-${TARGETARCH}

COPY --from=builder --chown=1001:0 /workspace/hypershell-controller /usr/local/bin/
# The policy interceptor sidecar (PLAT-PGP-09) ships in this image as a second
# binary; the controller runs it in each gateway pod at its own image digest.
COPY --from=builder --chown=1001:0 /workspace/hypershell-policy-interceptor /usr/local/bin/
COPY --from=builder --chown=1001:0 /workspace/charts/ /charts/
COPY --from=builder --chown=1001:0 /workspace/helm-runtime /usr/local/bin/helm

# Keep this the final COPY. The publisher also handles squashed Buildah layers.
COPY --from=builder --chown=1001:0 /workspace/verifier.inputs /usr/share/hypershell/verifier.inputs

ENTRYPOINT ["/usr/local/bin/hypershell-controller"]

LABEL org.opencontainers.image.title="HyperShell Controller" \
      org.opencontainers.image.description="Control plane that reconciles HyperShell resources via gRPC watch streams" \
      org.opencontainers.image.version="0.0.1"

# The single OpenShell gateway and supervisor release this controller build
# supports, sourced from OPENSHELL_TAG in OPENSHELL_VERSION
# (specs/platform/openshell-image-auto-update.spec.md, CICD-IMG-01..06). This is
# distinct from org.opencontainers.image.version above, which is the controller's
# own version; it is never a list, range, or wildcard. Local builds pass
# --build-arg OPENSHELL_TAG straight from OPENSHELL_VERSION; the Konflux pipelines
# pass it through build-args that `make sync-openshell-version` stamps and
# `make check-openshell-version` validates, so OPENSHELL_VERSION stays the single
# source of truth.
ARG OPENSHELL_TAG
LABEL app.hypershell.openshell.version="${OPENSHELL_TAG}"

# Release pipeline verification: force an on-push build to confirm bundle creation (no-op).

#!/usr/bin/env bash
set -euo pipefail
root=$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "${tmp}"' EXIT
unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE
mkdir -p "${tmp}/repo/components/control-plane" "${tmp}/repo/components/api-server/pkg" "${tmp}/repo/components/api-server/plugins/gateways" "${tmp}/repo/.tekton" "${tmp}/bin"
git -C "${tmp}/repo" init -q
git -C "${tmp}/repo" config user.name test
git -C "${tmp}/repo" config user.email test@example.com
printf 'source\n' > "${tmp}/repo/components/control-plane/app"
printf 'api source\n' > "${tmp}/repo/components/api-server/pkg/app"
cat > "${tmp}/repo/components/control-plane/Dockerfile" <<'DOCKERFILE'
RUN cd components/control-plane/tools/helm && CGO_ENABLED=0 go build -o /usr/local/bin/helm helm.sh/helm/v3/cmd/helm
RUN cd components/control-plane && CGO_ENABLED=0 go build -o /workspace/controller \
    ./cmd/controller
RUN cd components/control-plane && CGO_ENABLED=0 go list -deps ./internal/verifier > /workspace/inputs
DOCKERFILE
git -C "${tmp}/repo" add .
git -C "${tmp}/repo" commit -qm 'source'
source_sha=$(git -C "${tmp}/repo" rev-parse HEAD)
printf 'pipeline\n' > "${tmp}/repo/.tekton/controller.yaml"
git -C "${tmp}/repo" add .
git -C "${tmp}/repo" commit -qm 'pipeline only'
pipeline_sha=$(git -C "${tmp}/repo" rev-parse HEAD)
cat > "${tmp}/bin/skopeo" <<'STUB'
#!/usr/bin/env bash
[[ "${3##*:}" == "${PUBLISHED_SHA}" ]]
STUB
chmod +x "${tmp}/bin/skopeo"
# Stand in for "go list": log the call, then print GO_STUB_DIRS
# (repository-relative, "-" for none) as package directories, plus a
# control-plane and a standard-library directory that the resolver must drop.
# Fail, like Go without a module, when it is unset or GOARCH is
# GO_STUB_FAIL_ARCH.
cat > "${tmp}/bin/go" <<'STUB'
#!/usr/bin/env bash
echo "${GOOS} ${GOARCH} ${CGO_ENABLED} ${GOWORK} ${GOFLAGS} $*" >> "${GO_STUB_LOG}"
test -n "${GO_STUB_DIRS:-}" || exit 1
test "${GOARCH}" != "${GO_STUB_FAIL_ARCH:-}" || exit 1
root=$(cd ../.. && pwd -P)
printf '%s\n' /usr/lib/golang/src/fmt "${root}/components/control-plane/internal/app"
for d in ${GO_STUB_DIRS}; do
  test "${d}" = - || printf '%s\n' "${root}/${d}"
done
STUB
chmod +x "${tmp}/bin/go"
export GO_STUB_LOG="${tmp}/go.log"
export PATH="${tmp}/bin:${PATH}" KONFLUX_REGISTRY=registry.example/test PUBLISHED_SHA="${source_sha}"
source "${root}/scripts/openshell-upgrade-test/image-resolver.sh"
ref=$(main_image "${tmp}/repo" hypershell-control-plane-main components/control-plane .tekton/controller.yaml)
[[ "${ref}" == "${KONFLUX_REGISTRY}/hypershell-control-plane-main:${source_sha}" ]]
export PUBLISHED_SHA="${pipeline_sha}"
ref=$(main_image "${tmp}/repo" hypershell-control-plane-main components/control-plane .tekton/controller.yaml)
[[ "${ref}" == "${KONFLUX_REGISTRY}/hypershell-control-plane-main:${pipeline_sha}" ]]
# A main commit can change only agent documentation under api-server. The
# controller Dockerfile does not copy it, so the prior image remains valid.
printf 'agent rules\n' > "${tmp}/repo/components/api-server/AGENTS.md"
git -C "${tmp}/repo" add .
git -C "${tmp}/repo" commit -qm 'api documentation only'
ref=$(main_image "${tmp}/repo" hypershell-control-plane-main components/control-plane .tekton/controller.yaml)
[[ "${ref}" == "${KONFLUX_REGISTRY}/hypershell-control-plane-main:${pipeline_sha}" ]]
# A plugin's Go test does not enter the controller binary unless embedded.
printf 'package gateways\n' > "${tmp}/repo/components/api-server/plugins/gateways/integration_test.go"
git -C "${tmp}/repo" add .
git -C "${tmp}/repo" commit -qm 'plugin test only'
ref=$(main_image "${tmp}/repo" hypershell-control-plane-main components/control-plane .tekton/controller.yaml)
[[ "${ref}" == "${KONFLUX_REGISTRY}/hypershell-control-plane-main:${pipeline_sha}" ]]
printf '//go:embed integration_test.go\n' > "${tmp}/repo/components/api-server/plugins/gateways/embed.go"
git -C "${tmp}/repo" add .
git -C "${tmp}/repo" commit -qm 'embed plugin test'
if main_image "${tmp}/repo" hypershell-control-plane-main components/control-plane .tekton/controller.yaml; then
  echo 'incorrectly accepted an image when plugin files may be embedded' >&2
  exit 1
fi
git -C "${tmp}/repo" reset -q --hard HEAD~1
# In contrast, copied API code is a real image input and cannot be crossed.
printf 'changed API source\n' > "${tmp}/repo/components/api-server/pkg/app"
git -C "${tmp}/repo" add .
git -C "${tmp}/repo" commit -qm 'unpublished api source change'
if main_image "${tmp}/repo" hypershell-control-plane-main components/control-plane .tekton/controller.yaml; then
  echo 'incorrectly accepted an image with different API source' >&2
  exit 1
fi
git -C "${tmp}/repo" reset -q --hard HEAD~1
printf 'changed source\n' > "${tmp}/repo/components/control-plane/app"
git -C "${tmp}/repo" add .
git -C "${tmp}/repo" commit -qm 'unpublished source change'
if main_image "${tmp}/repo" hypershell-control-plane-main components/control-plane .tekton/controller.yaml; then
  echo 'incorrectly accepted an image with different source' >&2
  exit 1
fi
git -C "${tmp}/repo" reset -q --hard HEAD~1
# Without a package list, every copied API package is an input, so an
# unpublished change to a plugin's code cannot be crossed.
printf 'changed plugin source\n' > "${tmp}/repo/components/api-server/plugins/gateways/validation.go"
git -C "${tmp}/repo" add .
git -C "${tmp}/repo" commit -qm 'unpublished plugin source change'
if main_image "${tmp}/repo" hypershell-control-plane-main components/control-plane .tekton/controller.yaml; then
  echo 'incorrectly accepted an image when the controller packages are unknown' >&2
  exit 1
fi
# The controller compiles only the API packages its module imports. A change
# to a plugin it does not import (an API-only fix) keeps the prior image valid.
export GO_STUB_DIRS=components/api-server/pkg
: > "${GO_STUB_LOG}"
ref=$(main_image "${tmp}/repo" hypershell-control-plane-main components/control-plane .tekton/controller.yaml)
test "${ref}" = "${KONFLUX_REGISTRY}/hypershell-control-plane-main:${pipeline_sha}"
# Go lists the whole controller module for each image architecture, the way
# the image build runs Go.
expected='linux amd64 0 off -mod=readonly list -deps -f {{.Dir}} ./...
linux arm64 0 off -mod=readonly list -deps -f {{.Dir}} ./...'
test "$(cat "${GO_STUB_LOG}")" = "${expected}"
# Any doubt about the controller's packages restores the full comparison.
for mode in fail-arm64 no-api-packages local-changes build-tags; do
  case "${mode}" in
    fail-arm64) export GO_STUB_FAIL_ARCH=arm64 ;;
    no-api-packages) export GO_STUB_DIRS=- ;;
    local-changes) printf 'edit\n' > "${tmp}/repo/components/control-plane/app" ;;
    build-tags)
      printf 'RUN cd components/control-plane && go build -tags fips -o /workspace/x ./cmd/x\n' \
        >> "${tmp}/repo/components/control-plane/Dockerfile"
      git -C "${tmp}/repo" commit -qam 'build with tags' ;;
  esac
  if main_image "${tmp}/repo" hypershell-control-plane-main components/control-plane .tekton/controller.yaml \
    2> "${tmp}/err"; then
    echo "incorrectly accepted an image (${mode})" >&2
    exit 1
  fi
  if ! grep -q 'comparing all copied API code' "${tmp}/err"; then
    echo "did not fall back to the full comparison (${mode})" >&2
    cat "${tmp}/err" >&2
    exit 1
  fi
  unset GO_STUB_FAIL_ARCH
  export GO_STUB_DIRS=components/api-server/pkg
  git -C "${tmp}/repo" checkout -q -- .
done
git -C "${tmp}/repo" reset -q --hard HEAD~1
ref=$(main_image "${tmp}/repo" hypershell-control-plane-main components/control-plane .tekton/controller.yaml)
test "${ref}" = "${KONFLUX_REGISTRY}/hypershell-control-plane-main:${pipeline_sha}"
# A change to an imported API package still cannot be crossed.
printf 'changed API source\n' > "${tmp}/repo/components/api-server/pkg/app"
git -C "${tmp}/repo" add .
git -C "${tmp}/repo" commit -qm 'unpublished imported api source change'
if main_image "${tmp}/repo" hypershell-control-plane-main components/control-plane .tekton/controller.yaml; then
  echo 'incorrectly accepted an image with different imported API source' >&2
  exit 1
fi
unset GO_STUB_DIRS
# The real controller Dockerfile is a plain build of the control-plane module,
# also when a comment sits inside a continued RUN.
controller_build_is_plain "${root}/components/control-plane/Dockerfile"
cat > "${tmp}/Dockerfile" <<'DOCKERFILE'
RUN cd components/control-plane && \
# build the controller
    CGO_ENABLED=0 go build -o /w/c ./cmd/c
DOCKERFILE
controller_build_is_plain "${tmp}/Dockerfile"
# Builds that can compile packages outside the module's graph are refused.
bad_builds=(
  'RUN cd components/control-plane && go build -tags fips ./cmd/c'
  'ENV GOFLAGS=-tags=fips'
  'ENV GOEXPERIMENT=boringcrypto'
  'RUN <<EOF'
  'RUN cd components/api-server && go build ./cmd/api'
  'RUN go build ./components/api-server/cmd/api'
  'RUN cd components/control-plane && go -C ../api-server build .'
  'RUN cd components/control-plane/tools/helm && go build helm && cd ../../../api-server && go build .'
  'RUN cd components/control-plane && CGO_ENABLED=0 go build ../api-server/cmd/api'
  'RUN cd components/control-plane && CGO_ENABLED=0 go build github.com/openshift-online/hypershell/components/api-server/cmd/api'
  'RUN cd components/control-plane && CGO_ENABLED=1 go build ./cmd/c'
  'RUN cd components/control-plane && go build ./cmd/c'
  'RUN cd components/control-plane && CGO_ENABLED=0 go build ./cmd/a && go build ./cmd/b'
  'RUN cd components/control-plane && CGO_ENABLED=0 go build -overlay /o.json ./cmd/c'
  'RUN cd components/control-plane && CGO_ENABLED=0 go build -modfile /go.mod ./cmd/c'
  'RUN cd components/control-plane && CGO_ENABLED=0 go build ./cmd/c && cd /src/api && CGO_ENABLED=0 go build .'
  'RUN CGO_ENABLED=0 go build ./components/api-server/cmd/api'
  'RUN cd components/control-plane && make build'
  'RUN cd components/control-plane && ./hack/build.sh'
)
for build in "${bad_builds[@]}"; do
  printf '%s\n' "${build}" > "${tmp}/Dockerfile"
  if controller_build_is_plain "${tmp}/Dockerfile" 2> /dev/null; then
    echo "incorrectly accepted the build: ${build}" >&2
    exit 1
  fi
done
echo 'image resolver: passed'

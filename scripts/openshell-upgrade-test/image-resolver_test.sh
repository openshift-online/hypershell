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
# Stand in for "go list": print GO_STUB_DIRS (repository-relative) as package
# directories, plus a control-plane and a standard-library directory that the
# resolver must drop. Fail, like Go without a module, when it is unset.
cat > "${tmp}/bin/go" <<'STUB'
#!/usr/bin/env bash
test -n "${GO_STUB_DIRS:-}" || exit 1
root=$(cd ../.. && pwd -P)
printf '%s\n' /usr/lib/golang/src/fmt "${root}/components/control-plane/internal/app"
for d in ${GO_STUB_DIRS}; do printf '%s\n' "${root}/${d}"; done
STUB
chmod +x "${tmp}/bin/go"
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
# The controller compiles only the API packages it imports. A change to a
# plugin it does not import (an API-only fix) keeps the prior image valid.
export GO_STUB_DIRS=components/api-server/pkg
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
echo 'image resolver: passed'

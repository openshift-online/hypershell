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
echo 'image resolver: passed'

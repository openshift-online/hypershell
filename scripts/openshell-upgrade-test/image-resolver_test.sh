#!/usr/bin/env bash
set -euo pipefail
root=$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "${tmp}"' EXIT
unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE
mkdir -p "${tmp}/repo/components/control-plane" "${tmp}/repo/.tekton" "${tmp}/bin"
git -C "${tmp}/repo" init -q
git -C "${tmp}/repo" config user.name test
git -C "${tmp}/repo" config user.email test@example.com
printf 'source\n' > "${tmp}/repo/components/control-plane/app"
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
printf 'changed source\n' > "${tmp}/repo/components/control-plane/app"
git -C "${tmp}/repo" add .
git -C "${tmp}/repo" commit -qm 'unpublished source change'
if main_image "${tmp}/repo" hypershell-control-plane-main components/control-plane .tekton/controller.yaml; then
  echo 'incorrectly accepted an image with different source' >&2
  exit 1
fi
echo 'image resolver: passed'

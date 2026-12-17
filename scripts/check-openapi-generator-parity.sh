#!/usr/bin/env bash
# Assert that the api-server OpenAPI generation paths agree byte for byte
# (agent-runtime-images.spec.md, ARI-06): the default container path
# (Dockerfile.openapi) and the container-free JAR path
# (`make generate OPENAPI_GENERATOR=jar`) that the agent-runtime sandbox uses.
#
# The JAR comes from the same lock entry the full agent-runtime image bakes
# (components/agents/locks/full-tools-amd64.json) and is SHA-256 verified before
# use. Needs a container engine, `java`, `gofmt`, `curl`, `jq`, and
# `sha256sum` on PATH. Leaves components/api-server/pkg/api/openapi as generated
# by the JAR path.
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
api_dir="${repo_root}/components/api-server"
lock="${repo_root}/components/agents/locks/full-tools-amd64.json"
generated="pkg/api/openapi"

work="$(mktemp -d "${TMPDIR:-/tmp}/openapi-parity.XXXXXX")"
trap 'rm -rf "${work}"' EXIT

url="$(jq -er '.[] | select(.name == "openapi-generator-cli.jar") | .url' "${lock}")"
sha256="$(jq -er '.[] | select(.name == "openapi-generator-cli.jar") | .sha256' "${lock}")"
jar="${work}/openapi-generator-cli.jar"
curl --fail --silent --show-error --location --retry 3 --output "${jar}" "${url}"
printf '%s  %s\n' "${sha256}" "${jar}" | sha256sum --check --quiet
java -jar "${jar}" version

cd "${api_dir}"
make generate
cp -a "${generated}" "${work}/container"
make generate OPENAPI_GENERATOR=jar OPENAPI_GENERATOR_JAR="${jar}"
cp -a "${generated}" "${work}/jar"

if ! diff -r "${work}/container" "${work}/jar"; then
  echo "The container and JAR OpenAPI generation paths produced different output." >&2
  exit 1
fi
echo "Container and JAR OpenAPI generation paths are byte-identical ($(find "${work}/jar" -type f | wc -l) files)."

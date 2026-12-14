#!/usr/bin/env bash
# Unit test for strip-python-cyclonedx.sh and its wiring into the agent image
# definitions (specs/platform/konflux-enterprise-contract-conformance.spec.md,
# CICD-ECC-08).
set -euo pipefail

dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PASS=0
FAIL=0

check() {
  local name="$1"
  shift
  if "$@"; then
    PASS=$((PASS + 1))
  else
    FAIL=$((FAIL + 1))
    echo "FAIL: ${name}"
  fi
}

tmp="$(mktemp -d)"
trap 'rm -rf "${tmp}"' EXIT

site="${tmp}/usr/local/lib/python3.15/site-packages"
mkdir -p "${site}/filelock-4.3.3.dist-info/sboms" "${site}/pip/_vendor" \
  "${site}/rpds_py-1.0.dist-info/sboms" "${tmp}/usr/share/app"
echo '{"bomFormat":"CycloneDX","components":[]}' >"${site}/filelock-4.3.3.dist-info/sboms/filelock.cdx.json"
echo '{}' >"${site}/pip/_vendor/bom.cdx.json"
echo '<bom/>' | gzip >"${site}/pip/_vendor/other.cdx.xml.gz"
echo '{}' >"${site}/rpds_py-1.0.dist-info/sboms/rpds-py.cyclonedx.json"
echo 'Name: filelock' >"${site}/filelock-4.3.3.dist-info/METADATA"
echo '{}' >"${tmp}/usr/share/app/outside.cdx.json"

bash "${dir}/strip-python-cyclonedx.sh" "${tmp}/usr" >/dev/null

# Verifies: CICD-ECC-08.01
check "wheel SBOM removed" test ! -e "${site}/filelock-4.3.3.dist-info/sboms/filelock.cdx.json"
check "vendored JSON SBOM removed" test ! -e "${site}/pip/_vendor/bom.cdx.json"
check "compressed XML SBOM removed" test ! -e "${site}/pip/_vendor/other.cdx.xml.gz"
check "scanner-ignored name kept" test -e "${site}/rpds_py-1.0.dist-info/sboms/rpds-py.cyclonedx.json"
check "dist-info metadata kept" test -e "${site}/filelock-4.3.3.dist-info/METADATA"
check "file outside site-packages kept" test -e "${tmp}/usr/share/app/outside.cdx.json"

# Verifies: CICD-ECC-08.02
check "assemble-rootfs strips the base rootfs" \
  grep -q 'strip-python-cyclonedx.sh /rootfs/usr /rootfs' "${dir}/assemble-rootfs.sh"
for f in Containerfile.agent-runtime Containerfile.agent-runtime-slim; do
  check "${f} copies the helper into the assembler" \
    grep -q 'assemble-rootfs.sh components/agents/strip-python-cyclonedx.sh /inputs/' "${dir}/${f}"
done
check "agent-runtime strips the locked Python tools" \
  grep -q 'strip-python-cyclonedx.sh /python-tools' "${dir}/Containerfile.agent-runtime"
check "fullsend-sandbox strips pip-installed tools" \
  grep -q 'strip-python-cyclonedx.sh /usr/local' "${dir}/Containerfile.fullsend-sandbox"

echo "strip-python-cyclonedx: ${PASS} passed, ${FAIL} failed"
[ "${FAIL}" -eq 0 ]

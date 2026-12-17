#!/usr/bin/env bash
# Remove CycloneDX documents that Python packages ship inside site-packages, so
# the Konflux roxctl-scan task can index the image
# (specs/platform/konflux-enterprise-contract-conformance.spec.md, CICD-ECC-08).
#
# Why: ACS Scanner V4 (Claircore) reads every file named *.cdx.json, *.cdx.xml
# (optionally .gz) that no RPM owns as a Java SBOM. One document it cannot load
# fails the scan of the whole layer. Python wheels ship such documents under
# *.dist-info/sboms/ (PEP 770) and pip vendors one, and several of them have no
# root component or no components. The image SBOM still lists these Python
# packages from their dist-info metadata.
#
# Usage: strip-python-cyclonedx.sh DIR [RPM_ROOT]
#   DIR       directory tree to clean (for example /rootfs/usr or /usr/local)
#   RPM_ROOT  optional RPM install root; files owned by an RPM there are kept,
#             because the scanner skips them and removing them breaks rpm -V
set -euo pipefail

dir=$1
rpm_root=${2:-}

removed=0
while IFS= read -r -d '' file; do
    if [ -n "${rpm_root}" ] &&
        rpm --root "${rpm_root}" -qf "/${file#"${rpm_root%/}"/}" >/dev/null 2>&1; then
        echo "strip-python-cyclonedx: keep RPM-owned ${file}"
        continue
    fi
    rm -f -- "${file}"
    removed=$((removed + 1))
    echo "strip-python-cyclonedx: removed ${file}"
done < <(find "${dir}" -type f -path '*/site-packages/*' \
    \( -name '*.cdx.json' -o -name '*.cdx.json.gz' -o -name '*.cdx.xml' -o -name '*.cdx.xml.gz' \) \
    -print0)
echo "strip-python-cyclonedx: removed ${removed} file(s) under ${dir}"

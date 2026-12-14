#!/usr/bin/env bash
# OSG-DBS-01.03: every shipped overlay that renders the controller Deployment
# keeps dnsConfig option ndots=2. A strategic merge patch that sets
# dnsConfig.options replaces the whole list, so an overlay that adds an option
# (Kind adds use-vc) silently drops the base ndots=2 unless it repeats it.
# Without ndots=2 the controller resolves four-dot Service FQDNs such as
# openshell-gateway.<ns>.svc.cluster.local through the node search domains
# first, which added about 10s to each gateway access grant on CI.
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/../.." && pwd)"

PASS=0
FAIL=0

render() {
  if command -v kustomize >/dev/null 2>&1; then
    kustomize build --load-restrictor=LoadRestrictionsNone "$1"
  else
    kubectl kustomize --load-restrictor=LoadRestrictionsNone "$1"
  fi
}

# controller_dns_options prints "name=value" (or "name") for each dnsConfig
# option of the hypershell-controller Deployment in a rendered manifest stream.
controller_dns_options() {
  awk '
    function flush() {
      if (isdep && iscontroller) { printf "%s", opts }
      isdep = 0; iscontroller = 0; opts = ""; indns = 0; inopts = 0
    }
    /^---/ { flush(); next }
    /^kind: Deployment$/ { isdep = 1 }
    /^  name: hypershell-controller$/ { iscontroller = 1 }
    /^      dnsConfig:$/ { indns = 1; next }
    indns && /^        options:$/ { inopts = 1; next }
    indns && /^      [^ ]/ { indns = 0; inopts = 0 }
    inopts && /^        - name: / { sub(/^        - name: /, ""); opts = opts "\n" $0; next }
    inopts && /^          value: / { sub(/^          value: /, ""); gsub(/"/, ""); opts = opts "=" $0; next }
    END { flush() }
  ' | sed '/^$/d'
}

if ! command -v kustomize >/dev/null 2>&1 && ! command -v kubectl >/dev/null 2>&1; then
  echo "SKIP: neither kustomize nor kubectl is installed; controller dnsConfig not checked"
  exit 0
fi

check_overlay() {
  local overlay="$1"
  shift
  local rendered options want
  if ! rendered="$(render "${REPO_ROOT}/deploy/${overlay}" 2>&1)"; then
    FAIL=$((FAIL + 1))
    echo "FAIL: kustomize build deploy/${overlay}"
    printf '%s\n' "${rendered}" | tail -5
    return
  fi
  options="$(printf '%s\n' "${rendered}" | controller_dns_options)"
  for want in "$@"; do
    if grep -qxF -- "${want}" <<<"${options}"; then
      PASS=$((PASS + 1))
    else
      FAIL=$((FAIL + 1))
      printf 'FAIL: deploy/%s controller dnsConfig lacks %s (options: %s)\n' \
        "${overlay}" "${want}" "$(tr '\n' ' ' <<<"${options}")"
    fi
  done
}

check_overlay base ndots=2
check_overlay openshift ndots=2
check_overlay hub ndots=2
# Kind adds use-vc (TCP DNS) and must keep the base ndots=2.
check_overlay kind ndots=2 use-vc

echo "controller_dns_test: ${PASS} passed, ${FAIL} failed"
[[ "${FAIL}" -eq 0 ]]

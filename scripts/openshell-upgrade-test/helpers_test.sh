#!/usr/bin/env bash
set -euo pipefail
root=$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "${tmp}"' EXIT
export UPGRADE_TEST_DIR="${tmp}/state" UPGRADE_TEST_DRIVER=generic
source "${root}/scripts/openshell-upgrade-test/lib.sh"
db_mode() { echo secret; }
gwfield() { echo gateway-namespace; }
kubectl() {
  case " $* " in
    *' apply -f - '*) cat > "${tmp}/pod.json" ;;
    *' get pods -o json '*) cat <<'JSON'
{"items":[{"metadata":{"name":"openshell-gateway-aaa","uid":"gateway","ownerReferences":[{"kind":"ReplicaSet"}]}},{"metadata":{"name":"openshell-gateway-certgen-aaa","uid":"hook","ownerReferences":[{"kind":"Job"}]}},{"metadata":{"name":"openshell-gateway-bbb","uid":"old","deletionTimestamp":"2026-01-01T00:00:00Z","ownerReferences":[{"kind":"ReplicaSet"}]}},{"metadata":{"name":"openshell-gateway-0","uid":"stateful","ownerReferences":[{"kind":"StatefulSet"}]}}]}
JSON
    ;;
    *' logs '*) printf 'sample cols=1\n# migrations\n1 migration\n' ;;
    *) return 0 ;;
  esac
}
db_dump gateway > "${tmp}/dump"
grep -q 'sample cols=1' "${tmp}/dump"
jq -e '.spec.volumes[] | select(.name == "db-ca" and .configMap.name == "openshell-gateway-db-ca" and .configMap.optional == true)' "${tmp}/pod.json" >/dev/null
jq -e '.spec.containers[0] | any(.volumeMounts[]; .name == "db-ca" and .mountPath == "/etc/openshell-db-ca" and .readOnly == true) and any(.env[]; .name == "PGSSLROOTCERT" and .value == "/etc/openshell-db-ca/ca.pem")' "${tmp}/pod.json" >/dev/null
[[ $(gateway_pod_uid gateway-namespace) == gateway,stateful ]]
gwjson() { printf '%s\n' '{"name":"up-plain","namespace":"gateway-namespace","phase":"Pending","generation":2,"observed_generation":1,"gateway_version":null,"provisioning_conditions":[{"message":"waiting for deployment"}],"credentials":"must-not-appear"}'; }
gateway_diagnostics up-plain 2> "${tmp}/diagnostics"
grep -q 'waiting for deployment' "${tmp}/diagnostics"
if grep -q 'must-not-appear' "${tmp}/diagnostics"; then
  echo 'gateway diagnostics exposed non-status fields' >&2
  exit 1
fi
# Names are stable across phase processes, distinct for CI attempts, and change
# after cleanup rather than reusing a previous run's resources.
export GITHUB_RUN_ID=123456 GITHUB_RUN_ATTEMPT=1
ensure_run_identity
first=${GW_MAIN}
[[ ${first} =~ ^up-plain-[0-9a-f]{10}$ ]]
[[ ${GW_IDLE} == "up-idle-${first#up-plain-}" ]]
[[ ${GW_FRESH} == "up-fresh-${first#up-plain-}" ]]
resumed=$(bash -c 'source "$1/scripts/openshell-upgrade-test/lib.sh"; printf "%s" "$GW_MAIN"' _ "${root}")
[[ ${resumed} == "${first}" ]]
export GITHUB_RUN_ATTEMPT=2
ensure_run_identity
[[ ${GW_MAIN} == "${first}" ]]  # a failed or incomplete cleanup keeps ownership
: > "${UPGRADE_TEST_DIR}/cleanup-complete"
ensure_run_identity
[[ ${GW_MAIN} != "${first}" ]]
[[ $(cat "${UPGRADE_TEST_DIR}/identity") == "${GW_MAIN#up-plain-}" ]]
# Lazy authentication (OSG-SVCX-11): PASS needs every part observed; a
# contradiction is FAIL; a part the run could not observe is SKIP.
eval "$(sed -n '/^lazy_auth_check() {/,/^}/p' "${root}/scripts/openshell-upgrade-test/run.sh")"
check() { printf '%s %s\n' "$2" "$3" > "${tmp}/lazy"; }
lazy() { lazy_auth_check p "$1" hypershell-services-ns ev "${@:2}"; cut -d' ' -f1 "${tmp}/lazy"; }
pending='status=503 location=- signin=no pending=yes'
[[ $(lazy first "" u1 none present hypershell-services-ns "${pending}") == 0 ]]
[[ $(lazy first "" u1 none present hypershell-services-ns 'status=404 location=- signin=no pending=no') == 1 ]]
[[ $(lazy first "" u1 none present hypershell-services-ns 'status=302 location=idp/auth signin=yes pending=no') == skip ]]
[[ $(lazy first "" u1 none present hypershell-services-ns 'unreachable: timed out') == skip ]]
[[ $(lazy first "" u1 none present other-client "${pending}") == 1 ]]
[[ $(lazy first "" u1 none present none "${pending}") == skip ]]
[[ $(lazy first u0 u1 none present hypershell-services-ns "${pending}") == 1 ]]
[[ $(lazy first "" u1 present present hypershell-services-ns "${pending}") == 1 ]]
[[ $(lazy first "" u1 unknown present hypershell-services-ns "${pending}") == skip ]]
[[ $(lazy later u1 u1 present present hypershell-services-ns "") == 0 ]]
[[ $(lazy later u1 u2 present present hypershell-services-ns "") == 1 ]]
[[ $(lazy later "" u1 present present hypershell-services-ns "") == 1 ]]
[[ $(lazy later u1 "" present present hypershell-services-ns "") == 1 ]]
[[ $(lazy later u1 u1 present none hypershell-services-ns "") == 1 ]]
grep -q '^1 ev client-record=before:present after:none client=hypershell-services-ns; no client record after the service$' "${tmp}/lazy"
echo 'upgrade-test helpers: passed'

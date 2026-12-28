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
# Both supported workload types must finish their rollout; failure is a failure.
kubectl() {
  case " $* " in
    *' get deployment/openshell-gateway '*) [[ "${TEST_WORKLOAD}" == deployment ]] ;;
    *' get statefulset/openshell-gateway '*) [[ "${TEST_WORKLOAD}" == statefulset ]] ;;
    *' rollout status '*) [[ "${TEST_ROLLOUT}" == success ]] ;;
    *) return 1 ;;
  esac
}
TEST_WORKLOAD=deployment TEST_ROLLOUT=success wait_gateway_rollout test
TEST_WORKLOAD=statefulset TEST_ROLLOUT=success wait_gateway_rollout test
if TEST_WORKLOAD=deployment TEST_ROLLOUT=failure wait_gateway_rollout test; then
  echo 'failed gateway rollout unexpectedly passed' >&2
  exit 1
fi
if TEST_WORKLOAD=missing TEST_ROLLOUT=success wait_gateway_rollout test 2>/dev/null; then
  echo 'missing gateway workload unexpectedly passed' >&2
  exit 1
fi
# A new bundle can appear before the API reports the new gateway version.
# Convergence must wait for the version without accepting another bundle.
echo 0 > "${tmp}/version-polls"
gwjson() {
  local count
  count=$(cat "${tmp}/version-polls")
  count=$((count + 1))
  echo "${count}" > "${tmp}/version-polls"
  if (( count == 1 )); then
    printf '%s\n' '{"deployed_bundle":"new","generation":2,"observed_generation":2,"phase":"Running","gateway_version":"old"}'
  elif (( count == 2 )); then
    printf '%s\n' '{"deployed_bundle":"wrong","generation":2,"observed_generation":2,"phase":"Running","gateway_version":"new"}'
  else
    printf '%s\n' '{"deployed_bundle":"new","generation":2,"observed_generation":2,"phase":"Running","gateway_version":"new"}'
  fi
}
sleep() { :; }
wait_upgraded_gateway test new new 5
[[ $(cat "${tmp}/version-polls") == 3 ]]
# A permanently stale observation must fail after the bounded wait.
gwjson() { printf '%s\n' '{"deployed_bundle":"new","generation":2,"observed_generation":2,"phase":"Running","gateway_version":"old"}'; }
sleep() { SECONDS=$((SECONDS + 3)); }
if wait_upgraded_gateway test new new 1; then
  echo 'version convergence unexpectedly accepted a permanently stale version' >&2
  exit 1
fi
unset -f sleep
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
# AGT-EXT-01: a CLI container gets a provider credential by name through its
# environment, never as a value on the command line; the OpenShell v0.1.14 CLI
# rejects --credential KEY=VALUE, so make_provider must use the name-only form.
gwjson() { printf '%s\n' '{"name":"up-plain","namespace":"gateway-namespace","oidc":"{\"client_id\":\"cid\",\"issuer\":\"https://issuer\"}","route_address":"https://gw.example"}'; }
token() { echo test-token; }
# Read the variable in a child process, as docker and podman do, so a set but
# unexported variable fails the check.
fake_engine() {
  printf '%s\n' "$*" > "${tmp}/engine-args"
  printenv ECHO_PASSWORD > "${tmp}/engine-env" || : > "${tmp}/engine-env"
}
mkdir -p "${UPGRADE_TEST_DIR}"
CONTAINER_ENGINE=fake_engine UPGRADE_TEST_CLI=container CLI_TAG=v0 UPGRADE_TEST_CLI_RUN_ARGS=
forwarded='forwarded-by-name'
ECHO_PASSWORD="${forwarded}" osh up-plain provider create --name up-cred --credential ECHO_PASSWORD
grep -q -- ' -e ECHO_PASSWORD ' "${tmp}/engine-args"
grep -q -- '--credential ECHO_PASSWORD$' "${tmp}/engine-args"
if grep -qF -- "${forwarded}" "${tmp}/engine-args"; then
  echo 'osh put a credential value on the engine command line' >&2
  exit 1
fi
[[ $(cat "${tmp}/engine-env") == "${forwarded}" ]]
osh up-plain provider list
if grep -q -- '-e ECHO_PASSWORD' "${tmp}/engine-args"; then
  echo 'osh forwarded an unset credential variable' >&2
  exit 1
fi
# make_provider itself, through osh. run.sh dispatches on its first argument
# and cannot be sourced, so load only the function body.
eval "$(sed -n '/^make_provider() {/,/^}/p' "${root}/scripts/openshell-upgrade-test/run.sh")"
declare -F make_provider >/dev/null
fake_cli() {
  case " $* " in
    *' provider list '*) [[ -f "${tmp}/created" ]] && echo up-cred; return 0 ;;
    *' provider create '*)
      printf '%s\n' "$*" > "${tmp}/create-args"
      printenv ECHO_PASSWORD > "${tmp}/create-env" || : > "${tmp}/create-env"
      : > "${tmp}/created" ;;
  esac
}
CONTAINER_ENGINE=fake_cli
make_provider up-plain
grep -q -- ' -e ECHO_PASSWORD .*--credential ECHO_PASSWORD$' "${tmp}/create-args"
if grep -qF -- "${ECHO_SECRET}" "${tmp}/create-args"; then
  echo 'make_provider put the credential value on the CLI command line' >&2
  exit 1
fi
[[ $(cat "${tmp}/create-env") == "${ECHO_SECRET}" ]]
if grep -nE -- '--credential[= ]+"?[^ "]+=[^ "]' "${root}/scripts/openshell-upgrade-test/run.sh" \
    "${root}/scripts/openshell-upgrade-test/lib.sh"; then
  echo 'the upgrade test passes an inline --credential KEY=VALUE' >&2
  exit 1
fi
echo 'upgrade-test helpers: passed'

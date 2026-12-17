#!/usr/bin/env bash
# Shared helpers for the live OpenShell upgrade test
# (skills/tooling/test-openshell-upgrade/SKILL.md). Sourced by run.sh.
#
# Every fact about the environment is an input with a default that fits a
# `make kind-up` cluster. Set the inputs in the shell, or put them in a file
# and name it in UPGRADE_TEST_CONFIG. `run.sh doctor` checks them all.
#
#   KUBECONFIG / current context   cluster access; nothing else selects the cluster
#   UPGRADE_TEST_PR_ENV            number of a pull request whose ephemeral OpenShift
#                                  environment (hypershell-ci-pr-<number>) is the
#                                  cluster. Sets the driver to openshift-pr, which reads
#                                  the namespace, API, issuer, admin login and the new
#                                  images from that environment
#   HYPERSHELL_NAMESPACE           namespace of the API server and controller
#   UPGRADE_TEST_DRIVER            kind | openshift-pr | generic (default: kind when the
#                                  context is kind-*)
#   UPGRADE_TEST_API_URL           HyperShell API base URL
#   UPGRADE_TEST_OIDC_ISSUER       issuer that signs platform tokens
#   UPGRADE_TEST_OIDC_CLIENT_ID    client for the platform token
#   UPGRADE_TEST_USER / _PASSWORD  a platform:admin test user (password grant)
#   UPGRADE_TEST_TOKEN_COMMAND     instead of the password grant: a command that
#                                  prints a token; called as <command> <issuer> <client id>
#   UPGRADE_TEST_INSECURE_TLS      true | false: accept self-signed endpoints
#   UPGRADE_TEST_PLACEMENT         capability the test gateways are placed by (default:
#                                  the first capability, when exactly one cluster is registered)
#   UPGRADE_TEST_ECHO_NAMESPACE    namespace of the echo endpoint fixture (default up-echo;
#                                  the platform namespace on a PR environment, where the
#                                  test may not create namespaces). The test deletes the
#                                  namespace only if it created it
#   UPGRADE_TEST_CLI               container | local (an `openshell` on PATH)
#   UPGRADE_TEST_CLI_IMAGE         CLI image repository for container mode
#   UPGRADE_TEST_CLI_RUN_ARGS      extra container-engine arguments for the CLI
#   UPGRADE_TEST_DB                incluster | secret | skip (how to read gateway databases)
#   UPGRADE_TEST_PSQL_IMAGE        image with psql, for UPGRADE_TEST_DB=secret
#   UPGRADE_TEST_MAX_OUTAGE_SECONDS  longest gap between two good probes that still passes (default 30)
#   UPGRADE_TEST_EGRESS_HOST       internet host a sandbox policy allows (default www.redhat.com)
#   UPGRADE_TEST_DENIED_HOST       internet host no policy allows (default www.example.com)
#   UPGRADE_TEST_DIR               state and evidence directory
#   UPGRADE_TEST_ALLOWED_CLUSTERS  ManagedCluster names the run may place fixtures on,
#                                  comma or space separated. Required, with no default,
#                                  for the generic and openshift-pr drivers; unused on
#                                  Kind. Generic: every entry must be in
#                                  APPROVED_QUALIFICATION_CLUSTERS. openshift-pr: every
#                                  entry must be registered by the PR environment
#   UPGRADE_TEST_APP_DOMAIN        application domain of sandbox services (default: the
#                                  Domain in the hypershell-services ConfigMap)
#   UPGRADE_TEST_INACTIVE_PLACEMENT  capability of a second allowed cluster that
#                                  HYPERSHELL_SERVICE_EXPOSURE_CLUSTER_IDS does not permit,
#                                  for the inactive fixture (CICD-UPQ-05). Unset: the
#                                  inactive and supervisor-restart checks are SKIP
#   UPGRADE_TEST_INACTIVE_CONTEXT  kube context of that cluster when it is not the
#                                  current one
#   UPGRADE_TEST_LEGACY_REF        legacy-origin commit for the L1 and L2 fixtures
#                                  (default: the parent of the first main commit that
#                                  added gateway_service_routing; CICD-UPQT-01)
#   UPGRADE_TEST_LEASE_GRACE_SECONDS  grace after a route lease ends before access must be
#                                  denied (default 30; CICD-UPQ-12)
#   UPGRADE_TEST_BROKER_HOSTS      sign-in broker hosts whose TLS hop is recorded (default:
#                                  the qualification brokers on generic, github.com on a
#                                  PR environment; CICD-UPQ-09)
#   UPGRADE_TEST_VIEWER_USER / _PASSWORD          a user the run binds as gateway viewer
#   UPGRADE_TEST_PLATFORM_ADMIN_USER / _PASSWORD  a platform:admin user with no gateway role
#   UPGRADE_TEST_NO_BINDING_USER / _PASSWORD      a user with no role on the gateway
#   UPGRADE_TEST_GATEWAY_ADMIN_USER / _PASSWORD   a user the run binds as gateway admin
#                                  Access-management checks are SKIP without them (CICD-UPQ-10)

if [[ -n "${UPGRADE_TEST_CONFIG:-}" ]]; then
  # shellcheck disable=SC1090
  source "${UPGRADE_TEST_CONFIG}" || { echo "cannot read ${UPGRADE_TEST_CONFIG}" >&2; exit 1; }
fi

: "${UPGRADE_TEST_DIR:=${HOME}/.cache/hypershell-upgrade-test}"
if [[ -n "${UPGRADE_TEST_PR_ENV:-}" ]]; then
  UPGRADE_TEST_DRIVER=openshift-pr
  : "${HYPERSHELL_NAMESPACE:=hypershell-ci-pr-${UPGRADE_TEST_PR_ENV}}"
fi
: "${HYPERSHELL_NAMESPACE:=${KIND_NAMESPACE:-hypershell-system}}"
: "${CONTAINER_ENGINE:=$(command -v podman 2>/dev/null || command -v docker 2>/dev/null || echo podman)}"
if [[ -z "${UPGRADE_TEST_DRIVER:-}" ]]; then
  case "$(kubectl config current-context 2>/dev/null)" in
    kind-*) UPGRADE_TEST_DRIVER=kind ;;
    *) UPGRADE_TEST_DRIVER=generic ;;
  esac
fi
if [[ "${UPGRADE_TEST_DRIVER}" == kind ]]; then
  : "${KIND_CLUSTER_NAME:=hypershell-dev}"
  [[ "$(basename "${CONTAINER_ENGINE}")" == podman ]] && export KIND_EXPERIMENTAL_PROVIDER=podman
  # Defaults that only a `make kind-up` cluster guarantees.
  : "${UPGRADE_TEST_API_URL:=https://api.hypershell.localhost}"
  : "${UPGRADE_TEST_OIDC_ISSUER:=https://keycloak.hypershell.localhost/realms/hypershell}"
  : "${UPGRADE_TEST_USER:=admin}"
  : "${UPGRADE_TEST_PASSWORD:=admin}"
  : "${UPGRADE_TEST_INSECURE_TLS:=true}"
  : "${UPGRADE_TEST_PLACEMENT:=provider/kind}"
fi
if [[ "${UPGRADE_TEST_DRIVER}" == openshift-pr ]]; then
  # A PR environment is the platform namespace plus <namespace>-keycloak. CI
  # deploys both with trusted Route certificates and seeds an admin test user
  # whose password is in a Secret there. The password stays in this process.
  PR_KEYCLOAK_NAMESPACE="${HYPERSHELL_NAMESPACE}-keycloak"
  route_url() { # route_url <namespace> <route>: https://<host>, or nothing
    local host
    host=$(kubectl -n "$1" get route "$2" -o jsonpath='{.spec.host}' 2>/dev/null)
    [[ -n "${host}" ]] && echo "https://${host}"
  }
  [[ -n "${UPGRADE_TEST_API_URL:-}" ]] || UPGRADE_TEST_API_URL=$(route_url "${HYPERSHELL_NAMESPACE}" hypershell-api)
  if [[ -z "${UPGRADE_TEST_OIDC_ISSUER:-}" ]]; then
    UPGRADE_TEST_OIDC_ISSUER=$(route_url "${PR_KEYCLOAK_NAMESPACE}" keycloak)
    [[ -n "${UPGRADE_TEST_OIDC_ISSUER}" ]] && UPGRADE_TEST_OIDC_ISSUER+=/realms/hypershell
  fi
  : "${UPGRADE_TEST_USER:=admin}"
  if [[ -z "${UPGRADE_TEST_PASSWORD:-}" && -z "${UPGRADE_TEST_TOKEN_COMMAND:-}" ]]; then
    UPGRADE_TEST_PASSWORD=$(kubectl -n "${PR_KEYCLOAK_NAMESPACE}" get secret hypershell-e2e-test-users \
      -o jsonpath="{.data.${UPGRADE_TEST_USER}}" 2>/dev/null | base64 -d 2>/dev/null)
  fi
  : "${UPGRADE_TEST_ECHO_NAMESPACE:=${HYPERSHELL_NAMESPACE}}"
fi
: "${UPGRADE_TEST_API_URL:=}"
: "${UPGRADE_TEST_OIDC_ISSUER:=}"
: "${UPGRADE_TEST_OIDC_CLIENT_ID:=hypershell-frontend}"
: "${UPGRADE_TEST_USER:=}"
: "${UPGRADE_TEST_PASSWORD:=}"
: "${UPGRADE_TEST_TOKEN_COMMAND:=}"
: "${UPGRADE_TEST_INSECURE_TLS:=false}"
: "${UPGRADE_TEST_PLACEMENT:=}"
: "${UPGRADE_TEST_CLI:=container}"
: "${UPGRADE_TEST_CLI_IMAGE:=quay.io/opendatahub/odh-openshell-cli}"
: "${UPGRADE_TEST_CLI_RUN_ARGS:=}"
: "${UPGRADE_TEST_DB:=}"
: "${UPGRADE_TEST_PSQL_IMAGE:=quay.io/sclorg/postgresql-16-c9s:latest}"
: "${UPGRADE_TEST_MAX_OUTAGE_SECONDS:=30}"
: "${UPGRADE_TEST_APP_DOMAIN:=}"
# No default: an unset allowlist stops doctor and every mutating phase.
UPGRADE_TEST_ALLOWED_CLUSTERS=${UPGRADE_TEST_ALLOWED_CLUSTERS-}

# The clusters a qualification run may use (CICD-UPQ-04). This is the only
# copy in the harness; the test-openshell-upgrade skill repeats it for people.
# A run on any other target is diagnostic and never qualifies a bump.
APPROVED_QUALIFICATION_CLUSTERS=(hyp0 hyp0-spoke0 hyp0-spoke1 hyp0-spoke2)

CURL_TLS=()
[[ "${UPGRADE_TEST_INSECURE_TLS}" == true ]] && CURL_TLS=(-k)

# Fixture names. The test owns these and nothing else.
# Read an existing run identity on every invocation, including cleanup and report.
# Old state directories without one retain their original names for safe cleanup.
set_gateway_names() {
  local suffix=${1:-}
  GW_MAIN="up-plain${suffix:+-${suffix}}"
  GW_IDLE="up-idle${suffix:+-${suffix}}"
  GW_FRESH="up-fresh${suffix:+-${suffix}}"
  # Service exposure fixtures (CICD-UPQ-05, -07, CICD-UPQT-01, -02).
  GW_OPTOUT="up-optout${suffix:+-${suffix}}"
  GW_INACTIVE="up-inactive${suffix:+-${suffix}}"
  GW_INACTIVE_FRESH="up-inact-fresh${suffix:+-${suffix}}"
  GW_L1="up-legacy1${suffix:+-${suffix}}"
  GW_L2="up-legacy2${suffix:+-${suffix}}"
}
# Every gateway a run may create, for cleanup and for the after-phase diff.
run_gateways() {
  printf '%s\n' "${GW_MAIN}" "${GW_IDLE}" "${GW_FRESH}" "${GW_OPTOUT}" "${GW_INACTIVE}" "${GW_INACTIVE_FRESH}" "${GW_L1}" "${GW_L2}"
}
run_identity_file="${UPGRADE_TEST_DIR}/identity"
set_gateway_names "$(cat "${run_identity_file}" 2>/dev/null || true)"

# A build begins a new run after successful cleanup. Resuming a build or a phase
# retains the identity, even after a failed cleanup. GitHub attempts differ too.
ensure_run_identity() {
  local suffix
  if [[ -f "${run_identity_file}" && ! -f "${UPGRADE_TEST_DIR}/cleanup-complete" ]]; then
    suffix=$(cat "${run_identity_file}")
  else
    suffix=$(python3 - <<'PYCODE'
import hashlib, os, secrets
run = os.environ.get("GITHUB_RUN_ID")
if run:
    print(hashlib.sha256((run + ":" + os.environ.get("GITHUB_RUN_ATTEMPT", "1")).encode()).hexdigest()[:10])
else:
    print(secrets.token_hex(5))
PYCODE
    ) || return 1
    printf '%s\n' "${suffix}" > "${run_identity_file}" || return 1
    rm -f "${UPGRADE_TEST_DIR}/cleanup-complete"
  fi
  [[ "${suffix}" =~ ^[0-9a-f]{10}$ ]] || { echo "invalid upgrade test identity" >&2; return 1; }
  set_gateway_names "${suffix}"
}
ECHO_NS=${UPGRADE_TEST_ECHO_NAMESPACE:-up-echo}
ECHO_SECRET=upgrade-secret-123
: "${UPGRADE_TEST_EGRESS_HOST:=www.redhat.com}"
: "${UPGRADE_TEST_DENIED_HOST:=www.example.com}"
: "${SANDBOX_IMAGE_A:=nvcr.io/nvidia/base/ubuntu:24.04}"
: "${SANDBOX_IMAGE_B:=registry.access.redhat.com/ubi9/ubi:latest}"
: "${ECHO_IMAGE:=registry.access.redhat.com/ubi9/python-312:latest}"
CONTROLLER_MANIFEST=deploy/base/platform-resources/controller.yaml
DB_SECRET=openshell-gateway-db-uri

WORK="${UPGRADE_TEST_DIR}/work"
RESULTS="${UPGRADE_TEST_DIR}/results.tsv"
mkdir -p "${WORK}"

log() { printf '%s  %s\n' "$(date +%H:%M:%S)" "$*" >&2; }
die() { log "ERROR: $*"; exit 1; }

CHECKS_FILE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/checks.tsv"

# redact: remove credentials from text that goes into results, evidence files
# and reports (CICD-UPQ-13). Keeps header and cookie names, status codes, TLS
# parameters, fingerprints, hosts and run-unique values.
redact() {
  sed -E \
    -e 's/-----BEGIN ([A-Z ]*)PRIVATE KEY-----.*-----END [A-Z ]*PRIVATE KEY-----/[REDACTED PRIVATE KEY]/' \
    -e '/-----BEGIN [A-Z ]*PRIVATE KEY-----/,/-----END [A-Z ]*PRIVATE KEY-----/{/-----BEGIN /!d;s/.*/[REDACTED PRIVATE KEY]/;}' \
    -e 's/((^|[^A-Za-z-])([Pp][Rr][Oo][Xx][Yy]-)?[Aa][Uu][Tt][Hh][Oo][Rr][Ii][Zz][Aa][Tt][Ii][Oo][Nn]"?[:=] *"?)([A-Za-z]+ +)?[^ ",;]+/\1[REDACTED]/g' \
    -e 's/([Bb][Ee][Aa][Rr][Ee][Rr]|[Bb][Aa][Ss][Ii][Cc]) +[A-Za-z0-9._~+\/=-]+/\1 [REDACTED]/g' \
    -e 's/((^|[^A-Za-z-])[Xx]-([Ff]orwarded|[Aa]uth-[Rr]equest)-([Aa]ccess-[Tt]oken|[Ii]d-[Tt]oken|[Tt]oken)"?[:=] *"?)[^ ",;]+/\1[REDACTED]/g' \
    -e 's/((^|[^A-Za-z0-9_-])(access_token|refresh_token|id_token|client_secret|password|passwd|secret|token)"?: *"?)[^ ",;]+/\1[REDACTED]/g' \
    -e 's/eyJ[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+(\.[A-Za-z0-9_-]*)?/[REDACTED JWT]/g' \
    -e 's/([Ss]et-[Cc]ookie: *[^=; ]+=)[^;]*/\1[REDACTED]/g' \
    -e 's/((^|[^A-Za-z-])[Cc]ookie: *)[^=; ]+=[^; ]*(; *[^=; ]+=[^; ]*)*/\1[REDACTED]/g' \
    -e 's/("(access_token|refresh_token|id_token|client_secret|password|token|code)" *: *")[^"]*"/\1[REDACTED]"/g' \
    -e 's/((^|[^A-Za-z0-9_])(access_token|refresh_token|id_token|client_secret|password|passwd|token|code|state)=)[^&;, "]+/\1[REDACTED]/g'
}

# check_def <id>: the line of the required check set (checks.tsv) for that id.
check_def() {
  local line
  while IFS= read -r line; do
    [[ "${line%%$'\t'*}" == "$1" ]] && { printf '%s\n' "${line}"; return 0; }
  done < "${CHECKS_FILE}"
  return 1
}

# check <id> <ok: 0|1 or true|false, or skip> <observed> [evidence]
# Records one result of the required check set: verdict, class, id, fixture,
# phase, name, expected, observed, evidence (CICD-UPQ-13). The evidence
# defaults to the observed value. An id the check set does not list is a
# harness bug and records a FAIL, so it cannot pass unnoticed.
check() {
  local verdict=FAIL id=$1 def cid scope class fixture phase ev name expected observed evidence
  case "$2" in 0|true) verdict=PASS ;; skip) verdict=SKIP ;; esac
  observed=$(printf '%s' "$3" | tr '\t\n\r' '   ' | redact)
  evidence=$(printf '%s' "${4-$3}" | tr '\t\n\r' '   ' | redact)
  if def=$(check_def "${id}") && [[ -n "${def}" ]]; then
    IFS=$'\t' read -r cid scope class fixture phase ev name expected <<<"${def}"
  else
    verdict=FAIL class=unlisted fixture=- phase=unknown name="unlisted check ${id}" expected="a check listed in checks.tsv"
  fi
  : "${cid:-}" "${scope:-}" "${ev:-}"
  # A qualification check is mandatory on a generic run and optional on a
  # diagnostic driver; verdict.py decides from the recorded target kind.
  if [[ "${class}" == qualification ]]; then
    if [[ "${UPGRADE_TEST_DRIVER}" == generic ]]; then class=mandatory; else class=optional; fi
  fi
  printf '%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n' "${verdict}" "${class}" "${id}" "${fixture}" "${phase}" \
    "${name}" "${expected}" "${observed}" "${evidence}" >> "${RESULTS}"
  log "${verdict}  [${phase}] ${id}: ${name} - ${observed}"
}

# check_skip_all <reason> <id>...: record each check as SKIP with one reason.
check_skip_all() {
  local reason=$1 id
  shift
  for id in "$@"; do check "${id}" skip "${reason}"; done
}


# allowed_clusters: UPGRADE_TEST_ALLOWED_CLUSTERS, one name per line.
allowed_clusters() {
  tr ', ' '\n\n' <<<"${UPGRADE_TEST_ALLOWED_CLUSTERS}" | sed '/^$/d'
}

approved_cluster() { # approved_cluster <name>: in APPROVED_QUALIFICATION_CLUSTERS
  local c
  for c in "${APPROVED_QUALIFICATION_CLUSTERS[@]}"; do [[ "$1" == "${c}" ]] && return 0; done
  return 1
}

# cluster_scope_problems [<managed_clusters JSON>]: one line per reason the
# run must not touch the clusters it would use (CICD-UPQ-04); nothing when
# it may. Doctor and every mutating phase call it.
cluster_scope_problems() {
  [[ "${UPGRADE_TEST_DRIVER}" == kind ]] && return 0
  local mcs=${1-} c allowed=() registered placement_cap
  mapfile -t allowed < <(allowed_clusters)
  if [[ ${#allowed[@]} -eq 0 ]]; then
    echo "UPGRADE_TEST_ALLOWED_CLUSTERS is unset or blank; the ${UPGRADE_TEST_DRIVER} driver needs the ManagedCluster names the run may use"
    return 0
  fi
  [[ -n "${mcs}" ]] || mcs=$(api GET '/managed_clusters?size=500' 2>/dev/null)
  if ! jq -e '.items' >/dev/null 2>&1 <<<"${mcs}"; then
    echo "cannot list the registered ManagedClusters to check UPGRADE_TEST_ALLOWED_CLUSTERS"
    return 0
  fi
  registered=$(jq -r '.items[].name' <<<"${mcs}")
  for c in "${allowed[@]}"; do
    if [[ "${UPGRADE_TEST_DRIVER}" == generic ]] && ! approved_cluster "${c}"; then
      echo "UPGRADE_TEST_ALLOWED_CLUSTERS names ${c}, which is not an approved qualification cluster (${APPROVED_QUALIFICATION_CLUSTERS[*]})"
    fi
    if [[ "${UPGRADE_TEST_DRIVER}" == openshift-pr ]] && ! grep -qxF -- "${c}" <<<"${registered}"; then
      echo "UPGRADE_TEST_ALLOWED_CLUSTERS names ${c}, which the PR environment has not registered"
    fi
  done
  placement_cap=${UPGRADE_TEST_PLACEMENT:-}
  [[ -n "${placement_cap}" ]] || placement_cap=$(jq -r 'if (.items|length)==1 then (.items[0].capabilities // [])[0] // empty else empty end' <<<"${mcs}")
  [[ -n "${placement_cap}" ]] || return 0
  while read -r c; do
    [[ -n "${c}" ]] || continue
    printf '%s\n' "${allowed[@]}" | grep -qxF -- "${c}" \
      || echo "placement ${placement_cap} selects cluster ${c}, which UPGRADE_TEST_ALLOWED_CLUSTERS does not list"
  done < <(jq -r --arg p "${placement_cap}" '.items[] | select((.capabilities // []) | index($p)) | .name' <<<"${mcs}")
  return 0
}

# require_cluster_scope: stop unless the run may use the clusters it targets.
require_cluster_scope() {
  local problems
  problems=$(cluster_scope_problems)
  [[ -z "${problems}" ]] || die "refusing to change anything: ${problems//$'\n'/; }"
}

# record_fixture_clusters <gateway>...: append the ManagedCluster each fixture
# gateway runs on to fixture-clusters, and stop when one is outside the
# allowlist. The verdict reads the file to decide the target kind.
record_fixture_clusters() {
  local mcs gw cid name f="${UPGRADE_TEST_DIR}/fixture-clusters"
  mcs=$(api GET '/managed_clusters?size=500' 2>/dev/null)
  for gw in "$@"; do
    cid=$(gwfield "${gw}" '.cluster_id // empty' 2>/dev/null)
    # A gateway whose cluster cannot be read is recorded as unknown: the
    # verdict then treats the target as diagnostic, never as qualification.
    if [[ -z "${cid}" ]]; then
      name="unknown:${gw}"
    else
      name=$(jq -r --arg id "${cid}" '.items[]? | select(.id==$id) | .name' <<<"${mcs}")
      [[ -n "${name}" ]] || name="unknown:${cid}"
    fi
    echo "${name}" >> "${f}"
    if [[ "${UPGRADE_TEST_DRIVER}" != kind ]] && ! allowed_clusters | grep -qxF -- "${name}"; then
      die "fixture gateway ${gw} runs on ${name}, which UPGRADE_TEST_ALLOWED_CLUSTERS does not list; run cleanup"
    fi
  done
  sort -u -o "${f}" "${f}" 2>/dev/null || true
}

kube_context() { kubectl config current-context 2>/dev/null; }

# load_env: the stacks `build` recorded. Every phase after build stops when the
# current kube context is not the one build ran with, so a context switch in
# another terminal cannot send the Deployment swaps to a different cluster.
# `report` and `doctor` read it with `load_env any`: they change nothing, and a
# report must render anywhere.
load_env() {
  [[ -f "${UPGRADE_TEST_DIR}/env" ]] || die "no build recorded; run: run.sh build --pr <number>"
  # shellcheck disable=SC1091
  source "${UPGRADE_TEST_DIR}/env"
  [[ "${1:-}" == any ]] && return 0
  if [[ -n "${KUBE_CONTEXT:-}" && "$(kube_context)" != "${KUBE_CONTEXT}" ]]; then
    die "the kube context is '$(kube_context)' but build ran on '${KUBE_CONTEXT}'; switch back, or run build again for the new cluster"
  fi
}

# token [issuer] [client id]: a bearer token for the test user.
token() {
  local issuer=${1:-${UPGRADE_TEST_OIDC_ISSUER}} client=${2:-${UPGRADE_TEST_OIDC_CLIENT_ID}}
  if [[ -n "${UPGRADE_TEST_TOKEN_COMMAND}" ]]; then
    ${UPGRADE_TEST_TOKEN_COMMAND} "${issuer}" "${client}"
    return
  fi
  curl -sS ${CURL_TLS[@]+"${CURL_TLS[@]}"} -m 10 -X POST "${issuer}/protocol/openid-connect/token" \
    -d grant_type=password -d "client_id=${client}" \
    --data-urlencode "username=${UPGRADE_TEST_USER}" \
    --data-urlencode "password=${UPGRADE_TEST_PASSWORD}" | jq -r '.access_token // empty'
}

# api <METHOD> <path under /api/hypershell/v1> [curl args...]
api() {
  local method=$1 path=$2
  shift 2
  curl -sS ${CURL_TLS[@]+"${CURL_TLS[@]}"} -m 30 -X "${method}" -H "Authorization: Bearer $(token)" \
    -H 'Content-Type: application/json' "${UPGRADE_TEST_API_URL}/api/hypershell/v1${path}" "$@"
}

gwjson() { api GET /gateways | jq -c --arg n "$1" '.items[] | select(.name==$n)'; }
gwfield() { gwjson "$1" | jq -r "$2"; }

gateways_table() {
  api GET /gateways | jq -r '.items[] | [.name,.namespace,.phase,
    (.generation|tostring)+"/"+(.observed_generation|tostring),(.gateway_version//"-"),
    "target="+(.target_bundle//"-"),"deployed="+(.deployed_bundle//"-")] | @tsv' | sort
}

# wait_gw <name> <jq boolean expression> <timeout seconds>
wait_gw() {
  local name=$1 expr=$2 deadline=$((SECONDS + $3))
  while (( SECONDS < deadline )); do
    [[ "$(gwjson "${name}" | jq -r "${expr}" 2>/dev/null)" == "true" ]] && return 0
    sleep 3
  done
  return 1
}

# Show only gateway status and container state: never dump pod specs or Secrets.
# Call this before cleanup removes the resources needed to explain a timeout.
gateway_diagnostics() {
  local name=$1 gw ns
  gw=$(gwjson "${name}")
  log "gateway ${name} status: $(jq -c '{name,namespace,phase,generation,observed_generation,gateway_version,provisioning_conditions}' <<<"${gw}" 2>/dev/null || echo unavailable)"
  ns=$(jq -r '.namespace // empty' <<<"${gw}" 2>/dev/null)
  [[ -n "${ns}" ]] || return 0
  kubectl -n "${ns}" get pods -o json 2>/dev/null | jq -c '.items[] |
    {name:.metadata.name,phase:.status.phase,reason:.status.reason,
     containers:[.status.containerStatuses[]? | {name,ready,restartCount,state}]}' >&2 || true
}

# placement: the capability the test gateways ask for. Without an input, the
# first capability of the only registered cluster; nothing when that is unclear.
placement() {
  if [[ -n "${UPGRADE_TEST_PLACEMENT}" ]]; then
    echo "${UPGRADE_TEST_PLACEMENT}"
    return
  fi
  api GET /managed_clusters 2>/dev/null \
    | jq -r 'if (.items|length)==1 then (.items[0].capabilities // [])[0] // empty else empty end'
}

# env_namespaces [gateways|all]: the namespaces of this environment's gateways,
# and with "all" also their sandbox namespaces. Snapshots read only these, so
# other environments on a shared cluster never show up as changes.
env_namespaces() {
  local ns
  for ns in $(api GET /gateways | jq -r '.items[].namespace // empty' | sort -u); do
    kubectl get ns "${ns}" >/dev/null 2>&1 && echo "${ns}"
    [[ "${1:-all}" == all ]] && kubectl get ns "${ns}-default" >/dev/null 2>&1 && echo "${ns}-default"
  done
  return 0
}

set_target() { # set_target <gateway name> <target_bundle value>
  local id
  id=$(gwfield "$1" .id)
  api PATCH "/gateways/${id}" -d "$(jq -n --arg t "$2" '{target_bundle:$t}')" \
    | jq -c '{name,generation,target_bundle,reason}' >&2
}

# On Kind the gateway and Keycloak names resolve only inside the cluster
# network, so the CLI container joins it and gets the two host entries.
kind_cli_run_args() { # kind_cli_run_args <gateway host> <issuer>
  local addr issuer_host
  addr=$(kubectl -n "${HYPERSHELL_NAMESPACE}" get gateway hypershell-gw -o jsonpath='{.status.addresses[0].value}')
  issuer_host=$(sed -E 's#^https?://([^/:]+).*#\1#' <<<"$2")
  echo "--network kind --add-host $1:${addr} --add-host ${issuer_host}:${addr}"
}

# osh <gateway name> <openshell args...>
# Runs the OpenShell CLI against one gateway with a throwaway config. In
# container mode the CLI version follows the gateway image unless CLI_TAG is set.
osh() {
  local name=$1
  shift
  local j ns cid issuer endpoint host tag dir rc insecure=false extra
  j=$(gwjson "${name}")
  [[ -n "${j}" ]] || { echo "gateway ${name} not found" >&2; return 1; }
  ns=$(jq -r .namespace <<<"${j}")
  cid=$(jq -r '.oidc|fromjson|.client_id' <<<"${j}")
  issuer=$(jq -r '.oidc|fromjson|.issuer' <<<"${j}")
  endpoint=$(jq -r '.route_address' <<<"${j}" | sed -E 's#^grpcs?://#https://#')
  host=$(sed -E 's#^https://([^/:]+).*#\1#' <<<"${endpoint}")
  [[ "${UPGRADE_TEST_INSECURE_TLS}" == true ]] && insecure=true
  dir=$(mktemp -d "${UPGRADE_TEST_DIR}/cli.XXXXXX")
  mkdir -p "${dir}/.config/openshell/gateways/${name}"
  jq -n --arg n "${name}" --arg e "${endpoint}" --arg c "${cid}" --arg i "${issuer}" --argjson k "${insecure}" \
    '{name:$n,gateway_endpoint:$e,is_remote:true,gateway_port:0,auth_mode:"oidc",
      oidc_issuer:$i,oidc_client_id:$c,gateway_insecure:$k}' > "${dir}/.config/openshell/gateways/${name}/metadata.json"
  jq -n --arg t "$(token "${issuer}" "${cid}")" --arg c "${cid}" --arg i "${issuer}" \
    '{access_token:$t,issuer:$i,client_id:$c}' > "${dir}/.config/openshell/gateways/${name}/oidc_token.json"
  if [[ "${UPGRADE_TEST_CLI}" == local ]]; then
    ( cd "${WORK}" && HOME="${dir}" XDG_CONFIG_HOME="${dir}/.config" OPENSHELL_GATEWAY_INSECURE="${insecure}" \
        openshell -g "${name}" "$@" )
    rc=$?
  else
    tag=${CLI_TAG:-$(kubectl -n "${ns}" get deploy openshell-gateway \
      -o jsonpath='{.spec.template.spec.containers[0].image}' | sed 's/.*://')}
    extra=${UPGRADE_TEST_CLI_RUN_ARGS}
    [[ -z "${extra}" && "${UPGRADE_TEST_DRIVER}" == kind ]] && extra=$(kind_cli_run_args "${host}" "${issuer}")
    chmod -R a+rwX "${dir}"
    # shellcheck disable=SC2086  # extra is a list of engine arguments
    "${CONTAINER_ENGINE}" run --rm ${extra} \
      -v "${dir}:/home/cli:Z" -v "${WORK}:/work:ro,Z" -w /work \
      -e HOME=/home/cli -e "OPENSHELL_GATEWAY_INSECURE=${insecure}" \
      "${UPGRADE_TEST_CLI_IMAGE}:${tag}" -g "${name}" "$@"
    rc=$?
  fi
  rm -rf "${dir}"
  return ${rc}
}

cli_version() { # the CLI the old-client check uses
  if [[ "${UPGRADE_TEST_CLI}" == local ]]; then openshell --version 2>&1 | head -1; else echo "container $1"; fi
}

# allow_egress <sandbox>: let curl in that sandbox reach the egress host on 443.
# These helpers act on gateway OSH_GW, or on GW_MAIN when it is not set.
allow_egress() {
  osh "${OSH_GW:-${GW_MAIN}}" policy update "$1" --add-endpoint "${UPGRADE_TEST_EGRESS_HOST}:443" \
    --binary /usr/bin/curl --wait 2>&1 | quiet | tail -1 >&2
}

# egress_try <sandbox> <host>: one curl to https://<host>/ from that sandbox.
# Prints "<http code> <curl exit code>", for example "301 0" or "000 7", or
# "none" when curl never ran (no such sandbox, gateway unreachable, no curl in
# the image). The marker keeps CLI error text out of the result.
egress_try() {
  local out
  out=$(osh "${OSH_GW:-${GW_MAIN}}" sandbox exec -n "$1" -- \
    curl -s -m 15 -o /dev/null -w 'curl=%{http_code}:%{exitcode}' "https://$2/" 2>/dev/null \
    | grep -o 'curl=[0-9]*:[0-9]*' | tail -1)
  if [[ -n "${out}" ]]; then out=${out#curl=}; echo "${out/:/ }"; else echo none; fi
}

# egress_code <sandbox> <host>: egress_try until the host answers. Retries a few
# times, so a slow first DNS lookup or policy load does not read as a refusal.
egress_code() {
  local r="" _
  for _ in 1 2 3 4 5; do
    r=$(egress_try "$1" "$2")
    reached "${r%% *}" && break
    sleep 3
  done
  echo "${r}"
}

reached() { [[ "$1" =~ ^[23][0-9][0-9]$ ]]; }   # any 2xx or 3xx answer

# refused <egress_try result>: curl ran and could not reach the host. A result
# of "none" is not a refusal: the probe itself failed.
refused() { [[ "$1" =~ ^000\ [1-9][0-9]*$ ]]; }

# sandbox_kernel <sandbox>: the kernel the sandbox runs on (its node's kernel).
# Egress depends on it: OpenShell v0.1.10 broke egress below 6.4 only.
sandbox_kernel() {
  osh "${OSH_GW:-${GW_MAIN}}" sandbox exec -n "$1" -- uname -r 2>/dev/null | quiet | tail -1 | tr -cd '[:alnum:]._-'
}

# Sandbox service fixture: an HTTP server in a sandbox that serves a value
# unique to this run and sandbox, exposed with `openshell service expose`.
ROUTE_PORT=8000
ROUTE_SERVICE=web

# run_marker <sandbox>: the run-unique value the sandbox's service returns.
run_marker() { echo "route-$1-$(cat "${run_identity_file}" 2>/dev/null || echo none)"; }

# route_probe <sandbox>: the gateway HTTP probe. GET the sandbox's service
# through the OpenShell gateway's HTTP port, from a short-lived pod in the
# gateway namespace. It is never evidence of active exposure (CICD-UPQ-08):
# the active exposure probe uses it only to show that the gateway does not
# return the run-unique value. Prints
# "<code> <body>" for the service and, as a control, "control=<code>" for a
# service that does not exist (the gateway answers 404 when it routes at all).
route_probe() {
  local sb=$1 gw=${OSH_GW:-${GW_MAIN}} ns host domain ip port pod
  ns=$(gwfield "${gw}" .namespace)
  host=$(osh "${gw}" service list 2>&1 | quiet | awk -v s="${sb}" -v n="${ROUTE_SERVICE}" '$1==s && $2==n {print $NF}' \
    | sed -E 's#^https?://([^/:]+).*#\1#')
  [[ -n "${host}" ]] || { echo "no route: the gateway lists no service ${ROUTE_SERVICE} on ${sb}"; return 0; }
  domain=${host#*.}
  ip=$(kubectl -n "${ns}" get svc openshell-gateway -o jsonpath='{.spec.clusterIP}')
  port=$(kubectl -n "${ns}" get svc openshell-gateway -o jsonpath='{.spec.ports[?(@.name=="http")].port}')
  [[ -n "${ip}" && -n "${port}" ]] || { echo "no route: service openshell-gateway has no http port"; return 0; }
  pod="up-route-$(date +%s)-${RANDOM}"
  jq -n --arg pod "${pod}" --arg ns "${ns}" --arg img "${ECHO_IMAGE}" --arg h "${host}" --arg d "${domain}" \
    --arg ip "${ip}" --arg p "${port}" \
    '{apiVersion:"v1",kind:"Pod",metadata:{name:$pod,namespace:$ns},spec:{restartPolicy:"Never",
      securityContext:{runAsNonRoot:true,seccompProfile:{type:"RuntimeDefault"}},
      containers:[{name:"curl",image:$img,command:["sh","-c",
        ("c() { curl -sk -m 10 --resolve \"$1:" + $p + ":" + $ip + "\" -o /tmp/b -w \"%{http_code}\" \"https://$1:" + $p + "/marker.txt\"; }; "
         + "t=$(c " + $h + "); echo \"$t $(head -c 60 /tmp/b 2>/dev/null)\"; "
         + "echo \"control=$(c default--up-no-such-sandbox--none." + $d + ")\"")],
        securityContext:{allowPrivilegeEscalation:false,capabilities:{drop:["ALL"]}}}]}}' \
    | kubectl apply -f - >/dev/null || { echo "no route: cannot create a pod in ${ns}"; return 0; }
  kubectl -n "${ns}" wait --for=jsonpath='{.status.phase}'=Succeeded "pod/${pod}" --timeout=180s >/dev/null 2>&1
  kubectl -n "${ns}" logs "${pod}" 2>&1
  kubectl -n "${ns}" delete pod "${pod}" --wait=true >/dev/null 2>&1
}

# Drop the CLI's insecure-TLS warning and blank lines from its output.
quiet() { grep -v 'TLS certificate verification' | grep -v '^$' || true; }

# How gateway databases are read: the in-cluster Postgres of a dev cluster, or
# psql in a short-lived pod that uses the gateway's own credentials Secret.
db_mode() {
  if [[ -n "${UPGRADE_TEST_DB}" ]]; then
    echo "${UPGRADE_TEST_DB}"
  elif kubectl -n external-cloud-db get deploy postgres >/dev/null 2>&1; then
    echo incluster
  else
    echo secret
  fi
}

DB_SQL_TABLES="select table_name||' cols='||count(*) from information_schema.columns where table_schema='public' group by table_name order by 1"
DB_SQL_MIGRATIONS="select version||' '||description from _sqlx_migrations order by version"

# db_dump <gateway name>: tables and applied migrations of that gateway's database.
db_dump() {
  local ns db mode pod
  mode=$(db_mode)
  [[ "${mode}" == skip ]] && { echo "# skipped (UPGRADE_TEST_DB=skip)"; return 0; }
  ns=$(gwfield "$1" .namespace)
  echo "# tables"
  if [[ "${mode}" == incluster ]]; then
    db="gw_$(gwfield "$1" .id | tr '[:upper:]' '[:lower:]')"
    kubectl -n external-cloud-db exec deploy/postgres -- sh -c \
      "psql -U \"\${POSTGRES_USER:-postgres}\" -d '${db}' -At -c \"${DB_SQL_TABLES}\" -c \"select '# migrations'\" -c \"${DB_SQL_MIGRATIONS}\"" 2>&1
    return
  fi
  # A pod that runs to completion, then its log. Attaching to such a short pod
  # instead loses the output when the container ends before the attach. The CA
  # is optional for older gateways, but verify-full requires it when configured.
  pod="up-psql-$(date +%s)-${RANDOM}"
  jq -n --arg pod "${pod}" --arg ns "${ns}" --arg img "${UPGRADE_TEST_PSQL_IMAGE}" --arg s "${DB_SECRET}" \
    --arg t "${DB_SQL_TABLES}" --arg m "${DB_SQL_MIGRATIONS}" --arg h "select '# migrations'" \
    '{apiVersion:"v1",kind:"Pod",metadata:{name:$pod,namespace:$ns},spec:{restartPolicy:"Never",
      securityContext:{runAsNonRoot:true,seccompProfile:{type:"RuntimeDefault"}},
      volumes:[{name:"db-ca",configMap:{name:"openshell-gateway-db-ca",optional:true}}],
      containers:[{name:"psql",image:$img,
        volumeMounts:[{name:"db-ca",mountPath:"/etc/openshell-db-ca",readOnly:true}],
        command:["psql","-At","-c",$t,"-c",$h,"-c",$m],
        env:[{name:"PGHOST",valueFrom:{secretKeyRef:{name:$s,key:"host"}}},
             {name:"PGPORT",valueFrom:{secretKeyRef:{name:$s,key:"port"}}},
             {name:"PGDATABASE",valueFrom:{secretKeyRef:{name:$s,key:"dbname"}}},
             {name:"PGUSER",valueFrom:{secretKeyRef:{name:$s,key:"user"}}},
             {name:"PGPASSWORD",valueFrom:{secretKeyRef:{name:$s,key:"password"}}},
             {name:"PGSSLMODE",valueFrom:{secretKeyRef:{name:$s,key:"sslmode"}}},
             {name:"PGSSLROOTCERT",value:"/etc/openshell-db-ca/ca.pem"}],
        securityContext:{allowPrivilegeEscalation:false,capabilities:{drop:["ALL"]}}}]}}' \
    | kubectl apply -f - >/dev/null || { echo "cannot create the psql pod in ${ns}"; return 1; }
  if ! kubectl -n "${ns}" wait --for=jsonpath='{.status.phase}'=Succeeded "pod/${pod}" --timeout=180s >/dev/null 2>&1; then
    local phase reason
    phase=$(kubectl -n "${ns}" get pod "${pod}" -o jsonpath='{.status.phase}' 2>/dev/null)
    reason=$(kubectl -n "${ns}" get pod "${pod}" -o jsonpath='{.status.containerStatuses[0].state.waiting.reason}{.status.containerStatuses[0].state.terminated.reason}' 2>/dev/null)
    log "database snapshot failed for $1: pod phase=${phase:-unknown}, reason=${reason:-unknown}; details in the snapshot"
    echo "psql pod ended as ${phase:-unknown} (${reason:-unknown})"
  fi
  kubectl -n "${ns}" logs "${pod}" 2>&1
  kubectl -n "${ns}" delete pod "${pod}" --wait=true >/dev/null 2>&1
}

gateway_pod_name() { # gateway_pod_name <namespace>: the running gateway pod(s), comma-separated
  kubectl -n "$1" get pods -o json 2>/dev/null | jq -r '[.items[]
    | select(.metadata.name|startswith("openshell-gateway-"))
    | select(any(.metadata.ownerReferences[]?; .kind == "ReplicaSet" or .kind == "StatefulSet"))
    | select(.metadata.deletionTimestamp==null) | .metadata.name] | sort | join(",")'
}

gateway_pod_uid() { # gateway_pod_uid <namespace>
  kubectl -n "$1" get pods -o json | jq -r '[.items[]
    | select(.metadata.name|startswith("openshell-gateway-"))
    | select(any(.metadata.ownerReferences[]?; .kind == "ReplicaSet" or .kind == "StatefulSet"))
    | select(.metadata.deletionTimestamp==null) | .metadata.uid] | sort | join(",")'
}

helm_revisions() { # helm_revisions <namespace>
  kubectl -n "$1" get secret -l owner=helm,name=openshell-gateway -o name | wc -l | tr -d ' '
}

# snapshot <label>: record what an upgrade may change, for every gateway.
snapshot() {
  local d="${UPGRADE_TEST_DIR}/snap-$1" ns n
  rm -rf "${d}"
  mkdir -p "${d}"
  gateways_table > "${d}/gateways.tsv"
  for ns in $(env_namespaces all); do
    kubectl -n "${ns}" get pods -o json | jq -r '.items[]
      | select(.metadata.name|test("^up-(psql|route)-")|not)
      | [.metadata.namespace,.metadata.name,.metadata.uid,
         ([.status.containerStatuses[]?.restartCount]|add|tostring),
         ([.spec.containers[].image]|join(","))] | @tsv'
  done | sort > "${d}/pods.tsv"
  for ns in $(env_namespaces all); do
    kubectl -n "${ns}" get secret -o json | jq -r '.items[] | select(.type!="helm.sh/release.v1")
      | [.metadata.namespace,.metadata.name,.metadata.resourceVersion,.type] | @tsv'
  done | sort > "${d}/secrets.tsv"
  for ns in $(env_namespaces gateways); do
    kubectl -n "${ns}" get secret -l owner=helm -o json | jq -r '.items[]
      | [.metadata.namespace,.metadata.name,.metadata.labels.status] | @tsv'
  done | sort > "${d}/helm.tsv"
  for ns in $(env_namespaces gateways); do
    kubectl -n "${ns}" get cm openshell-gateway-config -o json 2>/dev/null \
      | jq -r '.data|to_entries[]|.value' > "${d}/config-${ns}.toml"
  done
  for n in "${GW_MAIN}" "${GW_IDLE}"; do
    db_dump "${n}" > "${d}/db-${n}.txt"
  done
  log "snapshot $1 -> ${d}"
}

# verify <label>: what a user of the main gateway can see. Read-only.
verify() {
  local out="${UPGRADE_TEST_DIR}/verify-$1.txt" ns
  ns=$(gwfield "${GW_MAIN}" .namespace)
  {
    echo "## sandboxes"
    osh "${GW_MAIN}" sandbox list 2>&1 | quiet | awk '{print $1, $NF}'
    echo "## providers"
    osh "${GW_MAIN}" provider list 2>&1 | quiet
    echo "## s-run marker"
    osh "${GW_MAIN}" sandbox exec -n s-run -- cat /sandbox/marker.txt 2>&1 | quiet | tail -1
    echo "## s-cred injection"
    osh "${GW_MAIN}" sandbox exec -n s-cred -- sh -c "cat /sandbox/marker.txt; \
      case \"\$ECHO_PASSWORD\" in *${ECHO_SECRET}*) echo env=LEAKED ;; openshell:resolve:*) echo env=placeholder ;; *) echo env=other ;; esac; \
      curl -s -m 10 -H \"Authorization: Bearer \$ECHO_PASSWORD\" http://up-echo.${ECHO_NS}.svc.cluster.local:8080/" 2>&1 \
      | quiet | grep -v 'cannot find name'
    echo "## running sandbox pods (name uid)"
    kubectl -n "${ns}-default" get pods -o json \
      | jq -r '.items[] | [.metadata.name,.metadata.uid] | @tsv' | sort
  } > "${out}"
  log "verify $1 -> ${out}"
}

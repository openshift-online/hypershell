#!/usr/bin/env bash
set -euo pipefail

# --- Color output (respects NO_COLOR and non-TTY) ---

# shellcheck source=../cluster/output.sh
source "$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/../cluster/output.sh"

# --- Defaults (defensive - Make exports these, but scripts can run standalone) ---

: "${KIND_CLUSTER_NAME:=hypershell-dev}"
: "${KIND_NAMESPACE:=hypershell-system}"
: "${CONTAINER_ENGINE:=$(command -v podman 2>/dev/null || echo docker)}"
REPO_ROOT="$(cd "${SCRIPT_DIR:-$(dirname "${BASH_SOURCE[0]:-$0}")}/../.." && pwd)"
# shellcheck source=../cluster/reconcile-test-users.sh
source "$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/../cluster/reconcile-test-users.sh"
# shellcheck source=../cluster/console-session-db.sh
source "$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/../cluster/console-session-db.sh"

# Prefer locally-built binaries from make kind-prereqs
if [[ -d "${REPO_ROOT}/bin" ]]; then
  export PATH="${REPO_ROOT}/bin:${PATH}"
fi
# Keep Kind on the same engine as the proxy lookup, even when the user's
# shell exports a different default provider.
case "$(basename "${CONTAINER_ENGINE}")" in
  docker) export KIND_EXPERIMENTAL_PROVIDER=docker ;;
  podman) export KIND_EXPERIMENTAL_PROVIDER=podman ;;
esac
# shellcheck source=../../OPENSHELL_VERSION
source "${REPO_ROOT}/OPENSHELL_VERSION"
: "${GATEWAY_IMAGE:=${OPENSHELL_GATEWAY_IMAGE}:${OPENSHELL_TAG}}"
: "${KEYCLOAK_HOSTNAME:=keycloak.hypershell.localhost}"
: "${KEYCLOAK_OIDC_ISSUER:=https://${KEYCLOAK_HOSTNAME}/realms/hypershell}"
: "${KEYCLOAK_OIDC_CLIENT_ID:=hypershell-frontend}"
: "${KEYCLOAK_OIDC_AUDIENCE:=hypershell-frontend}"
: "${KIND_DNS_PORT:=5553}"
: "${CPK_LOG:=/tmp/cloud-provider-kind.log}"
DNS_CONTAINER_NAME="${KIND_CLUSTER_NAME}-dns"

# SKIP_SEED and SEED_STRICT apply to Kind and OpenShift. KIND_* names remain aliases.
skip_seed() {
  case "${SKIP_SEED:-${KIND_SKIP_SEED:-}}" in
    true|TRUE|1|yes|YES) return 0 ;;
    *) return 1 ;;
  esac
}

seed_strict() {
  case "${SEED_STRICT:-${KIND_SEED_STRICT:-}}" in
    true|TRUE|1|yes|YES) return 0 ;;
    *) return 1 ;;
  esac
}

# KIND_HOLD_COMPONENTS=true makes kind-up bring up everything except the
# HyperShell components, which stay at 0 replicas until
# scripts/kind/set-component-images.sh sets their images and starts them.
hold_components() {
  case "${KIND_HOLD_COMPONENTS:-}" in
    true|TRUE|1|yes|YES) return 0 ;;
    *) return 1 ;;
  esac
}

# Kustomize `replicas` block that applies the hold with the manifests, so no
# pod of the manifest's image ever starts. Prints nothing when not held.
held_replicas_overlay() {
  hold_components || return 0
  local component
  printf 'replicas:\n'
  for component in api-server control-plane web-console; do
    printf '  - name: %s\n    count: 0\n' "$(kind_swap_deployment "${component}")"
  done
}

# Id of the first HyperShell list item whose name matches. Field order in the
# list payload is not stable (presenters emit id before name), so callers must
# not grep "name" then "id" in one object. Empty on missing name or bad JSON.
json_named_id() {
  python3 -c 'import json,sys
name=sys.argv[1]
try:
    data=json.load(sys.stdin)
except Exception:
    sys.exit(0)
if isinstance(data, dict):
    items=data.get("items") or []
elif isinstance(data, list):
    items=data
else:
    items=[]
for it in items:
    if isinstance(it, dict) and it.get("name") == name:
        print(it.get("id") or "")
        break
' "$1"
}

# Id of the named ManagedCluster only when a control plane registered it
# (non-empty oidc_subject). Every control plane self-registers under its
# HYPERSHELL_MANAGED_CLUSTER_NAME, so seeding waits for that record instead of
# creating one: a record created with POST /managed_clusters is an inert
# placeholder (empty oidc_subject) that turns the control plane's registration
# into a 409. Empty on missing name, unregistered record, or bad JSON.
json_registered_cluster_id() {
  python3 -c 'import json,sys
name=sys.argv[1]
try:
    data=json.load(sys.stdin)
except Exception:
    sys.exit(0)
if isinstance(data, dict):
    items=data.get("items") or []
elif isinstance(data, list):
    items=data
else:
    items=[]
for it in items:
    if isinstance(it, dict) and it.get("name") == name and (it.get("oidc_subject") or ""):
        print(it.get("id") or "")
        break
' "$1"
}

# --- Cluster helpers ---

cluster_exists() {
  kind get clusters 2>/dev/null | grep -q "^${KIND_CLUSTER_NAME}$" ||
    ${CONTAINER_ENGINE} inspect "${KIND_CLUSTER_NAME}-control-plane" >/dev/null 2>&1
}

require_cluster() {
  if ! cluster_exists; then
    error "No Kind cluster '${KIND_CLUSTER_NAME}' running. Run 'make kind-up' first."
    exit 1
  fi
}

kctx() {
  echo "kind-${KIND_CLUSTER_NAME}"
}

kube() {
  kubectl --context "$(kctx)" "$@"
}

# OCE stores its context privately. A recreated cluster's existing context
# can also point at an obsolete API port. Use Kind's live config for the
# duration of the command without changing the user's current context.
# Callers must not install their own EXIT trap afterwards; it would replace
# this cleanup. An existing EXIT trap is refused rather than silently dropped.
use_kind_kubeconfig() {
  local config
  if kube --request-timeout=3s get --raw=/readyz >/dev/null 2>&1; then return 0; fi
  if [[ -n "$(trap -p EXIT)" ]]; then
    error "use_kind_kubeconfig would replace the caller's EXIT trap"
    return 1
  fi
  config=$(mktemp "${TMPDIR:-/tmp}/hypershell-kind-kubeconfig.XXXXXX") || {
    error "Could not create a temporary kubeconfig"
    return 1
  }
  export KUBECONFIG=$config
  trap 'rm -f "$KUBECONFIG"' EXIT
  kind get kubeconfig --name "${KIND_CLUSTER_NAME}" > "$KUBECONFIG" || {
    error "Could not read the kubeconfig for Kind cluster ${KIND_CLUSTER_NAME}"
    return 1
  }
}

# --- Swap tracking (.kind-swaps) ---
# Format matches the OpenShift driver's per-namespace ledger
# (openshift_swap_file in scripts/cluster/lib.sh): one "component<TAB>image"
# line per swapped component, so both drivers can record and restore the
# exact working-tree image identity, not just the fact that a swap happened.
# The web console's hot-reload mode (KIND_HOT_RELOAD=true, the default) has no
# image of its own -- it redirects the Service to a host-run dev server -- so
# it is tracked with the sentinel image "hot-reload".
#
# Readers also accept a leftover pre-tab line that is just the component name
# (`^component$`). Those entries cannot restore an image (none was recorded);
# kind-up warns and leaves the marker so status still reports the component as
# swapped until the next `swap-component` rewrite.

SWAP_FILE=".kind-swaps"

# _swap_ledger_has / _swap_ledger_delete - match both the current
# "component<TAB>image" lines and a pre-tab leftover that is only the name.
_swap_ledger_has() {
  local component="$1"
  [[ -f "${SWAP_FILE}" ]] || return 1
  grep -q "^${component}[[:space:]]" "${SWAP_FILE}" 2>/dev/null \
    || grep -q "^${component}$" "${SWAP_FILE}" 2>/dev/null
}

_swap_ledger_delete() {
  local component="$1"
  local tmp
  tmp="$(mktemp)"
  sed "/^${component}[[:space:]]/d; /^${component}$/d" "${SWAP_FILE}" > "${tmp}"
  mv "${tmp}" "${SWAP_FILE}"
}

track_swap() {
  local component="$1"
  local image="$2"
  touch "${SWAP_FILE}"
  if _swap_ledger_has "${component}"; then
    _swap_ledger_delete "${component}"
  fi
  printf '%s\t%s\n' "${component}" "${image}" >> "${SWAP_FILE}"
}

clear_swap() {
  local component="$1"
  if [[ -f "${SWAP_FILE}" ]]; then
    _swap_ledger_delete "${component}"
    [[ -s "${SWAP_FILE}" ]] || rm -f "${SWAP_FILE}"
  fi
}

is_swapped() {
  local component="$1"
  _swap_ledger_has "${component}"
}

swap_image() {
  local component="$1"
  [[ -f "${SWAP_FILE}" ]] || return 0
  awk -F '\t' -v c="${component}" '$1 == c { print $2; exit }' "${SWAP_FILE}"
}

# Deployment/container mapping for the three swappable components, kept local
# to Kind's swap ledger so restore_swaps_after_reconcile does not need to pull
# in scripts/cluster/lib.sh's component_spec (which also carries build/push
# fields Kind's restore path does not need).
kind_swap_deployment() {
  case "$1" in
    api-server) printf 'hypershell-api-server' ;;
    control-plane) printf 'hypershell-controller' ;;
    web-console) printf 'hypershell-web-console' ;;
  esac
}

kind_swap_containers() {
  case "$1" in
    api-server) printf 'api-server migrate' ;;
    control-plane) printf 'controller' ;;
    web-console) printf 'web-console' ;;
  esac
}

# Mirrors the OpenShift driver's restore_swaps_after_reconcile
# (scripts/cluster/drivers/openshift.sh): `kind-up` re-applies the full
# manifest set on every run, which resets any swapped Deployment's image back
# to the overlay baseline. Call this right after that apply so a swapped
# component's working-tree image is restored immediately, the same
# apply-then-restore sequencing OpenShift uses. Hot-reload web console has no
# image to restore -- its Service/EndpointSlice redirect is handled by the
# scale-to-zero guard in up.sh -- so it is skipped here.
restore_swaps_after_reconcile() {
  local component image deployment containers args c
  for component in api-server control-plane web-console; do
    is_swapped "${component}" || continue
    image="$(swap_image "${component}")"
    if [[ -z "${image}" ]]; then
      warn "Swap ledger for ${component} has no image (pre-tab .kind-swaps format). Re-run the ${component} swap to record the working-tree image; this kind-up cannot restore it."
      continue
    fi
    if [[ "${component}" == "web-console" && "${image}" == "hot-reload" ]]; then
      continue
    fi
    info "Preserving ${component} working-tree image ${image}"
    deployment="$(kind_swap_deployment "${component}")"
    containers="$(kind_swap_containers "${component}")"
    args=()
    for c in ${containers}; do
      args+=("${c}=${image}")
    done
    kube set image "deployment/${deployment}" "${args[@]}" -n "${KIND_NAMESPACE}"
  done
}

# --- Coverage instrumentation (KIND_COVERAGE, DEV-LOC-18) ---

# coverage_enabled: true when KIND_COVERAGE=true asks for instrumented images.
coverage_enabled() {
  [[ "${KIND_COVERAGE:-}" == "true" ]]
}

# coverage_build_args COMPONENT: print, space-separated on one line, the extra
# image build arguments that instrument COMPONENT for coverage. Prints nothing
# when coverage is off. Go services get a -cover binary; the web console gets
# BFF source maps so NODE_V8_COVERAGE maps back to TypeScript.
coverage_build_args() {
  coverage_enabled || return 0
  case "$1" in
    api-server|control-plane) echo "--build-arg GO_COVERAGE=true" ;;
    web-console) echo "--build-arg BFF_SOURCE_MAPS=true" ;;
    *)
      error "coverage_build_args: unknown component '$1'"
      return 1
      ;;
  esac
}

# --- DNS (CoreDNS container) ---

dns_container_running() {
  ${CONTAINER_ENGINE} inspect -f '{{.State.Running}}' "${DNS_CONTAINER_NAME}" 2>/dev/null | grep -q true
}

start_dns() {
  if dns_container_running; then
    warn "CoreDNS already running (${DNS_CONTAINER_NAME})"
    return
  fi
  ${CONTAINER_ENGINE} rm -f "${DNS_CONTAINER_NAME}" 2>/dev/null || true
  info "Starting CoreDNS on 127.0.0.1:${KIND_DNS_PORT}..."
  ${CONTAINER_ENGINE} run -d \
    --name "${DNS_CONTAINER_NAME}" \
    --restart unless-stopped \
    -p "127.0.0.1:${KIND_DNS_PORT}:53/udp" \
    -p "127.0.0.1:${KIND_DNS_PORT}:53/tcp" \
    -v "${REPO_ROOT}/deploy/kind/coredns/Corefile:/Corefile:ro" \
    docker.io/coredns/coredns:1.12.0 >/dev/null
  sleep 1
  if dns_container_running; then
    success "CoreDNS started"
  else
    error "CoreDNS failed to start"
    ${CONTAINER_ENGINE} logs "${DNS_CONTAINER_NAME}" 2>&1 || true
  fi
}

stop_dns() {
  ${CONTAINER_ENGINE} rm -f "${DNS_CONTAINER_NAME}" 2>/dev/null || true
}

setup_resolver() {
  if [[ "${HAVE_SUDO:-true}" == "false" ]]; then
    warn "Skipping resolver setup (no sudo)"
    return
  fi
  case "$(uname -s)" in
    Darwin)
      local resolver_file="/etc/resolver/localhost"
      local expected
      expected="$(printf 'nameserver 127.0.0.1\nport %s\n' "${KIND_DNS_PORT}")"
      if [[ -f "${resolver_file}" ]] && [[ "$(cat "${resolver_file}")" == "${expected}" ]]; then
        info "macOS resolver already configured"
        return
      fi
      info "Configuring macOS resolver (requires sudo)..."
      if sudo mkdir -p /etc/resolver && \
         printf '%s\n' "${expected}" | sudo tee "${resolver_file}" >/dev/null; then
        success "macOS resolver configured: ${resolver_file}"
      else
        warn "Could not configure resolver - manually create ${resolver_file} with:"
        warn "  nameserver 127.0.0.1"
        warn "  port ${KIND_DNS_PORT}"
      fi
      ;;
    Linux)
      if command -v resolvectl >/dev/null 2>&1; then
        info "Configuring systemd-resolved for .localhost..."
        if sudo resolvectl dns lo "127.0.0.1:${KIND_DNS_PORT}" && \
           sudo resolvectl domain lo '~localhost'; then
          success "systemd-resolved configured"
        else
          warn "Could not configure systemd-resolved"
          warn "Add '127.0.0.1 <hostname>' to /etc/hosts as a fallback"
        fi
      else
        warn "resolvectl not found - add hostnames to /etc/hosts manually"
      fi
      ;;
  esac
}

cleanup_resolver() {
  case "$(uname -s)" in
    Darwin)
      # /etc/resolver/localhost is harmless without CoreDNS; skip to avoid sudo on teardown
      ;;
    Linux)
      if command -v resolvectl >/dev/null 2>&1; then
        sudo resolvectl revert lo 2>/dev/null || true
      fi
      ;;
  esac
}

# --- Cluster CoreDNS patch (in-cluster *.hypershell.localhost resolution) ---

patch_cluster_coredns() {
  local gw_ip="$1"
  local existing
  existing=$(kube get configmap coredns -n kube-system -o jsonpath='{.data.Corefile}' 2>/dev/null || true)
  if echo "${existing}" | grep -q "${gw_ip} keycloak.hypershell.localhost"; then
    info "Cluster CoreDNS already points hypershell.localhost at ${gw_ip}"
    return
  fi
  # All *.hypershell.localhost hosts (including keycloak) resolve to the gateway
  # LB IP so in-cluster traffic goes through the gateway's HTTPS listener on :443.
  # The gateway terminates TLS with the *.hypershell.localhost cert and forwards
  # to the backing Service. For keycloak this means the gateway pod validates
  # OIDC tokens against the canonical issuer (https://keycloak.hypershell.localhost)
  # exactly as the host does, trusting the self-signed CA via the
  # gateway-trusted-ca ConfigMap (SSL_CERT_FILE).
  #
  # cloud-provider-kind can assign a new LB IP when the cluster or CPK restarts.
  # Refresh the hosts block when the IP drifts so in-cluster OIDC discovery does
  # not keep pointing at an unreachable address from a previous gateway.
  local hosts_block
  hosts_block="hypershell.localhost:53 {
    hosts {
      ${gw_ip} keycloak.hypershell.localhost
      ${gw_ip} api.hypershell.localhost
      ${gw_ip} console.hypershell.localhost
      ${gw_ip} health.hypershell.localhost
      fallthrough
    }
  }"
  local patched
  if echo "${existing}" | grep -q "hypershell.localhost:53"; then
    warn "Refreshing cluster CoreDNS hypershell.localhost mapping -> ${gw_ip}"
    patched=$(echo "${existing}" | sed -E "s/([[:space:]]*)[0-9.]+ (keycloak|api|console|health)\\.hypershell\\.localhost/\\1${gw_ip} \\2.hypershell.localhost/g")
  else
    info "Patching cluster CoreDNS: *.hypershell.localhost -> ${gw_ip} (gateway LB)..."
    patched="${hosts_block}
${existing}"
  fi
  kube create configmap coredns -n kube-system \
    --from-literal="Corefile=${patched}" \
    --dry-run=client -o yaml | kube apply -f -
  kube rollout restart deployment/coredns -n kube-system
  kube rollout status deployment/coredns -n kube-system --timeout=60s
  success "Cluster CoreDNS patched"
}

# Pin the stand-in PostgreSQL FQDN into a Deployment's /etc/hosts.
# Kind CoreDNS is a single busy replica and is restarted mid-kind-up to add
# *.hypershell.localhost hosts. The Go resolver then times out on
# postgres.external-cloud-db.svc.cluster.local (CI: "dial tcp: lookup ...:
# i/o timeout"), while the same name still matches the verify-full
# certificate SAN. (Until OSG-DBS-01.03 the Kind controller patch dropped the
# base ndots:2, so these lookups also went through the node search domains.) hostAliases keeps that SAN and skips kube-dns.
# kubectl set image (CI swap) preserves hostAliases; a later kustomize apply
# of the Deployment would wipe them, so callers must run this after the last
# apply of that Deployment. The merge patch replaces the whole hostAliases
# list, so any other pinned entries for the same Deployment are passed as
# pre-rendered list items in the optional fourth argument.
pin_stand_in_postgres_hosts() {
  local deployment="$1"
  local ns="${2:-external-cloud-db}"
  local host="${3:-postgres.external-cloud-db.svc.cluster.local}"
  local extra_aliases="${4:-}"
  local ip
  ip="$(kube get svc postgres -n "${ns}" -o jsonpath='{.spec.clusterIP}')"
  if [[ -z "${ip}" || "${ip}" == "None" ]]; then
    error "stand-in postgres Service in ${ns} has no ClusterIP"
    return 1
  fi
  info "Pinning ${deployment} /etc/hosts ${host} -> ${ip} (bypass Kind CoreDNS)"
  kube patch deployment "${deployment}" -n "${KIND_NAMESPACE}" --type merge \
    --patch "$(cat <<EOF
spec:
  template:
    spec:
      hostAliases:
        - ip: "${ip}"
          hostnames:
            - "${host}"
            - postgres.external-cloud-db.svc
            - postgres
${extra_aliases}
EOF
)"
}

# Stand-in Vault Service (scripts/cluster/vault.sh). The controller reaches it
# at VaultDefaultAddress, whose host is also the serving certificate SAN.
KIND_VAULT_NS="openshell-vault"
KIND_VAULT_SVC="openshell-gateway-vault"

# The controller reaches the stand-in server with the
# hypershell-gateway-database-admin Secret, and the stand-in Vault for every
# gateway reconcile and deletion. Its Vault client disables keep-alives, so
# each request resolves the Vault host again; a stalled CoreDNS lookup used up
# the 10 s probe timeout and failed the gateway in CI ("vault reachability
# probe failed" / "vault auth probe failed ... context deadline exceeded").
pin_controller_gateway_db_hosts() {
  local ns="${1:-external-cloud-db}"
  local host="${2:-postgres.external-cloud-db.svc.cluster.local}"
  local vault_ip
  vault_ip="$(kube get svc "${KIND_VAULT_SVC}" -n "${KIND_VAULT_NS}" -o jsonpath='{.spec.clusterIP}')"
  if [[ -z "${vault_ip}" || "${vault_ip}" == "None" ]]; then
    error "stand-in Vault Service ${KIND_VAULT_NS}/${KIND_VAULT_SVC} has no ClusterIP"
    return 1
  fi
  info "Pinning hypershell-controller /etc/hosts ${KIND_VAULT_SVC}.${KIND_VAULT_NS}.svc -> ${vault_ip} (bypass Kind CoreDNS)"
  pin_stand_in_postgres_hosts hypershell-controller "${ns}" "${host}" "$(cat <<EOF
        - ip: "${vault_ip}"
          hostnames:
            - "${KIND_VAULT_SVC}.${KIND_VAULT_NS}.svc"
            - "${KIND_VAULT_SVC}.${KIND_VAULT_NS}.svc.cluster.local"
EOF
)"
}

# The API server keeps its own database on the same stand-in server
# (deploy/kind/database-external). database/sql keeps only two idle
# connections, so under parallel e2e load the API dials new connections often,
# and each dial looked the FQDN up through Kind CoreDNS. A stalled lookup held
# a request for 7-8 s before its first query, enough to push gateway-access
# requests past Envoy's 15 s route timeout (HTTP 504 in P2.5).
pin_api_server_db_hosts() {
  pin_stand_in_postgres_hosts hypershell-api-server "$@"
}

# The web console BFF reaches the same server with the
# hypershell-web-console-session-db Secret over verify-full against the same
# SAN, so it gets the same hostAliases entry as the controller. Run it after
# every apply of the web console Deployment, including the restores in
# scripts/kind/swap-component.sh (hot-reload exit, swap up and swap down).
pin_web_console_session_db_hosts() {
  pin_stand_in_postgres_hosts hypershell-web-console "$@"
}

# --- cloud-provider-kind SHA tracking ---

# The expected commit is written to bin/.cloud-provider-kind.sha by
# `make kind-prereqs`; CPK_SHA_MARKER records the commit of the instance that is
# actually running. up.sh compares the two to decide whether a restart is needed:
# cloud-provider-kind republishes the gateway LB on new random host ports every
# time it restarts, so we only pay that port churn when the pinned build has
# genuinely changed. A missing running-marker biases toward restart so the
# pinned build is always guaranteed.
CPK_SHA_FILE="${REPO_ROOT}/bin/.cloud-provider-kind.sha"
CPK_SHA_MARKER="/tmp/hypershell-kind-${KIND_CLUSTER_NAME}-cpk.sha"

# Expected (built) SHA: prefer the marker written by kind-prereqs; fall back to
# the binary's own stamped vcs.revision so this works even if the marker is
# missing (e.g. a binary built by an older Makefile). Always returns 0 (prints
# empty when unknown) so callers under `set -e` don't abort on a lookup miss.
cpk_expected_sha() {
  if [[ -f "${CPK_SHA_FILE}" ]]; then
    tr -d '[:space:]' < "${CPK_SHA_FILE}"
    return 0
  fi
  local bin
  bin="$(command -v cloud-provider-kind 2>/dev/null || echo "${REPO_ROOT}/bin/cloud-provider-kind")"
  if [[ -x "${bin}" ]]; then
    go version -m "${bin}" 2>/dev/null |
      awk -F= '/[[:space:]]vcs.revision=/{print $2}' | tr -d '[:space:]'
  fi
  return 0
}

# Running SHA: the commit recorded when the live instance was last started.
# Always returns 0 (empty output when no marker) for the same reason.
cpk_running_sha() {
  [[ -f "${CPK_SHA_MARKER}" ]] && tr -d '[:space:]' < "${CPK_SHA_MARKER}"
  return 0
}

record_cpk_sha() {
  printf '%s\n' "$1" > "${CPK_SHA_MARKER}"
}

# --- kubectl port-forward (no-sudo fallback) ---

KUBECTL_PF_DIR="/tmp/hypershell-kind-${KIND_CLUSTER_NAME}-pf"

kubectl_port_forwards_running() {
  [[ -d "${KUBECTL_PF_DIR}" ]] || return 1
  for pf in "${KUBECTL_PF_DIR}"/*.pid; do
    [[ -f "${pf}" ]] || continue
    kill -0 "$(cat "${pf}")" 2>/dev/null && return 0
  done
  return 1
}

start_kubectl_port_forwards() {
  stop_kubectl_port_forwards
  mkdir -p "${KUBECTL_PF_DIR}"

  info "Starting kubectl port-forwards..."

  local ctx
  ctx="$(kctx)"

  nohup kubectl --context "${ctx}" port-forward svc/hypershell-api-server \
    -n "${KIND_NAMESPACE}" 8000:8000 >"${KUBECTL_PF_DIR}/api-server.log" 2>&1 &
  echo $! > "${KUBECTL_PF_DIR}/api-server.pid"

  nohup kubectl --context "${ctx}" port-forward svc/hypershell-web-console \
    -n "${KIND_NAMESPACE}" 3000:3000 >"${KUBECTL_PF_DIR}/web-console.log" 2>&1 &
  echo $! > "${KUBECTL_PF_DIR}/web-console.pid"

  nohup kubectl --context "${ctx}" port-forward svc/keycloak-service \
    -n keycloak 8080:8080 >"${KUBECTL_PF_DIR}/keycloak.log" 2>&1 &
  echo $! > "${KUBECTL_PF_DIR}/keycloak.pid"

  sleep 2

  for svc_name in api-server web-console keycloak; do
    local pf="${KUBECTL_PF_DIR}/${svc_name}.pid"
    if [[ -f "${pf}" ]] && kill -0 "$(cat "${pf}")" 2>/dev/null; then
      success "  ${svc_name}: forwarding"
    else
      warn "  ${svc_name}: failed (check ${KUBECTL_PF_DIR}/${svc_name}.log)"
    fi
  done
}

stop_kubectl_port_forwards() {
  if [[ ! -d "${KUBECTL_PF_DIR}" ]]; then return; fi
  for pf in "${KUBECTL_PF_DIR}"/*.pid; do
    [[ -f "${pf}" ]] || continue
    kill "$(cat "${pf}")" 2>/dev/null || true
  done
  rm -rf "${KUBECTL_PF_DIR}"
}

# --- Port forwarding (443 → ephemeral) ---

PF_ANCHOR="com.hypershell/${KIND_CLUSTER_NAME}"
IPTABLES_CHAIN="HS-${KIND_CLUSTER_NAME}"

# Rules are kept per cluster, but only one cluster can own 127.0.0.1:443:
# pf picks the first matching child anchor (alphabetical) and iptables the
# first OUTPUT jump. Drop every other cluster's rule so the caller takes over.
release_other_port_forwards() {
  local other
  case "$(uname -s)" in
    Darwin)
      while read -r other; do
        [[ -n "${other}" && "${other}" != "${PF_ANCHOR}" ]] || continue
        info "Releasing host port 443 from ${other#com.hypershell/}..."
        sudo pfctl -a "${other}" -F all 2>/dev/null || warn "Could not flush pf anchor ${other}"
      done < <(sudo pfctl -a com.hypershell -s Anchors 2>/dev/null || true)
      ;;
    Linux)
      while read -r other; do
        [[ -n "${other}" && "${other}" != "${IPTABLES_CHAIN}" ]] || continue
        info "Releasing host port 443 from ${other#HS-}..."
        sudo iptables -t nat -D OUTPUT -j "${other}" 2>/dev/null || warn "Could not remove iptables jump to ${other}"
        sudo iptables -t nat -F "${other}" 2>/dev/null || true
        sudo iptables -t nat -X "${other}" 2>/dev/null || true
      done < <(sudo iptables -t nat -S OUTPUT 2>/dev/null |
                 awk '$1 == "-A" && $2 == "OUTPUT" && $3 == "-j" && $4 ~ /^HS-/ && NF == 4 {print $4}' || true)
      ;;
  esac
}

start_port_forward() {
  local ephemeral_port="$1"
  PORT_FORWARD_ACTIVE=""
  if [[ "${HAVE_SUDO:-true}" == "false" ]]; then
    warn "Skipping port forwarding (no sudo) - use port ${ephemeral_port} directly"
    return
  fi
  release_other_port_forwards
  case "$(uname -s)" in
    Darwin)
      info "Setting up port forwarding: 443 -> ${ephemeral_port} (pfctl)..."
      local pf_rules
      pf_rules=$(sed '/^rdr-anchor "com\.apple\/\*"/a\
rdr-anchor "com.hypershell/*"' /etc/pf.conf)
      local rdr_lines
      rdr_lines="rdr pass on lo0 inet proto tcp from any to 127.0.0.1 port 443 -> 127.0.0.1 port ${ephemeral_port}"
      if echo "${pf_rules}" | sudo pfctl -f - 2>/dev/null && \
         echo "${rdr_lines}" | sudo pfctl -a "${PF_ANCHOR}" -f - 2>/dev/null && \
         sudo pfctl -E 2>/dev/null; then
        PORT_FORWARD_ACTIVE=true
        success "Port forwarding active: https://localhost:443 -> :${ephemeral_port}"
      else
        warn "pfctl setup failed - access services on port ${ephemeral_port} instead"
      fi
      ;;
    Linux)
      info "Setting up port forwarding: 443 -> ${ephemeral_port} (iptables)..."
      sudo iptables -t nat -N "${IPTABLES_CHAIN}" 2>/dev/null || \
        sudo iptables -t nat -F "${IPTABLES_CHAIN}"
      if sudo iptables -t nat -A "${IPTABLES_CHAIN}" -p tcp -d 127.0.0.1 --dport 443 \
           -j REDIRECT --to-port "${ephemeral_port}" && \
         sudo iptables -t nat -C OUTPUT -j "${IPTABLES_CHAIN}" 2>/dev/null || \
         sudo iptables -t nat -A OUTPUT -j "${IPTABLES_CHAIN}"; then
        PORT_FORWARD_ACTIVE=true
        success "Port forwarding active: https://localhost:443 -> :${ephemeral_port}"
      else
        warn "iptables setup failed - access services on port ${ephemeral_port} instead"
      fi
      ;;
  esac
}

stop_port_forward() {
  # Tearing down rules needs the same privileges as adding them. Skip when we
  # have no sudo (HAVE_SUDO defaults to true for callers like port-forward.sh
  # that don't set it) so up.sh's no-sudo path never blocks on a password prompt.
  if [[ "${HAVE_SUDO:-true}" == "false" ]]; then
    return
  fi
  case "$(uname -s)" in
    Darwin)
      sudo pfctl -a "${PF_ANCHOR}" -F all 2>/dev/null || true
      ;;
    Linux)
      sudo iptables -t nat -D OUTPUT -j "${IPTABLES_CHAIN}" 2>/dev/null || true
      sudo iptables -t nat -F "${IPTABLES_CHAIN}" 2>/dev/null || true
      sudo iptables -t nat -X "${IPTABLES_CHAIN}" 2>/dev/null || true
      ;;
  esac
}

# --- Keycloak seed-user reconciliation ---

# Extra plain realm users seeded only in Kind, as grant targets for local
# gateway-access-management testing (grant owner/admin/viewer to another user,
# transfer/last-owner protection, directory search). Override to seed more.
: "${KIND_EXTRA_USERNAMES:=alice bob carol dana}"
read -r -a KIND_EXTRA_USERNAMES <<<"${KIND_EXTRA_USERNAMES}"

# Aligns live Keycloak users with the static developer-owned seeds
# (ephemeral-test-credentials.spec.md). Idempotent.
reconcile_keycloak_seed_users() {
  if [[ -n "${KIND_KEYCLOAK_URL:-}" ]]; then
    KEYCLOAK_BASE_URL="${KIND_KEYCLOAK_URL%/}"
  else
    KEYCLOAK_BASE_URL="https://${KEYCLOAK_HOSTNAME}${PORT_SUFFIX:-}"
  fi
  KEYCLOAK_CURL_INSECURE=true
  TEST_USER_PASSWORD_SOURCE=static
  info "Reconciling Keycloak seed users via ${KEYCLOAK_BASE_URL}..."
  if ! keycloak_reconcile_test_users; then
    error "Failed to reconcile static Keycloak test-tier principals"
    return 1
  fi
  success "Keycloak test-tier principals reconciled (admin/admin, developer/developer, platform-admin/platform-admin)"

  # Plain grant-target users for local gateway-access-management testing
  # (owner/admin/viewer tiers + Keycloak directory search). Kind-only; not
  # test-tier principals, not seeded on CI-owned environments. Password == username.
  if ! keycloak_reconcile_extra_users "${KIND_EXTRA_USERNAMES[@]}"; then
    error "Failed to reconcile Keycloak grant-target users"
    return 1
  fi
  success "Keycloak grant-target users reconciled (${KIND_EXTRA_USERNAMES[*]}; password == username)"
}

#!/usr/bin/env bash
# OpenShift lifecycle driver. Deploys into an ephemeral namespace group on an
# existing cluster; it never creates or destroys the cluster.
set -euo pipefail

OWNED_LABEL="hypershell.redhat.io/owned"
ENV_LABEL="hypershell.redhat.io/environment"
MANAGED_LABEL="app.kubernetes.io/managed-by"
MANAGED_VALUE="hypershell-lifecycle"
PART_OF_LABEL="app.kubernetes.io/part-of"
PART_OF_VALUE="hypershell"
# Control-plane stamps on gateway namespaces. Must match
# components/control-plane/internal/gateway/namespace.go (ManagedLabel,
# ManagedByValue, InstanceLabel). Distinct from MANAGED_VALUE above, which marks
# the platform/keycloak namespace group.
CP_MANAGED_LABEL="hypershell.redhat.io/managed"
CP_MANAGED_VALUE="true"
CP_MANAGED_BY_VALUE="hypershell-control-plane"
CP_INSTANCE_LABEL="hypershell.redhat.io/instance"

oc_cli() {
  oc "$@"
}

# Whether this environment brokers interactive login to GitHub in addition to
# the realm's seeded username/password form
# (ephemeral-pr-environments.spec.md: GitHub-Brokered Keycloak Authentication).
# Brokered e2e has no password grant, so seeding and the banner must use the
# hypershell-e2e service account instead of admin/admin.
# GitHub IdP is enabled when ESO has delivered a client_id into
# hypershell-github-oauth (ephemeral-ci-secrets.spec.md).
github_idp_enabled() {
  local client_id
  client_id="$(oc_cli get secret hypershell-github-oauth -n "${OPENSHIFT_KEYCLOAK_NAMESPACE}" \
    -o jsonpath='{.data.client_id}' 2>/dev/null | base64 -d 2>/dev/null || true)"
  [[ -n "${client_id}" ]]
}

hypershell_e2e_client_secret() {
  oc_cli get secret hypershell-e2e-client -n "${OPENSHIFT_KEYCLOAK_NAMESPACE}" \
    -o jsonpath='{.data.e2e-client-secret}' 2>/dev/null | base64 -d 2>/dev/null || true
}

is_ci_owned_pr_environment() {
  [[ "${OPENSHIFT_NAMESPACE:-}" == hypershell-ci-pr-* ]]
}

require_openshift_cluster() {
  if ! command -v oc >/dev/null 2>&1; then
    error "oc is not installed. Install the OpenShift CLI and retry."
    error "Provide an OpenShift cluster target before running 'make openshift-up'."
    exit 1
  fi
  if ! oc_cli whoami >/dev/null 2>&1; then
    error "No reachable OpenShift cluster in the current kubeconfig context."
    error "Log in with 'oc login' (or set KUBECONFIG) and retry. 'make openshift-up' does not create a cluster."
    exit 1
  fi
  if ! api_group_available route.openshift.io; then
    error "The current kubeconfig context is not an OpenShift cluster (route.openshift.io is missing)."
    error "Provide an OpenShift cluster target before running 'make openshift-up'."
    exit 1
  fi
}

resolve_openshift_namespace() {
  # Default: the current oc project. OPENSHIFT_NAMESPACE is an override.
  if [[ -n "${OPENSHIFT_NAMESPACE:-}" ]]; then
    return 0
  fi
  local project
  project="$(oc_cli project -q 2>/dev/null || true)"
  if [[ -z "${project}" ]]; then
    error "OPENSHIFT_NAMESPACE is unset and no oc project is selected."
    error "Run 'oc project <name>' or set OPENSHIFT_NAMESPACE to a unique RFC 1123 DNS label (max 54 characters)."
    exit 1
  fi
  OPENSHIFT_NAMESPACE="${project}"
  info "OPENSHIFT_NAMESPACE unset; using oc project '${OPENSHIFT_NAMESPACE}'"
}

validate_namespace_group() {
  # 54 characters keeps the derived "${ns}-keycloak" project inside the
  # 63-character DNS-label limit.
  validate_rfc1123_label "${OPENSHIFT_NAMESPACE}" 54 || exit 1
  OPENSHIFT_KEYCLOAK_NAMESPACE="$(keycloak_namespace_for "${OPENSHIFT_NAMESPACE}")"
  validate_rfc1123_label "${OPENSHIFT_KEYCLOAK_NAMESPACE}" 63 || exit 1
  if is_reserved_cluster_namespace "${OPENSHIFT_NAMESPACE}"; then
    error "Namespace '${OPENSHIFT_NAMESPACE}' is a reserved cluster namespace. Choose a different project."
    exit 1
  fi
  if is_reserved_cluster_namespace "${OPENSHIFT_KEYCLOAK_NAMESPACE}"; then
    error "Derived Keycloak namespace '${OPENSHIFT_KEYCLOAK_NAMESPACE}' is reserved. Choose a different platform name."
    exit 1
  fi
}

namespace_exists() {
  local out
  if ! out="$(oc_cli get project "$1" --ignore-not-found -o name 2>/dev/null)"; then
    error "checking for project $1 failed"
    exit 1
  fi
  [[ -n "${out}" ]]
}

current_project() {
  oc_cli project -q 2>/dev/null || true
}

use_project() {
  local ns="$1"
  local current
  current="$(current_project)"
  if [[ "${current}" == "${ns}" ]]; then
    return 0
  fi
  info "Using oc project ${ns}"
  if oc_cli project "${ns}" >/dev/null; then
    return 0
  fi
  error "Cannot switch to project ${ns}"
  exit 1
}

namespace_label_value() {
  oc_cli get namespace "$1" -o go-template="{{if .metadata.labels}}{{index .metadata.labels \"$2\"}}{{end}}" 2>/dev/null || true
}

namespace_is_owned() {
  [[ "$(namespace_label_value "$1" "${OWNED_LABEL}")" == "true" ]]
}

stamp_namespace_labels() {
  local ns="$1"
  local env_id="$2"
  local err
  if err="$(oc_cli label namespace "${ns}" \
    "${OWNED_LABEL}=true" \
    "${ENV_LABEL}=${env_id}" \
    "${MANAGED_LABEL}=${MANAGED_VALUE}" \
    "${PART_OF_LABEL}=${PART_OF_VALUE}" \
    --overwrite 2>&1)"; then
    return 0
  fi
  if grep -qi 'forbidden' <<<"${err}"; then
    warn "Cannot label namespace ${ns} (no permission to patch namespaces). Continuing."
    return 0
  fi
  error "Failed to label namespace ${ns}: ${err}"
  exit 1
}

# Namespaces labeled as a different HyperShell environment are foreign.
# Unlabeled namespaces are the developer's chosen target, not foreign.
refuse_foreign_namespace() {
  local ns="$1"
  local expected_env="${2:-}"
  if ! namespace_exists "${ns}"; then
    return 0
  fi
  local owned env_id
  owned="$(namespace_label_value "${ns}" "${OWNED_LABEL}")"
  env_id="$(namespace_label_value "${ns}" "${ENV_LABEL}")"
  if [[ "${owned}" != "true" ]]; then
    return 0
  fi
  if [[ -z "${env_id}" ]]; then
    error "Namespace '${ns}' is missing the ${ENV_LABEL} identifier. Refusing to adopt it."
    exit 1
  fi
  if [[ -n "${expected_env}" && "${env_id}" != "${expected_env}" ]]; then
    error "Namespace '${ns}' belongs to environment '${env_id}', not '${expected_env}'. Refusing to adopt it."
    exit 1
  fi
  printf '%s' "${env_id}"
}

# Recover a previously applied environment id from workload labels when the
# namespace itself could not be labeled.
env_id_from_workloads() {
  local ns="$1"
  oc_cli get deploy -n "${ns}" -o go-template \
    "{{range .items}}{{if .metadata.labels}}{{with index .metadata.labels \"${ENV_LABEL}\"}}{{.}}{{println}}{{end}}{{end}}{{end}}" \
    2>/dev/null | awk 'NF{print; exit}' || true
}

ensure_project() {
  local ns="$1"
  local env_id="$2"
  if namespace_exists "${ns}"; then
    if namespace_is_owned "${ns}"; then
      refuse_foreign_namespace "${ns}" "${env_id}" >/dev/null
    fi
    stamp_namespace_labels "${ns}" "${env_id}"
    return 0
  fi
  info "Creating project ${ns} (oc new-project)"
  local err
  if err="$(oc_cli new-project "${ns}" \
    --display-name="HyperShell ${ns}" \
    --description="HyperShell local-dev" 2>&1)"; then
    stamp_namespace_labels "${ns}" "${env_id}"
    return 0
  fi
  if grep -qi 'already exists' <<<"${err}"; then
    use_project "${ns}"
    stamp_namespace_labels "${ns}" "${env_id}"
    return 0
  fi
  if grep -qi 'forbidden' <<<"${err}"; then
    error "Cannot create project ${ns} (forbidden)."
    error "OpenShift developers create projects with 'oc new-project', not 'oc create namespace'."
    error "Ask an administrator to grant self-provisioner, or to create ${ns}."
    exit 1
  fi
  error "Failed to create project ${ns}: ${err}"
  exit 1
}

ensure_namespace_group() {
  local platform_env keycloak_env env_id
  platform_env=""
  keycloak_env=""
  if namespace_exists "${OPENSHIFT_NAMESPACE}" && namespace_is_owned "${OPENSHIFT_NAMESPACE}"; then
    platform_env="$(refuse_foreign_namespace "${OPENSHIFT_NAMESPACE}")"
  fi
  if namespace_exists "${OPENSHIFT_KEYCLOAK_NAMESPACE}" && namespace_is_owned "${OPENSHIFT_KEYCLOAK_NAMESPACE}"; then
    keycloak_env="$(refuse_foreign_namespace "${OPENSHIFT_KEYCLOAK_NAMESPACE}" "${platform_env}")"
  fi
  if [[ -n "${platform_env}" && -n "${keycloak_env}" && "${platform_env}" != "${keycloak_env}" ]]; then
    error "Namespace group mismatch: ${OPENSHIFT_NAMESPACE}=${platform_env} vs ${OPENSHIFT_KEYCLOAK_NAMESPACE}=${keycloak_env}"
    exit 1
  fi
  env_id="${platform_env:-${keycloak_env}}"
  if [[ -z "${env_id}" ]]; then
    env_id="$(env_id_from_workloads "${OPENSHIFT_NAMESPACE}")"
  fi
  if [[ -z "${env_id}" ]]; then
    env_id="$(uuidgen | tr '[:upper:]' '[:lower:]')"
  fi
  OPENSHIFT_ENVIRONMENT_ID="${env_id}"
  ensure_project "${OPENSHIFT_NAMESPACE}" "${env_id}"
  ensure_project "${OPENSHIFT_KEYCLOAK_NAMESPACE}" "${env_id}"
  if is_ci_owned_pr_environment; then
    if ! oc_cli label namespace "${OPENSHIFT_KEYCLOAK_NAMESPACE}" \
      "hypershell.redhat.io/ci-keycloak=true" --overwrite >/dev/null; then
      error "Failed to label ${OPENSHIFT_KEYCLOAK_NAMESPACE} for ESO projection"
      exit 1
    fi
  fi
  ensure_gateway_database_admin_secret
  use_project "${OPENSHIFT_NAMESPACE}"
  success "Namespace group ${OPENSHIFT_NAMESPACE} + ${OPENSHIFT_KEYCLOAK_NAMESPACE} (environment ${env_id})"
}

# ensure_gateway_database_admin_secret stages the controller's single admin
# credential Secret, hypershell-gateway-database-admin, in the platform project.
# deploy/base/platform-resources/controller.yaml mounts it at /etc/hypershell/gateway-database and
# the controller refuses to start without it, so it must exist before the
# overlay is applied. In production a platform team supplies it for a
# cloud-managed server (deploy/components/gateway-database-admin-secret); this
# ephemeral environment stands in with the bundled PostgreSQL Deployment, so the
# values mirror deploy/base/postgres.yaml's hypershell-db-app.
#
# The controller always connects with sslmode=verify-full, so the bundled server
# has to serve TLS: a throwaway CA + server certificate for
# hypershell-postgres.<ns>.svc.cluster.local is generated once
# (scripts/gen-postgres-tls.sh) into Secret hypershell-postgres-tls, which the
# Deployment mounts, and that CA is what the admin Secret carries as sslrootcert.
# Later runs reuse the existing TLS Secret so the CA keeps matching the
# certificate the running server presents.
ensure_gateway_database_admin_secret() {
  local ns="${OPENSHIFT_NAMESPACE}"
  local host="hypershell-postgres.${ns}.svc.cluster.local"
  local tls_dir ca_file
  if oc_cli get secret hypershell-postgres-tls -n "${ns}" >/dev/null 2>&1; then
    info "TLS Secret hypershell-postgres-tls already exists in ${ns}; reusing its CA"
  else
    info "Generating TLS certificate for ${host}..."
    tls_dir="$(mktemp -d)"
    if ! bash "${REPO_ROOT}/scripts/gen-postgres-tls.sh" "${tls_dir}" \
      "${host}" "hypershell-postgres.${ns}.svc" "hypershell-postgres"; then
      rm -rf "${tls_dir}"
      error "Failed to generate the PostgreSQL TLS certificate"
      return 1
    fi
    oc_cli create secret generic hypershell-postgres-tls \
      -n "${ns}" \
      --from-file=tls.crt="${tls_dir}/tls.crt" \
      --from-file=tls.key="${tls_dir}/tls.key" \
      --from-file=ca.crt="${tls_dir}/ca.crt" \
      --dry-run=client -o yaml | oc_cli apply -f - >/dev/null
    rm -rf "${tls_dir}"
    success "TLS Secret hypershell-postgres-tls created"
  fi

  ca_file="$(mktemp)"
  oc_cli get secret hypershell-postgres-tls -n "${ns}" \
    -o go-template='{{index .data "ca.crt" | base64decode}}' > "${ca_file}" 2>/dev/null || true
  if [[ ! -s "${ca_file}" ]]; then
    rm -f "${ca_file}"
    error "Secret hypershell-postgres-tls in ${ns} has no ca.crt; delete it and re-run openshift-up"
    return 1
  fi
  info "Creating admin Secret hypershell-gateway-database-admin in ${ns}..."
  oc_cli create secret generic hypershell-gateway-database-admin \
    -n "${ns}" \
    --from-literal=host="${host}" \
    --from-literal=port="5432" \
    --from-literal=user="hypershell" \
    --from-literal=password="hypershell-dev" \
    --from-literal=dbname="hypershell" \
    --from-literal=sslmode="verify-full" \
    --from-file=sslrootcert="${ca_file}" \
    --dry-run=client -o yaml | oc_cli apply -f - >/dev/null
  rm -f "${ca_file}"
  success "Admin Secret hypershell-gateway-database-admin staged (sslmode=verify-full)"
}

# stage_api_server_db_ca adds the bundled server's CA to hypershell-db-app as
# db.rootcert, which the api-server and its migrate init container read
# (--db-rootcert=/secrets/db.rootcert). The framework no longer falls back to
# plaintext when the CA is unreadable, so the Secret must carry it. A merge
# patch (not apply) keeps the key through later applies of the base Secret.
stage_api_server_db_ca() {
  local ns="${OPENSHIFT_NAMESPACE}" ca_b64
  ca_b64="$(oc_cli get secret hypershell-postgres-tls -n "${ns}" \
    -o go-template='{{index .data "ca.crt"}}' 2>/dev/null || true)"
  if [[ -z "${ca_b64}" ]]; then
    error "Secret hypershell-postgres-tls in ${ns} has no ca.crt; delete it and re-run openshift-up"
    return 1
  fi
  oc_cli patch secret hypershell-db-app -n "${ns}" --type=merge \
    -p "{\"data\":{\"db.rootcert\":\"${ca_b64}\"}}" >/dev/null || return 1
  success "hypershell-db-app carries the PostgreSQL CA (db.rootcert)"
}

# ensure_web_console_session_db_secret provisions the web console's session
# database on the bundled PostgreSQL server and stages its Secret,
# hypershell-web-console-session-db, in the platform project
# (oidc-integration.spec.md "Session Store", SEC-OIDC-13/14). The web console
# Deployment (deploy/base/applications/web-console.yaml) mounts it at
# /etc/hypershell/session-database, and the BFF refuses to start with OIDC
# without it, so it runs after the server is ready and before the overlay that
# deploys the web console. It connects over the pod's local socket as the
# server's superuser (hypershell-db-app user), creates a login role that owns
# only the hypershell_console_sessions database, has no privileges on the
# platform database and cannot connect to gateway databases, and reuses the password already in the Secret
# (scripts/cluster/console-session-db.sh). The Secret carries the same host and
# CA as hypershell-gateway-database-admin, with sslmode=verify-full. The bundled
# server keeps its data in an emptyDir, so this runs on every openshift-up.
ensure_web_console_session_db_secret() {
  local ns="${OPENSHIFT_NAMESPACE}"
  local host="hypershell-postgres.${ns}.svc.cluster.local"
  local ca_file rc=0
  ca_file="$(mktemp)"
  oc_cli get secret hypershell-postgres-tls -n "${ns}" \
    -o go-template='{{index .data "ca.crt" | base64decode}}' > "${ca_file}" 2>/dev/null || true
  if [[ ! -s "${ca_file}" ]]; then
    rm -f "${ca_file}"
    error "Secret hypershell-postgres-tls in ${ns} has no ca.crt; delete it and re-run openshift-up"
    return 1
  fi
  ensure_console_session_database oc_cli "${ns}" "${ns}" hypershell-postgres hypershell hypershell \
    "${host}" "${ca_file}" || rc=$?
  rm -f "${ca_file}"
  return "${rc}"
}

discover_gateway_base_domain() {
  local gw_name="$1"
  local gw_ns="$2"
  local host="" name=""
  host="$(oc_cli get "gateway.gateway.networking.k8s.io/${gw_name}" -n "${gw_ns}" \
    -o jsonpath='{.spec.listeners[?(@.name=="grpc")].hostname}' 2>/dev/null || true)"
  if [[ -n "${host}" ]]; then
    name="grpc"
  else
    # No listener is literally named "grpc" -- a multi-hub shared Gateway
    # names each listener after its hub (e.g. grpc-hyp4, grpc-hyp5), so fall
    # back to the first listener and use ITS name, not the literal "grpc".
    # GATEWAY_API_HTTP_LISTENER_NAME must match whichever listener supplied
    # the hostname below, or GRPCRoutes fail sectionName resolution
    # (NoMatchingParent) even though the domain looks right.
    host="$(oc_cli get "gateway.gateway.networking.k8s.io/${gw_name}" -n "${gw_ns}" \
      -o jsonpath='{.spec.listeners[0].hostname}' 2>/dev/null || true)"
    name="$(oc_cli get "gateway.gateway.networking.k8s.io/${gw_name}" -n "${gw_ns}" \
      -o jsonpath='{.spec.listeners[0].name}' 2>/dev/null || true)"
  fi
  if [[ -z "${host}" ]]; then
    error "Shared Gateway '${gw_ns}/${gw_name}' has no listener hostname."
    error "The gateway wildcard hostname is the base domain; 'make openshift-up' does not take GATEWAY_API_BASE_DOMAIN."
    exit 1
  fi
  if [[ -z "${name}" ]]; then
    error "Shared Gateway '${gw_ns}/${gw_name}' listener has no name."
    exit 1
  fi
  GATEWAY_API_BASE_DOMAIN="$(gateway_base_domain_from_hostname "${host}")"
  if [[ -z "${GATEWAY_API_BASE_DOMAIN}" ]]; then
    error "Could not derive a base domain from Gateway listener hostname '${host}'."
    exit 1
  fi
  GATEWAY_API_HTTP_LISTENER_NAME="${name}"
}

check_infrastructure() {
  header "Infrastructure prerequisites"
  local gw_name="${GATEWAY_API_GATEWAY_NAME}"
  local gw_ns="${GATEWAY_API_GATEWAY_NAMESPACE}"
  if ! oc_cli get "gateway.gateway.networking.k8s.io/${gw_name}" -n "${gw_ns}" >/dev/null 2>&1; then
    error "Required shared Gateway '${gw_name}' was not found in namespace '${gw_ns}'."
    error "An administrator must provision the Gateway, GatewayClass, certificate issuer, and wildcard certificate first."
    error "See deploy/openshift/infrastructure/GATEWAY-SETUP.md. 'make openshift-up' will not create cluster infrastructure."
    exit 1
  fi
  local gw_class
  gw_class="$(oc_cli get "gateway.gateway.networking.k8s.io/${gw_name}" -n "${gw_ns}" -o jsonpath='{.spec.gatewayClassName}' 2>/dev/null || true)"
  if [[ -z "${gw_class}" ]]; then
    error "Shared Gateway '${gw_ns}/${gw_name}' has no gatewayClassName."
    exit 1
  fi
  # GatewayClass is cluster-scoped. Typical developers cannot GET it; a
  # Programmed Gateway is the proof the class is serving this cluster.
  local programmed
  programmed="$(oc_cli get "gateway.gateway.networking.k8s.io/${gw_name}" -n "${gw_ns}" \
    -o jsonpath='{range .status.conditions[?(@.type=="Programmed")]}{.status}{end}' 2>/dev/null || true)"
  if [[ "${programmed}" != "True" ]]; then
    error "Shared Gateway '${gw_ns}/${gw_name}' is not Programmed=True (status=${programmed:-unknown})."
    error "Fix the cluster infrastructure before deploying HyperShell."
    exit 1
  fi
  discover_gateway_base_domain "${gw_name}" "${gw_ns}"
  success "Shared Gateway ${gw_ns}/${gw_name} (GatewayClass ${gw_class}) is ready"
  info "Gateway base domain: ${GATEWAY_API_BASE_DOMAIN} (from ${gw_ns}/${gw_name} listener '${GATEWAY_API_HTTP_LISTENER_NAME}')"
}

warn_skipped_cluster_rbac() {
  local err="$1"
  OPENSHIFT_CLUSTER_RBAC_APPLIED=false
  warn "Could not apply cluster-scoped RBAC for this environment."
  warn "${err}"
  warn "Expected ClusterRoleBinding ${OPENSHIFT_NAMESPACE}-dev-hypershell-controller"
  warn "bound to this environment's ClusterRole or to ClusterRole hypershell-controller."
  warn "Gateways and sandboxes will not provision until this environment's controller is bound."
  warn "Do not apply unprefixed ClusterRoleBinding hypershell-controller; that belongs to stage."
}

# roleRef is immutable. Delete a leftover ClusterRoleBinding so the next apply
# can point at the intended ClusterRole (prefixed copy vs cluster-wide).
replace_clusterrolebinding_if_role_ref_differs() {
  local name="$1"
  local want_ref="$2"
  local current
  current="$(oc_cli get clusterrolebinding "${name}" -o jsonpath='{.roleRef.name}' 2>/dev/null || true)"
  if [[ -z "${current}" || "${current}" == "${want_ref}" ]]; then
    return 0
  fi
  info "Replacing ClusterRoleBinding ${name} (roleRef ${current} -> ${want_ref}; roleRef is immutable)"
  oc_cli delete clusterrolebinding "${name}"
}

apply_rendered_cluster_rbac() {
  local rendered err
  if ! rendered="$(render_openshift_manifests "$@")"; then
    return 1
  fi
  assert_expected_cluster_scoped "${rendered}"
  if ! err="$(oc_cli apply -f "${rendered}" 2>&1)"; then
    rm -f "${rendered}"
    LAST_CLUSTER_RBAC_ERR="${err}"
    return 1
  fi
  printf '%s\n' "${err}"
  rm -f "${rendered}"
  return 0
}

bind_existing_clusterrole() {
  local prefix="${OPENSHIFT_NAMESPACE}-dev-"
  local crb="${prefix}hypershell-controller"
  if ! oc_cli get clusterrole hypershell-controller >/dev/null 2>&1; then
    LAST_CLUSTER_RBAC_ERR="ClusterRole hypershell-controller was not found"
    return 1
  fi
  info "Binding this environment to ClusterRole hypershell-controller (${crb})"
  if ! replace_clusterrolebinding_if_role_ref_differs "${crb}" "hypershell-controller"; then
    LAST_CLUSTER_RBAC_ERR="Could not replace ClusterRoleBinding ${crb} so roleRef can change"
    return 1
  fi
  apply_rendered_cluster_rbac \
    --only-namespace __cluster__ \
    --include-cluster-scoped \
    --omit-kinds ClusterRole \
    --keep-role-refs \
    --omit-names "${prefix}hypershell-controller-scc-bind"
}

apply_prefixed_cluster_rbac() {
  local prefix="${OPENSHIFT_NAMESPACE}-dev-"
  local crb="${prefix}hypershell-controller"
  # Apply the ClusterRole first. Applying it with the ClusterRoleBinding in one
  # shot can create a CRB that points at a ClusterRole that never exists, and
  # roleRef cannot be patched afterward.
  if ! apply_rendered_cluster_rbac \
    --only-namespace __cluster__ \
    --include-cluster-scoped \
    --only-kinds ClusterRole; then
    return 1
  fi
  if ! replace_clusterrolebinding_if_role_ref_differs "${crb}" "${crb}"; then
    LAST_CLUSTER_RBAC_ERR="Could not replace ClusterRoleBinding ${crb} so roleRef can change"
    return 1
  fi
  apply_rendered_cluster_rbac \
    --only-namespace __cluster__ \
    --include-cluster-scoped \
    --only-kinds ClusterRoleBinding
}

assert_expected_cluster_scoped() {
  local rendered="$1"
  local prefix="${OPENSHIFT_NAMESPACE}-dev-"
  local bad
  if ! bad="$(python3 -c '
from importlib.machinery import SourceFileLoader
from pathlib import Path
import sys
rw = SourceFileLoader("rewrite", sys.argv[1]).load_module()
bad = rw.unprefixed_cluster_scoped(Path(sys.argv[2]).read_text(), sys.argv[3])
if bad:
    print("\n".join(bad))
    raise SystemExit(1)
' "${CLUSTER_SCRIPT_DIR}/rewrite-namespaces.py" "${rendered}" "${prefix}")"; then
    error "Refusing cluster-scoped names that would collide with stage:"
    error "${bad}"
    exit 1
  fi
}

apply_sandbox_scc() {
  local err
  if err="$(oc_cli apply -n "${OPENSHIFT_NAMESPACE}" -f - 2>&1 <<EOF
apiVersion: rbac.authorization.k8s.io/v1
kind: RoleBinding
metadata:
  name: hypershell-sandbox-scc
  namespace: ${OPENSHIFT_NAMESPACE}
  labels:
    ${OWNED_LABEL}: "true"
    ${ENV_LABEL}: "${OPENSHIFT_ENVIRONMENT_ID}"
    ${MANAGED_LABEL}: "${MANAGED_VALUE}"
    ${PART_OF_LABEL}: "${PART_OF_VALUE}"
roleRef:
  apiGroup: rbac.authorization.k8s.io
  kind: ClusterRole
  name: system:openshift:scc:privileged
subjects:
  - kind: ServiceAccount
    name: openshell-gateway-sandbox
    namespace: ${OPENSHIFT_NAMESPACE}
EOF
)"; then
    printf '%s\n' "${err}"
    return 0
  fi
  if grep -qi 'forbidden' <<<"${err}"; then
    warn "Skipping privileged SCC RoleBinding (the current user cannot bind system:openshift:scc:privileged)."
    warn "Gateway sandboxes will not start until an administrator creates hypershell-sandbox-scc in ${OPENSHIFT_NAMESPACE}."
    return 0
  fi
  error "${err}"
  return 1
}

apply_cluster_rbac() {
  # Default: apply the overlay ClusterRole and ClusterRoleBinding, names prefixed
  # so they never replace stage's hypershell-controller. If ClusterRole create is
  # Forbidden (escalation prevention: rules the user does not hold), bind this
  # environment's service account to the existing cluster-wide ClusterRole.
  local prefix="${OPENSHIFT_NAMESPACE}-dev-"
  OPENSHIFT_CLUSTER_RBAC_APPLIED=true
  LAST_CLUSTER_RBAC_ERR=""

  info "Applying cluster-scoped RBAC from deploy/openshift (${prefix}*)..."
  if apply_prefixed_cluster_rbac; then
    apply_sandbox_scc
    return 0
  fi

  local err="${LAST_CLUSTER_RBAC_ERR}"
  if ! grep -qi 'forbidden' <<<"${err}"; then
    error "${err}"
    return 1
  fi

  warn "Could not create ClusterRole ${prefix}hypershell-controller."
  warn "${err}"
  warn "Falling back to existing ClusterRole hypershell-controller."
  if bind_existing_clusterrole; then
    success "Bound this environment to ClusterRole hypershell-controller"
    apply_sandbox_scc
    return 0
  fi
  warn_skipped_cluster_rbac "${LAST_CLUSTER_RBAC_ERR:-${err}}"
  apply_sandbox_scc || true
}

create_bootstrap_secrets() {
  local kc_svc="http://keycloak-service.${OPENSHIFT_KEYCLOAK_NAMESPACE}.svc.cluster.local:8080"
  local session
  session="$(openssl rand -hex 32)"

  oc_cli create secret generic hypershell-oidc-session \
    -n "${OPENSHIFT_NAMESPACE}" \
    --from-literal=SESSION_SECRET="${session}" \
    --dry-run=client -o yaml | oc_cli apply -f - >/dev/null

  oc_cli create secret generic hypershell-api-config \
    -n "${OPENSHIFT_NAMESPACE}" \
    --from-literal=api-service.issuerUrl="${kc_svc}/realms/hypershell" \
    --from-literal=api-service.clientId="hypershell-control-plane" \
    --from-literal=api-service.clientSecret="control-plane-secret" \
    --from-literal=api-service.jwkCertUrl="${kc_svc}/realms/hypershell/protocol/openid-connect/certs" \
    --dry-run=client -o yaml | oc_cli apply -f - >/dev/null

  oc_cli create secret generic hypershell-cp-oidc \
    -n "${OPENSHIFT_NAMESPACE}" \
    --from-literal=client-secret="control-plane-secret" \
    --dry-run=client -o yaml | oc_cli apply -f - >/dev/null

  oc_cli create secret generic hypershell-keycloak-admin \
    -n "${OPENSHIFT_NAMESPACE}" \
    --from-literal=server-url="${kc_svc}" \
    --from-literal=realm="hypershell" \
    --from-literal=client-id="hypershell-provisioner" \
    --from-literal=client-secret="provisioner-secret" \
    --dry-run=client -o yaml | oc_cli apply -f - >/dev/null
}

render_openshift_manifests() {
  local tmp rendered overlay_rel
  tmp="$(mktemp -d "${REPO_ROOT}/.openshift-render.XXXXXX")"
  overlay_rel="$(python3 -c 'import os, sys; print(os.path.relpath(sys.argv[1], sys.argv[2]))' \
    "${REPO_ROOT}/deploy/openshift" "${tmp}")"
  cat > "${tmp}/kustomization.yaml" <<EOF
apiVersion: kustomize.config.k8s.io/v1beta1
kind: Kustomization
resources:
  - ${overlay_rel}
labels:
  - pairs:
      ${PART_OF_LABEL}: ${PART_OF_VALUE}
      ${OWNED_LABEL}: "true"
      ${ENV_LABEL}: "${OPENSHIFT_ENVIRONMENT_ID}"
      ${MANAGED_LABEL}: ${MANAGED_VALUE}
    includeSelectors: false
patches:
  - patch: |
      apiVersion: apps/v1
      kind: Deployment
      metadata:
        name: hypershell-controller
        namespace: hypershell-system
      spec:
        template:
          spec:
            containers:
              - name: controller
                env:
                  - name: GATEWAY_API_GATEWAY_NAME
                    value: "${GATEWAY_API_GATEWAY_NAME}"
                  - name: GATEWAY_API_GATEWAY_NAMESPACE
                    value: "${GATEWAY_API_GATEWAY_NAMESPACE}"
                  - name: GATEWAY_API_BASE_DOMAIN
                    value: "${GATEWAY_API_BASE_DOMAIN}"
                  - name: GATEWAY_API_HTTP_LISTENER_NAME
                    value: "${GATEWAY_API_HTTP_LISTENER_NAME}"
                  - name: GATEWAY_OIDC_ISSUER_URL
                    value: "https://keycloak.pending.invalid/realms/hypershell"
EOF
  # OpenShift PR suites provision several gateways in parallel. The
  # controller and its Helm subprocesses share one container memory limit.
  # Leave room for child processes without changing developer or hub settings.
  if is_ci_owned_pr_environment; then
    cat >> "${tmp}/kustomization.yaml" <<'EOF'
  - patch: |
      apiVersion: apps/v1
      kind: Deployment
      metadata:
        name: hypershell-controller
        namespace: hypershell-system
      spec:
        template:
          spec:
            containers:
              - name: controller
                resources:
                  requests:
                    memory: 256Mi
                  limits:
                    memory: 512Mi
                env:
                  - name: GOMEMLIMIT
                    value: 256MiB
EOF
  fi
  rendered="$(mktemp)"
  if ! kustomize build --load-restrictor=LoadRestrictionsNone "${tmp}" \
    | python3 "${CLUSTER_SCRIPT_DIR}/rewrite-namespaces.py" \
      --platform-namespace "${OPENSHIFT_NAMESPACE}" \
      --keycloak-namespace "${OPENSHIFT_KEYCLOAK_NAMESPACE}" \
      --omit-namespaces \
      "$@" \
    > "${rendered}"; then
    rm -rf "${tmp}"
    rm -f "${rendered}"
    error "Failed to render OpenShift overlay"
    return 1
  fi
  rm -rf "${tmp}"
  if [[ ! -s "${rendered}" ]]; then
    rm -f "${rendered}"
    error "Rendered overlay is empty"
    return 1
  fi
  printf '%s' "${rendered}"
}

api_group_available() {
  # Capture into a variable rather than piping into `grep -q`: under
  # pipefail, grep -q exits the instant it sees a match, and if oc
  # api-resources is still writing more output at that moment it gets
  # SIGPIPE'd and the pipeline reports a spurious non-zero (141) status --
  # a real, observed race that intermittently (and cluster-dependently)
  # makes an installed API group look unavailable.
  local out
  out="$(oc_cli api-resources --api-group="$1" --no-headers 2>/dev/null)"
  [[ -n "${out}" ]]
}

apply_rendered_overlay() {
  local rendered="$1"
  local prune_args=(
    --prune
    -l "${ENV_LABEL}=${OPENSHIFT_ENVIRONMENT_ID}"
    --prune-allowlist=core/v1/ConfigMap
    --prune-allowlist=core/v1/Service
    --prune-allowlist=core/v1/ServiceAccount
    --prune-allowlist=apps/v1/Deployment
    --prune-allowlist=networking.k8s.io/v1/NetworkPolicy
    --prune-allowlist=route.openshift.io/v1/Route
    --prune-allowlist=rbac.authorization.k8s.io/v1/RoleBinding
  )
  if api_group_available cert-manager.io; then
    prune_args+=(
      --prune-allowlist=cert-manager.io/v1/Certificate
      --prune-allowlist=cert-manager.io/v1/Issuer
    )
  fi
  # Secrets are omitted from prune: bootstrap OIDC secrets are not in the overlay
  # and must survive reconcile. A reconcile that drops a swapped Deployment's
  # image is restored by restore_swaps_after_reconcile.
  if [[ ! -s "${rendered}" ]]; then
    error "Rendered overlay is empty"
    rm -f "${rendered}"
    exit 1
  fi
  if ! oc_cli apply -f "${rendered}" "${prune_args[@]}"; then
    warn "Apply with prune failed; applying without prune"
    oc_cli apply -f "${rendered}"
  fi
  rm -f "${rendered}"
}

# apply_postgres_fallback applies deploy/base/postgres.yaml with its pinned
# runAsUser/fsGroup stripped so the restricted-v2 SCC can assign identities from
# the project range. The overlay render below omits Deployment/Service
# hypershell-postgres for that reason (see apply_overlay): the manifest stays in
# deploy/openshift/kustomization.yaml so plain `kustomize build` consumers
# remain self-contained, but this driver applies it exactly once, from here.
apply_postgres_fallback() {
  info "Deploying the bundled PostgreSQL Deployment (dev stand-in for an externally provisioned server)"
  local rendered
  rendered="$(mktemp)"
  if ! python3 "${CLUSTER_SCRIPT_DIR}/rewrite-namespaces.py" \
    --platform-namespace "${OPENSHIFT_NAMESPACE}" \
    --keycloak-namespace "${OPENSHIFT_KEYCLOAK_NAMESPACE}" \
    --omit-namespaces \
    --only-namespace "${OPENSHIFT_NAMESPACE}" \
    --strip-openshift-uids \
    < "${REPO_ROOT}/deploy/base/postgres.yaml" \
    > "${rendered}"; then
    rm -f "${rendered}"
    error "Failed to render PostgreSQL fallback"
    return 1
  fi
  oc_cli apply -f "${rendered}"
  rm -f "${rendered}"
}

developer_omit_kinds() {
  local kinds="ClusterRole,ClusterRoleBinding"
  if ! api_group_available cert-manager.io; then
    kinds+=",Certificate,Issuer"
  fi
  printf '%s' "${kinds}"
}

apply_overlay() {
  header "Deploying Components"
  local rendered omit_kinds
  omit_kinds="$(developer_omit_kinds)"

  info "Applying Keycloak in project ${OPENSHIFT_KEYCLOAK_NAMESPACE}..."
  use_project "${OPENSHIFT_KEYCLOAK_NAMESPACE}"
  if ! rendered="$(render_openshift_manifests --only-namespace "${OPENSHIFT_KEYCLOAK_NAMESPACE}")"; then
    exit 1
  fi
  apply_rendered_overlay "${rendered}"

  info "Applying HyperShell in project ${OPENSHIFT_NAMESPACE}..."
  use_project "${OPENSHIFT_NAMESPACE}"
  apply_postgres_fallback
  # The web console mounts hypershell-web-console-session-db, which points at a
  # database on this server, so the server must be up and the database, role,
  # and Secret in place before the overlay below deploys the web console.
  wait_for_named_rollout hypershell-postgres "${OPENSHIFT_NAMESPACE}" 300s
  if ! stage_api_server_db_ca; then
    exit 1
  fi
  if ! ensure_web_console_session_db_secret; then
    exit 1
  fi
  # hypershell-postgres (Deployment + Service) is omitted here because
  # apply_postgres_fallback already applied it with the pinned uid/fsGroup
  # stripped; re-applying the unstripped base manifest would roll the
  # Deployment onto a pod the restricted-v2 SCC rejects. The bundled server
  # serves TLS (hypershell-postgres-tls), so the overlay's DB_SSLMODE=require for
  # the API server holds as-is.
  if ! rendered="$(render_openshift_manifests \
    --only-namespace "${OPENSHIFT_NAMESPACE}" \
    --omit-kinds "${omit_kinds}" \
    --omit-names hypershell-sandbox-scc,hypershell-postgres)"; then
    exit 1
  fi
  apply_rendered_overlay "${rendered}"

  success "Overlay applied"
}

restore_swaps_after_reconcile() {
  local component image
  for component in api-server control-plane web-console; do
    if is_openshift_swapped "${component}"; then
      image="$(openshift_swap_image "${component}")"
      if [[ -z "${image}" ]]; then
        warn "Swap state for ${component} is empty; clearing stale entry"
        clear_openshift_swap "${component}"
        continue
      fi
      info "Preserving ${component} working-tree image ${image}"
      component_spec "${component}"
      local args=()
      local c
      for c in ${CONTAINERS}; do
        args+=("${c}=${image}")
      done
      oc_cli set image "deployment/${DEPLOYMENT}" "${args[@]}" -n "${OPENSHIFT_NAMESPACE}"
    fi
  done
}

wait_for_route_host() {
  local name="$1"
  local ns="$2"
  local host=""
  local i
  for i in $(seq 1 30); do
    host="$(oc_cli get route "${name}" -n "${ns}" -o jsonpath='{.spec.host}' 2>/dev/null || true)"
    if [[ -n "${host}" ]]; then
      printf '%s' "${host}"
      return 0
    fi
    sleep 2
  done
  return 1
}

wait_for_named_rollout() {
  local deployment="$1"
  local ns="$2"
  local timeout="${3:-180s}"
  info "Waiting for ${deployment}..."
  if ! oc_cli rollout status "deployment/${deployment}" -n "${ns}" --timeout="${timeout}"; then
    error "${deployment} did not become ready in ${ns}"
    oc_cli describe "deploy/${deployment}" -n "${ns}" | tail -30 || true
    exit 1
  fi
  success "${deployment} ready"
}

wait_for_keycloak() {
  # The shared e2e cluster can need to scale up a node for this pod (cluster
  # autoscaler), which alone can take several minutes before it is even
  # Scheduled. The default rollout timeout is too tight for that.
  wait_for_named_rollout keycloak "${OPENSHIFT_KEYCLOAK_NAMESPACE}" 600s
}

configure_oidc_from_routes() {
  header "OIDC"
  wait_for_keycloak
  info "Waiting for Keycloak Route..."
  local kc_host api_host console_host
  if ! kc_host="$(wait_for_route_host keycloak "${OPENSHIFT_KEYCLOAK_NAMESPACE}")"; then
    error "Keycloak Route host was not assigned in ${OPENSHIFT_KEYCLOAK_NAMESPACE}"
    exit 1
  fi
  if ! api_host="$(wait_for_route_host hypershell-api "${OPENSHIFT_NAMESPACE}")"; then
    error "API Route host was not assigned in ${OPENSHIFT_NAMESPACE}"
    exit 1
  fi
  if ! console_host="$(wait_for_route_host hypershell-web-console "${OPENSHIFT_NAMESPACE}")"; then
    error "Web console Route host was not assigned in ${OPENSHIFT_NAMESPACE}"
    exit 1
  fi
  OPENSHIFT_KEYCLOAK_HOST="${kc_host}"
  OPENSHIFT_API_HOST="${api_host}"
  OPENSHIFT_CONSOLE_HOST="${console_host}"
  OPENSHIFT_KC_HOSTNAME="https://${kc_host}"
  OPENSHIFT_OIDC_ISSUER="https://${kc_host}/realms/hypershell"

  info "Setting Keycloak KC_HOSTNAME=${OPENSHIFT_KC_HOSTNAME} and console redirect host ${console_host}"
  # One strategic-merge patch so Keycloak rolls once. HYPERSHELL_CONSOLE_HOST is
  # consumed by the render-realm-config init container: --import-realm after a
  # pod recycle would otherwise restore localhost-only frontend redirect URIs
  # and Keycloak would reject the BFF callback ("Invalid parameter: redirect_uri").
  # `oc set env` without -c only patches spec.containers. A full-object replace
  # races Deployment status updates ("the object has been modified").
  keycloak_route_env_patch "${OPENSHIFT_KC_HOSTNAME}" "${console_host}" \
    | oc_cli patch deployment/keycloak -n "${OPENSHIFT_KEYCLOAK_NAMESPACE}" \
      --type=strategic --patch-file=/dev/stdin >/dev/null

  info "Configuring web console OIDC"
  oc_cli set env deployment/hypershell-web-console -n "${OPENSHIFT_NAMESPACE}" -c web-console \
    "OIDC_ISSUER=${OPENSHIFT_OIDC_ISSUER}" \
    OIDC_CLIENT_ID=hypershell-frontend \
    "OIDC_REDIRECT_URI=https://${console_host}/auth/callback" \
    "OIDC_POST_LOGOUT_REDIRECT_URI=https://${console_host}" >/dev/null
  oc_cli set env deployment/hypershell-web-console -n "${OPENSHIFT_NAMESPACE}" -c web-console \
    --from=secret/hypershell-oidc-session >/dev/null

  if github_idp_enabled; then
    local github_org github_allowlist
    github_org="$(oc_cli get secret hypershell-e2e-client -n "${OPENSHIFT_KEYCLOAK_NAMESPACE}" \
      -o jsonpath='{.data.org}' 2>/dev/null | base64 -d 2>/dev/null || true)"
    github_allowlist="$(oc_cli get secret hypershell-e2e-client -n "${OPENSHIFT_KEYCLOAK_NAMESPACE}" \
      -o jsonpath='{.data.allowlist}' 2>/dev/null | base64 -d 2>/dev/null || true)"
    info "Configuring web console GitHub org gate (${github_org:-openshift-online})"
    oc_cli set env deployment/hypershell-web-console -n "${OPENSHIFT_NAMESPACE}" -c web-console \
      "GITHUB_ORG_GATE=${github_org:-openshift-online}" \
      "GITHUB_USERNAME_ALLOWLIST=${github_allowlist}" >/dev/null
  else
    oc_cli set env deployment/hypershell-web-console -n "${OPENSHIFT_NAMESPACE}" -c web-console \
      GITHUB_ORG_GATE- GITHUB_USERNAME_ALLOWLIST- >/dev/null
  fi

  info "Configuring control plane public gateway issuer"
  oc_cli set env deployment/hypershell-controller -n "${OPENSHIFT_NAMESPACE}" -c controller \
    "GATEWAY_OIDC_ISSUER_URL=${OPENSHIFT_OIDC_ISSUER}" >/dev/null

  # --jwt-issuer must equal the token `iss`, which KC_HOSTNAME pins to the
  # external Route. The bootstrap api-service.issuerUrl is the in-cluster
  # Service URL used by the control plane to fetch tokens. The overlay omits
  # JWT_ISSUER so repeated applies cannot merge a secret-backed valueFrom with
  # this route-derived literal value on retained PR environments.
  info "Configuring API server JWT issuer"
  oc_cli set env deployment/hypershell-api-server -n "${OPENSHIFT_NAMESPACE}" -c api-server \
    "JWT_ISSUER=${OPENSHIFT_OIDC_ISSUER}" >/dev/null

  success "Routes: api=${api_host} console=${console_host} keycloak=${kc_host}"
}

# configure_vault_ca_source points this environment's controller at its own copy of the
# Vault serving CA (made by vault.sh), instead of the shared openshell-vault Secret.
# VaultCASource() in the control plane reads GATEWAY_VAULT_CA_SECRET as "namespace/name".
configure_vault_ca_source() {
  info "Configuring control plane Vault CA source ${OPENSHIFT_NAMESPACE}/hypershell-vault-ca"
  oc_cli set env deployment/hypershell-controller -n "${OPENSHIFT_NAMESPACE}" -c controller \
    "GATEWAY_VAULT_CA_SECRET=${OPENSHIFT_NAMESPACE}/hypershell-vault-ca" >/dev/null
}

wait_for_deployments() {
  header "Readiness"
  # Use `rollout status`, not `wait --for=condition=available`. With replicas=1
  # and the default rolling update the Deployment stays Available throughout a
  # rollout (the old pod keeps serving until the new one is Ready), so
  # `wait --for=condition=available` returns immediately after Route-derived
  # `oc set env` and swap restore -- while a rollout is still in flight.
  wait_for_keycloak

  if oc_cli get deployment/hypershell-postgres -n "${OPENSHIFT_NAMESPACE}" >/dev/null 2>&1; then
    wait_for_named_rollout hypershell-postgres "${OPENSHIFT_NAMESPACE}" 120s
  fi

  wait_for_named_rollout hypershell-api-server "${OPENSHIFT_NAMESPACE}"
  # The old pod can take 360s to stop (terminationGracePeriodSeconds).
  wait_for_named_rollout hypershell-controller "${OPENSHIFT_NAMESPACE}" 600s
  wait_for_named_rollout hypershell-web-console "${OPENSHIFT_NAMESPACE}"
}

# Talk to OpenShift Routes from the developer machine. The API server image has
# no curl, so oc exec cannot reach Keycloak or the API. -k matches kind-up:
# cluster default certs are not always in the local trust store.
openshift_curl() {
  curl -sS -k -m 15 "$@"
}

add_keycloak_redirect_uri() {
  if ! command -v curl >/dev/null 2>&1; then
    warn "curl is required on this machine to register the console redirect URI in Keycloak"
    return 0
  fi
  local callback="https://${OPENSHIFT_CONSOLE_HOST}/auth/callback"
  local kc="${OPENSHIFT_KC_HOSTNAME}"
  local token client_json client_id full updated http
  token="$(openshift_curl -X POST "${kc}/realms/master/protocol/openid-connect/token" \
    -d grant_type=password -d client_id=admin-cli \
    -d username=admin -d password=admin \
    | json_string_field access_token || true)"
  if [[ -z "${token}" ]]; then
    warn "Could not obtain Keycloak admin token to add console redirect URI"
    return 0
  fi
  client_json="$(openshift_curl -H "Authorization: Bearer ${token}" \
    "${kc}/admin/realms/hypershell/clients?clientId=hypershell-frontend" || true)"
  client_id="$(printf '%s' "${client_json}" | json_first_id || true)"
  if [[ -z "${client_id}" ]]; then
    warn "Could not find hypershell-frontend client to add redirect URI"
    return 0
  fi
  full="$(openshift_curl -H "Authorization: Bearer ${token}" \
    "${kc}/admin/realms/hypershell/clients/${client_id}" || true)"
  if [[ -z "${full}" ]]; then
    warn "Could not fetch hypershell-frontend client representation"
    return 0
  fi
  if printf '%s' "${full}" | grep -Fq "${callback}"; then
    info "Keycloak redirect URI already includes ${callback}"
    return 0
  fi
  info "Setting Keycloak redirect URIs for ${OPENSHIFT_CONSOLE_HOST}"
  updated="$(printf '%s' "${full}" | keycloak_client_with_console_redirects "${OPENSHIFT_CONSOLE_HOST}")"
  http="$(openshift_curl -o /dev/null -w '%{http_code}' -X PUT \
    -H "Authorization: Bearer ${token}" \
    -H "Content-Type: application/json" \
    "${kc}/admin/realms/hypershell/clients/${client_id}" \
    -d "${updated}" || true)"
  if [[ "${http}" != "204" && "${http}" != "200" ]]; then
    warn "Failed to update Keycloak redirect URIs (HTTP ${http:-none})"
    return 0
  fi
  success "Keycloak redirect URI ${callback}"
}

seed_via_api() {
  header "Gateway Provisioning"
  local kc_token_url="${OPENSHIFT_OIDC_ISSUER}/protocol/openid-connect/token"
  local api="https://${OPENSHIFT_API_HOST}"
  local token="" resp=""
  local i
  if ! command -v curl >/dev/null 2>&1; then
    warn "curl is required on this machine to seed the API; skip automatic seeding"
    if seed_strict; then
      error "Platform seeding failed and SEED_STRICT=true - failing"
      return 1
    fi
    return 0
  fi
  local -a token_args
  if github_idp_enabled; then
    # Brokered environments have no password grant (ephemeral-pr-environments
    # .spec.md); seed as the hypershell-e2e service account instead, which
    # holds platform:admin + gateway:creator for exactly this purpose.
    local e2e_secret
    e2e_secret="$(hypershell_e2e_client_secret)"
    if [[ -z "${e2e_secret}" ]]; then
      warn "GitHub IDP is enabled but hypershell-e2e-client has no e2e-client-secret; skip automatic seeding"
      if seed_strict; then
        error "Platform seeding failed and SEED_STRICT=true - failing"
        return 1
      fi
      return 0
    fi
    token_args=(-d grant_type=client_credentials -d client_id=hypershell-e2e -d "client_secret=${e2e_secret}")
  else
    token_args=(-d grant_type=password -d client_id=hypershell-frontend -d username=admin -d password=admin)
  fi
  info "Obtaining API token from Keycloak Route..."
  for i in $(seq 1 30); do
    resp="$(openshift_curl -X POST "${kc_token_url}" "${token_args[@]}" || true)"
    token="$(printf '%s' "${resp}" | json_string_field access_token || true)"
    if [[ -n "${token}" ]]; then
      break
    fi
    sleep 2
  done
  if [[ -z "${token}" ]]; then
    warn "Could not obtain API token; skip automatic seeding"
    if seed_strict; then
      error "Platform seeding failed and SEED_STRICT=true - failing"
      return 1
    fi
    return 0
  fi
  success "API token obtained"

  api_exec() {
    local method="$1" path="$2" data="${3:-}"
    if [[ -n "${data}" ]]; then
      openshift_curl -w "\n%{http_code}" -X "${method}" "${api}${path}" \
        -H "Authorization: Bearer ${token}" \
        -H "Content-Type: application/json" \
        -d "${data}" || true
    else
      openshift_curl -w "\n%{http_code}" -X "${method}" "${api}${path}" \
        -H "Authorization: Bearer ${token}" || true
    fi
  }

  extract_id() {
    local resp="$1"
    if echo "${resp}" | grep -q '"kind":"Error"'; then
      echo ""
      return
    fi
    echo "${resp}" | grep -o '"id":"[^"]*"' | head -1 | cut -d'"' -f4 || true
  }

  local seed_failed="" CLUSTER_ID="" GATEWAY_ID=""
  local raw http body

  # The control plane registers local-openshift itself
  # (HYPERSHELL_MANAGED_CLUSTER_NAME in deploy/openshift); wait for that record
  # (bounded) and use its id. Never POST /managed_clusters: a manually created
  # record would make the control plane's registration a 409
  # (specs/platform/managed-cluster-registration.spec.md).
  local cluster_name="local-openshift"
  local cluster_wait="${SEED_CLUSTER_WAIT_SECONDS:-240}"
  local cluster_deadline placeholder_id
  cluster_deadline=$(( $(date +%s) + cluster_wait ))
  info "Waiting up to ${cluster_wait}s for the control plane to register the ${cluster_name} ManagedCluster..."
  while :; do
    raw="$(api_exec GET /api/hypershell/v1/managed_clusters)"
    http="$(printf '%s' "${raw}" | tail -1)"
    body="$(printf '%s' "${raw}" | sed '$d')"
    if [[ "${http}" == "200" ]]; then
      CLUSTER_ID="$(printf '%s' "${body}" | json_registered_cluster_id "${cluster_name}")"
      if [[ -n "${CLUSTER_ID}" ]]; then
        break
      fi
    fi
    if (( $(date +%s) >= cluster_deadline )); then
      break
    fi
    sleep 5
  done
  if [[ -n "${CLUSTER_ID}" ]]; then
    success "${cluster_name} ManagedCluster registered by the control plane: ${CLUSTER_ID}"
  else
    placeholder_id="$(printf '%s' "${body}" | json_named_id "${cluster_name}")"
    if [[ -n "${placeholder_id}" ]]; then
      warn "ManagedCluster ${placeholder_id} is named ${cluster_name} but was not registered by a control plane (empty oidc_subject), so the control plane's registration is rejected with 409."
      warn "Delete it (DELETE /api/hypershell/v1/managed_clusters/${placeholder_id}) and restart the controller: oc -n ${OPENSHIFT_NAMESPACE} rollout restart deploy/hypershell-controller"
    else
      warn "Timed out after ${cluster_wait}s waiting for the control plane to register ${cluster_name} (last GET /managed_clusters HTTP ${http:-none}): ${body:0:200}"
      warn "Check the controller log: oc -n ${OPENSHIFT_NAMESPACE} logs deploy/hypershell-controller"
    fi
    seed_failed=true
  fi

  if [[ -z "${seed_failed}" ]]; then
    raw="$(api_exec GET /api/hypershell/v1/gateways)"
    http="$(printf '%s' "${raw}" | tail -1)"
    body="$(printf '%s' "${raw}" | sed '$d')"
    if [[ "${http}" == "200" ]]; then
      GATEWAY_ID="$(printf '%s' "${body}" | json_named_id dev-gateway)"
    fi
    # Keycloak runs start-dev on in-memory H2 with no persistent volume, so any
    # Keycloak pod restart (a config change, node drain, upgrade) discards every
    # dynamically-provisioned per-gateway OIDC client while dev-gateway's row
    # survives untouched in PostgreSQL. Reusing that stale dev-gateway then
    # permanently sticks it in status "Keycloak client is missing": the
    # reconciler deliberately never auto-recreates a missing client, since doing
    # so without also restoring RoleBindings and console mappers would leave it
    # silently half-provisioned (openshell-gateway-keycloak.spec.md, "Existing
    # gateway client is missing"). Until Keycloak has durable storage, always
    # recreate dev-gateway here instead of reusing one that might predate the
    # current Keycloak instance.
    if [[ -n "${GATEWAY_ID}" ]]; then
      info "Recreating dev-gateway ${GATEWAY_ID} (Keycloak has no persistent storage across restarts)..."
      api_exec DELETE "/api/hypershell/v1/gateways/${GATEWAY_ID}" >/dev/null
      GATEWAY_ID=""
    fi
    info "Creating Gateway..."
    # A user create carries only the user-writable fields: name + placement
    # (PLAT-DATA-23 default-deny field policy). Every other gateway field is
    # platform-managed and rejected for a user caller by the strict create
    # endpoint. The control plane supplies them during reconcile: route defaults
    # to enabled, and the per-gateway Keycloak OIDC client is set by
    # reconcileKeycloakClient (Keycloak is configured in this environment).
    # Create takes a required placement intent, not a cluster_id. The selector
    # matches HYPERSHELL_MANAGED_CLUSTER_CAPABILITIES in deploy/openshift.
    raw="$(api_exec POST /api/hypershell/v1/gateways \
      "{\"name\":\"dev-gateway\",\"placement\":{\"selector\":[\"network/public\",\"provider/aws\"]}}")"
    http="$(printf '%s' "${raw}" | tail -1)"
    body="$(printf '%s' "${raw}" | sed '$d')"
    GATEWAY_ID="$(extract_id "${body}")"
    if [[ -z "${GATEWAY_ID}" ]]; then
      warn "Gateway creation failed (HTTP ${http}): ${body:-no response}"
    else
      success "Gateway created: ${GATEWAY_ID}"
    fi
  fi

  if [[ -n "${seed_failed}" ]]; then
    warn "Automatic seeding incomplete - create resources manually after the API server is ready"
    warn "Hint: If your local branch has schema / contract changes, the baseline API server image in the registry might reject your seed request."
    warn "      To resolve this, swap in your working-tree API server build first, then run 'make openshift-seed':"
    warn "      1. SKIP_SEED=true make openshift-up"
    warn "      2. make openshift-api-server-up"
    warn "      3. make openshift-seed"
    if seed_strict; then
      error "Platform seeding failed and SEED_STRICT=true - failing"
      return 1
    fi
  fi
}

wait_for_ci_standing_secrets() {
  header "CI standing secrets"
  info "Waiting for ESO to project OAuth and test-tier secrets into ${OPENSHIFT_KEYCLOAK_NAMESPACE}"
  if ! bash "${CLUSTER_SCRIPT_DIR}/../ci/wait-for-secret-keys.sh" \
    "${OPENSHIFT_KEYCLOAK_NAMESPACE}" hypershell-github-oauth \
    client_id client_secret callback_url; then
    error "GitHub OAuth Secret hypershell-github-oauth is missing or not Ready in ${OPENSHIFT_KEYCLOAK_NAMESPACE}"
    error "Bring-up cannot continue: nobody would be able to log in."
    exit 1
  fi
  if ! bash "${CLUSTER_SCRIPT_DIR}/../ci/wait-for-secret-keys.sh" \
    "${OPENSHIFT_KEYCLOAK_NAMESPACE}" hypershell-e2e-test-users \
    admin developer platform-admin; then
    error "Test-tier Secret hypershell-e2e-test-users is missing or not Ready in ${OPENSHIFT_KEYCLOAK_NAMESPACE}"
    error "CI-owned bring-up cannot fall back to username-equals-password."
    exit 1
  fi
}

reconcile_openshift_test_users() {
  header "Test-tier principals"
  KEYCLOAK_BASE_URL="${OPENSHIFT_KC_HOSTNAME}"
  KEYCLOAK_CURL_INSECURE=true
  if is_ci_owned_pr_environment; then
    TEST_USER_PASSWORD_SOURCE=secret
    TEST_USER_SECRET_NAMESPACE="${OPENSHIFT_KEYCLOAK_NAMESPACE}"
    TEST_USER_OC=oc
    if ! keycloak_reconcile_test_users; then
      error "Failed to seed test-tier principals from Secret hypershell-e2e-test-users"
      exit 1
    fi
    success "Test-tier principals reconciled from the ESO Secret"
  elif github_idp_enabled; then
    # Same predicate as the visible password form: a GitHub-enabled login page
    # must not receive username-equals-password seeds.
    warn "GitHub IdP is enabled on a developer-owned environment; not seeding username-equals-password"
  else
    TEST_USER_PASSWORD_SOURCE=static
    if ! keycloak_reconcile_test_users; then
      error "Failed to seed static test-tier principals"
      exit 1
    fi
    success "Static test-tier principals reconciled"
  fi
}

ensure_ci_e2e_client_secret() {
  is_ci_owned_pr_environment || return 0
  local existing e2e_secret
  existing="$(oc_cli get secret hypershell-e2e-client -n "${OPENSHIFT_KEYCLOAK_NAMESPACE}" \
    -o jsonpath='{.data.e2e-client-secret}' 2>/dev/null || true)"
  if [[ -n "${existing}" ]]; then
    e2e_secret="$(printf '%s' "${existing}" | base64 -d)"
  else
    e2e_secret="$(openssl rand -hex 24)"
  fi
  oc_cli create secret generic hypershell-e2e-client -n "${OPENSHIFT_KEYCLOAK_NAMESPACE}" \
    --from-literal=e2e-client-enabled=true \
    --from-literal=e2e-client-secret="${e2e_secret}" \
    --from-literal=org="${PR_ENV_GITHUB_ORG:-openshift-online}" \
    --from-literal=allowlist="${PR_ENV_GITHUB_ALLOWLIST:-}" \
    --dry-run=client -o yaml | oc_cli apply -f - >/dev/null
  unset e2e_secret existing
}

print_banner() {
  header "HyperShell is running on OpenShift"
  echo ""
  info "Namespace:     ${OPENSHIFT_NAMESPACE} (Keycloak: ${OPENSHIFT_KEYCLOAK_NAMESPACE})"
  info "HTTP API:      https://${OPENSHIFT_API_HOST}"
  info "Web Console:   https://${OPENSHIFT_CONSOLE_HOST}"
  info "Keycloak:      ${OPENSHIFT_KC_HOSTNAME}"
  info "OIDC Issuer:   ${OPENSHIFT_OIDC_ISSUER}"
  info "Login:         https://${OPENSHIFT_CONSOLE_HOST}/auth/login"
  # One predicate for both "GitHub is on the login page" and "do not advertise
  # guessable passwords". The theme shows the username/password form whenever
  # GitHub is present, including a hand-crafted developer-owned env that has
  # Secret hypershell-github-oauth.
  local github_on=false
  if github_idp_enabled; then
    github_on=true
  fi
  if [[ "${github_on}" == true ]]; then
    if is_ci_owned_pr_environment; then
      info "Interactive login is GitHub (openshift-online org or allowlisted user) or a seeded test-tier username and password"
    else
      info "Interactive login is GitHub (openshift-online org or allowlisted user)"
    fi
    info "Keycloak admin: ${OPENSHIFT_KC_HOSTNAME}/admin/hypershell/console/"
  fi
  if is_ci_owned_pr_environment; then
    info "Test-tier principals are seeded from the cluster secret (passwords are not printed)"
  elif [[ "${github_on}" != true ]]; then
    info "Test users:    admin/admin (admins + users), developer/developer (users only)"
  fi
  echo ""
  info "API Server Logs:    oc logs -f -l app=hypershell-api-server -n ${OPENSHIFT_NAMESPACE}"
  info "Control Plane Logs: oc logs -f -l app=hypershell-controller -n ${OPENSHIFT_NAMESPACE}"
  info "Web Console Logs:   oc logs -f -l app=hypershell-web-console -n ${OPENSHIFT_NAMESPACE}"
  if [[ "${OPENSHIFT_CLUSTER_RBAC_APPLIED:-true}" != "true" ]]; then
    echo ""
    warn "This environment's controller is not bound to a ClusterRole."
    warn "Gateways/sandboxes need ClusterRoleBinding ${OPENSHIFT_NAMESPACE}-dev-hypershell-controller."
  fi
}

cluster_up() {
  header "HyperShell OpenShift Development Environment"
  echo ""
  require_openshift_cluster
  resolve_openshift_namespace
  OPENSHIFT_ENTRY_PROJECT="$(current_project)"
  trap 'if [[ -n "${OPENSHIFT_ENTRY_PROJECT:-}" ]]; then oc_cli project "${OPENSHIFT_ENTRY_PROJECT}" >/dev/null 2>&1 || true; fi' EXIT
  validate_namespace_group
  check_infrastructure
  ensure_namespace_group
  if is_ci_owned_pr_environment; then
    wait_for_ci_standing_secrets
    ensure_ci_e2e_client_secret
  fi
  create_bootstrap_secrets
  apply_cluster_rbac
  # Stand up the stand-in gateway-provider Vault (HYPERSHELL-369) before the control plane
  # deploys, so vault-default gateways resolve. One shared openshell-vault per cluster at
  # the convention address - the production shape. Idempotent, so safe on the shared e2e
  # cluster across PR environments.
  header "Stand-in gateway-provider Vault (HYPERSHELL-369)"
  # Vault setup needs cluster-scoped rights (a namespace and a system:auth-delegator
  # ClusterRoleBinding). On a developer-owned cluster without cluster-admin these are
  # forbidden; don't abort the whole bring-up for that. Skip with a clear warning and let
  # the environment come up. The gateway default is vault, and credential_driver is now
  # platform-managed (PLAT-DATA-23), so the control plane must be configured for kek-db
  # here (there is no reachable Vault to fall back to); a user cannot set it per gateway.
  #
  # vault.sh also copies the serving CA into this environment's namespace
  # (VAULT_CA_COPY_NAMESPACE), and the controller reads that copy
  # (GATEWAY_VAULT_CA_SECRET, set by configure_vault_ca_source). The e2e fail-closed step
  # P2.7 corrupts the CA it reads, so the break stays inside this environment and can never
  # leave the shared openshell-vault Secret broken for other PR environments.
  local vault_log vault_ok=""
  vault_log="$(mktemp)"
  if CLUSTER_DRIVER=openshift VAULT_KUBECTL="oc" VAULT_CA_COPY_NAMESPACE="${OPENSHIFT_NAMESPACE}" \
      bash "${CLUSTER_SCRIPT_DIR}/vault.sh" 2>&1 | tee "${vault_log}"; then
    vault_ok=1
  elif grep -qi 'forbidden' "${vault_log}"; then
    warn "Vault setup is forbidden on this cluster (not cluster-admin); skipping the stand-in Vault."
    warn "The control plane here must be configured for 'credential_driver: kek-db' (the default is vault and would fail closed without a reachable Vault; credential_driver is platform-managed and cannot be set per gateway by a user)."
  else
    rm -f "${vault_log}"
    error "Stand-in Vault setup failed."
    exit 1
  fi
  rm -f "${vault_log}"
  apply_overlay
  if [[ -n "${vault_ok}" ]]; then
    configure_vault_ca_source
  fi
  restore_swaps_after_reconcile
  configure_oidc_from_routes
  wait_for_deployments
  add_keycloak_redirect_uri || true
  reconcile_openshift_test_users
  if skip_seed; then
    info "SKIP_SEED=true - skipping platform seeding"
  else
    seed_via_api
  fi
  echo ""
  print_banner
}

cluster_seed() {
  header "Seeding HyperShell on OpenShift"
  echo ""
  require_openshift_cluster
  resolve_openshift_namespace
  OPENSHIFT_ENTRY_PROJECT="$(current_project)"
  trap 'if [[ -n "${OPENSHIFT_ENTRY_PROJECT:-}" ]]; then oc_cli project "${OPENSHIFT_ENTRY_PROJECT}" >/dev/null 2>&1 || true; fi' EXIT
  validate_namespace_group
  configure_oidc_from_routes
  if is_ci_owned_pr_environment; then
    wait_for_ci_standing_secrets
  fi
  reconcile_openshift_test_users
  seed_via_api
}

verify_owned_namespace() {
  local ns="$1"
  if ! namespace_exists "${ns}"; then
    warn "Namespace ${ns} does not exist"
    return 1
  fi
  # FORCE=true is the explicit override for unlabeled leftovers (labeling is
  # often forbidden on shared clusters). Reserved names stay refused in
  # validate_namespace_group even when FORCE is set.
  if [[ "${FORCE:-}" == "true" ]]; then
    warn "FORCE=true: skipping ownership check for ${ns}"
    return 0
  fi
  local owned env_id
  owned="$(namespace_label_value "${ns}" "${OWNED_LABEL}")"
  env_id="$(namespace_label_value "${ns}" "${ENV_LABEL}")"

  # Destructive operations must be fail-closed. An unlabeled project may be a
  # developer's currently selected project, but down cannot prove that this
  # lifecycle created it; deleting it could erase unrelated workloads.
  if [[ "${owned}" != "true" || -z "${env_id}" ]]; then
    error "Namespace '${ns}' is not a complete HyperShell environment (expected ${OWNED_LABEL}=true and ${ENV_LABEL}). Refusing to delete it. Re-run with FORCE=true to override."
    exit 1
  fi
  if [[ -n "${OPENSHIFT_ENVIRONMENT_ID:-}" && "${env_id}" != "${OPENSHIFT_ENVIRONMENT_ID}" ]]; then
    error "Namespace '${ns}' belongs to environment '${env_id}', not '${OPENSHIFT_ENVIRONMENT_ID}'. Refusing to delete it. Re-run with FORCE=true to override."
    exit 1
  fi
  OPENSHIFT_ENVIRONMENT_ID="${env_id}"
}

delete_hypershell_resources() {
  local ns="$1"
  info "Removing HyperShell resources from ${ns} (keeping the project)"
  oc_cli delete deploy,statefulset,job,cronjob,pod,svc,cm,secret,pvc,sa,role,rolebinding,route,networkpolicy \
    -n "${ns}" \
    -l "${MANAGED_LABEL}=${MANAGED_VALUE}" \
    --ignore-not-found --wait=true --timeout=180s >/dev/null 2>&1 || true
  oc_cli delete deploy,svc,cm,secret,pvc,sa \
    -n "${ns}" \
    -l app.kubernetes.io/name=hypershell \
    --ignore-not-found --wait=true --timeout=180s >/dev/null 2>&1 || true
  oc_cli delete issuer,certificate \
    -n "${ns}" \
    -l "${MANAGED_LABEL}=${MANAGED_VALUE}" \
    --ignore-not-found --wait=true --timeout=180s >/dev/null 2>&1 || true
  oc_cli delete deploy,svc,secret \
    -n "${ns}" \
    hypershell-postgres hypershell-db-app hypershell-postgres-tls hypershell-gateway-database-admin \
    hypershell-web-console-session-db \
    --ignore-not-found --wait=true --timeout=180s >/dev/null 2>&1 || true
  oc_cli delete secret \
    -n "${ns}" \
    hypershell-oidc-session hypershell-api-config hypershell-cp-oidc hypershell-keycloak-admin \
    --ignore-not-found --wait=true --timeout=180s >/dev/null 2>&1 || true
  # Bundled Keycloak is unlabeled (deploy/base/keycloak). Delete it by name so a
  # forbidden project-delete still clears the companion -keycloak namespace.
  oc_cli delete deploy,svc,cm,secret,route,networkpolicy \
    -n "${ns}" \
    keycloak keycloak-service keycloak-realm \
    keycloak-hypershell-theme keycloak-hypershell-theme-assets \
    keycloak-allow-platform \
    --ignore-not-found --wait=true --timeout=180s >/dev/null 2>&1 || true
}

wait_until_project_gone() {
  local ns="$1"
  local timeout="${2:-300}"
  local elapsed=0
  while namespace_exists "${ns}"; do
    if (( elapsed >= timeout )); then
      error "Timed out after ${timeout}s waiting for project ${ns} to be deleted"
      return 1
    fi
    sleep 2
    elapsed=$((elapsed + 2))
  done
}

remove_project() {
  local ns="$1"
  local err
  if ! namespace_exists "${ns}"; then
    info "Project ${ns} does not exist"
    return 0
  fi
  info "Deleting project ${ns}"
  if err="$(oc_cli delete project "${ns}" --wait=true --timeout=300s 2>&1)"; then
    wait_until_project_gone "${ns}" 60 || return 1
    success "Project ${ns} deleted"
    return 0
  fi
  if grep -qi 'not found' <<<"${err}"; then
    return 0
  fi
  if grep -qi 'forbidden' <<<"${err}"; then
    warn "Cannot delete project ${ns} (forbidden)."
    delete_hypershell_resources "${ns}"
    return 0
  fi
  error "Failed to delete project ${ns}: ${err}"
  return 1
}

# Selector for namespaces this control-plane instance stamped. Empty instance is
# refused by the caller; an empty label value would match unlabeled leftovers.
instance_managed_namespace_selector() {
  local instance="$1"
  printf '%s=%s,%s=%s,%s=%s' \
    "${CP_MANAGED_LABEL}" "${CP_MANAGED_VALUE}" \
    "${MANAGED_LABEL}" "${CP_MANAGED_BY_VALUE}" \
    "${CP_INSTANCE_LABEL}" "${instance}"
}

# Delete gateway namespaces this instance created. Periodic GC cannot do this
# after the platform project is gone. Never delete the platform or keycloak
# projects through this selector.
delete_instance_managed_namespaces() {
  local instance="$1"
  if [[ -z "${instance}" ]]; then
    error "Refusing to delete instance-managed namespaces with an empty instance identity"
    return 1
  fi
  info "Removing gateway namespaces for instance ${instance}"
  local selector names ns failed=""
  selector="$(instance_managed_namespace_selector "${instance}")"
  names="$(oc_cli get namespace -l "${selector}" \
    -o jsonpath='{range .items[*]}{.metadata.name}{"\n"}{end}' 2>/dev/null || true)"
  if [[ -z "${names}" ]]; then
    info "No instance-managed namespaces for ${instance}"
    return 0
  fi
  while IFS= read -r ns; do
    [[ -n "${ns}" ]] || continue
    if [[ "${ns}" == "${instance}" || "${ns}" == "${instance}-keycloak" ]]; then
      continue
    fi
    info "Deleting instance-managed namespace ${ns}"
    if oc_cli delete namespace "${ns}" --ignore-not-found --wait=true --timeout=300s >/dev/null; then
      success "Namespace ${ns} deleted"
    else
      warn "Failed to delete namespace ${ns}"
      failed=true
    fi
  done <<< "${names}"
  if [[ -n "${failed}" ]]; then
    error "Failed to delete one or more instance-managed namespaces for ${instance}"
    return 1
  fi
}

cluster_down() {
  header "Removing OpenShift environment"
  require_openshift_cluster
  resolve_openshift_namespace
  validate_namespace_group

  local ok_platform=false ok_keycloak=false
  if namespace_exists "${OPENSHIFT_NAMESPACE}"; then
    verify_owned_namespace "${OPENSHIFT_NAMESPACE}"
    ok_platform=true
  fi
  if namespace_exists "${OPENSHIFT_KEYCLOAK_NAMESPACE}"; then
    verify_owned_namespace "${OPENSHIFT_KEYCLOAK_NAMESPACE}"
    ok_keycloak=true
  fi
  if [[ "${ok_platform}" != "true" && "${ok_keycloak}" != "true" ]]; then
    info "No namespace group found for ${OPENSHIFT_NAMESPACE} / ${OPENSHIFT_KEYCLOAK_NAMESPACE}; still reaping instance-managed leftovers"
  fi

  # Shared deletion path with the PR-environment reaper so adding a resource
  # to teardown takes effect in both. Local swap files are CI-irrelevant and
  # stay here.
  info "Deleting this environment's cluster-scoped RBAC, namespace group, and instance-managed namespaces..."
  if ! OPENSHIFT_NAMESPACE="${OPENSHIFT_NAMESPACE}" \
    PR_ENV_KUBECTL="${OC:-oc}" \
    bash "${REPO_ROOT}/scripts/ci/teardown-pr-env.sh"; then
    error "Failed to tear down ${OPENSHIFT_NAMESPACE}"
    return 1
  fi
  clear_all_openshift_swaps
  success "Environment ${OPENSHIFT_NAMESPACE} (and its Keycloak project) removed"
}

# OpenShift has no cluster to destroy. Keep the Kind-shaped target as an alias.
cluster_teardown() {
  cluster_down
}

cluster_status() {
  header "OpenShift"
  if ! command -v oc >/dev/null 2>&1 || ! oc_cli whoami >/dev/null 2>&1; then
    warn "No reachable OpenShift cluster in the current kubeconfig context"
    return 0
  fi
  info "User:    $(oc_cli whoami 2>/dev/null || echo unknown)"
  info "Server:  $(oc_cli whoami --show-server 2>/dev/null || echo unknown)"
  echo ""

  resolve_openshift_namespace
  validate_namespace_group

  header "Namespaces"
  oc_cli get namespace "${OPENSHIFT_NAMESPACE}" "${OPENSHIFT_KEYCLOAK_NAMESPACE}" 2>/dev/null \
    || warn "Namespace group not found"
  echo ""

  header "Pods (${OPENSHIFT_NAMESPACE})"
  oc_cli get pods -n "${OPENSHIFT_NAMESPACE}" -o wide 2>/dev/null || warn "Namespace not found"
  echo ""
  header "Pods (${OPENSHIFT_KEYCLOAK_NAMESPACE})"
  oc_cli get pods -n "${OPENSHIFT_KEYCLOAK_NAMESPACE}" -o wide 2>/dev/null || warn "Namespace not found"
  echo ""

  header "Services"
  oc_cli get svc -n "${OPENSHIFT_NAMESPACE}" 2>/dev/null || true
  oc_cli get svc -n "${OPENSHIFT_KEYCLOAK_NAMESPACE}" 2>/dev/null || true
  echo ""

  header "Routes"
  oc_cli get route -n "${OPENSHIFT_NAMESPACE}" 2>/dev/null || true
  oc_cli get route -n "${OPENSHIFT_KEYCLOAK_NAMESPACE}" 2>/dev/null || true
  echo ""

  header "Gateway"
  oc_cli get gateway "${GATEWAY_API_GATEWAY_NAME}" -n "${GATEWAY_API_GATEWAY_NAMESPACE}" 2>/dev/null \
    || warn "Shared Gateway ${GATEWAY_API_GATEWAY_NAMESPACE}/${GATEWAY_API_GATEWAY_NAME} not found"
  oc_cli get grpcroutes -n "${OPENSHIFT_NAMESPACE}" 2>/dev/null || true
  echo ""

  header "Component Swap Status"
  local file
  file="$(openshift_swap_file)"
  if [[ -f "${file}" ]] && [[ -s "${file}" ]]; then
    info "Swapped components:"
    local comp image
    while IFS=$'\t' read -r comp image; do
      [[ -n "${comp}" ]] || continue
      info "  - ${comp} (working-tree ${image})"
    done < "${file}"
    info "Baseline components:"
    for comp in api-server control-plane web-console; do
      if ! is_openshift_swapped "${comp}"; then
        info "  - ${comp} (registry image)"
      fi
    done
  else
    info "All components running baseline (registry) images"
  fi
}

swap_registry_prefix() {
  require_swap_registry || exit 1
  local prefix="${SWAP_REGISTRY#https://}"
  prefix="${prefix#http://}"
  printf '%s' "${prefix%/}"
}

swap_registry_host() {
  local prefix
  prefix="$(swap_registry_prefix)"
  printf '%s' "${prefix%%/*}"
}

login_swap_registry() {
  local prefix host
  prefix="$(swap_registry_prefix)"
  OPENSHIFT_PUSH_REGISTRY="${prefix}"
  OPENSHIFT_PULL_REGISTRY="${prefix}"
  host="$(swap_registry_host)"
  info "SWAP_REGISTRY=${prefix} (host ${host})"
  if [[ -n "${SWAP_REPOSITORY:-}" ]]; then
    info "SWAP_REPOSITORY=${SWAP_REPOSITORY}"
  fi
  if [[ -n "$(resolved_pull_secret_path)" ]]; then
    login_registry_with_pull_secret "${host}" || exit 1
    return 0
  fi
  if ${CONTAINER_ENGINE} login --get-login "${host}" >/dev/null 2>&1; then
    return 0
  fi
  error "Not logged in to ${host}."
  error "Set PULL_SECRET to a kubernetes.io/dockerconfigjson Secret YAML (KIND_PULL_SECRET is still accepted), or run: ${CONTAINER_ENGINE} login ${host}"
  exit 1
}

push_component_image() {
  local component="$1"
  component_spec "${component}"
  local commit
  commit="$(git -C "${REPO_ROOT}" rev-parse --short HEAD 2>/dev/null || echo unknown)"
  local tag="${commit}-${OPENSHIFT_NAMESPACE}"
  tag="$(printf '%s' "${tag}" | tr '[:upper:]' '[:lower:]' | sed -E 's/[^a-z0-9._-]+/-/g')"
  local repo
  repo="$(swap_image_repository "${component}")" || exit 1
  local push_ref="${repo}:${tag}"
  local build_arch target_arch
  build_arch="$(swap_build_goarch)" || exit 1
  target_arch="$(swap_target_goarch)" || exit 1

  info "Building ${component} from working tree for linux/${target_arch} (native compile linux/${build_arch})..."
  ${CONTAINER_ENGINE} build --platform "linux/${target_arch}" -t "${LOCAL_IMAGE}" \
    -f "${REPO_ROOT}/${DOCKERFILE}" ${BUILD_ARGS[@]+"${BUILD_ARGS[@]}"} \
    --build-arg "BUILDARCH=${build_arch}" \
    --build-arg "TARGETARCH=${target_arch}" \
    --build-arg "TARGETOS=linux" \
    "${REPO_ROOT}/${BUILD_CONTEXT}"
  ${CONTAINER_ENGINE} tag "${LOCAL_IMAGE}" "${push_ref}"
  info "Pushing ${push_ref}..."
  # Pin the registry manifest digest from this push, not `inspect` of the
  # local image. Local digests (and the blob/config SHAs in podman progress)
  # are not the digest Quay stores, so a cluster pull by that digest fails
  # with manifest unknown. `podman push --digestfile` writes the digest the
  # registry accepted. Docker prints `digest: sha256:...` on stdout instead.
  local digestfile push_log digest=""
  digestfile="$(mktemp)"
  push_log="$(mktemp)"
  if ${CONTAINER_ENGINE} push --help 2>&1 | grep -q -- '--digestfile'; then
    ${CONTAINER_ENGINE} push --digestfile="${digestfile}" "${push_ref}"
    digest="$(tr -d '[:space:]' < "${digestfile}")"
  else
    ${CONTAINER_ENGINE} push "${push_ref}" >"${push_log}" 2>&1 || {
      cat "${push_log}"
      rm -f "${digestfile}" "${push_log}"
      exit 1
    }
    cat "${push_log}"
    digest="$(registry_digest_from_push_log < "${push_log}")"
  fi
  rm -f "${digestfile}" "${push_log}"
  if [[ "${digest}" == sha256:* ]]; then
    OPENSHIFT_SWAPPED_IMAGE="${repo}@${digest}"
  else
    OPENSHIFT_SWAPPED_IMAGE="${push_ref}"
  fi
}

rollout_component_image() {
  local component="$1"
  local image="$2"
  component_spec "${component}"
  local args=() c
  for c in ${CONTAINERS}; do
    args+=("${c}=${image}")
  done
  oc_cli set image "deployment/${DEPLOYMENT}" "${args[@]}" -n "${OPENSHIFT_NAMESPACE}"
  local desired
  desired="$(oc_cli get deployment "${DEPLOYMENT}" -n "${OPENSHIFT_NAMESPACE}" \
    -o jsonpath='{.spec.replicas}' 2>/dev/null || echo 0)"
  if [[ "${desired:-0}" -lt 1 ]]; then
    oc_cli scale "deployment/${DEPLOYMENT}" -n "${OPENSHIFT_NAMESPACE}" --replicas=1
  fi
  oc_cli rollout restart "deployment/${DEPLOYMENT}" -n "${OPENSHIFT_NAMESPACE}"
  local timeout=180s
  # The old pod can take 360s to stop (terminationGracePeriodSeconds).
  [[ "${component}" != "control-plane" ]] || timeout=600s
  oc_cli rollout status "deployment/${DEPLOYMENT}" -n "${OPENSHIFT_NAMESPACE}" --timeout="${timeout}"
}

component_swap() {
  local component="$1"
  header "Swap ${component} (up)"
  require_openshift_cluster
  resolve_openshift_namespace
  validate_namespace_group
  if ! namespace_exists "${OPENSHIFT_NAMESPACE}"; then
    error "No OpenShift environment in namespace '${OPENSHIFT_NAMESPACE}'. Run 'make openshift-up' first."
    exit 1
  fi
  refuse_foreign_namespace "${OPENSHIFT_NAMESPACE}" >/dev/null
  login_swap_registry
  push_component_image "${component}"
  info "Rolling out ${component} to ${OPENSHIFT_SWAPPED_IMAGE}"
  rollout_component_image "${component}" "${OPENSHIFT_SWAPPED_IMAGE}"
  track_openshift_swap "${component}" "${OPENSHIFT_SWAPPED_IMAGE}"
  success "${component} swapped to working-tree image ${OPENSHIFT_SWAPPED_IMAGE}"
}

component_revert() {
  local component="$1"
  header "Swap ${component} (down)"
  require_openshift_cluster
  resolve_openshift_namespace
  validate_namespace_group
  if ! is_openshift_swapped "${component}"; then
    warn "${component} is already running the baseline image."
    return 0
  fi
  component_spec "${component}"
  info "Reverting ${component} to baseline image ${BASELINE_IMAGE}..."
  rollout_component_image "${component}" "${BASELINE_IMAGE}"
  clear_openshift_swap "${component}"
  success "${component} reverted to baseline."
}

#!/usr/bin/env bash
# Real-Keycloak integration test of the client of an imported
# PlatformServiceAccount on the Kind development cluster
# (specs/platform/platform-service-accounts.spec.md, PLAT-PSA-18,
# PLAT-PSA-18.02, PLAT-PSA-29.02, PLAT-PSA-29.03, PLAT-PSA-29.21,
# PLAT-PSA-29.22).
#
# The test shows the issuer-and-subject lookup of Keycloak federated client
# authentication against the real Kind Keycloak and the real Kind API server:
# a client secret never authenticates an imported client, the token of another
# account's ServiceAccount (or of the API server's own ServiceAccount) is
# refused, and each account authenticates only with its own ServiceAccount.
# The realm has Keycloak's built-in service_account, basic, and organization
# client scopes, as a deployed realm does, and each imported client keeps no
# default client scope although Keycloak links service_account on its writes.
# The control plane's administrator client converges the clients without an
# identity-provider role; the script fails when that client has one.
#
# The script prepares what the platform realm configuration (hypershell-gitops)
# provides in a real deployment, then runs the Go test with
# HYPERSHELL_REQUIRE_PSA_IDENTITY_IT=1 so a missing setup fails instead of
# skipping:
#   - the namespace PSA_IT_NAMESPACE (default hypershell-psa-it);
#   - the realm's "kubernetes" identity provider, which trusts the Kind
#     service-account issuer. Keycloak reads the issuer's keys with its own
#     in-cluster ServiceAccount, as for the prober (OBS-PRB-06).
# Keycloak 26.7 enables the federated client authentication features by
# default (client-auth-federated, kubernetes-service-accounts).
#
#   make kind-psa-identity-it
#
# The test changes the platform's Keycloak realm. The Kind E2E job runs it
# through `make kind-realm-it`, as its own step that finishes before the Go and
# console suites start (E2E-CORE-25.20).
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=lib.sh
source "${SCRIPT_DIR}/lib.sh"
require_cluster

: "${PSA_IT_NAMESPACE:=hypershell-psa-it}"
: "${PSA_IT_KEYCLOAK_PORT:=18089}"
: "${E2E_KC_ADMIN_USER:=admin}"
: "${E2E_KC_ADMIN_PASSWORD:=admin}"
KEYCLOAK_NAMESPACE="keycloak"
KEYCLOAK_SERVICE="keycloak-service"
REALM="hypershell"
IDP_ALIAS="kubernetes"
KEYCLOAK_URL="http://127.0.0.1:${PSA_IT_KEYCLOAK_PORT}"
TMP_DIR="$(mktemp -d)"
PF_PID=""

cleanup() {
  if [[ -n "${PF_PID}" ]]; then
    kill "${PF_PID}" 2>/dev/null || true
  fi
  rm -rf "${TMP_DIR}"
}
trap cleanup EXIT

for tool in curl jq go kind; do
  if ! command -v "${tool}" >/dev/null 2>&1; then
    error "${tool} is required"
    exit 1
  fi
done

header "Preparing the PlatformServiceAccount identity namespace ${PSA_IT_NAMESPACE}"
kube create namespace "${PSA_IT_NAMESPACE}" --dry-run=client -o yaml | kube apply -f -
# A kubeconfig of only the Kind context: the test talks to the API server as the
# cluster administrator to create ServiceAccounts and request their tokens.
kind get kubeconfig --name "${KIND_CLUSTER_NAME}" >"${TMP_DIR}/kubeconfig"
chmod 600 "${TMP_DIR}/kubeconfig"
SA_ISSUER="$(kube get --raw /.well-known/openid-configuration | jq -r '.issuer // empty')"
if [[ -z "${SA_ISSUER}" ]]; then
  error "the Kind API server publishes no service-account issuer"
  exit 1
fi
info "Kind service-account issuer: ${SA_ISSUER}"

header "Reaching Keycloak (port-forward :${PSA_IT_KEYCLOAK_PORT} -> ${KEYCLOAK_SERVICE}:8080)"
kube wait --for=condition=available "deployment/keycloak" -n "${KEYCLOAK_NAMESPACE}" --timeout=180s
kube port-forward -n "${KEYCLOAK_NAMESPACE}" "svc/${KEYCLOAK_SERVICE}" \
  "${PSA_IT_KEYCLOAK_PORT}:8080" >"${TMP_DIR}/port-forward.log" 2>&1 &
PF_PID=$!
ready=false
for _ in $(seq 1 30); do
  if curl -fsS -o /dev/null "${KEYCLOAK_URL}/realms/${REALM}/.well-known/openid-configuration" 2>/dev/null; then
    ready=true
    break
  fi
  sleep 1
done
if [[ "${ready}" != "true" ]]; then
  error "Keycloak did not answer through the port-forward"
  cat "${TMP_DIR}/port-forward.log" >&2 || true
  exit 1
fi

# The administrator token stays in a variable and in curl's header file; it is
# never echoed.
admin_token="$(curl -fsS "${KEYCLOAK_URL}/realms/master/protocol/openid-connect/token" \
  --data-urlencode "grant_type=password" \
  --data-urlencode "client_id=admin-cli" \
  --data-urlencode "username=${E2E_KC_ADMIN_USER}" \
  --data-urlencode "password=${E2E_KC_ADMIN_PASSWORD}" | jq -r '.access_token // empty')"
if [[ -z "${admin_token}" ]]; then
  error "could not get a Keycloak administrator token"
  exit 1
fi
printf 'Authorization: Bearer %s\n' "${admin_token}" >"${TMP_DIR}/auth-header"
chmod 600 "${TMP_DIR}/auth-header"

kc_admin() {
  # kc_admin METHOD PATH [JSON_BODY] - prints the HTTP status; the body is in
  # ${TMP_DIR}/response.json.
  local method="$1" path="$2" body="${3:-}"
  local args=(-sS -o "${TMP_DIR}/response.json" -w '%{http_code}' -X "${method}"
    -H "@${TMP_DIR}/auth-header" "${KEYCLOAK_URL}/admin/realms/${REALM}${path}")
  if [[ -n "${body}" ]]; then
    args+=(-H "Content-Type: application/json" --data "${body}")
  fi
  curl "${args[@]}"
}

# The control plane's own Keycloak administrator client converges the imported
# clients, as it does in a deployment.
provisioner_id="$(kube get secret hypershell-keycloak-admin -n "${KIND_NAMESPACE}" -o jsonpath='{.data.client-id}' | base64 -d)"
provisioner_secret="$(kube get secret hypershell-keycloak-admin -n "${KIND_NAMESPACE}" -o jsonpath='{.data.client-secret}' | base64 -d)"
if [[ -z "${provisioner_id}" || -z "${provisioner_secret}" ]]; then
  error "Secret hypershell-keycloak-admin in ${KIND_NAMESPACE} has no client-id or client-secret"
  exit 1
fi

# kc_admin_json METHOD PATH JQ_FILTER - prints the filter result of a 200
# response; fails with the HTTP status for any other response.
kc_admin_json() {
  local method="$1" path="$2" filter="$3" status
  status="$(kc_admin "${method}" "${path}")"
  if [[ "${status}" != "200" ]]; then
    error "${method} ${path} returned HTTP ${status}"
    return 1
  fi
  jq -r "${filter}" "${TMP_DIR}/response.json"
}

# The control plane converges imported clients without any identity-provider
# role (PLAT-PSA-29.21): fail, before the realm is changed, when its
# administrator client still has one, so the test below proves the clients
# converge without it.
header "Checking that ${provisioner_id} has no identity-provider role"
realm_management_uuid="$(kc_admin_json GET "/clients?clientId=realm-management" '.[0].id // empty')"
provisioner_uuid="$(kc_admin_json GET "/clients?clientId=${provisioner_id}" '.[0].id // empty')"
if [[ -z "${realm_management_uuid}" || -z "${provisioner_uuid}" ]]; then
  error "the realm has no realm-management client or no client ${provisioner_id}"
  exit 1
fi
provisioner_user_id="$(kc_admin_json GET "/clients/${provisioner_uuid}/service-account-user" '.id // empty')"
if [[ -z "${provisioner_user_id}" ]]; then
  error "the client ${provisioner_id} has no service-account user"
  exit 1
fi
# composite lists the effective roles, including roles of a composite role.
idp_roles="$(kc_admin_json GET "/users/${provisioner_user_id}/role-mappings/clients/${realm_management_uuid}/composite" \
  '[.[].name | select(. == "view-identity-providers" or . == "manage-identity-providers")] | join(", ")')"
if [[ -n "${idp_roles}" ]]; then
  error "${provisioner_id} holds ${idp_roles}; the control plane must converge imported clients without an identity-provider role (PLAT-PSA-29.21). A realm imported before this change keeps the role: redeploy, or restart the Keycloak deployment in ${KEYCLOAK_NAMESPACE} to import the current realm"
  exit 1
fi
success "${provisioner_id} has no identity-provider role"

# PLAT-PSA-18.02: the realm has Keycloak's built-in client scopes of a deployed
# (upgrade-migrated) realm, outside the realm default lists, so the Go test
# below shows PLAT-PSA-29.22 against the client scopes of the deployed realms.
header "Checking the built-in client scopes of the ${REALM} realm"
realm_scopes="$(kc_admin_json GET "/client-scopes" '[.[].name] | join(",")')"
for scope in service_account basic organization; do
  if [[ ",${realm_scopes}," != *",${scope},"* ]]; then
    error "the realm has no client scope ${scope} (PLAT-PSA-18.02). A realm imported before this change lacks it: redeploy, or restart the Keycloak deployment in ${KEYCLOAK_NAMESPACE} to import the current realm"
    exit 1
  fi
done
for list in default-default-client-scopes default-optional-client-scopes; do
  linked="$(kc_admin_json GET "/${list}" \
    '[.[].name | select(. == "service_account" or . == "basic" or . == "organization")] | join(", ")')"
  if [[ -n "${linked}" ]]; then
    error "the realm ${list} list contains ${linked}; the built-in scopes must not be realm defaults (PLAT-PSA-18.02)"
    exit 1
  fi
done
success "the realm has service_account, basic, and organization, and none is a realm default"

# jwt_claims TOKEN - prints the JSON payload of a JWT without verifying it.
jwt_claims() {
  local payload
  payload="$(printf '%s' "$1" | cut -d. -f2 | tr '_-' '/+')"
  while (( ${#payload} % 4 )); do
    payload+="="
  done
  printf '%s' "${payload}" | base64 -d
}

# The tokens of the other realm clients keep the claims that the platform reads
# (PLAT-PSA-18.02): the control plane registers its ManagedCluster with `sub`
# and the managed-cluster-registrar realm role, and the administrator client
# needs a subject. The console and e2e suites check the user clients.
header "Checking the claims of the realm's service-account client tokens"
control_plane_uuid="$(kc_admin_json GET "/clients?clientId=hypershell-control-plane" '.[0].id // empty')"
if [[ -z "${control_plane_uuid}" ]]; then
  error "the realm has no client hypershell-control-plane"
  exit 1
fi
control_plane_secret="$(kc_admin_json GET "/clients/${control_plane_uuid}/client-secret" '.value // empty')"
for pair in "hypershell-control-plane:${control_plane_secret}" "${provisioner_id}:${provisioner_secret}"; do
  client="${pair%%:*}"
  # The secret goes to curl in a 0600 file, not on its command line.
  (umask 077 && printf '%s' "${pair#*:}" >"${TMP_DIR}/client-secret")
  access_token=""
  if token_response="$(curl -fsS "${KEYCLOAK_URL}/realms/${REALM}/protocol/openid-connect/token" \
    --data-urlencode "grant_type=client_credentials" \
    --data-urlencode "client_id=${client}" \
    --data-urlencode "client_secret@${TMP_DIR}/client-secret")"; then
    access_token="$(jq -r '.access_token // empty' <<<"${token_response}")"
  fi
  rm -f "${TMP_DIR}/client-secret"
  unset token_response
  if [[ -z "${access_token}" ]]; then
    error "could not get a token for ${client}"
    exit 1
  fi
  claims="$(jwt_claims "${access_token}")"
  if [[ -z "$(jq -r '.sub // empty' <<<"${claims}")" ]]; then
    error "the token of ${client} has no sub claim"
    exit 1
  fi
  if [[ "${client}" == "hypershell-control-plane" ]] &&
    ! jq -e '(.realm_access.roles // []) | index("managed-cluster-registrar")' <<<"${claims}" >/dev/null; then
    error "the token of hypershell-control-plane lacks the managed-cluster-registrar realm role"
    exit 1
  fi
done
unset access_token claims control_plane_secret pair
success "the service-account client tokens carry sub and the registrar role"

header "Ensuring the realm's \"${IDP_ALIAS}\" identity provider trusts ${SA_ISSUER}"
idp="$(jq -cn --arg alias "${IDP_ALIAS}" --arg issuer "${SA_ISSUER}" \
  '{alias: $alias, providerId: "kubernetes", enabled: true, config: {issuer: $issuer}}')"
status="$(kc_admin GET "/identity-provider/instances/${IDP_ALIAS}")"
case "${status}" in
  200)
    if [[ "$(jq -r '.config.issuer // empty' "${TMP_DIR}/response.json")" == "${SA_ISSUER}" ]]; then
      info "the identity provider exists"
    else
      status="$(kc_admin PUT "/identity-provider/instances/${IDP_ALIAS}" "${idp}")"
      if [[ "${status}" != "204" ]]; then
        error "updating the identity provider returned HTTP ${status}"
        cat "${TMP_DIR}/response.json" >&2 || true
        exit 1
      fi
      success "updated the identity provider issuer"
    fi
    ;;
  404)
    status="$(kc_admin POST "/identity-provider/instances" "${idp}")"
    if [[ "${status}" != "201" ]]; then
      error "creating the identity provider returned HTTP ${status}; are the client-auth-federated and kubernetes-service-accounts features disabled?"
      cat "${TMP_DIR}/response.json" >&2 || true
      exit 1
    fi
    success "created the identity provider"
    ;;
  *)
    error "reading the identity provider returned HTTP ${status}"
    cat "${TMP_DIR}/response.json" >&2 || true
    exit 1
    ;;
esac

header "Running the imported-client integration test against the Kind Keycloak"
HYPERSHELL_REQUIRE_PSA_IDENTITY_IT=1 \
  KEYCLOAK_INTEGRATION_URL="${KEYCLOAK_URL}" \
  KEYCLOAK_INTEGRATION_REALM="${REALM}" \
  KEYCLOAK_INTEGRATION_CLIENT_ID="${provisioner_id}" \
  KEYCLOAK_INTEGRATION_CLIENT_SECRET="${provisioner_secret}" \
  HYPERSHELL_PSA_IDENTITY_IT_KUBECONFIG="${TMP_DIR}/kubeconfig" \
  HYPERSHELL_PSA_IDENTITY_IT_NAMESPACE="${PSA_IT_NAMESPACE}" \
  HYPERSHELL_PSA_IDENTITY_IT_API_SERVER_SERVICE_ACCOUNT="${KIND_NAMESPACE}/hypershell-api-server" \
  go -C "${REPO_ROOT}/components/control-plane" test ./internal/serviceaccountkeycloak \
  -run '^TestIntegrationImportedClientsAuthenticateOnlyWithTheirOwnServiceAccount$' \
  -count=1 -v -timeout 10m
success "imported-client integration test passed"

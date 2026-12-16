#!/usr/bin/env bash
# Kind-backed integration test of the CI token broker's PlatformServiceAccount
# path (specs/platform/ci-trust-ext-api.spec.md, PLAT-CITR-23, scenario
# PLAT-CITR-23.02).
#
# The test runs POST /api/hypershell/v1/ci/token end to end on the Kind API
# server, with the real namespace self-check, the real TokenRequest of each
# account ServiceAccount, and the real Kind Keycloak, which selects each
# account client by the assertion issuer and subject. Two imported accounts
# have federated credentials for one CIProvider, so one identity provider
# alias. It shows that each broker token has the azp and sub of the account's
# own client and user, that a CI token with another repository_id or
# repository_owner_id gets 403, that a replayed CI token gets 403, and that
# expires_in is 180 or less.
#
# The CI tokens come from a test CI issuer: the script creates a disposable
# realm, imports an RSA signing key that it generates, and gives the key to the
# Go test, so the test signs any claims it needs. The API server reads the
# disposable realm's JWKS over https through the Kind gateway, as it reads a
# real forge's JWKS.
#
# The script prepares what hypershell-gitops provides on a real hub, then runs
# the Go test with HYPERSHELL_REQUIRE_CI_BROKER_IT=1 so a missing setup fails
# instead of skipping:
#   - the account namespace and the API server's TokenRequest Role come from
#     deploy/kind/ci-broker.yaml, and the API server patch in
#     deploy/kind/kustomization.yaml turns the account path on;
#   - the realm's "kubernetes" identity provider trusts the Kind
#     service-account issuer (as scripts/kind/psa-identity-it.sh ensures).
# The script does not restart the API server: the Kind E2E job runs the Go and
# console suites against the same API server.
#
#   make kind-ci-broker-it
#
# The test changes the platform's Keycloak realm, so `make kind-realm-it` runs
# this target, and the Kind E2E job runs that target as its own step before the
# Go and console suites start (E2E-CORE-25.20). `make e2e` does not run it.
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=lib.sh
source "${SCRIPT_DIR}/lib.sh"
require_cluster

: "${CI_BROKER_IT_KEYCLOAK_PORT:=18093}"
: "${CI_BROKER_IT_DATABASE_PORT:=18094}"
: "${CI_BROKER_IT_API_PORT:=18095}"
: "${E2E_KC_ADMIN_USER:=admin}"
: "${E2E_KC_ADMIN_PASSWORD:=admin}"
KEYCLOAK_NAMESPACE="keycloak"
KEYCLOAK_SERVICE="keycloak-service"
DATABASE_NAMESPACE="external-cloud-db"
REALM="hypershell"
IDP_ALIAS="kubernetes"
KEYCLOAK_URL="http://127.0.0.1:${CI_BROKER_IT_KEYCLOAK_PORT}"
JWKS_REALM="ci-broker-it-$(date +%s)-${RANDOM}"
TMP_DIR="$(mktemp -d)"
PF_PIDS=()
REALM_CREATED=""

admin_token() {
  # Keycloak master administrator tokens live about a minute, so each phase
  # gets a fresh one (cleanup runs after the test). The token stays in curl's
  # header file; it is never echoed.
  local token
  # The password reaches curl on stdin (printf is a shell builtin), so it is
  # not on any command line.
  token="$(printf '%s' "${E2E_KC_ADMIN_PASSWORD}" | curl -fsS "${KEYCLOAK_URL}/realms/master/protocol/openid-connect/token" \
    --data-urlencode "grant_type=password" \
    --data-urlencode "client_id=admin-cli" \
    --data-urlencode "username=${E2E_KC_ADMIN_USER}" \
    --data-urlencode "password@-" | jq -r '.access_token // empty')" || return 1
  if [[ -z "${token}" ]]; then
    return 1
  fi
  printf 'Authorization: Bearer %s\n' "${token}" >"${TMP_DIR}/auth-header"
  chmod 600 "${TMP_DIR}/auth-header"
}

kc_admin() {
  # kc_admin METHOD PATH [JSON_BODY] - PATH is under /admin; prints the HTTP
  # status, and the body is in ${TMP_DIR}/response.json.
  local method="$1" path="$2" body="${3:-}"
  local args=(-sS -o "${TMP_DIR}/response.json" -w '%{http_code}' -X "${method}"
    -H "@${TMP_DIR}/auth-header" "${KEYCLOAK_URL}/admin${path}")
  if [[ -n "${body}" ]]; then
    args+=(-H "Content-Type: application/json" --data "${body}")
  fi
  curl "${args[@]}"
}

cleanup() {
  local rc=$?
  if [[ -n "${REALM_CREATED}" ]]; then
    if admin_token && [[ "$(kc_admin DELETE "/realms/${JWKS_REALM}")" == "204" ]]; then
      info "deleted the disposable realm ${JWKS_REALM}"
    else
      warn "could not delete the disposable realm ${JWKS_REALM}"
    fi
  fi
  for pid in ${PF_PIDS[@]+"${PF_PIDS[@]}"}; do
    kill "${pid}" 2>/dev/null || true
  done
  rm -rf "${TMP_DIR}"
  exit "${rc}"
}
trap cleanup EXIT

for tool in curl jq go kind openssl; do
  if ! command -v "${tool}" >/dev/null 2>&1; then
    error "${tool} is required"
    exit 1
  fi
done

port_forward() {
  # port_forward NAME NAMESPACE TARGET LOCAL:REMOTE
  local name="$1" namespace="$2" target="$3" ports="$4"
  # kubectl itself runs in the background, not the kube function in a
  # subshell, so the cleanup kill stops the port-forward.
  kubectl --context "$(kctx)" port-forward -n "${namespace}" "${target}" "${ports}" \
    >"${TMP_DIR}/${name}-port-forward.log" 2>&1 &
  PF_PIDS+=("$!")
  for _ in $(seq 1 30); do
    if grep -q "Forwarding from" "${TMP_DIR}/${name}-port-forward.log" 2>/dev/null; then
      return 0
    fi
    sleep 1
  done
  error "the ${name} port-forward did not start"
  cat "${TMP_DIR}/${name}-port-forward.log" >&2 || true
  return 1
}

header "Reading the broker's account namespace from the API server"
kube rollout status "deployment/hypershell-api-server" -n "${KIND_NAMESPACE}" --timeout=300s
ACCOUNT_NAMESPACE="$(kube get deployment hypershell-api-server -n "${KIND_NAMESPACE}" -o json |
  jq -r '.spec.template.spec.containers[] | select(.name == "api-server") | .env[]? |
    select(.name == "HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_NAMESPACE") | .value // empty')"
if [[ -z "${ACCOUNT_NAMESPACE}" ]]; then
  error "the Kind API server has no HYPERSHELL_PLATFORM_SERVICE_ACCOUNT_NAMESPACE; is deploy/kind applied?"
  exit 1
fi
if ! kube get namespace "${ACCOUNT_NAMESPACE}" >/dev/null 2>&1; then
  error "the account namespace ${ACCOUNT_NAMESPACE} does not exist; is deploy/kind/ci-broker.yaml applied?"
  exit 1
fi
info "account namespace: ${ACCOUNT_NAMESPACE}"
# The broker's namespace self-check (PLAT-CITR-25) keeps the account path off
# for an hour when the API server started without this right, so a missing
# RoleBinding is reported here instead of as a test timeout.
if ! kube auth can-i create serviceaccounts --subresource=token -n "${ACCOUNT_NAMESPACE}" \
  --as="system:serviceaccount:${KIND_NAMESPACE}:hypershell-api-server" >/dev/null; then
  error "the API server cannot create ServiceAccount tokens in ${ACCOUNT_NAMESPACE}; apply deploy/kind/ci-broker.yaml and restart the API server"
  exit 1
fi
# A kubeconfig of only the Kind context: the test creates and removes the
# account ServiceAccounts as the cluster administrator.
kind get kubeconfig --name "${KIND_CLUSTER_NAME}" >"${TMP_DIR}/kubeconfig"
chmod 600 "${TMP_DIR}/kubeconfig"
SA_ISSUER="$(kube get --raw /.well-known/openid-configuration | jq -r '.issuer // empty')"
if [[ -z "${SA_ISSUER}" ]]; then
  error "the Kind API server publishes no service-account issuer"
  exit 1
fi

header "Reaching Keycloak, PostgreSQL, and the API server"
kube wait --for=condition=available "deployment/keycloak" -n "${KEYCLOAK_NAMESPACE}" --timeout=180s
port_forward keycloak "${KEYCLOAK_NAMESPACE}" "svc/${KEYCLOAK_SERVICE}" "${CI_BROKER_IT_KEYCLOAK_PORT}:8080"
port_forward database "${DATABASE_NAMESPACE}" "svc/postgres" "${CI_BROKER_IT_DATABASE_PORT}:5432"
port_forward api "${KIND_NAMESPACE}" "svc/hypershell-api-server" "${CI_BROKER_IT_API_PORT}:8000"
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
  exit 1
fi
if ! admin_token; then
  error "could not get a Keycloak administrator token"
  exit 1
fi

header "Ensuring the realm's \"${IDP_ALIAS}\" identity provider trusts ${SA_ISSUER}"
idp="$(jq -cn --arg alias "${IDP_ALIAS}" --arg issuer "${SA_ISSUER}" \
  '{alias: $alias, providerId: "kubernetes", enabled: true, config: {issuer: $issuer}}')"
status="$(kc_admin GET "/realms/${REALM}/identity-provider/instances/${IDP_ALIAS}")"
case "${status}" in
  200)
    if [[ "$(jq -r '.config.issuer // empty' "${TMP_DIR}/response.json")" != "${SA_ISSUER}" ]]; then
      status="$(kc_admin PUT "/realms/${REALM}/identity-provider/instances/${IDP_ALIAS}" "${idp}")"
      if [[ "${status}" != "204" ]]; then
        error "updating the identity provider returned HTTP ${status}"
        exit 1
      fi
      success "updated the identity provider issuer"
    fi
    ;;
  404)
    status="$(kc_admin POST "/realms/${REALM}/identity-provider/instances" "${idp}")"
    if [[ "${status}" != "201" ]]; then
      error "creating the identity provider returned HTTP ${status}"
      exit 1
    fi
    success "created the identity provider"
    ;;
  *)
    error "reading the identity provider returned HTTP ${status}"
    exit 1
    ;;
esac

header "Creating the test CI issuer (disposable realm ${JWKS_REALM})"
# The test holds the private key, so it signs CI tokens with any claims; the
# realm only publishes the public key in its JWKS.
openssl genpkey -algorithm RSA -pkeyopt rsa_keygen_bits:2048 -out "${TMP_DIR}/signing-key.pem" 2>/dev/null
chmod 600 "${TMP_DIR}/signing-key.pem"
openssl req -new -x509 -key "${TMP_DIR}/signing-key.pem" -subj "/CN=${JWKS_REALM}" -days 1 \
  -out "${TMP_DIR}/signing-cert.pem" 2>/dev/null
status="$(kc_admin POST "/realms" "$(jq -cn --arg realm "${JWKS_REALM}" '{id: $realm, realm: $realm, enabled: true}')")"
if [[ "${status}" != "201" ]]; then
  error "creating the disposable realm returned HTTP ${status}"
  exit 1
fi
REALM_CREATED=true
component="$(jq -cn --arg realm "${JWKS_REALM}" \
  --rawfile key "${TMP_DIR}/signing-key.pem" --rawfile cert "${TMP_DIR}/signing-cert.pem" \
  '{name: "ci-broker-it", providerId: "rsa", providerType: "org.keycloak.keys.KeyProvider", parentId: $realm,
    config: {priority: ["200"], enabled: ["true"], active: ["true"], algorithm: ["RS256"],
      privateKey: [$key], certificate: [$cert]}}')"
status="$(kc_admin POST "/realms/${JWKS_REALM}/components" "${component}")"
if [[ "${status}" != "201" ]]; then
  error "importing the test signing key returned HTTP ${status}"
  exit 1
fi
success "the disposable realm publishes the test signing key"

# The control plane's own Keycloak administrator client converges the imported
# clients, as it does in a deployment.
provisioner_id="$(kube get secret hypershell-keycloak-admin -n "${KIND_NAMESPACE}" -o jsonpath='{.data.client-id}' | base64 -d)"
provisioner_secret="$(kube get secret hypershell-keycloak-admin -n "${KIND_NAMESPACE}" -o jsonpath='{.data.client-secret}' | base64 -d)"
if [[ -z "${provisioner_id}" || -z "${provisioner_secret}" ]]; then
  error "Secret hypershell-keycloak-admin in ${KIND_NAMESPACE} has no client-id or client-secret"
  exit 1
fi
db_field() {
  kube get secret hypershell-db-app -n "${KIND_NAMESPACE}" -o jsonpath="{.data.$1}" | base64 -d
}
db_user="$(db_field user)"
db_password="$(db_field password)"
db_name="$(db_field dbname)"
db_sslmode="$(db_field sslmode)"
if [[ -z "${db_user}" || -z "${db_password}" || -z "${db_name}" ]]; then
  error "Secret hypershell-db-app in ${KIND_NAMESPACE} has no user, password, or dbname"
  exit 1
fi
# The URL is written to a file, so the password is never on a command line.
jq -rn --arg user "${db_user}" --arg password "${db_password}" --arg name "${db_name}" \
  --arg port "${CI_BROKER_IT_DATABASE_PORT}" --arg sslmode "${db_sslmode:-disable}" \
  '"postgres://\($user | @uri):\($password | @uri)@127.0.0.1:\($port)/\($name | @uri)?sslmode=\($sslmode | @uri)"' \
  >"${TMP_DIR}/database-url"
chmod 600 "${TMP_DIR}/database-url"

header "Running the CI broker integration test against the Kind API server"
if ! HYPERSHELL_REQUIRE_CI_BROKER_IT=1 \
  KEYCLOAK_INTEGRATION_URL="${KEYCLOAK_URL}" \
  KEYCLOAK_INTEGRATION_REALM="${REALM}" \
  KEYCLOAK_INTEGRATION_CLIENT_ID="${provisioner_id}" \
  KEYCLOAK_INTEGRATION_CLIENT_SECRET="${provisioner_secret}" \
  HYPERSHELL_CI_BROKER_IT_KUBECONFIG="${TMP_DIR}/kubeconfig" \
  HYPERSHELL_CI_BROKER_IT_NAMESPACE="${ACCOUNT_NAMESPACE}" \
  HYPERSHELL_CI_BROKER_IT_API_URL="http://127.0.0.1:${CI_BROKER_IT_API_PORT}" \
  HYPERSHELL_CI_BROKER_IT_DATABASE_URL="$(cat "${TMP_DIR}/database-url")" \
  HYPERSHELL_CI_BROKER_IT_JWKS_REALM="${JWKS_REALM}" \
  HYPERSHELL_CI_BROKER_IT_SIGNING_KEY_FILE="${TMP_DIR}/signing-key.pem" \
  go -C "${REPO_ROOT}/components/control-plane" test ./internal/serviceaccountkeycloak \
  -run '^TestIntegrationCIBrokerExchangesForTwoAccountsUnderOneIdentityProvider$' \
  -count=1 -v -timeout 10m; then
  error "CI broker integration test failed; the API server's broker decisions follow"
  kube logs "deployment/hypershell-api-server" -n "${KIND_NAMESPACE}" --tail=2000 2>/dev/null |
    grep -E 'CI token broker|ci_broker|ciBroker|namespace rights' | tail -n 50 >&2 || true
  exit 1
fi
success "CI broker integration test passed"

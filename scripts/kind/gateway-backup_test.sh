#!/usr/bin/env bash
# Unit tests for scripts/kind/gateway-backup.sh and the Kind gateway backup
# settings (GTW-BKP-18). No cluster required: kube is stubbed.
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
KIND_NAMESPACE="hypershell-test"
# shellcheck source=gateway-backup.sh
source "${SCRIPT_DIR}/gateway-backup.sh"

PASS=0
FAIL=0

assert_eq() {
  local want="$1" got="$2" label="$3"
  if [[ "${want}" == "${got}" ]]; then
    PASS=$((PASS + 1))
  else
    FAIL=$((FAIL + 1))
    printf 'FAIL: %s (want=%q got=%q)\n' "${label}" "${want}" "${got}"
  fi
}

assert_ok() {
  local label="$1"
  shift
  if "$@"; then
    PASS=$((PASS + 1))
  else
    FAIL=$((FAIL + 1))
    printf 'FAIL: %s (expected success)\n' "${label}"
  fi
}

assert_fail() {
  local label="$1"
  shift
  if "$@"; then
    FAIL=$((FAIL + 1))
    printf 'FAIL: %s (expected failure)\n' "${label}"
  else
    PASS=$((PASS + 1))
  fi
}

TMP="$(mktemp -d)"
trap 'rm -rf "${TMP}"' EXIT

# --- generate_kek: 32 random bytes, base64 on one line ---
kek="$(generate_kek)"
assert_eq "44" "${#kek}" "KEK is 44 base64 characters"
decoded_len="$(printf '%s' "${kek}" | base64 -d 2>/dev/null | wc -c | tr -d ' ')" ||
  decoded_len="$(printf '%s' "${kek}" | base64 -D | wc -c | tr -d ' ')"
assert_eq "32" "${decoded_len}" "KEK decodes to 32 bytes"
assert_ok "two KEKs differ" test "${kek}" != "$(generate_kek)"
assert_eq "16" "$(random_hex 8 | wc -c | tr -d ' ')" "random_hex 8 prints 16 characters"

# --- render_admission_policy: names this environment's controller only ---
rendered="$(render_admission_policy)"
assert_fail "no placeholder left in the rendered policy" grep -q '__KIND_NAMESPACE__' <<<"${rendered}"
assert_ok "the rendered policy allows the environment's controller" \
  grep -q "'system:serviceaccount:hypershell-test:hypershell-controller'" <<<"${rendered}"
assert_ok "the rendered policy keeps the GitOps policy name" \
  grep -q 'name: hypershell-gateway-backup-agent' <<<"${rendered}"
assert_ok "only the Job controller may create agent Pods" \
  grep -q "system:serviceaccount:kube-system:job-controller" <<<"${rendered}"

# --- ensure_kek_secret: never replaces an existing key ---
KUBE_LOG="${TMP}/kube.log"
STUB_SECRET_EXISTS=true
STUB_KEK="existing"
kube() {
  printf '%s\n' "$*" >> "${KUBE_LOG}"
  case "$1 $2" in
    "get secret")
      [[ "${STUB_SECRET_EXISTS}" == "true" ]] || return 1
      if [[ "$*" == *go-template* ]]; then printf '%s' "${STUB_KEK}"; fi
      return 0 ;;
    "create secret")
      # The value must arrive as a file, never on argv.
      if [[ "$*" == *--from-literal* ]]; then echo "secret value on argv" >&2; return 1; fi
      printf 'kind: Secret\n'
      return 0 ;;
    "apply -f") cat >/dev/null; return 0 ;;
  esac
  return 0
}

: > "${KUBE_LOG}"
ensure_kek_secret hypershell-backup-kek >/dev/null
assert_fail "an existing KEK is reused, not re-created" grep -q '^create secret' "${KUBE_LOG}"

: > "${KUBE_LOG}"
STUB_SECRET_EXISTS=false
ensure_kek_secret hypershell-backup-kek >/dev/null
assert_ok "a missing KEK is created" grep -q '^create secret generic hypershell-backup-kek -n hypershell-test --from-file=' "${KUBE_LOG}"

: > "${KUBE_LOG}"
STUB_SECRET_EXISTS=true
STUB_KEK=""
ensure_kek_secret hypershell-backup-agent-kek >/dev/null
assert_ok "a KEK Secret without a kek key is filled in" grep -q '^create secret generic hypershell-backup-agent-kek' "${KUBE_LOG}"

# --- The Kind overlay, the store manifest and this script agree ---
overlay="${REPO_ROOT}/deploy/kind/kustomization.yaml"
env_value() {
  grep -A1 "name: $1\$" "${overlay}" | sed -n 's/^ *value: *"\{0,1\}\([^"]*\)"\{0,1\}$/\1/p' | head -1
}
bucket="$(env_value HYPERSHELL_BACKUP_STORE_BUCKET)"
assert_eq "hypershell-backups" "${bucket}" "the Kind controller has a backup store bucket"
assert_ok "the store creates the controller's bucket" \
  grep -q "\"/data/${bucket}\"" "${BACKUP_STORE_MANIFEST}"
assert_eq "http://${BACKUP_STORE_DEPLOYMENT}.${BACKUP_STORE_NS}.svc.cluster.local:9000" \
  "$(env_value HYPERSHELL_BACKUP_STORE_ENDPOINT)" "the endpoint names the stand-in store Service"
assert_eq "secret" "$(env_value HYPERSHELL_BACKUP_KEK_PROVIDER)" "Kind uses secret KEKs"
assert_ok "the Kind controller advertises purpose/gateway-backup with its bucket (GTW-BKP-04)" \
  grep -q 'purpose/gateway-backup' <<<"$(env_value HYPERSHELL_MANAGED_CLUSTER_CAPABILITIES)"
assert_ok "the agent egress CIDRs are set" test -n "$(env_value HYPERSHELL_BACKUP_AGENT_EGRESS_CIDRS)"

# --- The Vault fixture creates the backup agent role and policy (section 5.5) ---
vault_script="${REPO_ROOT}/scripts/cluster/vault.sh"
assert_ok "vault.sh writes policy openshell-gateway-backup" \
  grep -q 'vault policy write openshell-gateway-backup -' "${vault_script}"
assert_ok "vault.sh binds role openshell-gateway-backup to its ServiceAccount" \
  grep -q 'bound_service_account_names="openshell-gateway-backup"' "${vault_script}"
assert_ok "the backup role has token_max_ttl 900" grep -q 'token_max_ttl=900' "${vault_script}"
# bash 3.2 cannot source a process substitution, so eval the function body.
eval "$(sed -n '/^backup_policy() {/,/^}/p' "${vault_script}")"
policy="$(backup_policy auth_kubernetes_x)"
assert_ok "the backup policy grants create, read and update on data" \
  grep -q 'capabilities = \["create", "read", "update"\]' <<<"${policy}"
assert_ok "the backup policy grants list on metadata" grep -q 'capabilities = \["list"\]' <<<"${policy}"
assert_fail "the backup policy grants no delete" grep -q 'delete' <<<"${policy}"
assert_ok "the backup policy is templated on the token's namespace" \
  grep -q 'openshell-gw/{{identity.entity.aliases.auth_kubernetes_x.metadata.service_account_namespace}}/metadata/openshell/provider-credentials/\*' <<<"${policy}"

echo "Kind gateway backup tests: ${PASS} passed, ${FAIL} failed"
if ((FAIL > 0)); then
  exit 1
fi

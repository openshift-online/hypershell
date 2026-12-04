#!/usr/bin/env bash
# gateway-backup.sh - set up gateway backup and restore in the Kind environment
# (specs/platform/gateway-backup-restore.spec.md, GTW-BKP-04, GTW-BKP-06 and
# GTW-BKP-18), so backup and restore run through the same code paths as on IBM
# Cloud:
#
#   1. the stand-in S3-compatible backup store (deploy/kind/gateway-backup/
#      backup-store.yaml) with bucket hypershell-backups, its root credentials
#      generated on the first run and kept in Secret backup-store/backup-store-root;
#   2. the controller's Secrets in KIND_NAMESPACE: hypershell-backup-store (the
#      store credentials, files access_key_id and secret_access_key) and the two
#      "secret" mode key-encryption keys hypershell-backup-kek and
#      hypershell-backup-agent-kek (file kek: 32 random bytes, base64). The keys
#      are generated on the first run and reused afterwards, so earlier backups
#      stay readable. Nothing here is committed;
#   3. the ValidatingAdmissionPolicy hypershell-gateway-backup-agent
#      (deploy/kind/gateway-backup/admission-policy.yaml), rendered with this
#      environment's controller ServiceAccount as the allowed requester.
#
# The controller settings that point at the store (bucket, endpoint, region, KEK
# provider, agent egress CIDRs, purpose/gateway-backup capability) are in
# deploy/kind/kustomization.yaml. The Vault role openshell-gateway-backup is
# created by scripts/cluster/vault.sh. Idempotent: safe to re-run.
#
# Run by scripts/kind/up.sh before the overlay is applied: the controller exits at
# startup when the bucket is set and these Secrets are missing.
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=lib.sh
source "${SCRIPT_DIR}/lib.sh"

BACKUP_STORE_NS="backup-store"
BACKUP_STORE_DEPLOYMENT="s3"
BACKUP_STORE_ROOT_SECRET="backup-store-root"
BACKUP_STORE_MANIFEST="${REPO_ROOT}/deploy/kind/gateway-backup/backup-store.yaml"
BACKUP_ADMISSION_POLICY="${REPO_ROOT}/deploy/kind/gateway-backup/admission-policy.yaml"
CONTROLLER_STORE_SECRET="hypershell-backup-store"
CONTROLLER_KEK_SECRET="hypershell-backup-kek"
CONTROLLER_AGENT_KEK_SECRET="hypershell-backup-agent-kek"

# random_hex N prints 2N lowercase hex characters from N random bytes.
random_hex() {
  od -An -N"$1" -tx1 /dev/urandom | tr -d ' \n'
}

# generate_kek prints 32 random bytes, base64 encoded on one line (GTW-BKP-04).
generate_kek() {
  head -c 32 /dev/urandom | base64 | tr -d '\n'
}

# render_admission_policy prints the admission policy with this environment's
# controller ServiceAccount namespace substituted.
render_admission_policy() {
  sed "s|__KIND_NAMESPACE__|${KIND_NAMESPACE}|g" "${BACKUP_ADMISSION_POLICY}"
}

secret_exists() {
  kube get secret "$2" -n "$1" >/dev/null 2>&1
}

# secret_value NAMESPACE NAME KEY prints the decoded value of one Secret key.
secret_value() {
  kube get secret "$2" -n "$1" -o go-template="{{index .data \"$3\" | base64decode}}"
}

# apply_secret_from_dir NAMESPACE NAME DIR creates or updates a generic Secret
# with one key per file in DIR. Values are passed as files, never on argv.
apply_secret_from_dir() {
  kube create secret generic "$2" -n "$1" --from-file="$3" \
    --dry-run=client -o yaml | kube apply -f - >/dev/null
}

ensure_store_root_credentials() {
  if secret_exists "${BACKUP_STORE_NS}" "${BACKUP_STORE_ROOT_SECRET}"; then
    success "Backup store credentials '${BACKUP_STORE_ROOT_SECRET}' already exist - reusing them"
    return 0
  fi
  local dir
  dir="$(mktemp -d)"
  ( umask 077
    printf 'hsbk%s' "$(random_hex 8)" > "${dir}/access_key_id"
    random_hex 24 > "${dir}/secret_access_key" )
  apply_secret_from_dir "${BACKUP_STORE_NS}" "${BACKUP_STORE_ROOT_SECRET}" "${dir}"
  rm -rf "${dir}"
  success "Backup store credentials '${BACKUP_STORE_ROOT_SECRET}' created"
}

# ensure_controller_store_secret copies the store credentials into the
# controller's namespace on every run, so a re-created store and the controller
# never disagree.
ensure_controller_store_secret() {
  local dir key
  dir="$(mktemp -d)"
  for key in access_key_id secret_access_key; do
    ( umask 077; secret_value "${BACKUP_STORE_NS}" "${BACKUP_STORE_ROOT_SECRET}" "${key}" > "${dir}/${key}" )
    if [[ ! -s "${dir}/${key}" ]]; then
      rm -rf "${dir}"
      error "Secret ${BACKUP_STORE_NS}/${BACKUP_STORE_ROOT_SECRET} has no ${key}; delete it and re-run kind-up"
      exit 1
    fi
  done
  apply_secret_from_dir "${KIND_NAMESPACE}" "${CONTROLLER_STORE_SECRET}" "${dir}"
  rm -rf "${dir}"
  success "Backup store Secret '${CONTROLLER_STORE_SECRET}' synced into ${KIND_NAMESPACE}"
}

# ensure_kek_secret NAME creates a "secret" mode KEK Secret once. An existing
# key is never replaced: backups sealed under it would become unreadable.
ensure_kek_secret() {
  local name="$1" dir
  if secret_exists "${KIND_NAMESPACE}" "${name}" && \
     [[ -n "$(secret_value "${KIND_NAMESPACE}" "${name}" kek 2>/dev/null || true)" ]]; then
    success "Key-encryption key '${name}' already exists - reusing it"
    return 0
  fi
  dir="$(mktemp -d)"
  ( umask 077; generate_kek > "${dir}/kek" )
  apply_secret_from_dir "${KIND_NAMESPACE}" "${name}" "${dir}"
  rm -rf "${dir}"
  success "Key-encryption key '${name}' created"
}

deploy_backup_store() {
  info "Deploying the stand-in S3 backup store in namespace '${BACKUP_STORE_NS}'..."
  kube create namespace "${BACKUP_STORE_NS}" --dry-run=client -o yaml | kube apply -f - >/dev/null
  ensure_store_root_credentials
  kube apply -f "${BACKUP_STORE_MANIFEST}" >/dev/null
  if ! kube rollout status "deployment/${BACKUP_STORE_DEPLOYMENT}" -n "${BACKUP_STORE_NS}" --timeout=180s; then
    error "Backup store did not become ready"
    kube logs -n "${BACKUP_STORE_NS}" "deployment/${BACKUP_STORE_DEPLOYMENT}" --all-containers --tail=50 || true
    exit 1
  fi
  success "Backup store ready at http://${BACKUP_STORE_DEPLOYMENT}.${BACKUP_STORE_NS}.svc.cluster.local:9000"
}

apply_admission_policy() {
  info "Applying admission policy hypershell-gateway-backup-agent (allowed controller: ${KIND_NAMESPACE}/hypershell-controller)..."
  render_admission_policy | kube apply -f - >/dev/null
  success "Admission policy hypershell-gateway-backup-agent applied"
}

main() {
  header "Gateway backup store"
  deploy_backup_store
  ensure_controller_store_secret
  ensure_kek_secret "${CONTROLLER_KEK_SECRET}"
  ensure_kek_secret "${CONTROLLER_AGENT_KEK_SECRET}"
  apply_admission_policy
}

if [[ "${BASH_SOURCE[0]}" == "$0" ]]; then
  main "$@"
fi

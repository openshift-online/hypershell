#!/usr/bin/env bash
# Exercise the locked init decision with the exit codes returned by Vault.
set -euo pipefail
here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
export VAULT_KUBECTL="$tmp/kube" TEST_DIR="$tmp"
cat > "$VAULT_KUBECTL" <<'EOF'
#!/usr/bin/env bash
set -eu
case "$*" in
  "apply -f -") cat >/dev/null ;;
  *"get pod "*"metadata.name"*) echo vault-test ;;
  *"get pod "*"status.phase"*) echo Running ;;
  *"create configmap openshell-gateway-vault-reconcile-lock"*) touch "$TEST_DIR/locked" ;;
  *"vault status"*)
    if [[ -e $TEST_DIR/locked && $TEST_STATE == unavailable ]]; then exit 1; fi
    printf 'Initialized     %s\nSealed          true\n' "$TEST_STATE"
    exit 2 ;;
  *"get secret openshell-gateway-vault-unseal"*) printf 'fixture' | base64 ;;
  *"vault operator unseal "*) echo unseal > "$TEST_DIR/action"; exit 42 ;;
  *"vault operator init"*) echo init > "$TEST_DIR/action"; exit 42 ;;
esac
EOF
chmod +x "$VAULT_KUBECTL"
for state in true false unavailable; do
  rm -f "$tmp/locked"
  echo none > "$tmp/action"
  if TEST_STATE="$state" bash "$here/vault.sh" > "$tmp/log" 2>&1; then
    echo "Unexpected success with stubbed Vault" >&2
    exit 1
  fi
  case "$state" in
    true) expected=unseal ;;
    false) expected=init ;;
    unavailable) expected=none ;;
  esac
  if [[ ! -e $tmp/locked || $(cat "$tmp/action") != "$expected" ]]; then
    echo "Vault initialized=$state: expected $expected, got $(cat "$tmp/action")" >&2
    exit 1
  fi
done

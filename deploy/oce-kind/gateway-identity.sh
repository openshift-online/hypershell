#!/usr/bin/env bash
# Give OCE its own openshell-admin identity on the managed dev-gateway.
# OCE creates its Workspaces through the gateway API, and only the admin tier can
# create them gateway-wide (docs/runbooks/oce-gateway.md, Path A step 4). The
# client secret is returned once, so the credential bundle is written to the
# private state directory and reused on later runs.
set -euo pipefail
set +x
umask 077
: "${OCE_KIND_STATE:?Set OCE_KIND_STATE}"
: "${HYPERSHELL_REPO:?Set HYPERSHELL_REPO}"
export KUBECONFIG="$OCE_KIND_STATE/kubeconfig"
k=(kubectl --kubeconfig "$KUBECONFIG" --context kind-hypershell-oce)
fail() { printf '%s\n' "$*" >&2; exit 1; }

bundle="$OCE_KIND_STATE/gateway-service-account.json"
if [[ -s $bundle ]]; then
  jq -e '.credential | (.client_id, .client_secret, .token_endpoint, .audience) | strings | length > 0' \
    "$bundle" >/dev/null || fail "$bundle is incomplete; recover it or delete the oce service account and the file."
  echo 'Reusing the saved OCE gateway service account.'
  exit 0
fi
read -r gateway_namespace < "$OCE_KIND_STATE/gateway-namespace"
read -r keycloak_host < "$OCE_KIND_STATE/keycloak-host"

work=$(mktemp -d "$OCE_KIND_STATE/gateway-identity.XXXXXX")
pf_pid=""
cleanup() {
  [[ -z $pf_pid ]] || kill "$pf_pid" 2>/dev/null || true
  rm -rf "$work"
}
trap cleanup EXIT

# Trust Keycloak through the same CA bundle the gateway uses to validate its tokens.
"${k[@]}" -n "$gateway_namespace" get configmap gateway-trusted-ca -o json |
  jq -er '.data["ca.crt"]' > "$work/keycloak-ca.crt"
token_url="https://$keycloak_host/realms/hypershell/protocol/openid-connect/token"
# The local development admin; this environment's standard credentials.
curl -fsS --cacert "$work/keycloak-ca.crt" -X POST "$token_url" \
  -d grant_type=password -d client_id=hypershell-frontend -d username=admin -d password=admin |
  jq -er .access_token > "$work/token"

port=$(( (RANDOM % 20000) + 20000 ))
"${k[@]}" -n hypershell-system port-forward svc/hypershell-api-server "$port:8000" > "$work/port-forward.log" 2>&1 &
pf_pid=$!
api="http://localhost:$port"
for attempt in {1..30}; do
  curl -fsS -o /dev/null "$api/api/hypershell/v1/gateways" -H "Authorization: Bearer $(cat "$work/token")" 2>/dev/null && break
  [[ $attempt != 30 ]] || { cat "$work/port-forward.log" >&2; fail 'The HyperShell API did not answer through the port-forward.'; }
  sleep 1
done

gateways=$(curl -fsS "$api/api/hypershell/v1/gateways" -H "Authorization: Bearer $(cat "$work/token")")
gateway_id=$(jq -er --arg ns "$gateway_namespace" \
  '[.items[] | select(.namespace == $ns)] | if length == 1 then first.id else error("gateway not found") end' <<< "$gateways") ||
  fail "No HyperShell gateway owns namespace $gateway_namespace."
mode=$(jq -r --arg id "$gateway_id" '.items[] | select(.id == $id) | .workspace_mode' <<< "$gateways")
[[ $mode == managed ]] ||
  fail "dev-gateway is in $mode workspace mode, which is immutable; OCE needs a managed gateway. Use a fresh OCE cluster."

# A private hsctl configuration: the shared one may point at another environment.
export HYPERSHELL_CONFIG="$work/hsctl.json"
(cd "$HYPERSHELL_REPO/components/cli" && go build -o "$work/hsctl" ./cmd/hsctl)
"$work/hsctl" login --url "$api" --token-file "$work/token" >/dev/null
# Creation is refused until the gateway is ready, so retry for a while.
for attempt in {1..60}; do
  if "$work/hsctl" create serviceAccount --gateway-id "$gateway_id" --name oce --role openshell-admin \
    --description 'OpenClaw Enterprise (make kind-up-with-oce)' --output-file "$work/bundle.json" 2> "$work/create.log"; then
    mv "$work/bundle.json" "$bundle"
    printf 'Created OCE gateway service account %s.\n' "$(jq -r .client_id "$bundle")"
    exit 0
  fi
  rm -f "$work/bundle.json"
  grep -q 'service_account_name_exists\|already uses this name' "$work/create.log" &&
    fail "Service account oce already exists on $gateway_id but its credential bundle is missing; delete it with hsctl and rerun."
  [[ $attempt != 60 ]] || { cat "$work/create.log" >&2; fail 'Could not create the OCE gateway service account.'; }
  sleep 5
done

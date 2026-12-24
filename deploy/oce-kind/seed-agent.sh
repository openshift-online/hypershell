#!/usr/bin/env bash
set -euo pipefail
set +x
umask 077
: "${OCE_REPO:?Set OCE_REPO}"
: "${OCE_KIND_STATE:?Set OCE_KIND_STATE}"
: "${ENMAAS_API_KEY_FILE:?Set ENMAAS_API_KEY_FILE}"
export RUN_DIR="$OCE_KIND_STATE" KUBECONFIG="$OCE_KIND_STATE/kubeconfig" CONTEXT=kind-hypershell-oce
export PLATFORM_NS=oce-system RELEASE=oce
export OCE_CHART="$OCE_REPO/deploy/helm/openclaw-enterprise"
export INSTALLATION_FILE="$RUN_DIR/installation.json" VALUES_FILE="$RUN_DIR/values.json"
export OCC_SERVICE_KEY_FILE="$RUN_DIR/initial-admin-service-key.json"
# shellcheck source=lock.sh
source "$(dirname -- "${BASH_SOURCE[0]}")/lock.sh"
exec 9>"$RUN_DIR/seed-agent.lock"
try_lock 9 || { echo 'Another Codex seed is running.' >&2; exit 1; }
assets="$OCE_REPO/docs/snippets/openshell-quickstart"
cp "$assets/request.mts" "$RUN_DIR/request.mts"
# The upstream helper allows only Namespace paths; the EnMaaS Static Template is created at /connection-templates.
python3 -c '
import sys
from pathlib import Path
path = Path(sys.argv[1])
old = "const namespacePath = /^\\/namespaces(?:\\/|$)/;"
text = path.read_text()
if text.count(old) != 1:
    raise SystemExit("Unexpected OCE request helper; cannot allow /connection-templates.")
path.write_text(text.replace(old, "const namespacePath = /^\\/(?:namespaces|connection-templates)(?:\\/|$)/;"))
' "$RUN_DIR/request.mts"
mkdir -p "$RUN_DIR/kubernetes"
cp "$assets/kubernetes/trusted-envoy-peers.sh" "$RUN_DIR/kubernetes/"
# OCE's network helper, wrapped to select this HyperShell gateway's Workspace namespaces.
cp "$assets/kubernetes/service-policies.py" "$RUN_DIR/kubernetes/oce-service-policies.py"
cp "$(dirname -- "${BASH_SOURCE[0]}")/service-policies.py" "$RUN_DIR/kubernetes/service-policies.py"
cp "$OCE_REPO/docs/snippets/openshell-quickstart/chat.mts" "$RUN_DIR/chat.mts"
source "$assets/operator-session.sh"
source "$assets/platform-kubernetes.sh"
read -r namespace < "$RUN_DIR/namespace-id"
export OPENSHELL_NAMESPACE TENANT_NAMESPACE
read -r OPENSHELL_NAMESPACE < "$RUN_DIR/gateway-namespace"
base="/namespaces/$namespace"
TENANT_NAMESPACE=$(kube get ns -l "openclaw.dev/namespace=$namespace" -o json |
  jq -er '.items|select(length==1)|first.metadata.name')
export ENVOY_IMAGE
ENVOY_IMAGE=$(kube -n oce-system get envoyproxy oce-agent-gateways -o json |
  jq -er '.spec.provider.kubernetes.envoyDeployment.container.image')
request GET "$base" | jq -e '.data.status=="ready"' >/dev/null

model_host=api.enmaas.devshift.net
model_url=https://$model_host/v1
# A Template-backed model route needs one Installation ceiling entry for the stock Codex binary of this node's arch.
case $(kube get nodes -o jsonpath='{.items[0].status.nodeInfo.architecture}') in
  amd64) codex_triple=x86_64-unknown-linux-musl ;;
  arm64) codex_triple=aarch64-unknown-linux-musl ;;
  *) echo 'Unsupported node architecture for Codex.' >&2; exit 1 ;;
esac
codex_binary=$(grep -oE "\"/app/[^\"]*/$codex_triple/bin/codex\"" \
  "$OCE_REPO/apps/controller/src/drivers/sandbox/openshell/codex-artifacts.ts" | tr -d '"')
[[ -n $codex_binary && $codex_binary != *$'\n'* ]] || { echo 'Cannot find the stock Codex binary in the OCE source.' >&2; exit 1; }
jq --arg url "$model_url" --arg host "$model_host" --arg binary "$codex_binary" \
  '.drivers.compute.configuration.runtime.modelProvider={protocol:"openai-responses",baseUrl:$url} |
   .sandboxNetworkPolicyCeiling=[{id:"kind-codex-enmaas",binary:$binary,host:$host,ports:[{from:443,to:443}]}]' \
  "$INSTALLATION_FILE" > "$RUN_DIR/installation-enmaas.json"
if ! cmp -s "$RUN_DIR/installation-enmaas.json" "$INSTALLATION_FILE"; then
  INSTALLATION_FILE="$RUN_DIR/installation-enmaas.json" upgrade_installation
  mv "$RUN_DIR/installation-enmaas.json" "$INSTALLATION_FILE"
else
  rm "$RUN_DIR/installation-enmaas.json"
fi

# These two APIs have no idempotency key. Retain uncertain writes for inspection, never replay them.
create_once() {
  local record="$RUN_DIR/$1.json" path=$2 id
  if [[ -e $record ]]; then
    cat >/dev/null
    id=$(jq -er '.data.id' "$record")
    request GET "$path/$id" > "$record.live"
    jq -e --slurpfile saved "$record" '.data.id==$saved[0].data.id' "$record.live" >/dev/null
    return
  fi
  if [[ -e $record.pending ]]; then
    cat >/dev/null
    printf 'Unconfirmed creation: %s. Read back %s and recover its response before retrying; do not blindly delete the pending file.\n' "$record.pending" "$path" >&2
    return 1
  fi
  request POST "$path" --data-binary @- > "$record.pending"
  jq -e '.data.id | strings | length>0' "$record.pending" >/dev/null
  mv "$record.pending" "$record"
}
# TokenService holds the key. A namespace Static Template approves only the EnMaaS Responses request.
jq -n --arg ns "$namespace" --arg host "$model_host" \
  '{mode:"static",displayName:"kind-codex-enmaas",namespaceId:$ns,
    destinations:[{host:$host,port:443,path:"/v1/responses",method:"POST"}]}' |
  create_once codex-template /connection-templates
template=$(jq -er '.data.id' "$RUN_DIR/codex-template.json")
jq -n --rawfile token "$ENMAAS_API_KEY_FILE" --arg template "$template" \
  '{name:"kind-codex-enmaas",type:"static",config:{},connectionTemplateId:$template,
    secret:($token|gsub("^\\s+|\\s+$";""))}|select(.secret|length>0)' |
  create_once codex-source "$base/credential-sources"
modelSource=$(jq -er '.data.id' "$RUN_DIR/codex-source.json")
request GET "$base/credential-sources/$modelSource" |
  jq -e '.data | .state=="ready" and .type=="static"' >/dev/null

# Guided provisioning refuses managed Sources, so create the Agent directly.
jq -n --arg model gpt-6-luna -f "$assets/codex-configuration.jq" |
  create_once codex-configuration "$base/configurations"
cfg=$(jq -er '.data.id' "$RUN_DIR/codex-configuration.json")
generation=$(jq -er '.data.generation' "$RUN_DIR/codex-configuration.json")
jq -n --arg cfg "$cfg" --argjson generation "$generation" --arg source "$modelSource" \
  '{name:"codex-test",configurationId:$cfg,expectedConfigurationGeneration:$generation,
    executionMode:"dedicated",gatewayManagedMode:true,nativeAdmin:true,
    harnessAuth:{method:"credential_source",sourceId:$source},credentialSources:[{sourceId:$source}]}' |
  create_once codex-agent "$base/agents"
agent=$(jq -er '.data.id' "$RUN_DIR/codex-agent.json")
principal=$(jq -er '.data.servicePrincipalId' "$RUN_DIR/codex-agent.json")
# The Agent's principal may operate only its model Source.
jq -n '{name:"codex-test-sources",permissions:[{action:"operate",resourceKind:"credential_source"}]}' |
  create_once codex-role "$base/iam/roles"
role=$(jq -er '.data.id' "$RUN_DIR/codex-role.json")
jq -n --arg p "$principal" --arg r "$role" --arg s "$modelSource" \
  '{subjectKind:"identity",subjectId:$p,roleId:$r,resourceKind:"credential_source",resourceId:$s}' |
  create_once codex-binding "$base/iam/access-bindings"
if [[ ! -s $RUN_DIR/codex-transport.json ]]; then
  request POST "$base/agents/$agent/runtime-credentials" --data '{}' > "$RUN_DIR/codex-transport.tmp"
  mv "$RUN_DIR/codex-transport.tmp" "$RUN_DIR/codex-transport.json"
fi
# Deploy once; a rerun waits for the recorded revision instead of creating another.
if [[ -s $RUN_DIR/requested-revision ]]; then
  wait_deployment "$(cat "$RUN_DIR/requested-revision")"
else
  deploy_and_wait
fi
printf '%s\n' "$agent" > "$RUN_DIR/codex-agent-id"
printf 'Checking codex-test (gpt-6-luna) through the OCE gateway...\n'
printf '%s\n' 'Reply with OCE_READY.' > "$RUN_DIR/codex-prompt"
turn "$RUN_DIR/codex-prompt" > "$RUN_DIR/codex-result.json"
jq -e '.outcome.status=="ok" and (.outcome.terminalReply.text|contains("OCE_READY"))' "$RUN_DIR/codex-result.json" >/dev/null
printf 'Codex agent answered OCE_READY.\n'

#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=lib.sh
source "${SCRIPT_DIR}/lib.sh"
# shellcheck source=cloud-provider.sh
source "${SCRIPT_DIR}/cloud-provider.sh"

header "Port Forwarding"
require_cluster
if [[ ${KIND_NO_SUDO:-} == true ]]; then HAVE_SUDO=false; fi

use_kind_kubeconfig

PROXY_CONTAINER=$(gateway_proxy)
if [[ ${KIND_RESTART_CPK:-} == true ]] || cpk_stale_listener "${PROXY_CONTAINER}"; then
  pid=$(cpk_pid)
  start_cpk "$pid"
  [[ ${CPK_RUNNING:-} == true ]] || exit 1
  info "Waiting for the replacement ${KIND_CLUSTER_NAME} gateway to serve HTTPS..."
  for attempt in {1..60}; do
    PROXY_CONTAINER=$(gateway_proxy)
    if [[ -n $PROXY_CONTAINER ]]; then
      GATEWAY_PORT=$(gateway_port "$PROXY_CONTAINER" 2>/dev/null || true)
      GW_IP=$(kube get gateway hypershell-gw -n "${KIND_NAMESPACE}" \
        -o jsonpath='{.status.addresses[0].value}' 2>/dev/null || true)
      # Gateway status can still contain the previous proxy's IP after restart.
      if [[ -n $GATEWAY_PORT && -n $GW_IP ]] &&
         "${CONTAINER_ENGINE}" inspect --format '{{range .NetworkSettings.Networks}}{{println .IPAddress}}{{end}}' "$PROXY_CONTAINER" |
           grep -Fxq "$GW_IP" &&
         gateway_https_ready "$GATEWAY_PORT"; then
        break
      fi
    fi
    if [[ $attempt == 60 ]]; then
      error "Gateway HTTPS or address did not become ready - check ${CPK_LOG}"
      exit 1
    fi
    sleep 2
  done
elif [[ -n $PROXY_CONTAINER ]]; then
  GATEWAY_PORT=$(gateway_port "$PROXY_CONTAINER")
  if [[ -z $GATEWAY_PORT ]]; then
    error "Could not discover HTTPS port mapping from proxy container"
    exit 1
  fi
  GW_IP=$(kube get gateway hypershell-gw -n "${KIND_NAMESPACE}" \
    -o jsonpath='{.status.addresses[0].value}' 2>/dev/null || true)
else
  info "No cloud-provider-kind proxy for ${KIND_CLUSTER_NAME} - using kubectl port-forward"
  start_kubectl_port_forwards
  exit 0
fi

info "Discovered port: 443 -> ${GATEWAY_PORT}"
if [[ ${HAVE_SUDO:-true} == true ]]; then
  sudo -v || { error "sudo is required to repair host port 443 (set KIND_NO_SUDO=true to skip)"; exit 1; }
fi
stop_port_forward
start_port_forward "${GATEWAY_PORT}"
if [[ -n $GW_IP ]]; then
  patch_cluster_coredns "$GW_IP"
else
  warn "Could not read gateway IP from status - skipping in-cluster CoreDNS sync"
fi
[[ ${PORT_FORWARD_ACTIVE:-} == true || ${HAVE_SUDO:-true} == false ]]

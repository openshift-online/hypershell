#!/usr/bin/env bash
# Shared by kind-up and kind-fix-ports after sourcing lib.sh.
CPK_GATEWAY_LABEL=io.x-k8s.cloud-provider-kind.gateway.name

# The provider runs one proxy per Gateway, across all local Kind clusters.
# An empty result permits kubectl fallback. A failed or ambiguous lookup does not.
gateway_proxy() {
  local id key="${KIND_CLUSTER_NAME}/${KIND_NAMESPACE}/hypershell-gw"
  id=$("${CONTAINER_ENGINE}" ps -q --filter "label=${CPK_GATEWAY_LABEL}=${key}") || return 1
  if [[ $id == *$'\n'* ]]; then
    error "Multiple cloud-provider-kind proxies for ${key}"
    return 1
  fi
  printf '%s\n' "$id"
}

gateway_port() {
  "${CONTAINER_ENGINE}" port "$1" 443/tcp |
    awk -F: '/^(0\.0\.0\.0|127\.0\.0\.1):[0-9]+$/ && !port {port=$NF} END {if (port) print port}'
}

# Check the TLS listener via loopback and the Keycloak SNI. The local cert
# is self-signed and any HTTP status proves that Envoy has loaded its listener.
gateway_https_ready() {
  curl -ksS --noproxy '*' --max-time 3 --connect-to "${KEYCLOAK_HOSTNAME}:443:127.0.0.1:$1" \
    -o /dev/null "https://${KEYCLOAK_HOSTNAME}/" 2>/dev/null
}

# A macOS network change can strand the provider's xDS socket on a removed
# interface. Require both a stale address in the selected Envoy bootstrap
# and failed HTTPS. A transient application failure alone is insufficient.
cpk_stale_listener() {
  local address interfaces port
  [[ $(uname -s) == Darwin && -n $1 ]] || return 1
  address=$("${CONTAINER_ENGINE}" inspect --format '{{range .Config.Cmd}}{{println .}}{{end}}' "$1" |
    awk '
      $1 == "cluster_name:" && $2 == "xds_cluster" {xds=1}
      xds && $1 == "address:" && $2 ~ /^[0-9]+[.][0-9]+[.][0-9]+[.][0-9]+$/ {print $2; xds=0}
    ') || return 1
  [[ -n $address && $address != 0.0.0.0 && $address != *$'\n'* ]] || return 1
  interfaces=$(ifconfig -a | awk '$1 == "inet" {print $2}') || return 1
  if [[ -z $interfaces ]] || grep -Fxq "$address" <<< "$interfaces"; then return 1; fi
  port=$(gateway_port "$1") || return 1
  [[ -n $port ]] || return 1
  command -v curl >/dev/null || return 1
  if gateway_https_ready "$port"; then return 1; fi
  warn "Gateway HTTPS failed and its xDS address ${address} is no longer on this Mac"
}

# Match the executable at the start of argv, excluding sudo and shell wrappers.
# Linux pgrep -x truncates this executable name to 15 characters.
cpk_pid() {
  local pid
  if [[ $(uname -s) == Darwin ]]; then
    pid=$(pgrep -x cloud-provider-kind) || [[ $? == 1 ]] || return 1
  else
    pid=$(pgrep -f '^([^[:space:]]*/)?cloud-provider-kind([[:space:]]|$)') || [[ $? == 1 ]] || return 1
  fi
  if [[ $pid == *$'\n'* ]]; then
    error "Multiple cloud-provider-kind processes found - cannot safely select one"
    return 1
  fi
  printf '%s\n' "$pid"
}

# Pass the running PID for a restart. Check prerequisites before interrupting
# any gateways. macOS requires root and Docker Desktop may use a per-user socket.
start_cpk() {
  local pid=${1:-} binary stale current endpoint
  local -a privileged=(sudo -n -E)
  binary=$(command -v cloud-provider-kind) || {
    error "cloud-provider-kind not found - run make kind-prereqs"
    return 1
  }
  if [[ -n $pid ]]; then
    warn "Restarting the shared cloud-provider-kind briefly interrupts all local Kind gateways"
  fi
  if [[ $(uname -s) == Darwin ]]; then
    if [[ ${HAVE_SUDO:-true} == false ]]; then
      warn "cloud-provider-kind requires sudo on macOS"
      return 0
    fi
    if [[ $(basename "${CONTAINER_ENGINE}") == docker ]]; then
      endpoint=${DOCKER_HOST:-$("${CONTAINER_ENGINE}" context inspect --format '{{.Endpoints.docker.Host}}')}
      [[ -n $endpoint ]] || { error "No Docker endpoint for cloud-provider-kind"; return 1; }
      privileged=(sudo -n /usr/bin/env "PATH=$PATH" "DOCKER_HOST=$endpoint" KIND_EXPERIMENTAL_PROVIDER=docker)
    fi
    sudo -v || { error "sudo is required to start cloud-provider-kind on macOS"; return 1; }
  fi
  # The provider may have changed while waiting for the sudo prompt.
  current=$(cpk_pid)
  if [[ $current != "$pid" ]]; then
    error "cloud-provider-kind changed during setup - retry to inspect the new instance"
    return 1
  fi
  : >> "${CPK_LOG}"
  if [[ -n $pid ]]; then
    if ! kill -TERM "$pid" 2>/dev/null; then
      if [[ ${HAVE_SUDO:-true} == false ]] || ! sudo kill -TERM "$pid"; then
        error "Could not stop cloud-provider-kind (PID $pid)"
        return 1
      fi
    fi
    for _ in {1..30}; do
      current=$(cpk_pid)
      [[ -n $current ]] || break
      sleep 1
    done
    if [[ -n $current ]]; then
      error "cloud-provider-kind did not stop - leaving proxies in place"
      return 1
    fi
  fi

  # Every Gateway proxy embeds the old daemon's xDS port. Recreate just those
  # labeled proxies, leaving unrelated containers and Service LBs alone.
  stale=$("${CONTAINER_ENGINE}" ps -aq --filter "label=${CPK_GATEWAY_LABEL}")
  if [[ -n $stale ]]; then
    info "Removing stale cloud-provider-kind gateway proxies..."
    # shellcheck disable=SC2086
    "${CONTAINER_ENGINE}" rm -f $stale >/dev/null || {
      error "Could not remove stale gateway proxies; cloud-provider-kind is stopped - rerun to retry"
      return 1
    }
  fi

  info "Starting cloud-provider-kind..."
  if [[ $(uname -s) != Darwin ]]; then
    nohup "$binary" --enable-lb-port-mapping >"${CPK_LOG}" 2>&1 </dev/null &
    sleep 2
  fi
  current=$(cpk_pid)
  if [[ -z $current ]]; then
    if [[ ${HAVE_SUDO:-true} == false ]]; then
      warn "cloud-provider-kind could not start - will use kubectl port-forward instead"
      return
    fi
    "${privileged[@]}" nohup "$binary" --enable-lb-port-mapping >"${CPK_LOG}" 2>&1 </dev/null &
    sleep 2
    current=$(cpk_pid)
    if [[ -z $current ]]; then
      error "cloud-provider-kind failed to start - check ${CPK_LOG}"
      return 1
    fi
  fi
  # Used by up.sh to select the port-forwarding strategy.
  # shellcheck disable=SC2034
  CPK_RUNNING=true
  record_cpk_sha "$(cpk_expected_sha)"
  success "cloud-provider-kind started"
}

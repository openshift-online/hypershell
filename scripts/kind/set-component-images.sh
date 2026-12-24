#!/usr/bin/env bash
# Point Kind deployments at specific container images, start the ones that
# kind-up held at 0 replicas, and wait for rollouts.
#
# CI runs kind-up with KIND_HOLD_COMPONENTS=true, so no HyperShell component
# runs while Konflux builds the images. Once the builds finish, this script
# sets the images and starts API server, controller and web console, in that
# order: the controller's gRPC watch streams need a running API server.
#
# Environment (all optional). An empty image keeps the one in the manifest; a
# held component is started either way:
#   API_SERVER_IMAGE
#   CONTROL_PLANE_IMAGE
#   WEB_CONSOLE_IMAGE
#   ROLLOUT_TIMEOUT     per-deployment `kubectl rollout status` ceiling as a Go
#                       duration (default 600s: the controller can take
#                       360s to stop before its new pod starts). Raise it when a PR image is
#                       large or the registry is throttling so a slow image
#                       pull does not trip the rollout wait.
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=lib.sh
source "${SCRIPT_DIR}/lib.sh"

require_cluster

: "${ROLLOUT_TIMEOUT:=600s}"

deployment_image() {
  local deployment="$1" container="$2"
  kube get "deployment/${deployment}" -n "${KIND_NAMESPACE}" \
    -o "jsonpath={.spec.template.spec.containers[?(@.name==\"${container}\")].image}{.spec.template.spec.initContainers[?(@.name==\"${container}\")].image}" 2>/dev/null || true
}

# True when every named container of the deployment already has the image. The
# live image is the only source of truth here: CI never writes the local-dev
# .kind-swaps ledger.
has_image() {
  local deployment="$1" image="$2" container
  shift 2
  for container in "$@"; do
    [[ "$(deployment_image "${deployment}" "${container}")" == "${image}" ]] || return 1
  done
}

# roll_component COMPONENT IMAGE: set the image if it differs, start the
# deployment if it is held at 0 replicas, and wait only when either happened.
roll_component() {
  local component="$1" image="$2"
  local deployment container replicas changed=""
  local containers=() set_image_args=()
  deployment="$(kind_swap_deployment "${component}")"
  read -r -a containers <<<"$(kind_swap_containers "${component}")"

  if [[ -z "${image}" ]]; then
    info "  ${component}: no image override"
  elif has_image "${deployment}" "${image}" "${containers[@]}"; then
    info "  ${component} already on ${image}"
  else
    info "  ${component} -> ${image}"
    for container in "${containers[@]}"; do
      set_image_args+=("${container}=${image}")
    done
    kube set image "deployment/${deployment}" "${set_image_args[@]}" -n "${KIND_NAMESPACE}"
    changed=true
  fi

  replicas="$(kube get "deployment/${deployment}" -n "${KIND_NAMESPACE}" -o jsonpath='{.spec.replicas}')"
  # A hot-reload web console is at 0 replicas because it runs on the host.
  if [[ "${replicas}" == "0" && "$(swap_image "${component}")" != "hot-reload" ]]; then
    info "  ${component}: starting (was held at 0 replicas)"
    kube scale "deployment/${deployment}" -n "${KIND_NAMESPACE}" --replicas=1
    changed=true
  fi

  [[ -n "${changed}" ]] || return 0
  kube rollout status "deployment/${deployment}" -n "${KIND_NAMESPACE}" --timeout="${ROLLOUT_TIMEOUT}"
}

header "Component Images"

roll_component api-server "${API_SERVER_IMAGE:-}"
roll_component control-plane "${CONTROL_PLANE_IMAGE:-}"
roll_component web-console "${WEB_CONSOLE_IMAGE:-}"

success "Component images ready"

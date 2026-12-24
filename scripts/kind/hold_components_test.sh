#!/usr/bin/env bash
# KIND_HOLD_COMPONENTS: kind-up keeps the HyperShell components at 0 replicas,
# and set-component-images.sh sets their images and starts them in order.
# Verifies: DEV-LOC-01.03, E2E-CORE-26.04
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/../.." && pwd)"
UP_SH="${SCRIPT_DIR}/up.sh"

PASS=0
FAIL=0

assert_eq() {
  if [[ "$1" == "$2" ]]; then
    PASS=$((PASS + 1))
  else
    FAIL=$((FAIL + 1))
    printf 'FAIL: %s\n--- expected\n%s\n--- actual\n%s\n' "$3" "$1" "$2"
  fi
}

WORK="$(mktemp -d)"
trap 'rm -rf "${WORK}"' EXIT
mkdir -p "${WORK}/bin" "${WORK}/run"
CALLS="${WORK}/calls"

# --- set-component-images.sh against a stub cluster ---

cat > "${WORK}/bin/kind" <<'STUB'
#!/usr/bin/env bash
echo hypershell-dev
STUB
# Reads answer from REPLICAS_<deployment> and IMAGE; writes are recorded.
cat > "${WORK}/bin/kubectl" <<'STUB'
#!/usr/bin/env bash
[[ "$1" == "--context" ]] && shift 2
case "$*" in
  "get deployment/"*".spec.replicas"*)
    case "$2" in
      *api-server) printf '%s' "${API_REPLICAS}" ;;
      *controller) printf '%s' "${CP_REPLICAS}" ;;
      *web-console) printf '%s' "${WC_REPLICAS}" ;;
    esac ;;
  "get deployment/"*) printf 'registry/%s:manifest' "${2#deployment/hypershell-}" ;;
  *)
    printf '%s\n' "$*" >> "${CALLS}"
    [[ -z "${FAIL_ON:-}" || "$*" != *"${FAIL_ON}"* ]] || exit 1 ;;
esac
STUB
chmod +x "${WORK}/bin/kind" "${WORK}/bin/kubectl"

# run_set_images REPLICAS [VAR=value...]: prints the recorded cluster writes.
# The working directory is a scratch one, so the ledger is the test's own.
run_set_images() {
  local replicas="$1"
  shift
  : > "${CALLS}"
  (
    cd "${WORK}/run"
    env -u API_SERVER_IMAGE -u CONTROL_PLANE_IMAGE -u WEB_CONSOLE_IMAGE -u ROLLOUT_TIMEOUT \
      PATH="${WORK}/bin:${PATH}" CALLS="${CALLS}" CONTAINER_ENGINE=docker \
      KIND_CLUSTER_NAME=hypershell-dev KIND_NAMESPACE=ns \
      API_REPLICAS="${replicas}" CP_REPLICAS="${replicas}" WC_REPLICAS="${replicas}" "$@" \
      bash "${WORK}/scripts/kind/set-component-images.sh" >"${WORK}/out" 2>&1
  ) || echo "exit $?" >> "${CALLS}"
  cat "${CALLS}"
}

# lib.sh prepends the checkout's bin/ to PATH, which can hold a real kind.
# Run from a copy without bin/ so the stubs always win.
mkdir -p "${WORK}/scripts"
cp -R "${SCRIPT_DIR}" "${SCRIPT_DIR}/../cluster" "${WORK}/scripts/"
cp "${REPO_ROOT}/OPENSHELL_VERSION" "${WORK}/"

start_all='scale deployment/hypershell-api-server -n ns --replicas=1
rollout status deployment/hypershell-api-server -n ns --timeout=600s
scale deployment/hypershell-controller -n ns --replicas=1
rollout status deployment/hypershell-controller -n ns --timeout=600s
scale deployment/hypershell-web-console -n ns --replicas=1
rollout status deployment/hypershell-web-console -n ns --timeout=600s'

assert_eq "${start_all}" "$(run_set_images 0)" \
  "held components start in order when every image is empty"

assert_eq "${start_all}" "$(run_set_images 0 \
  API_SERVER_IMAGE=registry/api-server:manifest \
  CONTROL_PLANE_IMAGE=registry/controller:manifest \
  WEB_CONSOLE_IMAGE=registry/web-console:manifest)" \
  "held components start when the manifest already has the image"

assert_eq 'set image deployment/hypershell-api-server api-server=new-api migrate=new-api -n ns
scale deployment/hypershell-api-server -n ns --replicas=1
rollout status deployment/hypershell-api-server -n ns --timeout=600s
set image deployment/hypershell-controller controller=new-cp -n ns
scale deployment/hypershell-controller -n ns --replicas=1
rollout status deployment/hypershell-controller -n ns --timeout=600s
scale deployment/hypershell-web-console -n ns --replicas=1
rollout status deployment/hypershell-web-console -n ns --timeout=600s' \
  "$(run_set_images 0 API_SERVER_IMAGE=new-api CONTROL_PLANE_IMAGE=new-cp)" \
  "a held component gets its image before it starts"

assert_eq "" "$(run_set_images 1)" "running components without an image are left alone"

assert_eq 'set image deployment/hypershell-controller controller=new-cp -n ns
rollout status deployment/hypershell-controller -n ns --timeout=9s' \
  "$(run_set_images 1 API_SERVER_IMAGE=registry/api-server:manifest \
    CONTROL_PLANE_IMAGE=new-cp ROLLOUT_TIMEOUT=9s)" \
  "running components are swapped only when the image differs, and not scaled"

assert_eq 'scale deployment/hypershell-api-server -n ns --replicas=1
rollout status deployment/hypershell-api-server -n ns --timeout=600s
exit 1' \
  "$(run_set_images 0 FAIL_ON='rollout status deployment/hypershell-api-server')" \
  "a failed API server rollout stops before the controller starts"

printf 'web-console\thot-reload\n' > "${WORK}/run/.kind-swaps"
assert_eq "" "$(run_set_images 1 WC_REPLICAS=0)" \
  "a hot-reload web console stays at 0 replicas"
rm -f "${WORK}/run/.kind-swaps"

# --- up.sh ---

# shellcheck source=lib.sh
source "${SCRIPT_DIR}/lib.sh"

unset KIND_HOLD_COMPONENTS
assert_eq "" "$(held_replicas_overlay)" "no replicas block without the setting"
assert_eq 'replicas:
  - name: hypershell-api-server
    count: 0
  - name: hypershell-controller
    count: 0
  - name: hypershell-web-console
    count: 0' "$(KIND_HOLD_COMPONENTS=true held_replicas_overlay)" \
  "the setting renders the three deployments at 0 replicas"
# shellcheck disable=SC2016 # literal text of up.sh
assert_eq 2 "$(grep -cxF '$(held_replicas_overlay)' "${UP_SH}")" \
  "both generated kind-up overlays carry the replicas block"

# Run up.sh's own restart and readiness sections with recorded kubectl calls.
restart_section="$(sed -n '/^_api_restarted=""$/,/^local_registry=/p' "${UP_SH}" | sed '$d')"
rollout_section="$(sed -n '/^if \[\[ "${FORCE_ROLLOUT}"/,/^fi$/p' "${UP_SH}")"
readiness_section="$(sed -n '/^header "Readiness"$/,/^# --- kubectl port-forward/p' "${UP_SH}")"

# run_up_sections: prints the kubectl calls and any seed.sh run.
run_up_sections() (
  cd "${WORK}/run"
  : > "${CALLS}"
  # shellcheck disable=SC2329 # called by the evaluated sections
  kube() { printf '%s\n' "$*" >> "${CALLS}"; }
  # shellcheck disable=SC2034 # read by the evaluated sections
  KIND_NAMESPACE=ns SCRIPT_DIR="${WORK}/stub" FORCE_ROLLOUT="${1:-}"
  eval "${restart_section}
${rollout_section}
${readiness_section}" >/dev/null
  cat "${CALLS}"
)
mkdir -p "${WORK}/stub"
printf '#!/usr/bin/env bash\necho seed >> "%s"\n' "${CALLS}" > "${WORK}/stub/seed.sh"
chmod +x "${WORK}/stub/seed.sh"
unset SKIP_SEED KIND_SKIP_SEED

ready='rollout status deployment/hypershell-api-server -n ns --timeout=120s
rollout status deployment/hypershell-controller -n ns --timeout=600s
rollout status deployment/hypershell-web-console -n ns --timeout=120s
seed'
default_start='rollout restart deployment/hypershell-api-server -n ns
wait --for=condition=available deployment/hypershell-api-server -n ns --timeout=120s
rollout restart deployment/hypershell-controller -n ns
wait --for=condition=available deployment/hypershell-controller -n ns --timeout=600s'
assert_eq "${default_start}
${ready}" "$(run_up_sections)" "without the setting kind-up restarts, waits and seeds"
assert_eq "${default_start}
rollout restart deployment/hypershell-web-console -n ns
${ready}" "$(run_up_sections true)" "without the setting rebuilt images are rolled out"

printf 'api-server\tlocal\nweb-console\thot-reload\n' > "${WORK}/run/.kind-swaps"
assert_eq "rollout restart deployment/hypershell-controller -n ns
wait --for=condition=available deployment/hypershell-controller -n ns --timeout=600s
scale deployment/hypershell-web-console -n ns --replicas=0
${ready}" "$(run_up_sections)" "without the setting swapped components are handled as before"
rm -f "${WORK}/run/.kind-swaps"

assert_eq "" "$(KIND_HOLD_COMPONENTS=true run_up_sections true)" \
  "with the setting kind-up does not restart, wait for or seed the components"

echo "Kind held components tests: ${PASS} passed, ${FAIL} failed"
[[ "${FAIL}" -eq 0 ]]

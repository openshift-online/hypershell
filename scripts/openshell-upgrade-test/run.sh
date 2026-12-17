#!/usr/bin/env bash
# Live OpenShell upgrade test on a HyperShell cluster.
# Procedure and judgment: skills/tooling/test-openshell-upgrade/SKILL.md
# Environment inputs and their defaults: the header of lib.sh.
#
# Usage: run.sh <phase> [args]
#   doctor        check every input and permission the test needs; changes nothing
#   build --pr <number> | --new-ref <ref> [--base-ref <ref>]
#         [--old-controller-image <ref> --new-controller-image <ref>
#          --old-api-image <ref> --new-api-image <ref>]
#         [--legacy-ref <ref>] [--legacy-controller-image <ref> --legacy-api-image <ref>]
#                 prepare the old stack (base), the new stack (base + change) and
#                 the legacy-origin stack of the legacy fixtures; builds and loads
#                 images on Kind, finds them on a PR environment, or records the
#                 given ones
#   old           roll the old stack in and start a fresh result log
#   legacy        create the legacy fixtures L1 and L2 on the legacy-origin stack,
#                 roll the old stack back in and cut L2 over
#   fixtures      create the test gateways, sandboxes and credential, the opt-out
#                 fixture and the inactive fixture
#   before        record the state before the upgrade
#   pending       ask for the new bundle while the old controller still runs
#   upgrade       roll the new stack in under a connectivity probe
#   after         compare the state and exercise the fixtures
#   current       upgrade the idle gateway with target_bundle=current
#   reapply       force a reapply with a #token
#   fresh         create a new gateway, provider and sandbox on the new stack
#   protocols     HTTP/1.1, HTTP/2, WebSocket and the TLS hops of active services
#   signin        sign-in, cookies, identity headers and access management
#   lifecycle     controller restart, lease expiry, withdrawal and isolation
#   reconcile     reapply and controller restart on the legacy and opt-out
#                 fixtures, then re-enable the opt-out fixture and cut L1 over
#   inactive      the inactive fixture with a blank and a nonmatching allowlist
#   supervisor    supervisor restarts on the inactive fixture once permitted
#   report        write report.md (each step explained, its checks, the diffs),
#                 comment.md (the PR comment), report.html and verdict.json;
#                 exits 0 only when the verdict is PASS
#   verdict       compute verdict.json from the saved results only; exits 0 for
#                 PASS, 1 for FAIL, 3 for INCOMPLETE
#   all           old, legacy, fixtures, before, pending, upgrade, after, current,
#                 reapply, fresh, protocols, signin, lifecycle, reconcile, inactive,
#                 supervisor, report; exits 0 only when the verdict is PASS. Only
#                 one `all` after one build is a complete run (CICD-UPQ-15)
#   cleanup       delete the fixtures and restore the original Deployments
#   purge         cleanup, then remove the worktrees and the state directory
#   osh <gateway> <openshell args...>    run the OpenShell CLI against a gateway
#   db-dump <gateway>                    print the tables and migrations of its database
#   status        print the gateway table
#
# State lives in UPGRADE_TEST_DIR (default ~/.cache/hypershell-upgrade-test).
set -uo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
SELF="${SCRIPT_DIR}/run.sh"
# shellcheck source=lib.sh
source "${SCRIPT_DIR}/lib.sh"
# shellcheck source=exposure.sh
source "${SCRIPT_DIR}/exposure.sh"

# ---------------------------------------------------------------- build

build_image() { # build_image <tag> <dockerfile> <context> [build args...]
  local tag=$1 dockerfile=$2 context=$3
  shift 3
  if "${CONTAINER_ENGINE}" image exists "${tag}" 2>/dev/null; then
    log "image ${tag} already built"
  else
    log "building ${tag}"
    "${CONTAINER_ENGINE}" build -q -t "${tag}" -f "${dockerfile}" "$@" "${context}" >/dev/null \
      || die "build of ${tag} failed"
  fi
  local tar
  tar=$(mktemp "${UPGRADE_TEST_DIR}/image.XXXXXX.tar")
  "${CONTAINER_ENGINE}" save "${tag}" -o "${tar}" && kind load image-archive "${tar}" --name "${KIND_CLUSTER_NAME}"
  local rc=$?
  rm -f "${tar}"
  [[ ${rc} -eq 0 ]] || die "loading ${tag} into Kind failed"
  echo "${tag}" >> "${UPGRADE_TEST_DIR}/built-images"
}

openshell_tag() { ( source "$1/OPENSHELL_VERSION" && echo "${OPENSHELL_TAG}" ); }

# Where Konflux pushes the images of every main commit that changes a component.
KONFLUX_REGISTRY=quay.io/redhat-user-workloads/hcm-eng-prod-tenant/hypershell-main

# Resolve published base images, allowing source-identical pipeline-only gaps.
# shellcheck source=image-resolver.sh
source "${SCRIPT_DIR}/image-resolver.sh"

# deployed_image <deployment> <container>: the image that runs now. Before the
# first roll that is what CI deployed; after it, the saved original.
deployed_image() {
  local f="${UPGRADE_TEST_DIR}/orig-$1.json"
  if [[ -f "${f}" ]]; then
    jq -r --arg c "$2" '.spec.template.spec.containers[] | select(.name==$c) | .image' "${f}"
  else
    kubectl -n "${HYPERSHELL_NAMESPACE}" get deploy "$1" -o json \
      | jq -r --arg c "$2" '.spec.template.spec.containers[] | select(.name==$c) | .image'
  fi
}

cmd_build() {
  local pr="" new_ref="" base_ref="origin/main"
  local old_cp_image="" new_cp_image="" old_api="" new_api=""
  local legacy_ref=${UPGRADE_TEST_LEGACY_REF:-} legacy_cp_image="" legacy_api=""
  while [[ $# -gt 0 ]]; do
    case "$1" in
      --pr) pr=$2; shift 2 ;;
      --new-ref) new_ref=$2; shift 2 ;;
      --base-ref) base_ref=$2; shift 2 ;;
      --old-controller-image) old_cp_image=$2; shift 2 ;;
      --new-controller-image) new_cp_image=$2; shift 2 ;;
      --old-api-image) old_api=$2; shift 2 ;;
      --new-api-image) new_api=$2; shift 2 ;;
      --legacy-ref) legacy_ref=$2; shift 2 ;;
      --legacy-controller-image) legacy_cp_image=$2; shift 2 ;;
      --legacy-api-image) legacy_api=$2; shift 2 ;;
      *) die "unknown build argument $1" ;;
    esac
  done
  [[ -n "${pr}" || -n "${new_ref}" ]] || die "build needs --pr <number> or --new-ref <ref>"
  ensure_run_identity || die "cannot prepare a run identity"
  log "run gateways: ${GW_MAIN}, ${GW_IDLE}, ${GW_FRESH}"

  local repo base_sha new_sha old_wt="${UPGRADE_TEST_DIR}/old" new_wt="${UPGRADE_TEST_DIR}/new"
  repo=$(git -C "${SCRIPT_DIR}" rev-parse --show-toplevel)
  if [[ "${base_ref}" == origin/* ]]; then
    git -C "${repo}" fetch -q origin "${base_ref#origin/}" || die "fetch of ${base_ref} failed"
  fi
  base_sha=$(git -C "${repo}" rev-parse "${base_ref}^{commit}") || die "cannot resolve ${base_ref}"
  if [[ -n "${pr}" ]]; then
    git -C "${repo}" fetch -q origin "pull/${pr}/head" || die "fetch of PR ${pr} failed"
    new_sha=$(git -C "${repo}" rev-parse FETCH_HEAD)
  else
    new_sha=$(git -C "${repo}" rev-parse "${new_ref}^{commit}") || die "cannot resolve ${new_ref}"
  fi

  # Old stack: the base as it is.
  if [[ -d "${old_wt}" && "$(git -C "${old_wt}" rev-parse HEAD)" != "${base_sha}" ]]; then
    git -C "${repo}" worktree remove --force "${old_wt}"
  fi
  [[ -d "${old_wt}" ]] || git -C "${repo}" worktree add -q --detach "${old_wt}" "${base_sha}" \
    || die "cannot create ${old_wt}"

  # New stack: the base with the change merged in, so both stacks differ only
  # by the change under test.
  if [[ -d "${new_wt}" ]]; then
    if [[ -n "$(git -C "${new_wt}" status --porcelain)" ]]; then
      die "${new_wt} has unresolved or uncommitted changes; resolve, commit, and run build again"
    fi
    if ! git -C "${new_wt}" merge-base --is-ancestor "${new_sha}" HEAD \
      || ! git -C "${new_wt}" merge-base --is-ancestor "${base_sha}" HEAD; then
      git -C "${repo}" worktree remove --force "${new_wt}"
    fi
  fi
  if [[ ! -d "${new_wt}" ]]; then
    git -C "${repo}" worktree add -q --detach "${new_wt}" "${base_sha}" || die "cannot create ${new_wt}"
    if ! git -C "${new_wt}" -c user.name=upgrade-test -c user.email=upgrade-test@localhost \
      merge -q --no-edit "${new_sha}" >/dev/null 2>&1; then
      log "the change does not merge cleanly into ${base_ref}. Conflicted files:"
      git -C "${new_wt}" diff --name-only --diff-filter=U >&2
      log "resolve them in ${new_wt}, commit the merge, and run build again"
      exit 3
    fi
  fi

  local old_short new_short old_tag new_tag old_bundle new_bundle
  old_short=$(git -C "${old_wt}" rev-parse --short=10 HEAD)
  new_short=$(git -C "${new_wt}" rev-parse --short=10 HEAD)
  old_tag=$(openshell_tag "${old_wt}")
  new_tag=$(openshell_tag "${new_wt}")
  # The test names each controller's bundle itself (HYPERSHELL_BUNDLE), so the
  # name a target must match is known before that controller ever runs.
  old_bundle="upgrade-test-old-${old_short}"
  new_bundle="upgrade-test-new-${new_short}"

  if [[ -n "${old_cp_image}${new_cp_image}${old_api}${new_api}" ]]; then
    [[ -n "${old_cp_image}" && -n "${new_cp_image}" && -n "${old_api}" && -n "${new_api}" ]] \
      || die "give all four images: --old-controller-image --new-controller-image --old-api-image --new-api-image"
    log "using the given images; they must match the two commits, the test cannot verify that"
  elif [[ "${UPGRADE_TEST_DRIVER}" == kind ]]; then
    old_cp_image="localhost/hypershell-controller:upgrade-old-${old_short}"
    new_cp_image="localhost/hypershell-controller:upgrade-new-${new_short}"
    old_api="localhost/hypershell:upgrade-old-${old_short}"
    if git -C "${new_wt}" diff --quiet "${base_sha}" HEAD -- components/api-server; then
      new_api=${old_api}
    else
      new_api="localhost/hypershell:upgrade-new-${new_short}"
    fi
    build_image "${old_api}" "${old_wt}/components/api-server/Dockerfile" "${old_wt}/components/api-server" \
      --build-arg "GIT_VERSION=upgrade-test-old"
    [[ "${new_api}" == "${old_api}" ]] || build_image "${new_api}" "${new_wt}/components/api-server/Dockerfile" \
      "${new_wt}/components/api-server" --build-arg "GIT_VERSION=upgrade-test-new"
    build_image "${old_cp_image}" "${old_wt}/components/control-plane/Dockerfile" "${old_wt}" --build-arg "OPENSHELL_TAG=${old_tag}"
    build_image "${new_cp_image}" "${new_wt}/components/control-plane/Dockerfile" "${new_wt}" --build-arg "OPENSHELL_TAG=${new_tag}"
  elif [[ "${UPGRADE_TEST_DRIVER}" == openshift-pr ]]; then
    # CI built the pull request's images and swapped them in; the environment
    # runs them now. The old images are main's Konflux builds at the base.
    command -v skopeo >/dev/null || die "skopeo is needed to find the base images; install it or pass the four --*-image options"
    new_cp_image=$(deployed_image hypershell-controller controller)
    new_api=$(deployed_image hypershell-api-server api-server)
    [[ -n "${new_cp_image}" && -n "${new_api}" ]] || die "cannot read the images the PR environment runs"
    old_cp_image=$(main_image "${old_wt}" hypershell-control-plane-main \
      components/control-plane Dockerfile .tekton/hypershell-control-plane-main-push.yaml) \
      || die "no Konflux controller image for the base; pass the four --*-image options"
    old_api=$(main_image "${old_wt}" hypershell-api-server-main \
      components/api-server .tekton/hypershell-api-server-main-push.yaml deploy pipelines/release-bundle \
      scripts/release_bundle.py scripts/render_release_bundle_pipeline.py tests/e2e) \
      || die "no Konflux API server image for the base; pass the four --*-image options"
    log "new images: the ones the PR environment runs (${new_cp_image}, ${new_api})"
    log "old images: main's Konflux builds at the base (${old_cp_image}, ${old_api})"
    if [[ -n "${pr}" && "${pr}" != "${UPGRADE_TEST_PR_ENV}" ]]; then
      log "WARNING: building PR ${pr} but the environment belongs to PR ${UPGRADE_TEST_PR_ENV}; its images are that PR's"
    fi
  else
    die "this cluster is not Kind, so images cannot be loaded into it; pass the four --*-image options with images it can pull"
  fi

  # Legacy-origin stack for the L1 and L2 fixtures (CICD-UPQT-01): the last
  # commit before gateway_service_routing existed. Without it the legacy
  # checks are SKIP with the reason, so the run is INCOMPLETE.
  local legacy_wt="${UPGRADE_TEST_DIR}/legacy" legacy_sha="" legacy_bundle="" legacy_unavailable="" intro
  if [[ -z "${legacy_ref}" ]]; then
    intro=$(git -C "${repo}" log --first-parent --format=%H -S'gateway_service_routing' "${base_sha}" \
      -- components/api-server/plugins/gateways/migration.go | tail -1)
    if [[ -n "${intro}" ]]; then legacy_ref="${intro}^1"
    else legacy_unavailable="the base has no gateway_service_routing migration, so it has no legacy-origin commit"; fi
  fi
  if [[ -z "${legacy_unavailable}" ]]; then
    legacy_sha=$(git -C "${repo}" rev-parse "${legacy_ref}^{commit}" 2>/dev/null) \
      || legacy_unavailable="cannot resolve the legacy-origin ref ${legacy_ref}"
  fi
  if [[ -z "${legacy_unavailable}" ]]; then
    if [[ -d "${legacy_wt}" && "$(git -C "${legacy_wt}" rev-parse HEAD)" != "${legacy_sha}" ]]; then
      git -C "${repo}" worktree remove --force "${legacy_wt}"
    fi
    [[ -d "${legacy_wt}" ]] || git -C "${repo}" worktree add -q --detach "${legacy_wt}" "${legacy_sha}" \
      || legacy_unavailable="cannot create ${legacy_wt}"
  fi
  if [[ -z "${legacy_unavailable}" ]]; then
    local legacy_short
    legacy_short=$(git -C "${legacy_wt}" rev-parse --short=10 HEAD)
    legacy_bundle="upgrade-test-legacy-${legacy_short}"
    if [[ -n "${legacy_cp_image}${legacy_api}" ]]; then
      [[ -n "${legacy_cp_image}" && -n "${legacy_api}" ]] \
        || die "give both legacy images: --legacy-controller-image --legacy-api-image"
    elif [[ "${UPGRADE_TEST_DRIVER}" == kind ]]; then
      legacy_cp_image="localhost/hypershell-controller:upgrade-legacy-${legacy_short}"
      legacy_api="localhost/hypershell:upgrade-legacy-${legacy_short}"
      build_image "${legacy_api}" "${legacy_wt}/components/api-server/Dockerfile" "${legacy_wt}/components/api-server" \
        --build-arg "GIT_VERSION=upgrade-test-legacy"
      build_image "${legacy_cp_image}" "${legacy_wt}/components/control-plane/Dockerfile" "${legacy_wt}" \
        --build-arg "OPENSHELL_TAG=$(openshell_tag "${legacy_wt}")"
    elif [[ "${UPGRADE_TEST_DRIVER}" == openshift-pr ]]; then
      legacy_cp_image=$(main_image "${legacy_wt}" hypershell-control-plane-main \
        components/control-plane Dockerfile .tekton/hypershell-control-plane-main-push.yaml) || legacy_cp_image=""
      legacy_api=$(main_image "${legacy_wt}" hypershell-api-server-main \
        components/api-server .tekton/hypershell-api-server-main-push.yaml) || legacy_api=""
      [[ -n "${legacy_cp_image}" && -n "${legacy_api}" ]] \
        || legacy_unavailable="no Konflux images for the legacy-origin commit ${legacy_short}; pass --legacy-controller-image and --legacy-api-image"
    else
      legacy_unavailable="no legacy-origin images: pass --legacy-controller-image and --legacy-api-image built from ${legacy_short}"
    fi
  fi
  [[ -z "${legacy_unavailable}" ]] || log "WARNING: ${legacy_unavailable}; the legacy fixture checks will be SKIP"

  cat > "${UPGRADE_TEST_DIR}/env" <<EOF
OLD_WT=${old_wt}
NEW_WT=${new_wt}
OLD_TAG=${old_tag}
NEW_TAG=${new_tag}
OLD_BUNDLE=${old_bundle}
NEW_BUNDLE=${new_bundle}
OLD_CONTROLLER_IMAGE=${old_cp_image}
NEW_CONTROLLER_IMAGE=${new_cp_image}
OLD_API=${old_api}
NEW_API=${new_api}
KUBE_CONTEXT=$(printf '%q' "$(kube_context)")
BASE_SHA=${base_sha}
HEAD_SHA=${new_sha}
BUILD_ID=$(date +%s)-${RANDOM}
LEGACY_WT=${legacy_wt}
LEGACY_SHA=${legacy_sha}
LEGACY_BUNDLE=${legacy_bundle}
LEGACY_CONTROLLER_IMAGE=${legacy_cp_image}
LEGACY_API=${legacy_api}
LEGACY_UNAVAILABLE=$(printf '%q' "${legacy_unavailable}")
EOF
  # A build starts a new run: phases recorded against an earlier build do not
  # count towards a complete run.
  rm -f "${UPGRADE_TEST_DIR}/phases.log" "${UPGRADE_TEST_DIR}"/digests-*.json "${UPGRADE_TEST_DIR}/fixture-clusters" \
    "${UPGRADE_TEST_DIR}/verdict.json" "${UPGRADE_TEST_DIR}"/service-*.url "${UPGRADE_TEST_DIR}/legacy-skipped" \
    "${UPGRADE_TEST_DIR}/deleted-sandboxes" "${UPGRADE_TEST_DIR}/restarted-sandboxes" \
    "${UPGRADE_TEST_DIR}/inactive-routing-before"
  log "old stack: ${base_ref} at ${old_short}, OpenShell ${old_tag}"
  log "new stack: merge at ${new_short}, OpenShell ${new_tag}"
  [[ "${old_tag}" != "${new_tag}" ]] || log "WARNING: both stacks pin the same OpenShell version"
}

# ----------------------------------------------------------------- roll

DEPLOYMENTS=(hypershell-api-server hypershell-controller)

save_originals() {
  local d
  for d in "${DEPLOYMENTS[@]}"; do
    [[ -f "${UPGRADE_TEST_DIR}/orig-${d}.json" ]] && continue
    kubectl -n "${HYPERSHELL_NAMESPACE}" get deploy "${d}" -o json > "${UPGRADE_TEST_DIR}/orig-${d}.json" \
      || die "cannot save Deployment ${d}"
  done
}

restore_originals() {
  local d
  for d in "${DEPLOYMENTS[@]}"; do
    [[ -f "${UPGRADE_TEST_DIR}/orig-${d}.json" ]] || continue
    jq 'del(.metadata.resourceVersion,.metadata.uid,.metadata.creationTimestamp,.metadata.generation,.status)' \
      "${UPGRADE_TEST_DIR}/orig-${d}.json" | kubectl replace -f - >&2 || die "cannot restore ${d}"
    kubectl -n "${HYPERSHELL_NAMESPACE}" rollout status "deploy/${d}" --timeout=300s >&2
    rm -f "${UPGRADE_TEST_DIR}/orig-${d}.json"
  done
}

# The controller's default OpenShell images are env values in its manifest.
# Take them from the stack's own manifest so image and pins move together.
controller_pins() { # controller_pins <worktree> -> JSON env list
  python3 - "$1/${CONTROLLER_MANIFEST}" <<'PY'
import json, sys, yaml
pins = []
for doc in yaml.safe_load_all(open(sys.argv[1])):
    if not doc or doc.get("kind") != "Deployment":
        continue
    for c in doc["spec"]["template"]["spec"]["containers"]:
        for e in c.get("env", []):
            if e["name"].endswith("_IMAGE") and "value" in e:
                pins.append({"name": e["name"], "value": e["value"]})
print(json.dumps(pins))
PY
}

roll() { # roll old|new|legacy
  load_env
  local wt api bundle image pins patch
  if [[ $1 == old ]]; then
    wt=${OLD_WT} api=${OLD_API} bundle=${OLD_BUNDLE} image=${OLD_CONTROLLER_IMAGE}
  elif [[ $1 == legacy ]]; then
    [[ -n "${LEGACY_API:-}" && -z "${LEGACY_UNAVAILABLE:-}" ]] || die "no legacy-origin stack: ${LEGACY_UNAVAILABLE:-run build again}"
    wt=${LEGACY_WT} api=${LEGACY_API} bundle=${LEGACY_BUNDLE} image=${LEGACY_CONTROLLER_IMAGE}
  else
    wt=${NEW_WT} api=${NEW_API} bundle=${NEW_BUNDLE} image=${NEW_CONTROLLER_IMAGE}
  fi
  save_originals
  kubectl -n "${HYPERSHELL_NAMESPACE}" set image deploy/hypershell-api-server "api-server=${api}" "migrate=${api}" >&2
  kubectl -n "${HYPERSHELL_NAMESPACE}" rollout status deploy/hypershell-api-server --timeout=300s >&2 \
    || die "API server did not roll to ${api}"
  pins=$(controller_pins "${wt}") || die "cannot read controller pins from ${wt}"
  patch=$(jq -n --arg img "${image}" --arg bundle "${bundle}" --argjson env "${pins}" \
    '{spec:{template:{spec:{containers:[{name:"controller",image:$img,
       env:($env + [{name:"HYPERSHELL_BUNDLE",value:$bundle}])}]}}}}')
  kubectl -n "${HYPERSHELL_NAMESPACE}" patch deploy hypershell-controller --type strategic -p "${patch}" >&2
  kubectl -n "${HYPERSHELL_NAMESPACE}" rollout status deploy/hypershell-controller --timeout=300s >&2 \
    || die "controller did not roll to ${image}"
  log "rolled $1 stack: bundle ${bundle}, image ${image}"
}

cmd_old() {
  : > "${RESULTS}"
  roll old
}

# ------------------------------------------------------------- fixtures

sandbox_exists() { osh "${OSH_GW:-${GW_MAIN}}" sandbox list 2>&1 | awk '{print $1}' | grep -qx "$1"; }

make_sandbox() { # make_sandbox <name> <create args...>; on gateway OSH_GW or GW_MAIN
  local name=$1 gw=${OSH_GW:-${GW_MAIN}}
  shift
  if ! sandbox_exists "${name}"; then
    timeout 300 "${SELF}" osh "${gw}" sandbox create --name "${name}" "$@" </dev/null 2>&1 | quiet | grep -i created >&2
  fi
  local i
  for i in $(seq 1 30); do
    osh "${gw}" sandbox exec -n "${name}" -- sh -c "echo marker-${name}-${MARKER_AGE:-old} > /sandbox/marker.txt" >/dev/null 2>&1 && return 0
    sleep 5
  done
  die "sandbox ${name} never accepted a command"
}

# make_provider <gateway>: the up-echo profile and the up-cred provider that
# holds the echo secret. The profile file is written by the fixtures phase.
make_provider() {
  local gw=$1
  osh "${gw}" provider list 2>&1 | awk '{print $1}' | grep -qx up-cred && return 0
  # The CLI runs with the work directory as its current directory, in a
  # container or locally, so a relative path works in both.
  osh "${gw}" provider profile import --file up-echo.yaml 2>&1 | quiet >&2
  osh "${gw}" provider create --name up-cred --type up-echo \
    --credential "ECHO_PASSWORD=${ECHO_SECRET}" 2>&1 | quiet >&2
  osh "${gw}" provider list 2>&1 | awk '{print $1}' | grep -qx up-cred
}

cmd_fixtures() {
  load_env
  local n
  local fixtures=("${GW_MAIN}" "${GW_IDLE}" "${GW_OPTOUT}")
  for n in "${fixtures[@]}"; do
    [[ -n "$(gwjson "${n}")" ]] && continue
    api POST /gateways -d "$(jq -n --arg n "${n}" --arg p "$(placement)" '{name:$n,placement:{selector:[$p]}}')" \
      | jq -c '{name,namespace,reason}' >&2
  done
  # The inactive fixture sits on a cluster the API server does not permit for
  # service exposure (CICD-UPQ-05); without that cluster its checks are SKIP.
  if [[ -n "${UPGRADE_TEST_INACTIVE_PLACEMENT}" ]]; then
    fixtures+=("${GW_INACTIVE}")
    [[ -n "$(gwjson "${GW_INACTIVE}")" ]] || api POST /gateways \
      -d "$(jq -n --arg n "${GW_INACTIVE}" --arg p "${UPGRADE_TEST_INACTIVE_PLACEMENT}" '{name:$n,placement:{selector:[$p]}}')" \
      | jq -c '{name,namespace,reason}' >&2
  fi
  for n in "${fixtures[@]}"; do
    wait_gw "${n}" '.phase=="Running" and .gateway_version!=null and .observed_generation==.generation' 600 \
      || { gateway_diagnostics "${n}"; die "gateway ${n} did not become Running with a reported version"; }
  done
  record_fixture_clusters "${fixtures[@]}"

  if ! kubectl get ns "${ECHO_NS}" >/dev/null 2>&1; then
    kubectl create ns "${ECHO_NS}" >/dev/null || die "cannot create namespace ${ECHO_NS}"
    touch "${UPGRADE_TEST_DIR}/created-echo-ns"
  fi
  kubectl apply -f - >&2 <<EOF
apiVersion: v1
kind: Pod
metadata: {name: up-echo, namespace: ${ECHO_NS}, labels: {app: up-echo}}
spec:
  securityContext: {runAsNonRoot: true, seccompProfile: {type: RuntimeDefault}}
  containers:
  - name: echo
    image: ${ECHO_IMAGE}
    securityContext: {allowPrivilegeEscalation: false, capabilities: {drop: [ALL]}}
    command: ["python3", "-c"]
    args:
    - |
      import http.server
      class H(http.server.BaseHTTPRequestHandler):
          def do_GET(s):
              b = ("auth=" + str(s.headers.get("Authorization")) + "\n").encode()
              s.send_response(200); s.send_header("Content-Length", str(len(b))); s.end_headers(); s.wfile.write(b)
      http.server.HTTPServer(("0.0.0.0", 8080), H).serve_forever()
---
apiVersion: v1
kind: Service
metadata: {name: up-echo, namespace: ${ECHO_NS}}
spec: {selector: {app: up-echo}, ports: [{port: 8080, targetPort: 8080}]}
EOF
  kubectl -n "${ECHO_NS}" wait --for=condition=Ready pod/up-echo --timeout=180s >&2 || die "echo pod not ready"

  cat > "${WORK}/up-echo.yaml" <<EOF
id: up-echo
display_name: Upgrade Echo
description: Static bearer credential fixture for the upgrade test.
category: other
credentials:
  - name: echo_password
    description: Static secret stored before the upgrade.
    env_vars: [ECHO_PASSWORD]
    required: true
    auth_style: bearer
    header_name: authorization
endpoints:
  - host: up-echo.${ECHO_NS}.svc.cluster.local
    port: 8080
    protocol: rest
    access: read-only
    enforcement: enforce
binaries:
  - /usr/bin/curl
EOF
  make_provider "${GW_MAIN}" || die "could not create the provider up-cred; see the CLI output above"

  make_sandbox s-run --from "${SANDBOX_IMAGE_A}"
  make_sandbox s-stop --from "${SANDBOX_IMAGE_A}"
  make_sandbox s-cred --from "${SANDBOX_IMAGE_B}" --provider up-cred
  make_sandbox s-web --from "${SANDBOX_IMAGE_B}"
  allow_egress s-web
  # Service A is exposed in "before", so the lazy authentication check sees the
  # gateway with no service first (CICD-UPQ-08).
  route_start s-web
  optout_setup
  inactive_ready && inactive_setup
  osh "${GW_MAIN}" sandbox stop s-stop 2>&1 | quiet | tail -1 >&2
  # The "before" snapshot must not catch the stopped sandbox's pods mid-exit.
  local ns
  ns="$(gwfield "${GW_MAIN}" .namespace)-default"
  kubectl -n "${ns}" wait --for=delete pod/s-stop --timeout=180s >&2 || die "s-stop did not stop"
  for _ in $(seq 1 40); do
    # Three running sandboxes, each with its supervisor pod.
    [[ "$(kubectl -n "${ns}" get pods --no-headers 2>/dev/null | wc -l | tr -d ' ')" == 6 ]] && break
    sleep 3
  done
  log "fixtures ready"
}

# --------------------------------------------------------------- phases

ver() { echo "${1#v}"; }   # gateway_version reports the tag without its leading v

cmd_before() {
  load_env
  record_fixture_clusters "${GW_MAIN}" "${GW_IDLE}"
  # Service exposure on the active fixture, before the snapshot, so the
  # authentication resources the first service creates are in it.
  exposure_state exposure.active.before "${GW_MAIN}"
  exposure_probe exposure.active.before.a "${GW_MAIN}" s-web first
  snapshot before
  verify before
  # Names the report needs after the gateways are gone.
  # run_context: what the report calls the cluster. On a PR environment the
  # namespace, not the context, which names the CI cluster's API host and service
  # account in a public job summary.
  run_context() {
    if [[ "${UPGRADE_TEST_DRIVER}" == openshift-pr ]]; then echo "${HYPERSHELL_NAMESPACE} (PR environment)"; else kube_context; fi
  }
  # The cluster is recorded here, so a report rendered later (after cleanup, or
  # with another context) still names the cluster the test ran on.
  cat > "${UPGRADE_TEST_DIR}/run" <<EOF
MAIN_NS=$(gwfield "${GW_MAIN}" .namespace)
RUN_CONTEXT=$(printf '%q' "$(run_context)")
RUN_DRIVER=${UPGRADE_TEST_DRIVER}
SANDBOX_KERNEL=$(sandbox_kernel s-web)
EOF
  local f="${UPGRADE_TEST_DIR}/verify-before.txt" n role
  for n in "${GW_MAIN}" "${GW_IDLE}"; do
    role=main
    [[ "${n}" == "${GW_IDLE}" ]] && role=idle
    check "before.${role}-old-version" \
      "$([[ "$(gwfield "${n}" .gateway_version)" == "$(ver "${OLD_TAG}")" ]]; echo $?)" "${n}: $(gwfield "${n}" .gateway_version)"
    check "before.${role}-old-bundle" \
      "$([[ "$(gwfield "${n}" .deployed_bundle)" == "${OLD_BUNDLE}" ]]; echo $?)" "${n}: $(gwfield "${n}" .deployed_bundle)"
  done
  check before.credential "$(grep -qx "auth=Bearer ${ECHO_SECRET}" "${f}"; echo $?)" \
    "$(grep '^auth=' "${f}" | head -1)"
  check before.placeholder "$(grep -qx 'env=placeholder' "${f}"; echo $?)" \
    "$(grep '^env=' "${f}" | head -1)"
  check before.marker "$(grep -qx 'marker-s-run-old' "${f}"; echo $?)" "s-run"
  egress_checks before.egress-allowed before.egress-refused s-web
  optout_state exposure.optout.before
  inactive_off exposure.inactive.before.off "${GW_INACTIVE}"
}

# ------------------------------------------------------- service exposure
# The active exposure probe (CICD-UPQ-08): a service exposed with the OpenShell
# CLI is served through the application Gateway listener, after sign-in, by its
# sandbox's supervisor, and not by the OpenShell gateway. A gateway HTTP probe
# (route_probe) is never evidence of active exposure; here it only shows that
# the gateway did not carry the run-unique value.

# app_domain: the application domain service hosts are issued under.
app_domain() {
  if [[ -n "${UPGRADE_TEST_APP_DOMAIN}" ]]; then echo "${UPGRADE_TEST_APP_DOMAIN}"; return 0; fi
  kubectl -n "${HYPERSHELL_NAMESPACE}" get cm hypershell-services -o jsonpath='{.data.apps\.json}' 2>/dev/null \
    | jq -r '.Domain // empty' 2>/dev/null
}

# exposure_state <check prefix> <gateway>: the API reports exposure enabled with
# the routing record disabled, and the rendered gateway.toml has gateway
# service routing off.
exposure_state() {
  local p=$1 gw=$2 j ns lines
  j=$(gwjson "${gw}")
  [[ -n "${j}" ]] || j='{}'
  check "${p}.state" \
    "$(jq -e '.service_discovery_enabled==true and .gateway_service_routing=="disabled" and .service_exposure_state=="enabled"' <<<"${j}" >/dev/null 2>&1; echo $?)" \
    "$(jq -r '"service_exposure_state=\(.service_exposure_state // "absent") reason=\(.service_exposure_reason // "-") discovery=\(.service_discovery_enabled // "absent") routing=\(.gateway_service_routing // "null") mode=\(.workspace_mode // "absent")"' <<<"${j}" 2>/dev/null)"
  ns=$(jq -r '.namespace // empty' <<<"${j}" 2>/dev/null)
  lines=$(kubectl -n "${ns:-none}" get cm openshell-gateway-config -o json 2>/dev/null \
    | jq -r '.data|to_entries[]|.value' | grep -E '^[[:space:]]*enable_gateway_service_routing' | tr -s ' \t' ' ' | sort -u | paste -sd';' -)
  check "${p}.routing-off" "$([[ -n "${lines}" && "${lines}" != *true* ]]; echo $?)" \
    "${lines:-enable_gateway_service_routing is not rendered in gateway.toml of ${ns:-an unknown namespace}}"
}

# route_start <sandbox>: write the run-unique value, copy the workload
# (workload.py: /marker.txt, /headers, /ws) into the sandbox and start it.
route_start() {
  local sb=$1 gw=${OSH_GW:-${GW_MAIN}} code
  code=$(base64 < "${SCRIPT_DIR}/workload.py" | tr -d '\n')
  osh "${gw}" sandbox exec -n "${sb}" -- sh -c "mkdir -p /tmp/www && echo $(run_marker "${sb}") > /tmp/www/marker.txt \
    && echo ${code} | base64 -d > /tmp/workload.py; \
    curl -s -m 3 -o /dev/null http://127.0.0.1:${ROUTE_PORT}/headers \
    || (nohup python3 /tmp/workload.py ${ROUTE_PORT} /tmp/www >/dev/null 2>&1 &); sleep 1" >/dev/null 2>&1
}

# app_probe <mode> <args>...: app_probe.py with the sign-in settings in its
# environment only, never on its command line.
app_probe() {
  UPGRADE_TEST_USER="${UPGRADE_TEST_USER}" UPGRADE_TEST_PASSWORD="${UPGRADE_TEST_PASSWORD}" \
    UPGRADE_TEST_INSECURE_TLS="${UPGRADE_TEST_INSECURE_TLS}" python3 "${SCRIPT_DIR}/app_probe.py" "$@"
}

proxy_uid() { kubectl -n "$1" get deploy hypershell-service-auth -o jsonpath='{.metadata.uid}' 2>/dev/null; }

# exposure_probe <check prefix> <gateway> <sandbox> <first|later>: steps 1 to 6
# of the active exposure probe for service web on that sandbox.
exposure_probe() {
  local p=$1 gw=$2 sb=$3 order=$4 ns domain out url host label proxy0 proxy1="" r code="" ok
  local rec0 rec1 first="" cl
  local OSH_GW=${gw}
  ns=$(gwfield "${gw}" .namespace)
  domain=$(app_domain)
  proxy0=$(proxy_uid "${ns}")
  rec0=$(client_record "${ns}")
  route_start "${sb}"
  # 1. Expose with the OpenShell CLI, with no HyperShell API call before it.
  out=$(osh "${gw}" service expose "${sb}" "${ROUTE_PORT}" "${ROUTE_SERVICE}" 2>&1 | quiet)
  url=$(grep -oE 'https://[^[:space:]"]+' <<<"${out}" | tail -1)
  host=$(sed -E 's#^https://([^/:]+).*#\1#' <<<"${url}")
  label=${host%%.*}
  [[ -n "${url}" ]] && printf '%s\n' "${url}" > "${UPGRADE_TEST_DIR}/service-${sb}.url"
  # 2. One DNS label directly under the application domain.
  if [[ -z "${url}" ]]; then
    check "${p}.expose" 1 "url=none: the CLI returned no https URL: $(tail -1 <<<"${out}" | cut -c1-160)"
  elif [[ -z "${domain}" ]]; then
    check "${p}.expose" skip "url=${url}; the application domain is unknown: set UPGRADE_TEST_APP_DOMAIN or deploy the hypershell-services ConfigMap"
  else
    check "${p}.expose" "$([[ -n "${label}" && "${host}" == "${label}.${domain}" ]]; echo $?)" "url=${url} domain=${domain}"
  fi
  # 3. Lazy authentication (OSG-SVCX-11). Right after the first service is
  # exposed, before sign-in is ready, the host answers the pending response.
  # The first answer that is not a connection error is the observation.
  if [[ "${order}" == first && -n "${url}" ]]; then
    for _ in $(seq 1 10); do
      first=$(app_probe anonymous "${url%/}/marker.txt")
      [[ "${first}" != unreachable:* ]] && break
      sleep 1
    done
  fi
  for _ in $(seq 1 60); do
    proxy1=$(proxy_uid "${ns}")
    [[ -n "${proxy1}" ]] && kubectl -n "${ns}" rollout status deploy/hypershell-service-auth --timeout=5s >/dev/null 2>&1 && break
    sleep 3
  done
  rec1=$(client_record "${ns}")
  if [[ -z "${url}" ]]; then
    # Without a URL only the OAuth2 Proxy is observed: a correct one is SKIP.
    if [[ "${order}" == first ]]; then ok=$([[ -z "${proxy0}" && -n "${proxy1}" ]]; echo $?)
    else ok=$([[ -n "${proxy0}" && "${proxy1}" == "${proxy0}" ]]; echo $?); fi
    if [[ "${ok}" == 0 ]]; then
      check "${p}.lazy-auth" skip "proxy=before:${proxy0:-none} after:${proxy1:-none}; no service URL, so the client and the pending response cannot be observed"
    else
      check "${p}.lazy-auth" 1 "proxy=before:${proxy0:-none} after:${proxy1:-none}"
    fi
    check_skip_all "no service URL to probe: the expose check failed" \
      "${p}.signin-required" "${p}.app-response" "${p}.backend" "${p}.no-gateway"
    return 0
  fi
  # An unauthenticated request goes to sign-in, never to the workload. Wait for
  # the route to be served first; a pending answer is not the result.
  r=""
  for _ in $(seq 1 40); do
    r=$(app_probe anonymous "${url%/}/marker.txt")
    code=$(sed -nE 's/^status=([0-9]+).*/\1/p' <<<"${r}")
    [[ "${code}" =~ ^30[1278]$ || "${code}" == 200 ]] && break
    sleep 5
  done
  if [[ "${r}" == unreachable:* ]]; then
    check "${p}.signin-required" skip "application ingress unavailable: ${r#unreachable: }"
  else
    check "${p}.signin-required" "$([[ "${code}" =~ ^30[1278]$ && "${r}" == *" signin=yes"* ]]; echo $?)" "${r}"
  fi
  # The identity-provider client the OAuth2 Proxy sends the browser to: the
  # gateway's own client, the same one for every service of the gateway.
  cl=$(app_probe client "${url%/}/marker.txt" | sed -nE 's/^client=([^ ]+).*/\1/p')
  lazy_auth_check "${p}" "${order}" "hypershell-services-${ns}" "proxy=before:${proxy0:-none} after:${proxy1:-none}" \
    "${proxy0}" "${proxy1}" "${rec0}" "${rec1}" "${cl:-none}" "${first}"
  exposure_reach "${p}" "${gw}" "${sb}" "${url}"
}

# client_record <gateway namespace>: whether the controller's cleanup record
# for the gateway's identity-provider client exists. The controller writes it
# before it creates the client (client_cleanup.go trackClient), so "none"
# means this installation has not created the client. Prints present, none or
# unknown.
client_record() {
  local out
  if out=$(kubectl -n "${HYPERSHELL_NAMESPACE}" get configmap "hs-app-client-$1" -o name 2>&1); then
    echo present
  elif grep -q NotFound <<<"${out}"; then
    echo none
  else
    echo unknown
  fi
}

# lazy_auth_check <prefix> <first|later> <expected client> <evidence> <proxy0>
# <proxy1> <record0> <record1> <client> <first anonymous answer>
# first: no proxy and no client record before; the pending response before
# readiness; the proxy, the record and the expected client after.
# later: the same proxy, the record and the expected client; no second set.
# A contradiction is FAIL; an observation the run could not make is SKIP.
lazy_auth_check() {
  local p=$1 order=$2 want=$3 ev=$4 proxy0=$5 proxy1=$6 rec0=$7 rec1=$8 cl=$9 first=${10} bad="" why=""
  ev="${ev} client-record=before:${rec0} after:${rec1} client=${cl}"
  if [[ "${order}" == first ]]; then
    ev="${ev} first-answer=(${first:-none})"
    [[ -n "${proxy0}" ]] && bad+="an OAuth2 Proxy existed before the first service; "
    [[ "${rec0}" == present ]] && bad+="the client record existed before the first service; "
    if [[ "${first}" == *" pending=yes"* ]]; then
      :
    elif [[ "${first}" == status=* && "${first}" != *" signin=yes"* ]]; then
      bad+="the first answer before readiness was not the pending response; "
    else
      why+="the pending response could not be observed (sign-in was already ready or the host was unreachable); "
    fi
  else
    [[ -z "${proxy0}" ]] && bad+="no OAuth2 Proxy existed before the later service; "
    [[ -n "${proxy0}" && -n "${proxy1}" && "${proxy1}" != "${proxy0}" ]] && bad+="the OAuth2 Proxy was replaced; "
  fi
  [[ -z "${proxy1}" ]] && bad+="no ready OAuth2 Proxy after the service; "
  [[ "${rec1}" == none ]] && bad+="no client record after the service; "
  if [[ "${cl}" == none ]]; then
    why+="the sign-in redirect named no client; "
  elif [[ "${cl}" != "${want}" ]]; then
    bad+="the sign-in redirect uses client ${cl}, not ${want}; "
  fi
  [[ "${rec0}" == unknown || "${rec1}" == unknown ]] && why+="the client record could not be read; "
  if [[ -n "${bad}" ]]; then
    check "${p}.lazy-auth" 1 "${ev}; ${bad%; }"
  elif [[ -n "${why}" ]]; then
    check "${p}.lazy-auth" skip "${ev}; ${why%; }"
  else
    check "${p}.lazy-auth" 0 "${ev}"
  fi
}

# exposure_reach <check prefix> <gateway> <sandbox> <url>: steps 4 to 6.
exposure_reach() {
  local p=$1 gw=$2 sb=$3 url=$4 ns host marker t0 r route backend port ip pod lines gwp gwpod logs
  if [[ -z "${url}" ]]; then
    check_skip_all "no service URL recorded for ${sb}" "${p}.app-response" "${p}.backend" "${p}.no-gateway"
    return 0
  fi
  ns=$(gwfield "${gw}" .namespace)
  host=$(sed -E 's#^https://([^/:]+).*#\1#' <<<"${url}")
  marker=$(run_marker "${sb}")
  t0=$(date -u +%Y-%m-%dT%H:%M:%SZ)
  # 4. After sign-in, the application Gateway listener returns the value.
  r=$(app_probe signin "${url%/}/marker.txt" "${marker}")
  case "${r}" in
    unreachable:*) check "${p}.app-response" skip "application ingress unavailable: ${r#unreachable: }" ;;
    signin:*) check "${p}.app-response" skip "sign-in could not be completed: ${r#signin: }" ;;
    *) check "${p}.app-response" "$([[ "${r}" == "status=200 marker=found"* ]]; echo $?)" "marker=${marker} ${r}" ;;
  esac
  # 5. The route's backend endpoint is the sandbox's ready supervisor pod on 9443.
  route=$(kubectl -n "${ns}" get httproute -l "hypershell.io/app-host=${host%%.*}" -o json 2>/dev/null)
  backend=$(jq -r '[.items[0].spec.rules[]? | select(any(.matches[]?; .path.value=="/")) | .backendRefs[0]] | (.[0] // {}) | .name // empty' <<<"${route}" 2>/dev/null)
  port=$(jq -r '[.items[0].spec.rules[]? | select(any(.matches[]?; .path.value=="/")) | .backendRefs[0]] | (.[0] // {}) | .port // empty' <<<"${route}" 2>/dev/null)
  ip=$(kubectl -n "${ns}" get endpointslice -l "kubernetes.io/service-name=${backend:-none}" -o json 2>/dev/null \
    | jq -r '[.items[].endpoints[]? | select(.conditions.ready!=false) | .addresses[]] | unique | join(",")')
  pod=$(kubectl -n "${ns}-default" get pods -o json 2>/dev/null | jq -r --arg ip "${ip:-none}" --arg sb "${sb}" '[.items[]
    | select(.status.podIP==$ip)
    | select(.metadata.labels["openshell.ai/boundary-role"]=="supervisor")
    | select((.metadata.name|startswith($sb)) or ([.metadata.labels[]?] | index($sb)))
    | select(any(.status.conditions[]?; .type=="Ready" and .status=="True"))
    | .metadata.name] | join(",")')
  check "${p}.backend" "$([[ "${port}" == 9443 && -n "${ip}" && "${ip}" != *,* && -n "${pod}" && "${pod}" != *,* ]]; echo $?)" \
    "backend=${ip:-none}:${port:-none} service=${backend:-none} supervisor-pod=${pod:-none}"
  # 6. The OpenShell gateway did not carry the request. The gateway HTTP probe
  # runs first, so the log window holds at least that request: a log that
  # cannot be read, or is empty, proves nothing and is SKIP.
  gwp=$(route_probe "${sb}" | head -1)
  logs="" lines=""
  gwpod=$(gateway_pod_name "${ns}")
  if [[ -n "${gwpod}" && "${gwpod}" != *,* ]] \
    && logs=$(kubectl -n "${ns}" logs "${gwpod}" --all-containers --since-time="${t0}" 2>/dev/null) \
    && [[ -n "${logs}" ]]; then
    lines=$(grep -cF -- "${host}" <<<"${logs}")
    check "${p}.no-gateway" "$([[ "${lines}" -eq 0 && "${gwp}" != *"${marker}"* ]]; echo $?)" \
      "gateway-probe=${gwp:-no answer} gateway-log-lines-with-host=${lines} gateway-log-lines=$(wc -l <<<"${logs}" | tr -d ' ')"
  else
    check "${p}.no-gateway" skip "gateway log of ${gwpod:-no gateway pod} could not be read or was empty since ${t0}; gateway-probe=${gwp:-no answer}"
  fi
}

# supervisor_stable <check id> <sandbox namespace> <sandbox>: the sandbox's pods
# kept their UID and images from the before snapshot to the after snapshot.
supervisor_stable() {
  local id=$1 ns=$2 sb=$3 before after
  before=$(grep -F -- "${ns}"$'\t'"${sb}" "${UPGRADE_TEST_DIR}/snap-before/pods.tsv" 2>/dev/null | cut -f2,3,5 | sort)
  after=$(grep -F -- "${ns}"$'\t'"${sb}" "${UPGRADE_TEST_DIR}/snap-after/pods.tsv" 2>/dev/null | cut -f2,3,5 | sort)
  check "${id}" "$([[ -n "${before}" && "${before}" == "${after}" ]]; echo $?)" \
    "uid=$(cut -f2 <<<"${after:-none}" | paste -sd, -) images=$(cut -f3 <<<"${after:-none}" | paste -sd, -)${before:+; before: $(cut -f2 <<<"${before}" | paste -sd, -)}"
}

# record_digests <phase> <namespace of a gateway on the candidate>: the image
# digests the candidate stack runs, for the run metadata (CICD-UPQ-15).
record_digests() {
  local gw api ctl
  gw=$(pod_image_ids "$2" openshell-gateway-)
  ctl=$(pod_image_ids "${HYPERSHELL_NAMESPACE}" hypershell-controller-)
  api=$(pod_image_ids "${HYPERSHELL_NAMESPACE}" hypershell-api-server-)
  jq -n --arg g "${gw}" --arg c "${ctl}" --arg a "${api}" '{gateway:$g,controller:$c,api:$a}' \
    > "${UPGRADE_TEST_DIR}/digests-$1.json"
}

pod_image_ids() { # pod_image_ids <namespace> <pod name prefix>
  kubectl -n "$1" get pods -o json 2>/dev/null | jq -r --arg p "$2" '[.items[]
    | select(.metadata.name|startswith($p)) | select(.metadata.deletionTimestamp==null)
    | .status.containerStatuses[0].imageID // empty] | unique | join(",")'
}

cmd_pending() {
  load_env
  local ns uid0 seen=1
  ns=$(gwfield "${GW_MAIN}" .namespace)
  uid0=$(gateway_pod_uid "${ns}")
  set_target "${GW_MAIN}" "${NEW_BUNDLE}"
  # The exposure fixtures go through the same candidate upgrade.
  local n
  for n in "${GW_OPTOUT}" "${GW_INACTIVE}" "${GW_L1}" "${GW_L2}"; do
    [[ -n "$(gwjson "${n}")" ]] && set_target "${n}" "${NEW_BUNDLE}"
  done
  wait_gw "${GW_MAIN}" '[.provisioning_conditions[]?.message]|join(" ")|contains("not available on this cluster")' 120 && seen=0
  check pending.condition "${seen}" \
    "$(gwjson "${GW_MAIN}" | jq -r '[.provisioning_conditions[]?|select(.message!="")|.type+": "+.message]|join("; ")')"
  sleep 30
  snapshot pending
  check pending.bundle-unchanged \
    "$([[ "$(gwfield "${GW_MAIN}" .deployed_bundle)" == "${OLD_BUNDLE}" ]]; echo $?)" "$(gwfield "${GW_MAIN}" .deployed_bundle)"
  check pending.pod-untouched "$([[ "$(gateway_pod_uid "${ns}")" == "${uid0}" ]]; echo $?)" "${uid0}"
  check pending.serves \
    "$(osh "${GW_MAIN}" status 2>&1 | grep -q Connected; echo $?)" "phase $(gwfield "${GW_MAIN}" .phase)"
  check pending.nothing-else \
    "$(diff -q <(cat "${UPGRADE_TEST_DIR}"/snap-before/{pods,secrets,helm}.tsv) <(cat "${UPGRADE_TEST_DIR}"/snap-pending/{pods,secrets,helm}.tsv) >/dev/null; echo $?)" \
    "pods, secrets and Helm releases of every gateway"
}

# One line per probe: the time, then the status and version, or why it failed
# ("no answer: <first line of the error>", "no answer: timed out").
cmd_probe_loop() {
  local t out line
  while [[ ! -f "${UPGRADE_TEST_DIR}/stop-probe" ]]; do
    t=$(date +%H:%M:%S)
    out=$(timeout 20 "${SELF}" osh "${GW_MAIN}" status 2>&1)
    line=$(grep -E 'Status|Version' <<<"${out}" | tr -s ' \n' ' ')
    if [[ "${line}" != *Connected* ]]; then
      line="no answer: $(quiet <<<"${out}" | head -1 | tr -s ' \t' ' ' | cut -c1-160)"
      [[ "${line}" == "no answer: " ]] && line="no answer: timed out"
    fi
    printf '%s  %s\n' "${t}" "${line}"
    sleep 1
  done >> "${UPGRADE_TEST_DIR}/probe.log"
}

# probe_outage <probe.log>: "<longest outage in seconds> <good probes>". The
# outage counts from the start of the log to the first good answer, between
# two good answers, and from the last good answer to the end of the log, so a
# gateway that never answers or stops answering for good cannot pass. Times
# that go backwards are taken to cross midnight.
probe_outage() {
  awk '{ split($1, t, ":"); raw = t[1]*3600 + t[2]*60 + t[3]
         if (n && raw + off < prev) off += 86400
         now = raw + off; prev = now
         if (!n) first = now; n++; last = now
         if (/Connected/) { if (good) { if (now - lastgood > max) max = now - lastgood } else lead = now - first
                            good++; lastgood = now } }
       END { if (!good) max = last - first
             else { if (lead > max) max = lead; if (last - lastgood > max) max = last - lastgood }
             print max + 0, good + 0 }' "$1"
}

cmd_upgrade() {
  load_env
  local idle_ns idle_uid start took ok=1 total failed gap good probe_pid
  idle_ns=$(gwfield "${GW_IDLE}" .namespace)
  idle_uid=$(gateway_pod_uid "${idle_ns}")
  rm -f "${UPGRADE_TEST_DIR}/stop-probe" "${UPGRADE_TEST_DIR}/probe.log"
  "${SELF}" probe-loop &
  probe_pid=$!
  # Stop the probe however this phase ends; `die` exits, and a probe left
  # running keeps starting CLI containers and writing to the next run's log.
  # shellcheck disable=SC2064  # expand the pid now
  trap "touch '${UPGRADE_TEST_DIR}/stop-probe'; kill ${probe_pid} 2>/dev/null" EXIT
  sleep 10
  start=${SECONDS}
  roll new
  wait_gw "${GW_MAIN}" ".deployed_bundle==\"${NEW_BUNDLE}\" and .observed_generation==.generation and .phase==\"Running\"" 600 && ok=0
  took=$((SECONDS - start))
  sleep 20
  touch "${UPGRADE_TEST_DIR}/stop-probe"
  wait
  check upgrade.main-upgraded "${ok}" "${took}s after the rollout started"
  check upgrade.main-new-version \
    "$([[ "$(gwfield "${GW_MAIN}" .gateway_version)" == "$(ver "${NEW_TAG}")" ]]; echo $?)" "$(gwfield "${GW_MAIN}" .gateway_version)"
  total=$(wc -l < "${UPGRADE_TEST_DIR}/probe.log" | tr -d ' ')
  failed=$(grep -vc Connected "${UPGRADE_TEST_DIR}/probe.log")
  # A single-replica gateway cannot swap its pod with no gap at all, so the
  # measure is the longest outage, not zero failures.
  read -r gap good < <(probe_outage "${UPGRADE_TEST_DIR}/probe.log")
  check upgrade.outage \
    "$([[ ${good:-0} -gt 0 && ${gap:-0} -le ${UPGRADE_TEST_MAX_OUTAGE_SECONDS} ]]; echo $?)" \
    "longest gap ${gap}s (at most ${UPGRADE_TEST_MAX_OUTAGE_SECONDS}s); ${failed} of ${total} probes failed"
  check upgrade.idle-stayed \
    "$([[ "$(gwfield "${GW_IDLE}" .gateway_version)" == "$(ver "${OLD_TAG}")" && "$(gateway_pod_uid "${idle_ns}")" == "${idle_uid}" ]]; echo $?)" \
    "$(gwfield "${GW_IDLE}" .gateway_version)"
  record_digests upgrade "$(gwfield "${GW_MAIN}" .namespace)"
}

forget_results() { # forget_results <phase>
  [[ -f "${RESULTS}" ]] || return 0
  awk -F'\t' -v p="$1" '$5 != p' "${RESULTS}" > "${RESULTS}.tmp" && mv "${RESULTS}.tmp" "${RESULTS}"
}

subset() { [[ -z "$(comm -23 <(sort "$1") <(sort "$2"))" ]]; }   # every line of $1 is in $2

cmd_after() {
  load_env
  snapshot after
  verify after
  local d="${UPGRADE_TEST_DIR}" ns out dbb dba changed reissued
  ns=$(gwfield "${GW_MAIN}" .namespace)
  dbb="${d}/snap-before/db-${GW_MAIN}.txt" dba="${d}/snap-after/db-${GW_MAIN}.txt"

  check after.user-view \
    "$(diff -q "${d}/verify-before.txt" "${d}/verify-after.txt" >/dev/null; echo $?)" \
    "$(diff "${d}/verify-before.txt" "${d}/verify-after.txt" | grep -c '^[<>]') changed lines"
  # The gateway's own namespace only; the sandbox namespace gains secrets with
  # every new sandbox. Secrets the cluster issues for service accounts (OpenShift
  # registry pull secrets, token secrets) are re-issued when the chart recreates
  # a service account; they hold no gateway data, so they are listed, not failed.
  changed=$(diff <(awk -F'\t' -v ns="${ns}" '$1==ns' "${d}/snap-before/secrets.tsv") \
    <(awk -F'\t' -v ns="${ns}" '$1==ns' "${d}/snap-after/secrets.tsv") \
    | awk -F'\t' '/^[<>]/ {sub(/^[<>] /, ""); print $4 "\t" $2}' | sort -u)
  reissued=$(awk -F'\t' '$1 ~ /^kubernetes.io\/(dockercfg|service-account-token)$/ {print $2}' <<<"${changed}" | paste -sd, -)
  changed=$(awk -F'\t' '$1 != "" && $1 !~ /^kubernetes.io\/(dockercfg|service-account-token)$/ {print $2 " (" $1 ")"}' <<<"${changed}" | paste -sd, -)
  check after.secrets "$([[ -z "${changed}" ]]; echo $?)" \
    "$(awk -F'\t' -v ns="${ns}" '$1==ns' "${d}/snap-after/secrets.tsv" | wc -l | tr -d ' ') secrets${changed:+; changed: ${changed}}${reissued:+; re-issued by the cluster: ${reissued}}"
  check after.gateway-pod \
    "$(awk -F'\t' -v ns="${ns}" -v t=":${NEW_TAG}" '$1==ns && $2 ~ /^openshell-gateway-/ && $4=="0" && index($5,t) {ok=1} END {exit !ok}' "${d}/snap-after/pods.tsv"; echo $?)" \
    "$(awk -F'\t' -v ns="${ns}" '$1==ns && $2 ~ /^openshell-gateway-/ {print "restarts=" $4, $5}' "${d}/snap-after/pods.tsv")"
  if [[ "$(db_mode)" == skip ]]; then
    check after.database skip "UPGRADE_TEST_DB=skip"
  else
    check after.database \
      "$([[ "$(grep -c ' cols=' "${dbb}")" -gt 0 ]] && subset <(grep -v '^#' "${dbb}" | sed 's/ cols=.*//') <(grep -v '^#' "${dba}" | sed 's/ cols=.*//'); echo $?)" \
      "$(grep -c ' cols=' "${dbb}") tables before, $(diff "${dbb}" "${dba}" | grep -c '^>') new lines after"
  fi
  # Pods of every gateway the run asked to upgrade may change; the idle
  # gateway and every other gateway's pods may not.
  local upgraded n
  upgraded=$(for n in "${GW_MAIN}" "${GW_OPTOUT}" "${GW_INACTIVE}" "${GW_L1}" "${GW_L2}"; do gwfield "${n}" '.namespace // empty'; done | paste -sd'|' -)
  check after.others-untouched \
    "$(diff -q <(grep -vE "^(${upgraded:-${ns}})(-default)?"$'\t' "${d}/snap-before/pods.tsv") \
      <(grep -vE "^(${upgraded:-${ns}})(-default)?"$'\t' "${d}/snap-after/pods.tsv") >/dev/null; echo $?)" \
    "pods outside the upgraded gateways (${upgraded:-${ns}})"

  osh "${GW_MAIN}" sandbox start s-stop 2>&1 | quiet | tail -1 >&2
  out=""
  for _ in $(seq 1 30); do
    out=$(osh "${GW_MAIN}" sandbox exec -n s-stop -- cat /sandbox/marker.txt 2>&1 | quiet | tail -1)
    [[ "${out}" == marker-s-stop-old ]] && break
    sleep 5
  done
  check after.stopped-sandbox "$([[ "${out}" == marker-s-stop-old ]]; echo $?)" "${out}"

  timeout 300 "${SELF}" osh "${GW_MAIN}" sandbox create --name s-new --from "${SANDBOX_IMAGE_B}" --provider up-cred </dev/null >/dev/null 2>&1
  out=""
  for _ in $(seq 1 30); do
    out=$(osh "${GW_MAIN}" sandbox exec -n s-new -- sh -c \
      "curl -s -m 10 -H \"Authorization: Bearer \$ECHO_PASSWORD\" http://up-echo.${ECHO_NS}.svc.cluster.local:8080/" 2>&1 | quiet | tail -1)
    [[ "${out}" == "auth=Bearer ${ECHO_SECRET}" ]] && break
    sleep 5
  done
  check after.new-sandbox-credential "$([[ "${out}" == "auth=Bearer ${ECHO_SECRET}" ]]; echo $?)" "${out}"

  # The sandbox from before the upgrade still runs the old supervisor; the new
  # one runs the new supervisor and gets the same policy now.
  egress_checks after.egress-allowed-old after.egress-refused-old s-web
  allow_egress s-new
  egress_checks after.egress-allowed-new after.egress-refused-new s-new
  # Service A, exposed before the upgrade and still served by the supervisor
  # its sandbox started with, then service B on a sandbox created after the
  # upgrade, both through the application Gateway (CICD-UPQ-06). A gateway HTTP
  # probe is evidence only that the gateway did not carry the request.
  # Verifies: OSG-ROUT-13.05
  exposure_state exposure.active.after "${GW_MAIN}"
  exposure_reach exposure.active.after.a "${GW_MAIN}" s-web "$(cat "${UPGRADE_TEST_DIR}/service-s-web.url" 2>/dev/null)"
  supervisor_stable exposure.active.after.supervisor-stable "${ns}-default" s-web
  exposure_probe exposure.active.after.b "${GW_MAIN}" s-new later

  out=$(CLI_TAG="${OLD_TAG}" osh "${GW_MAIN}" sandbox list 2>&1 | quiet)
  check after.old-cli "$(grep -q '^s-run' <<<"${out}"; echo $?)" \
    "$(cli_version "${OLD_TAG}"): $(grep -c . <<<"${out}") lines"
  exposure_after
}

# egress_checks <phase> <sandbox> [label]: the allowed host answers, a host
# outside the policy stays blocked. On a failure in "before", check that the
# cluster itself has internet access.
# The refusal must come from curl itself (HTTP 000 with a connection error), so
# a sandbox that is gone or a CLI that failed cannot pass as "refused".
egress_checks() { # egress_checks <allowed check id> <refused check id> <sandbox>
  local allowed_id=$1 refused_id=$2 sb=$3 r
  r=$(egress_code "${sb}" "${UPGRADE_TEST_EGRESS_HOST}")
  check "${allowed_id}" "$(reached "${r%% *}"; echo $?)" "${sb} -> ${UPGRADE_TEST_EGRESS_HOST}: $(egress_evidence "${r}")"
  r=$(egress_try "${sb}" "${UPGRADE_TEST_DENIED_HOST}")
  check "${refused_id}" "$(refused "${r}"; echo $?)" "${sb} -> ${UPGRADE_TEST_DENIED_HOST}: $(egress_evidence "${r}")"
}

egress_evidence() { # "301 0" -> "HTTP 301"; "000 7" -> "HTTP 000, curl exit 7"
  case "$1" in
    none) echo "curl did not run (sandbox or gateway unreachable)" ;;
    *" 0") echo "HTTP ${1%% *}" ;;
    *) echo "HTTP ${1%% *}, curl exit ${1##* }" ;;
  esac
}

cmd_current() {
  load_env
  local start=${SECONDS} ok=1
  set_target "${GW_IDLE}" current
  wait_gw "${GW_IDLE}" ".deployed_bundle==\"${NEW_BUNDLE}\" and .observed_generation==.generation and .phase==\"Running\" and .gateway_version==\"$(ver "${NEW_TAG}")\"" 600 && ok=0
  check current.idle-upgraded "${ok}" \
    "$((SECONDS - start))s, version $(gwfield "${GW_IDLE}" .gateway_version)"
}

cmd_reapply() {
  load_env
  local ns uid0 uid1 rev0 ok=1 target
  ns=$(gwfield "${GW_MAIN}" .namespace)
  uid0=$(gateway_pod_uid "${ns}")
  rev0=$(helm_revisions "${ns}")
  target="${NEW_BUNDLE}#reapply-$(date +%s)"
  set_target "${GW_MAIN}" "${target}"
  for _ in $(seq 1 60); do
    if [[ "$(helm_revisions "${ns}")" -gt "${rev0}" ]] \
      && [[ "$(gwjson "${GW_MAIN}" | jq -r '.observed_generation==.generation and .phase=="Running"')" == true ]]; then ok=0; break; fi
    sleep 3
  done
  check reapply.helm-revision "${ok}" "revisions ${rev0} -> $(helm_revisions "${ns}")"
  uid1=$(gateway_pod_uid "${ns}")
  check reapply.pod-kept \
    "$([[ -n "${uid0}" && "${uid1}" == "${uid0}" ]]; echo $?)" "before=${uid0:-none}; after=${uid1:-none}"
}

# A brand-new install on the upgraded stack: a gateway that never ran the old
# version, a provider, and a sandbox that uses it.
cmd_fresh() {
  load_env
  local start ok=1 ns out images gw=${GW_FRESH}
  local OSH_GW=${GW_FRESH}   # the sandbox helpers act on this gateway
  local MARKER_AGE=new       # and mark the workspace as written after the upgrade
  start=${SECONDS}
  if [[ -z "$(gwjson "${gw}")" ]]; then
    api POST /gateways -d "$(jq -n --arg n "${gw}" --arg p "$(placement)" '{name:$n,placement:{selector:[$p]}}')" \
      | jq -c '{name,namespace,reason}' >&2
  fi
  wait_gw "${gw}" ".phase==\"Running\" and .observed_generation==.generation and .gateway_version==\"$(ver "${NEW_TAG}")\"" 600 && ok=0
  check fresh.version "${ok}" \
    "$((SECONDS - start))s, version $(gwfield "${gw}" .gateway_version)"
  [[ ${ok} -eq 0 ]] || return 1
  check fresh.bundle \
    "$([[ "$(gwfield "${gw}" .deployed_bundle)" == "${NEW_BUNDLE}" ]]; echo $?)" "$(gwfield "${gw}" .deployed_bundle)"
  ns=$(gwfield "${gw}" .namespace)
  out=$(kubectl -n "${ns}" get pods -o json | jq -r '.items[] | select(.metadata.name|startswith("openshell-gateway-"))
    | [.spec.containers[0].image, ([.status.containerStatuses[]?.restartCount]|add|tostring)] | @tsv' | head -1)
  check fresh.image \
    "$([[ "${out}" == *":${NEW_TAG}"* ]]; echo $?)" "$(tr '\t' ' ' <<<"${out}") restarts"

  make_provider "${gw}"
  check fresh.provider "$?" "up-cred, profile up-echo"
  make_sandbox s-fresh --from "${SANDBOX_IMAGE_B}" --provider up-cred
  out=$(osh "${gw}" sandbox exec -n s-fresh -- cat /sandbox/marker.txt 2>&1 | quiet | tail -1)
  check fresh.workspace \
    "$([[ "${out}" == marker-s-fresh-new ]]; echo $?)" "${out}"
  images=$(kubectl -n "${ns}-default" get pods -o json | jq -r '[.items[].spec.containers[].image | select(test("supervisor"))] | unique | join(",")')
  check fresh.supervisor \
    "$([[ -n "${images}" && "${images}" != *","* && "${images}" == *":${NEW_TAG}" ]]; echo $?)" "${images:-no supervisor pod}"
  out=""
  for _ in $(seq 1 30); do
    out=$(osh "${gw}" sandbox exec -n s-fresh -- sh -c \
      "curl -s -m 10 -H \"Authorization: Bearer \$ECHO_PASSWORD\" http://up-echo.${ECHO_NS}.svc.cluster.local:8080/" 2>&1 | quiet | tail -1)
    [[ "${out}" == "auth=Bearer ${ECHO_SECRET}" ]] && break
    sleep 5
  done
  check fresh.credential "$([[ "${out}" == "auth=Bearer ${ECHO_SECRET}" ]]; echo $?)" "${out}"
  out=$(osh "${gw}" sandbox exec -n s-fresh -- sh -c \
    "case \"\$ECHO_PASSWORD\" in *${ECHO_SECRET}*) echo env=LEAKED ;; openshell:resolve:*) echo env=placeholder ;; *) echo env=other ;; esac" \
    2>&1 | quiet | tail -1)
  check fresh.placeholder "$([[ "${out}" == env=placeholder ]]; echo $?)" "${out}"
  allow_egress s-fresh
  egress_checks fresh.egress-allowed fresh.egress-refused s-fresh
  record_fixture_clusters "${gw}"
  record_digests fresh "${ns}"
  exposure_state exposure.fresh "${gw}"
  exposure_probe exposure.fresh.c "${gw}" s-fresh first
}

# Checks of one phase as a Markdown table.
checks_table() { # checks_table <phase>
  echo "| Result | Check | Evidence |"
  echo "|---|---|---|"
  awk -F'\t' -v p="$1" '$5==p { gsub(/\|/, "/", $8); print "| " $1 " | `" $3 "` " $6 " | " $8 " |" }' "${RESULTS}"
}

fenced() { echo '```'; cat; echo '```'; }

# The report explains each step, so a reader who never saw the test can judge
# it. It reads saved evidence only, so it still works after cleanup.
render_report() {
  local d="${UPGRADE_TEST_DIR}" passed failed skipped v=() incomplete
  # shellcheck disable=SC1091
  source "${d}/run"
  passed=$(grep -c '^PASS' "${RESULTS}")
  failed=$(grep -c '^FAIL' "${RESULTS}")
  skipped=$(grep -c '^SKIP' "${RESULTS}")
  # The verdict comes from verdict.json only (CICD-UPQ-14); counts never decide it.
  mapfile -t v < <(jq -r '.overall, .upgrade, .exposure, .target_kind, (.qualifies|tostring), (.complete|tostring)' \
    "${d}/verdict.json" 2>/dev/null)
  [[ ${#v[@]} -eq 6 ]] || v=(INCOMPLETE INCOMPLETE INCOMPLETE diagnostic false false)
  incomplete=$(jq -r '.incomplete[]? | "| `\(.id)` | \(.fixture) | \(.phase) | \(.reason | gsub("[|]"; "/")) |"' \
    "${d}/verdict.json" 2>/dev/null)
  cat <<EOF
# OpenShell upgrade test: ${OLD_TAG} to ${NEW_TAG}

**Verdict: ${v[0]}.** Upgrade: ${v[1]}. Service exposure: ${v[2]}. Target: ${v[3]}.
Complete run: ${v[5]}. $([[ "${v[4]}" == true ]] && echo "This run qualifies this bump." \
  || echo "This run does not qualify the bump.")

Recorded: ${passed} checks passed, ${failed} failed, ${skipped} skipped. The verdict
also counts mandatory checks that recorded nothing; see "Mandatory checks without
passing evidence" below and \`verdict.json\`.

This test answers one question: can gateways that already exist move to the
new OpenShell version without losing anything?

It uses two builds of HyperShell on one live cluster.

- The **old stack** is the base branch as it is today. It deploys OpenShell ${OLD_TAG}.
  Its controller image is \`${OLD_CONTROLLER_IMAGE}\`, and its bundle name is \`${OLD_BUNDLE}\`.
- The **new stack** is the base branch with the change merged in. It deploys OpenShell ${NEW_TAG}.
  Its controller image is \`${NEW_CONTROLLER_IMAGE}\`, and its bundle name is \`${NEW_BUNDLE}\`.

The bundle name is what a gateway's \`target_bundle\` must match before a
controller touches it. The test gives each controller its name through
\`HYPERSHELL_BUNDLE\`, the same setting a release uses.

The cluster is \`${RUN_CONTEXT:-unknown}\`, driven as \`${RUN_DRIVER:-${UPGRADE_TEST_DRIVER}}\`.
Sandboxes ran on kernel \`${SANDBOX_KERNEL:-unknown}\`. Egress results hold for that kernel only:
OpenShell v0.1.10 broke egress on kernels older than 6.4 (RHEL 9 and RHCOS) and nowhere else.

## Step 1. Build a realistic starting point on the old version

The test rolls the old stack in. Then it creates what a real environment has
before an upgrade:

- Gateway \`${GW_MAIN}\`, which will be upgraded on request.
- Gateway \`${GW_IDLE}\`, which nobody asks to upgrade. It is the control.
- A running sandbox, a stopped sandbox, and a sandbox with a stored credential,
  all on \`${GW_MAIN}\`. Each has a marker file in its workspace.
- A sandbox whose policy allows \`${UPGRADE_TEST_EGRESS_HOST}\` on port 443. A
  sandbox reaches the internet only through such a policy, so this is the real
  egress path: the supervisor's proxy and network rules.
- A small echo service in the cluster. It returns the Authorization header it
  receives, so the test can see whether the gateway injects the credential.
- An HTTP server in the egress sandbox, exposed with \`openshell service expose\`
  while the gateway has HyperShell service exposure on and gateway service
  routing off. The test signs in through the service's OAuth2 Proxy and fetches
  a run-unique value from the service URL, then follows the HTTPRoute to the
  supervisor's port 9443 and checks that the gateway never carried the request.

These checks prove the fixtures work before anything changes. A failure here is
a problem with the test or the cluster, not with the upgrade.

$(checks_table before)

## Step 2. Ask for the new version before it is available

The test sets \`target_bundle\` on \`${GW_MAIN}\` to the new bundle. The old
controller is still the only one running. It must refuse to act, say why, and
leave the gateway alone. The test waits 30 seconds and compares pods, secrets
and Helm releases of every gateway with the state from step 1.

This is the safety property of an upgrade: a request can be made early, and
nothing moves until the right controller arrives.

$(checks_table pending)

## Step 3. Roll the new controller in

The test replaces the API server and the controller with the new stack. Nobody
touches the gateways. During the whole rollout a client asks \`${GW_MAIN}\` for
its status every second or two, like a user with an open CLI.

Three things must happen. The waiting gateway upgrades by itself. The client
is cut off only briefly: a gateway has one pod, so a short gap while that pod
is replaced is expected, and the check fails above ${UPGRADE_TEST_MAX_OUTAGE_SECONDS} seconds. The gateway
with no target stays on the old version.

$(checks_table upgrade)

## Step 4. Check what survived the upgrade

The test repeats every observation from step 1 on the upgraded gateway and
compares. Then it uses the fixtures the way a user would after an upgrade:

- It starts the sandbox that was stopped before the upgrade.
- It creates a new sandbox with the credential that was stored before the upgrade.
- It checks internet egress twice: from the sandbox created before the upgrade,
  which still runs the old supervisor, and from the new sandbox, which runs the
  new one. Each must reach \`${UPGRADE_TEST_EGRESS_HOST}\` and must still be refused
  \`${UPGRADE_TEST_DENIED_HOST}\`, a host outside its policy. A pass on refusal shows
  the policy still decides; it does not fail open.
- It lists sandboxes with the old CLI version.
- It fetches the service exposed before the upgrade, which the old supervisor
  still serves, through the application path, and checks that the supervisor
  pod was not replaced. Then it exposes a service in the new sandbox and
  checks that it reuses the existing OAuth2 Proxy.

$(checks_table after)

### What changed in the gateway configuration

This is the difference in the rendered \`gateway.toml\` of \`${GW_MAIN}\`. Lines
with \`<\` are from before, lines with \`>\` are from after. Every line must be
explained by the change under test or by the upstream release notes.

$(diff "${d}/snap-before/config-${MAIN_NS}.toml" "${d}/snap-after/config-${MAIN_NS}.toml" | fenced)

### What changed in the gateway database

Each gateway has its own database, and the gateway migrates it when it starts.
This is the difference in tables and applied migrations. A new migration is
one-way: the old gateway image may not start on this database again, so a
rollback would need a database restore.

$(diff "${d}/snap-before/db-${GW_MAIN}.txt" "${d}/snap-after/db-${GW_MAIN}.txt" | fenced)

### Sandboxes that were running

These pods ran through the upgrade without a restart. They keep the old
supervisor image until they are stopped and started. That is expected.

$(grep "^${MAIN_NS}-default" "${d}/snap-after/pods.tsv" | awk -F'\t' '{print $2, $5}' | fenced)

## Step 5. Upgrade the idle gateway with \`current\`

\`target_bundle=current\` means "whatever bundle this cluster's controller runs".
It is the way to upgrade on clusters without named bundles. The test sets it on
\`${GW_IDLE}\`, which was still on the old version.

$(checks_table current)

## Step 6. Force a reapply

Adding \`#<token>\` to the target asks the controller to deploy again although
nothing else changed. It is the retry button. The test sets it on \`${GW_MAIN}\`,
which is already on the new version. The controller must run Helm again, and the
gateway pod must not restart, because nothing in it changed.

$(checks_table reapply)

## Step 7. Install from scratch on the new version

Everything so far was born on the old version. A user who starts after the
upgrade gets none of that history, so the test also creates gateway
\`${GW_FRESH}\` on the new stack. On it, it creates the same credential provider
and one sandbox, \`s-fresh\`, that uses it. The sandbox must run the new
supervisor, get the credential injected, see only a placeholder, reach
\`${UPGRADE_TEST_EGRESS_HOST}\` through its policy, be refused \`${UPGRADE_TEST_DENIED_HOST}\`,
and serve an exposed service through the application path, not the gateway.

A failure here with steps 1 to 6 passing means the new version breaks new
installs, not upgrades.

$(checks_table fresh)

## Step 8. Service exposure on every fixture

The remaining phases qualify service exposure through the application path.
They use the active gateways from the steps above, plus three more fixtures:

- the opt-out gateway \`${GW_OPTOUT}\`, whose routing record is disabled;
- the inactive gateway \`${GW_INACTIVE}\`, on a cluster the API server does not
  allow for service exposure;
- the legacy gateways \`${GW_L1}\` and \`${GW_L2}\`, which were created on the
  last version before gateway service routing existed.

Every check names its fixture and its phase. A fixture the run could not set up
is SKIP, and the verdict is then INCOMPLETE.

### Legacy fixtures

The legacy-origin stack creates L1 and L2. Then the old stack returns, L1 must
keep gateway routing and L2 is cut over explicitly. The upgrade, reapply and
cutover checks for L1 and L2 appear under step 4 and under Reconcile.

$(checks_table legacy)

### Protocols and TLS

On an upgraded and on a fresh gateway, HTTP/1.1, HTTP/2 and WebSocket must reach
the workload through the application Gateway listener. The client edge, the
supervisor connection and the OAuth2 Proxy to Keycloak hop must negotiate TLS 1.3
with \`X25519MLKEM768\`. A client that offers only X25519 or only TLS 1.2 is
rejected, and so is a request whose SNI and Host name different services. Each
supervisor certificate verifies only against its own gateway's root.

$(checks_table protocols)

### Sign-in and access

Sign-in must return to the service URL and set host-only, Secure, HttpOnly
cookies. The workload receives the verified identity, and spoofed identity
headers and credentials are stripped. Only a gateway:admin can change exposure;
a gateway:viewer, a platform:admin alone or a user with no binding cannot. A
public service answers anonymous requests without identity, and restoring
sign-in protects it again.

$(checks_table signin)

### Lifecycle

Services must answer again after a short controller restart, and they are
denied once the lease expires. A deleted service or sandbox stops serving, and
re-exposing a service does not inherit an old public grant. A session or a pod
of one gateway cannot reach another gateway, and the same service name on two
gateways gets distinct hosts.

$(checks_table lifecycle)

### Reconcile on the legacy and opt-out fixtures

A reapply or a controller restart must not turn routing on for a gateway that
has not opted in. Re-enabling the opt-out gateway must serve its service only
after sign-in and must not restore the old public grant. Cutting L1 over on the
candidate stack must last through another reapply and controller restart.

$(checks_table reconcile)

### Inactive fixture

On a cluster outside the allowlist a user can still expose a service, and
nothing may appear on the application path. The before and after checks are
listed under steps 1 and 4. This phase repeats the check with a blank allowlist
and with a nonmatching one, and checks that a fresh managed gateway on such a
cluster has no legacy URL.

$(checks_table inactive)

### Supervisor restarts

A restart that keeps the same supervisor image is allowed and keeps the image.
A supervisor image that cannot be verified stays blocked. No supervisor may
change unless a restart was requested.

$(checks_table supervisor)

## Mandatory checks without passing evidence

A mandatory check that is absent, skipped or lacks its evidence makes the
verdict INCOMPLETE, never PASS. $([[ -n "${incomplete}" ]] || echo "None.")
$([[ -n "${incomplete}" ]] && printf '%s\n' "" "| Check | Fixture | Phase | Why |" "|---|---|---|---|" "${incomplete}")

## Not covered by this test

- The web console is not swapped.
- A gateway pinned to an old image cannot be created through the API.
- Anything listed as SKIP or as a mandatory check without passing evidence above.
$([[ "${v[3]}" == qualification ]] || printf '%s\n' \
  "- This target is diagnostic. Only a generic run on approved hyp0 clusters can qualify a bump.")
$([[ "${UPGRADE_TEST_DRIVER}" == kind ]] && printf '%s\n' \
  "- On Kind the application ingress does not route; the exposure checks that need it are SKIP and the verdict is INCOMPLETE." \
  "- Kind is one node of plain Kubernetes. Routes, storage classes and multi-cluster placement are not exercised.")

## Evidence

All files are in \`${d}\`: \`verdict.json\`, \`run-meta.json\`, \`results.tsv\`, \`snap-before/\`, \`snap-pending/\`,
\`snap-after/\`, \`verify-before.txt\`, \`verify-after.txt\`, \`probe.log\`.
EOF
}

# save_render_inputs: the small files render.py reads. Each is optional, so a
# run that stopped early still renders a comment that says so.
save_render_inputs() {
  local d="${UPGRADE_TEST_DIR}" env_name run_url="" MAIN_NS="" RUN_CONTEXT="" RUN_DRIVER="" SANDBOX_KERNEL=""
  # shellcheck disable=SC1091
  [[ -f "${d}/run" ]] && source "${d}/run"
  if [[ -n "${UPGRADE_TEST_PR_ENV:-}" ]]; then
    env_name="${HYPERSHELL_NAMESPACE} (PR environment)"
  else
    env_name="${RUN_CONTEXT:-$(kube_context)} (${RUN_DRIVER:-${UPGRADE_TEST_DRIVER}})"
  fi
  [[ -n "${GITHUB_RUN_ID:-}" ]] && run_url="${GITHUB_SERVER_URL:-https://github.com}/${GITHUB_REPOSITORY}/actions/runs/${GITHUB_RUN_ID}"
  jq -n --arg old "${OLD_TAG:-}" --arg new "${NEW_TAG:-}" --arg ob "${OLD_BUNDLE:-}" --arg nb "${NEW_BUNDLE:-}" \
    --arg env "${env_name}" --arg run "${run_url}" --arg k "${SANDBOX_KERNEL}" \
    '{old_tag:$old,new_tag:$new,old_bundle:$ob,new_bundle:$nb,environment:$env,run_url:$run,kernel:$k}' > "${d}/facts.json"
  : > "${d}/config.diff"; : > "${d}/db.diff"; : > "${d}/sandboxes.txt"
  [[ -f "${RESULTS}" ]] || : > "${RESULTS}"
  [[ -n "${MAIN_NS}" && -f "${d}/snap-after/gateways.tsv" ]] || return 0
  diff "${d}/snap-before/config-${MAIN_NS}.toml" "${d}/snap-after/config-${MAIN_NS}.toml" > "${d}/config.diff"
  diff "${d}/snap-before/db-${GW_MAIN}.txt" "${d}/snap-after/db-${GW_MAIN}.txt" > "${d}/db.diff"
  awk -F'\t' -v ns="${MAIN_NS}-default" '$1==ns {print $2, $5}' "${d}/snap-after/pods.tsv" > "${d}/sandboxes.txt"
  return 0
}

# write_run_meta: run-meta.json, what the verdict needs besides the results
# (CICD-UPQ-15). Reads only files the run saved, so it works anywhere.
write_run_meta() {
  local d="${UPGRADE_TEST_DIR}" RUN_DRIVER="" phases digests clusters
  # shellcheck disable=SC1091
  [[ -f "${d}/run" ]] && source "${d}/run"
  phases=$(jq -R -s -c 'split("\n") | map(select(length>0) | split("\t") | {phase:.[0],mode:.[1],build:.[2],tls:(.[3] // "unrecorded")})' \
    < <(cat "${d}/phases.log" 2>/dev/null))
  digests=$(for f in "${d}"/digests-*.json; do
      [[ -f "${f}" ]] || continue
      jq -c --arg p "$(basename "${f}" .json)" '{($p|ltrimstr("digests-")): .}' "${f}"
    done | jq -s -c 'add // {}')
  clusters=$(jq -R -s -c 'split("\n") | map(select(length>0))' < <(cat "${d}/fixture-clusters" 2>/dev/null))
  jq -n --arg ov "${OLD_TAG:-}" --arg nv "${NEW_TAG:-}" --arg ob "${OLD_BUNDLE:-}" --arg nb "${NEW_BUNDLE:-}" \
    --arg base "${BASE_SHA:-}" --arg head "${HEAD_SHA:-}" --arg build "${BUILD_ID:-}" \
    --arg driver "${RUN_DRIVER:-${UPGRADE_TEST_DRIVER}}" --arg id "$(cat "${run_identity_file}" 2>/dev/null)" \
    --argjson phases "${phases:-[]}" --argjson digests "${digests:-{\}}" --argjson clusters "${clusters:-[]}" \
    --argjson approved "$(printf '%s\n' "${APPROVED_QUALIFICATION_CLUSTERS[@]}" | jq -R -s -c 'split("\n") | map(select(length>0))')" \
    '{old_version:$ov,candidate_version:$nv,old_bundle:$ob,candidate_bundle:$nb,base_commit:$base,head_commit:$head,
      build_id:$build,driver:$driver,run_identity:$id,phases:$phases,digests:$digests,fixture_clusters:$clusters,
      approved_clusters:$approved}' > "${d}/run-meta.json"
}

# verdict: verdict.json from the saved results only (CICD-UPQ-14). Exit 0 for
# PASS, 1 for FAIL, 3 for INCOMPLETE.
cmd_verdict() {
  [[ -f "${UPGRADE_TEST_DIR}/env" ]] && load_env any
  write_run_meta || die "cannot write run-meta.json"
  python3 "${SCRIPT_DIR}/verdict.py" "${UPGRADE_TEST_DIR}" "${CHECKS_FILE}"
}

# report: report.md (every step explained, for the job summary), plus the PR
# comment (comment.md), the HTML report (report.html) and verdict.json.
# Exits with the verdict status: 0 only for PASS.
cmd_report() {
  local rc
  [[ -f "${UPGRADE_TEST_DIR}/env" ]] && load_env any
  save_render_inputs
  cmd_verdict >&2
  rc=$?
  python3 "${SCRIPT_DIR}/render.py" "${UPGRADE_TEST_DIR}" || log "WARNING: render.py failed"
  [[ -f "${UPGRADE_TEST_DIR}/run" ]] || { log "no run recorded; the before phase writes it (comment.md says no checks ran)"; return 3; }
  render_report > "${UPGRADE_TEST_DIR}/report.md"
  cat "${UPGRADE_TEST_DIR}/report.md"
  log "reports saved: ${UPGRADE_TEST_DIR}/report.md, comment.md, report.html, verdict.json"
  [[ ${rc} -eq 0 || ${rc} -eq 1 || ${rc} -eq 3 ]] || rc=1
  return ${rc}
}

# record_phase <phase>: append to phases.log, which tells a complete run (one
# `all` after one build, every phase once, in order) from a partial one. The
# last column says whether the phase verified TLS certificates: a phase run with
# UPGRADE_TEST_INSECURE_TLS=true cannot qualify (CICD-UPQ-09).
record_phase() {
  local mode=single build tls=verified
  [[ -n "${UPGRADE_TEST_ALL_ID:-}" ]] && mode="all:${UPGRADE_TEST_ALL_ID}"
  [[ "${UPGRADE_TEST_INSECURE_TLS}" == true ]] && tls=insecure
  build=$(sed -n 's/^BUILD_ID=//p' "${UPGRADE_TEST_DIR}/env" 2>/dev/null)
  printf '%s\t%s\t%s\t%s\n' "$1" "${mode}" "${build:-none}" "${tls}" >> "${UPGRADE_TEST_DIR}/phases.log"
}

cmd_cleanup() {
  # A preflight failure can invoke cleanup before build initialized this run.
  # Never fall back to deleting the old fixed names in that case.
  if [[ ! -f "${run_identity_file}" && ! -f "${UPGRADE_TEST_DIR}/env" ]]; then
    log "no upgrade run was initialized; nothing to clean up"
    return 0
  fi
  local n id ns unclean=0 namespaces=()
  for n in $(run_gateways); do
    id=$(gwfield "${n}" .id)
    [[ -n "${id}" ]] || continue
    ns=$(gwfield "${n}" .namespace)
    namespaces+=("${ns}" "${ns}-default")
    api DELETE "/gateways/${id}" >/dev/null
  done
  for n in $(run_gateways); do
    for _ in $(seq 1 100); do [[ -z "$(gwjson "${n}")" ]] && break; sleep 3; done
    [[ -z "$(gwjson "${n}")" ]] || { log "WARNING: gateway ${n} is still being deleted"; unclean=1; }
  done
  # The controller that deployed the gateways also removes them, so wait for
  # their namespaces before swapping it out.
  for ns in ${namespaces[@]+"${namespaces[@]}"}; do
    kubectl wait --for=delete "ns/${ns}" --timeout=300s >&2 || { log "WARNING: namespace ${ns} is still terminating"; unclean=1; }
  done
  if [[ -f "${UPGRADE_TEST_DIR}/created-echo-ns" ]]; then
    kubectl delete ns "${ECHO_NS}" --ignore-not-found --wait=false >&2
    rm -f "${UPGRADE_TEST_DIR}/created-echo-ns"
  else
    kubectl -n "${ECHO_NS}" delete pod/up-echo service/up-echo --ignore-not-found --wait=false >&2
  fi
  # Restores the controller replicas and HYPERSHELL_SERVICE_EXPOSURE_CLUSTER_IDS
  # the exposure phases changed.
  restore_originals
  log "original Deployments restored"
  rm -rf "${PRIVATE_DIR}"
  if (( unclean )); then
    log "WARNING: fixture cleanup timed out; inspect the gateway and namespace warnings above"
    return 1
  fi
  log "fixtures removed"
  touch "${UPGRADE_TEST_DIR}/cleanup-complete"
}

cmd_purge() {
  cmd_cleanup
  local repo wt
  repo=$(git -C "${SCRIPT_DIR}" rev-parse --show-toplevel)
  for wt in "${UPGRADE_TEST_DIR}/old" "${UPGRADE_TEST_DIR}/new" "${UPGRADE_TEST_DIR}/legacy"; do
    [[ -d "${wt}" ]] && git -C "${repo}" worktree remove --force "${wt}"
  done
  rm -rf "${UPGRADE_TEST_DIR}"
}

# --------------------------------------------------------------- doctor

# same_api_server <token>: the API URL and the kube context must reach the same
# API server, or the swaps land on one cluster while the checks read another.
# The API answers with an x-operation-id; the API server it swaps logs it.
same_api_server() {
  local op sel n
  op=$(curl -sS ${CURL_TLS[@]+"${CURL_TLS[@]}"} -m 20 -D - -o /dev/null -H "Authorization: Bearer $1" \
    "${UPGRADE_TEST_API_URL}/api/hypershell/v1/gateways" 2>/dev/null \
    | awk -F': ' 'tolower($1)=="x-operation-id" {print $2}' | tr -d '\r')
  sel=$(kubectl -n "${HYPERSHELL_NAMESPACE}" get deploy hypershell-api-server -o json 2>/dev/null \
    | jq -r '.spec.selector.matchLabels // {} | to_entries | map(.key + "=" + .value) | join(",")')
  if [[ -z "${op}" || -z "${sel}" ]]; then
    echo "warn  could not tell whether ${UPGRADE_TEST_API_URL} is the API server in ${HYPERSHELL_NAMESPACE} (no operation id or selector)"
    return 0
  fi
  for _ in 1 2 3 4 5; do
    n=$(kubectl -n "${HYPERSHELL_NAMESPACE}" logs -l "${sel}" -c api-server --since=2m --tail=-1 2>/dev/null | grep -c "${op}")
    [[ "${n}" -gt 0 ]] && break
    sleep 2
  done
  if [[ "${n}" -gt 0 ]]; then
    ok "${UPGRADE_TEST_API_URL} is the API server in ${HYPERSHELL_NAMESPACE} on this context"
  elif kubectl auth can-i get pods/log -n "${HYPERSHELL_NAMESPACE}" >/dev/null 2>&1; then
    no "${UPGRADE_TEST_API_URL} is not the API server in ${HYPERSHELL_NAMESPACE} on context '$(kube_context)': its request ${op} is not in that server's log (check KUBECONFIG and UPGRADE_TEST_API_URL)"
  else
    echo "warn  may not read API server logs, so could not tell whether ${UPGRADE_TEST_API_URL} is the API server in ${HYPERSHELL_NAMESPACE}"
  fi
}

# Read-only preflight. Prints one line per need and fails if any is unmet.
cmd_doctor() {
  local bad=0 t code ctx d mode p
  ok() { printf 'ok    %s\n' "$*"; }
  no() { printf 'FAIL  %s\n' "$*"; bad=1; }
  can() { kubectl auth can-i "$@" >/dev/null 2>&1; }

  echo "# tools"
  for t in kubectl jq curl git python3; do
    if command -v "${t}" >/dev/null; then ok "${t}"; else no "${t} is not installed"; fi
  done
  if python3 -c 'import yaml' 2>/dev/null; then ok "python3 yaml module"; else no "python3 has no yaml module (PyYAML)"; fi

  echo "# cluster"
  ctx=$(kubectl config current-context 2>/dev/null)
  if kubectl get ns "${HYPERSHELL_NAMESPACE}" >/dev/null 2>&1; then
    ok "context ${ctx}, namespace ${HYPERSHELL_NAMESPACE}, driver ${UPGRADE_TEST_DRIVER}"
  else
    no "cannot reach namespace ${HYPERSHELL_NAMESPACE} with context '${ctx}' (set KUBECONFIG or HYPERSHELL_NAMESPACE)"
  fi
  for d in "${DEPLOYMENTS[@]}"; do
    if ! kubectl -n "${HYPERSHELL_NAMESPACE}" get deploy "${d}" >/dev/null 2>&1; then
      no "Deployment ${d} not found"
    # Argo CD and Flux revert a swap. A managed-by label alone does not:
    # `make openshift-up` stamps managed-by=hypershell-lifecycle to mark what
    # it owns, and nothing reconciles from it.
    elif kubectl -n "${HYPERSHELL_NAMESPACE}" get deploy "${d}" -o json | jq -e '
        ((.metadata.labels // {}) + (.metadata.annotations // {}))
        | (keys | any(test("argocd.argoproj.io|fluxcd.io")))
          or ((.["app.kubernetes.io/managed-by"] // "") | test("(?i)argo|flux"))' >/dev/null; then
      no "Deployment ${d} is owned by a GitOps or packaging tool, which would revert the swap; use a cluster nobody else reconciles"
    elif kubectl -n "${HYPERSHELL_NAMESPACE}" get deploy "${d}" -o json \
        | jq -e '(.metadata.labels // {}) | has("app.kubernetes.io/instance")' >/dev/null; then
      # Argo CD's older label tracking uses this label. Helm and Kustomize set it
      # too, so it is a warning, not a failure.
      echo "warn  Deployment ${d} has app.kubernetes.io/instance, which Argo CD label tracking uses; make sure nothing reconciles it"
    else
      ok "Deployment ${d} exists and nothing else reconciles it"
    fi
  done
  if can patch deployments -n "${HYPERSHELL_NAMESPACE}"; then ok "may patch Deployments in ${HYPERSHELL_NAMESPACE}"; else no "may not patch Deployments in ${HYPERSHELL_NAMESPACE}"; fi
  if can get secrets -A && can get pods -A && can get configmaps -A; then
    ok "may read pods, secrets and configmaps in every namespace"
  else
    echo "warn  may not read every namespace; the test needs pods, secrets and configmaps in the gateway namespaces it creates"
  fi
  if kubectl get ns "${ECHO_NS}" >/dev/null 2>&1; then
    ok "namespace ${ECHO_NS} exists"
  elif can create namespaces; then
    ok "may create the ${ECHO_NS} namespace"
  else
    no "may not create namespaces (needed for ${ECHO_NS}; set UPGRADE_TEST_ECHO_NAMESPACE to one you may use)"
  fi

  echo "# target clusters"
  if [[ "${UPGRADE_TEST_DRIVER}" == kind ]]; then
    ok "Kind: UPGRADE_TEST_ALLOWED_CLUSTERS is not used; the run is diagnostic"
  else
    local problems
    problems=$(cluster_scope_problems)
    if [[ -z "${problems}" ]]; then
      ok "UPGRADE_TEST_ALLOWED_CLUSTERS: $(allowed_clusters | paste -sd, -)"
    else
      while IFS= read -r p; do no "${p}"; done <<<"${problems}"
    fi
    if [[ "${UPGRADE_TEST_DRIVER}" == generic ]] && [[ -z "${problems}" ]]; then
      ok "target kind: qualification when every fixture lands on an approved cluster (${APPROVED_QUALIFICATION_CLUSTERS[*]})"
    else
      echo "info  target kind: diagnostic; this run cannot qualify a bump (CICD-UPQ-04)"
    fi
  fi

  echo "# identity"
  if [[ -z "${UPGRADE_TEST_API_URL}" ]]; then
    no "UPGRADE_TEST_API_URL is not set"
  elif [[ -z "${UPGRADE_TEST_TOKEN_COMMAND}" && ( -z "${UPGRADE_TEST_OIDC_ISSUER}" || -z "${UPGRADE_TEST_USER}" || -z "${UPGRADE_TEST_PASSWORD}" ) ]]; then
    no "no way to get a token: set UPGRADE_TEST_OIDC_ISSUER, UPGRADE_TEST_USER and UPGRADE_TEST_PASSWORD, or UPGRADE_TEST_TOKEN_COMMAND"
  else
    t=$(token 2>/dev/null)
    if [[ -z "${t}" ]]; then
      no "the token request returned no token (issuer ${UPGRADE_TEST_OIDC_ISSUER}, client ${UPGRADE_TEST_OIDC_CLIENT_ID})"
    else
      ok "got a token for ${UPGRADE_TEST_USER:-the token command}"
      code=$(curl -sS ${CURL_TLS[@]+"${CURL_TLS[@]}"} -m 20 -o /dev/null -w '%{http_code}' \
        -H "Authorization: Bearer ${t}" "${UPGRADE_TEST_API_URL}/api/hypershell/v1/gateways" 2>/dev/null)
      if [[ "${code}" == 200 ]]; then ok "API ${UPGRADE_TEST_API_URL} lists gateways"; else no "API ${UPGRADE_TEST_API_URL} answered ${code:-nothing} to a gateway list"; fi
      same_api_server "${t}"
      if jq -Rr 'split(".")[1] | gsub("-";"+") | gsub("_";"/") | . + "=" * ((4 - length % 4) % 4) | @base64d' <<<"${t}" 2>/dev/null \
        | grep -q 'platform:admin'; then
        ok "the token carries platform:admin (needed to set target_bundle)"
      else
        echo "warn  could not see platform:admin in the token; setting target_bundle may be refused"
      fi
      p=$(placement)
      if [[ -z "${p}" ]]; then
        no "UPGRADE_TEST_PLACEMENT is not set and more than one cluster is registered (set a capability of the cluster that should host the test gateways)"
      elif api GET /managed_clusters 2>/dev/null | jq -e --arg p "${p}" \
        '[.items[]? | select((.capabilities // []) | index($p))] | length > 0' >/dev/null; then
        ok "a registered cluster offers ${p}"
      else
        no "no registered cluster offers the capability ${p}"
      fi
      for d in "${GW_MAIN}" "${GW_IDLE}"; do
        [[ -z "$(gwjson "${d}")" ]] || echo "warn  gateway ${d} already exists; the test will reuse it (run cleanup for a fresh start)"
      done
    fi
  fi

  echo "# OpenShell CLI"
  if [[ "${UPGRADE_TEST_CLI}" == local ]]; then
    if command -v openshell >/dev/null; then
      ok "local CLI: $(openshell --version 2>&1 | head -1) (one version for every step)"
    else
      no "UPGRADE_TEST_CLI=local but there is no openshell on PATH"
    fi
  elif "${CONTAINER_ENGINE}" info >/dev/null 2>&1; then
    ok "CLI runs in a container with ${CONTAINER_ENGINE}, image ${UPGRADE_TEST_CLI_IMAGE}:<gateway version>"
  else
    no "${CONTAINER_ENGINE} does not work here; install it or set UPGRADE_TEST_CLI=local"
  fi

  echo "# images"
  if [[ -f "${UPGRADE_TEST_DIR}/env" ]]; then
    load_env any
    if [[ -n "${KUBE_CONTEXT:-}" && "${KUBE_CONTEXT}" != "$(kube_context)" ]]; then
      no "stacks were recorded on context '${KUBE_CONTEXT}', not this one; run build again for this cluster"
    else
      ok "stacks recorded: ${OLD_TAG} (${OLD_CONTROLLER_IMAGE}) -> ${NEW_TAG} (${NEW_CONTROLLER_IMAGE})"
    fi
  elif [[ "${UPGRADE_TEST_DRIVER}" == openshift-pr ]]; then
    if command -v skopeo >/dev/null; then
      ok "build will use the images of PR environment ${UPGRADE_TEST_PR_ENV} and main's Konflux images for the base"
    else
      no "skopeo is not installed (build needs it to find main's Konflux images)"
    fi
  elif [[ "${UPGRADE_TEST_DRIVER}" == kind ]]; then
    if kind get clusters 2>/dev/null | grep -qx "${KIND_CLUSTER_NAME}"; then
      ok "build will load images into Kind cluster ${KIND_CLUSTER_NAME}"
    else
      no "Kind cluster ${KIND_CLUSTER_NAME} not found from here (set KIND_CLUSTER_NAME)"
    fi
  else
    echo "warn  no stacks recorded yet; on this cluster build needs the four --*-image options"
  fi

  echo "# gateway database"
  mode=$(db_mode)
  case "${mode}" in
    incluster)
      if can create pods/exec -n external-cloud-db; then ok "reads the in-cluster Postgres"; else no "may not exec into the in-cluster Postgres (or set UPGRADE_TEST_DB=secret or skip)"; fi ;;
    secret)
      if can create pods -A; then
        ok "reads each gateway database with psql in a short-lived pod (${UPGRADE_TEST_PSQL_IMAGE}) and the gateway's ${DB_SECRET} Secret"
      else
        no "may not create pods in gateway namespaces (or set UPGRADE_TEST_DB=skip)"
      fi ;;
    skip) echo "warn  database checks are skipped (UPGRADE_TEST_DB=skip)" ;;
    *) no "UPGRADE_TEST_DB must be incluster, secret or skip" ;;
  esac

  echo
  if [[ ${bad} -eq 0 ]]; then echo "doctor: ready"; else echo "doctor: not ready"; fi
  return ${bad}
}

# The phases of one complete run, in order; verdict.py CANONICAL_PHASES lists
# the same.
ALL_PHASES="old legacy fixtures before pending upgrade after current reapply fresh protocols signin lifecycle reconcile inactive supervisor"

phase=${1:-}
[[ $# -gt 0 ]] && shift
case "${phase}" in
  old|legacy|fixtures|before|pending|upgrade|after|current|reapply|fresh|protocols|signin|lifecycle|reconcile|inactive|supervisor)
    # Every phase that changes the cluster first checks that the run may use
    # the clusters it targets (CICD-UPQ-04).
    require_cluster_scope ;;
esac
case "${phase}" in
  doctor) cmd_doctor ;;
  build) cmd_build "$@" ;;
  old|fixtures)
    "cmd_${phase}" || exit $?
    record_phase "${phase}" ;;
  # A phase run again replaces its earlier results, so a fixed FAIL goes away
  # and no check is counted twice. The run is then partial (CICD-UPQ-15).
  legacy|before|pending|upgrade|after|current|reapply|fresh|protocols|signin|lifecycle|reconcile|inactive|supervisor)
    forget_results "${phase}"
    "cmd_${phase}" || exit $?
    record_phase "${phase}" ;;
  report) cmd_report ;;
  verdict) cmd_verdict ;;
  all)
    cmd_doctor || die "doctor found problems; fix them before the test changes anything"
    UPGRADE_TEST_ALL_ID="$(date +%s)-$$"
    export UPGRADE_TEST_ALL_ID
    for p in ${ALL_PHASES}; do
      log "=== ${p}"
      "${SELF}" "${p}" || { log "phase ${p} stopped; the run is partial. Fix the cause, then run build and all again"; break; }
    done
    cmd_report
    ;;
  cleanup) cmd_cleanup ;;
  purge) cmd_purge ;;
  osh) osh "$@" ;;
  db-dump) db_dump "$@" ;;
  probe-loop) cmd_probe_loop ;;
  status) gateways_table ;;
  *) sed -n '2,49p' "${BASH_SOURCE[0]}"; exit 2 ;;
esac

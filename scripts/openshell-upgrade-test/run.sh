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
#                 prepare the old stack (base) and the new stack (base + change);
#                 builds and loads images on Kind, finds them on a PR
#                 environment, or records the given ones
#   old           roll the old stack in and start a fresh result log
#   fixtures      create the test gateways, sandboxes and credential
#   before        record the state before the upgrade
#   pending       ask for the new bundle while the old controller still runs
#   upgrade       roll the new stack in under a connectivity probe
#   after         compare the state and exercise the fixtures
#   current       upgrade the idle gateway with target_bundle=current
#   reapply       force a reapply with a #token
#   fresh         create a new gateway, provider and sandbox on the new stack
#   report        write report.md (each step explained, its checks, the diffs),
#                 comment.md (the PR comment) and report.html
#   all           old, fixtures, before, pending, upgrade, after, current, reapply,
#                 fresh, report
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
  while [[ $# -gt 0 ]]; do
    case "$1" in
      --pr) pr=$2; shift 2 ;;
      --new-ref) new_ref=$2; shift 2 ;;
      --base-ref) base_ref=$2; shift 2 ;;
      --old-controller-image) old_cp_image=$2; shift 2 ;;
      --new-controller-image) new_cp_image=$2; shift 2 ;;
      --old-api-image) old_api=$2; shift 2 ;;
      --new-api-image) new_api=$2; shift 2 ;;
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
EOF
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

roll() { # roll old|new
  load_env
  local wt api bundle image pins patch
  if [[ $1 == old ]]; then
    wt=${OLD_WT} api=${OLD_API} bundle=${OLD_BUNDLE} image=${OLD_CONTROLLER_IMAGE}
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
  for n in "${GW_MAIN}" "${GW_IDLE}"; do
    [[ -n "$(gwjson "${n}")" ]] && continue
    api POST /gateways -d "$(jq -n --arg n "${n}" --arg p "$(placement)" '{name:$n,placement:{selector:[$p]}}')" \
      | jq -c '{name,namespace,reason}' >&2
  done
  for n in "${GW_MAIN}" "${GW_IDLE}"; do
    wait_gw "${n}" '.phase=="Running" and .gateway_version!=null and .observed_generation==.generation' 600 \
      || { gateway_diagnostics "${n}"; die "gateway ${n} did not become Running with a reported version"; }
  done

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
  route_serve s-web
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
  local f="${UPGRADE_TEST_DIR}/verify-before.txt" n
  for n in "${GW_MAIN}" "${GW_IDLE}"; do
    check before "${n} runs the old version" \
      "$([[ "$(gwfield "${n}" .gateway_version)" == "$(ver "${OLD_TAG}")" ]]; echo $?)" "$(gwfield "${n}" .gateway_version)"
    check before "${n} was deployed by the old bundle" \
      "$([[ "$(gwfield "${n}" .deployed_bundle)" == "${OLD_BUNDLE}" ]]; echo $?)" "$(gwfield "${n}" .deployed_bundle)"
  done
  check before "credential reaches the endpoint" "$(grep -qx "auth=Bearer ${ECHO_SECRET}" "${f}"; echo $?)" \
    "$(grep '^auth=' "${f}" | head -1)"
  check before "sandbox sees only a placeholder" "$(grep -qx 'env=placeholder' "${f}"; echo $?)" \
    "$(grep '^env=' "${f}" | head -1)"
  check before "workspace marker written" "$(grep -qx 'marker-s-run-old' "${f}"; echo $?)" "s-run"
  egress_checks before s-web
  route_check before s-web "sandbox service"
}

# route_check <phase> <sandbox> <label>: the sandbox's exposed service answers
# through the gateway. SKIP when the control shows the probe cannot reach the
# gateway's HTTP port at all (a NetworkPolicy, for example): then the test
# says nothing about routes.
route_check() {
  local phase=$1 sb=$2 label=$3 out first control
  out=$(route_probe "${sb}")
  first=$(head -1 <<<"${out}")
  control=$(sed -n 's/^control=//p' <<<"${out}" | head -1)
  if [[ "${first}" == "no route: the gateway lists no service"* ]]; then
    # The record is gone: that is a finding about the gateway, not the probe.
    check "${phase}" "${label} on ${sb} answers through the gateway" 1 "${first#no route: }"
  elif [[ "${control}" != 404 ]]; then
    check "${phase}" "${label} on ${sb} answers through the gateway" skip \
      "the gateway answered ${control:-nothing} for a service that does not exist (expected 404): ${first}"
  else
    check "${phase}" "${label} on ${sb} answers through the gateway" \
      "$([[ "${first}" == "200 route-${sb}" ]]; echo $?)" "${first}"
  fi
}

cmd_pending() {
  load_env
  local ns uid0 seen=1
  ns=$(gwfield "${GW_MAIN}" .namespace)
  uid0=$(gateway_pod_uid "${ns}")
  set_target "${GW_MAIN}" "${NEW_BUNDLE}"
  wait_gw "${GW_MAIN}" '[.provisioning_conditions[]?.message]|join(" ")|contains("not available on this cluster")' 120 && seen=0
  check pending "condition explains the wait" "${seen}" \
    "$(gwjson "${GW_MAIN}" | jq -r '[.provisioning_conditions[]?|select(.message!="")|.type+": "+.message]|join("; ")')"
  sleep 30
  snapshot pending
  check pending "deployed bundle unchanged" \
    "$([[ "$(gwfield "${GW_MAIN}" .deployed_bundle)" == "${OLD_BUNDLE}" ]]; echo $?)" "$(gwfield "${GW_MAIN}" .deployed_bundle)"
  check pending "gateway pod untouched" "$([[ "$(gateway_pod_uid "${ns}")" == "${uid0}" ]]; echo $?)" "${uid0}"
  check pending "gateway still serves" \
    "$(osh "${GW_MAIN}" status 2>&1 | grep -q Connected; echo $?)" "phase $(gwfield "${GW_MAIN}" .phase)"
  check pending "nothing else changed in the environment" \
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
  check upgrade "main gateway upgraded with no further request" "${ok}" "${took}s after the rollout started"
  check upgrade "main gateway reports the new version" \
    "$([[ "$(gwfield "${GW_MAIN}" .gateway_version)" == "$(ver "${NEW_TAG}")" ]]; echo $?)" "$(gwfield "${GW_MAIN}" .gateway_version)"
  total=$(wc -l < "${UPGRADE_TEST_DIR}/probe.log" | tr -d ' ')
  failed=$(grep -vc Connected "${UPGRADE_TEST_DIR}/probe.log")
  # A single-replica gateway cannot swap its pod with no gap at all, so the
  # measure is the longest outage, not zero failures.
  read -r gap good < <(probe_outage "${UPGRADE_TEST_DIR}/probe.log")
  check upgrade "clients were cut off for at most ${UPGRADE_TEST_MAX_OUTAGE_SECONDS}s" \
    "$([[ ${good:-0} -gt 0 && ${gap:-0} -le ${UPGRADE_TEST_MAX_OUTAGE_SECONDS} ]]; echo $?)" \
    "longest gap ${gap}s; ${failed} of ${total} probes failed"
  check upgrade "idle gateway stayed on the old version" \
    "$([[ "$(gwfield "${GW_IDLE}" .gateway_version)" == "$(ver "${OLD_TAG}")" && "$(gateway_pod_uid "${idle_ns}")" == "${idle_uid}" ]]; echo $?)" \
    "$(gwfield "${GW_IDLE}" .gateway_version)"
}

forget_results() { # forget_results <phase>
  [[ -f "${RESULTS}" ]] || return 0
  awk -F'\t' -v p="$1" '$2 != p' "${RESULTS}" > "${RESULTS}.tmp" && mv "${RESULTS}.tmp" "${RESULTS}"
}

subset() { [[ -z "$(comm -23 <(sort "$1") <(sort "$2"))" ]]; }   # every line of $1 is in $2

cmd_after() {
  load_env
  snapshot after
  verify after
  local d="${UPGRADE_TEST_DIR}" ns out dbb dba changed reissued
  ns=$(gwfield "${GW_MAIN}" .namespace)
  dbb="${d}/snap-before/db-${GW_MAIN}.txt" dba="${d}/snap-after/db-${GW_MAIN}.txt"

  check after "users see the same sandboxes, providers and data" \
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
  check after "secrets were not regenerated" "$([[ -z "${changed}" ]]; echo $?)" \
    "$(awk -F'\t' -v ns="${ns}" '$1==ns' "${d}/snap-after/secrets.tsv" | wc -l | tr -d ' ') secrets${changed:+; changed: ${changed}}${reissued:+; re-issued by the cluster: ${reissued}}"
  check after "gateway pod runs the new image without restarts" \
    "$(awk -F'\t' -v ns="${ns}" -v t=":${NEW_TAG}" '$1==ns && $2 ~ /^openshell-gateway-/ && $4=="0" && index($5,t) {ok=1} END {exit !ok}' "${d}/snap-after/pods.tsv"; echo $?)" \
    "$(awk -F'\t' -v ns="${ns}" '$1==ns && $2 ~ /^openshell-gateway-/ {print "restarts=" $4, $5}' "${d}/snap-after/pods.tsv")"
  if [[ "$(db_mode)" == skip ]]; then
    check after "database kept every table and migration" skip "UPGRADE_TEST_DB=skip"
  else
    check after "database kept every table and migration" \
      "$([[ "$(grep -c ' cols=' "${dbb}")" -gt 0 ]] && subset <(grep -v '^#' "${dbb}" | sed 's/ cols=.*//') <(grep -v '^#' "${dba}" | sed 's/ cols=.*//'); echo $?)" \
      "$(grep -c ' cols=' "${dbb}") tables before, $(diff "${dbb}" "${dba}" | grep -c '^>') new lines after"
  fi
  check after "other gateways were not touched" \
    "$(diff -q <(grep -v "^${ns}" "${d}/snap-before/pods.tsv") <(grep -v "^${ns}" "${d}/snap-after/pods.tsv") >/dev/null; echo $?)" \
    "pods outside ${ns}"

  osh "${GW_MAIN}" sandbox start s-stop 2>&1 | quiet | tail -1 >&2
  out=""
  for _ in $(seq 1 30); do
    out=$(osh "${GW_MAIN}" sandbox exec -n s-stop -- cat /sandbox/marker.txt 2>&1 | quiet | tail -1)
    [[ "${out}" == marker-s-stop-old ]] && break
    sleep 5
  done
  check after "stopped sandbox starts and keeps its workspace" "$([[ "${out}" == marker-s-stop-old ]]; echo $?)" "${out}"

  timeout 300 "${SELF}" osh "${GW_MAIN}" sandbox create --name s-new --from "${SANDBOX_IMAGE_B}" --provider up-cred </dev/null >/dev/null 2>&1
  out=""
  for _ in $(seq 1 30); do
    out=$(osh "${GW_MAIN}" sandbox exec -n s-new -- sh -c \
      "curl -s -m 10 -H \"Authorization: Bearer \$ECHO_PASSWORD\" http://up-echo.${ECHO_NS}.svc.cluster.local:8080/" 2>&1 | quiet | tail -1)
    [[ "${out}" == "auth=Bearer ${ECHO_SECRET}" ]] && break
    sleep 5
  done
  check after "new sandbox gets the stored credential" "$([[ "${out}" == "auth=Bearer ${ECHO_SECRET}" ]]; echo $?)" "${out}"

  # The sandbox from before the upgrade still runs the old supervisor; the new
  # one runs the new supervisor and gets the same policy now.
  egress_checks after s-web "pre-upgrade sandbox"
  allow_egress s-new
  egress_checks after s-new "new sandbox"
  # The route exposed before the upgrade, served by the old supervisor through
  # the upgraded gateway, and a route exposed after it on the same gateway.
  # route_probe calls the gateway Service's http port from inside the gateway
  # namespace: it covers the gateway's service routing, which an OpenShell bump
  # can change, but not the Route or Gateway listener in front of it (see Limits).
  # Verifies: OSG-ROUT-13.05
  route_check after s-web "pre-upgrade sandbox service"
  route_serve s-new
  route_check after s-new "post-upgrade sandbox service"

  out=$(CLI_TAG="${OLD_TAG}" osh "${GW_MAIN}" sandbox list 2>&1 | quiet)
  check after "old CLI still works against the new gateway" "$(grep -q '^s-run' <<<"${out}"; echo $?)" \
    "$(cli_version "${OLD_TAG}"): $(grep -c . <<<"${out}") lines"
}

# egress_checks <phase> <sandbox> [label]: the allowed host answers, a host
# outside the policy stays blocked. On a failure in "before", check that the
# cluster itself has internet access.
# The refusal must come from curl itself (HTTP 000 with a connection error), so
# a sandbox that is gone or a CLI that failed cannot pass as "refused".
egress_checks() {
  local phase=$1 sb=$2 label=${3:-sandbox} r
  r=$(egress_code "${sb}" "${UPGRADE_TEST_EGRESS_HOST}")
  check "${phase}" "${label} reaches ${UPGRADE_TEST_EGRESS_HOST} through its policy" \
    "$(reached "${r%% *}"; echo $?)" "${sb}: $(egress_evidence "${r}")"
  r=$(egress_try "${sb}" "${UPGRADE_TEST_DENIED_HOST}")
  check "${phase}" "${label} is refused ${UPGRADE_TEST_DENIED_HOST}, which no policy allows" \
    "$(refused "${r}"; echo $?)" "${sb}: $(egress_evidence "${r}")"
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
  check current "target_bundle=current upgrades the idle gateway" "${ok}" \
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
  check reapply "token forces a new Helm revision" "${ok}" "revisions ${rev0} -> $(helm_revisions "${ns}")"
  uid1=$(gateway_pod_uid "${ns}")
  check reapply "reapply at the same version keeps the pod" \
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
  check fresh "new gateway comes up on the new version" "${ok}" \
    "$((SECONDS - start))s, version $(gwfield "${gw}" .gateway_version)"
  [[ ${ok} -eq 0 ]] || return 1
  check fresh "new gateway was deployed by the new bundle" \
    "$([[ "$(gwfield "${gw}" .deployed_bundle)" == "${NEW_BUNDLE}" ]]; echo $?)" "$(gwfield "${gw}" .deployed_bundle)"
  ns=$(gwfield "${gw}" .namespace)
  out=$(kubectl -n "${ns}" get pods -o json | jq -r '.items[] | select(.metadata.name|startswith("openshell-gateway-"))
    | [.spec.containers[0].image, ([.status.containerStatuses[]?.restartCount]|add|tostring)] | @tsv' | head -1)
  check fresh "new gateway pod runs the new image" \
    "$([[ "${out}" == *":${NEW_TAG}"* ]]; echo $?)" "$(tr '\t' ' ' <<<"${out}") restarts"

  make_provider "${gw}"
  check fresh "provider with a stored credential can be created" "$?" "up-cred, profile up-echo"
  make_sandbox s-fresh --from "${SANDBOX_IMAGE_B}" --provider up-cred
  out=$(osh "${gw}" sandbox exec -n s-fresh -- cat /sandbox/marker.txt 2>&1 | quiet | tail -1)
  check fresh "new sandbox runs and keeps a workspace file" \
    "$([[ "${out}" == marker-s-fresh-new ]]; echo $?)" "${out}"
  images=$(kubectl -n "${ns}-default" get pods -o json | jq -r '[.items[].spec.containers[].image | select(test("supervisor"))] | unique | join(",")')
  check fresh "new sandbox runs the new supervisor" \
    "$([[ -n "${images}" && "${images}" != *","* && "${images}" == *":${NEW_TAG}" ]]; echo $?)" "${images:-no supervisor pod}"
  out=""
  for _ in $(seq 1 30); do
    out=$(osh "${gw}" sandbox exec -n s-fresh -- sh -c \
      "curl -s -m 10 -H \"Authorization: Bearer \$ECHO_PASSWORD\" http://up-echo.${ECHO_NS}.svc.cluster.local:8080/" 2>&1 | quiet | tail -1)
    [[ "${out}" == "auth=Bearer ${ECHO_SECRET}" ]] && break
    sleep 5
  done
  check fresh "new sandbox gets the stored credential" "$([[ "${out}" == "auth=Bearer ${ECHO_SECRET}" ]]; echo $?)" "${out}"
  out=$(osh "${gw}" sandbox exec -n s-fresh -- sh -c \
    "case \"\$ECHO_PASSWORD\" in *${ECHO_SECRET}*) echo env=LEAKED ;; openshell:resolve:*) echo env=placeholder ;; *) echo env=other ;; esac" \
    2>&1 | quiet | tail -1)
  check fresh "sandbox sees only a placeholder" "$([[ "${out}" == env=placeholder ]]; echo $?)" "${out}"
  allow_egress s-fresh
  egress_checks fresh s-fresh "new sandbox"
  route_serve s-fresh
  route_check fresh s-fresh "new sandbox service"
}

# Checks of one phase as a Markdown table.
checks_table() { # checks_table <phase>
  echo "| Result | Check | Evidence |"
  echo "|---|---|---|"
  awk -F'\t' -v p="$1" '$2==p { gsub(/\|/, "/", $4); print "| " $1 " | " $3 " | " $4 " |" }' "${RESULTS}"
}

fenced() { echo '```'; cat; echo '```'; }

# The report explains each step, so a reader who never saw the test can judge
# it. It reads saved evidence only, so it still works after cleanup.
render_report() {
  local d="${UPGRADE_TEST_DIR}" passed failed skipped
  # shellcheck disable=SC1091
  source "${d}/run"
  passed=$(grep -c '^PASS' "${RESULTS}")
  failed=$(grep -c '^FAIL' "${RESULTS}")
  skipped=$(grep -c '^SKIP' "${RESULTS}")
  cat <<EOF
# OpenShell upgrade test: ${OLD_TAG} to ${NEW_TAG}

**Result: ${passed} checks passed, ${failed} failed, ${skipped} skipped.**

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
- An HTTP server in the egress sandbox, exposed with \`openshell service expose\`.
  A pod in the gateway namespace fetches it through the gateway's HTTP port.
  This is the sandbox service route path.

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
  still serves, through the upgraded gateway. Then it exposes a service in the
  new sandbox and fetches that one through the same gateway.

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
and serve an exposed service through the gateway.

A failure here with steps 1 to 6 passing means the new version breaks new
installs, not upgrades.

$(checks_table fresh)

## Not covered by this test

- The web console is not swapped.
- A gateway pinned to an old image cannot be created through the API.
- Anything listed as SKIP above.
$([[ "${UPGRADE_TEST_DRIVER}" == kind ]] && printf '%s\n' \
  "- On Kind the external sandbox service URLs do not route; the route checks use the in-cluster path only." \
  "- Kind is one node of plain Kubernetes. Routes, storage classes and multi-cluster placement are not exercised.")

## Evidence

All files are in \`${d}\`: \`results.tsv\`, \`snap-before/\`, \`snap-pending/\`,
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

# report: report.md (every step explained, for the job summary), plus the PR
# comment (comment.md) and the HTML report (report.html) from render.py.
cmd_report() {
  [[ -f "${UPGRADE_TEST_DIR}/env" ]] && load_env any
  save_render_inputs
  python3 "${SCRIPT_DIR}/render.py" "${UPGRADE_TEST_DIR}" || log "WARNING: render.py failed"
  [[ -f "${UPGRADE_TEST_DIR}/run" ]] || die "no run recorded; the before phase writes it (comment.md says no checks ran)"
  render_report > "${UPGRADE_TEST_DIR}/report.md"
  cat "${UPGRADE_TEST_DIR}/report.md"
  log "reports saved: ${UPGRADE_TEST_DIR}/report.md, comment.md, report.html"
  ! grep -q '^FAIL' "${RESULTS}"
}

cmd_cleanup() {
  # A preflight failure can invoke cleanup before build initialized this run.
  # Never fall back to deleting the old fixed names in that case.
  if [[ ! -f "${run_identity_file}" && ! -f "${UPGRADE_TEST_DIR}/env" ]]; then
    log "no upgrade run was initialized; nothing to clean up"
    return 0
  fi
  local n id ns unclean=0 namespaces=()
  for n in "${GW_MAIN}" "${GW_IDLE}" "${GW_FRESH}"; do
    id=$(gwfield "${n}" .id)
    [[ -n "${id}" ]] || continue
    ns=$(gwfield "${n}" .namespace)
    namespaces+=("${ns}" "${ns}-default")
    api DELETE "/gateways/${id}" >/dev/null
  done
  for n in "${GW_MAIN}" "${GW_IDLE}" "${GW_FRESH}"; do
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
  restore_originals
  log "original Deployments restored"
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
  for wt in "${UPGRADE_TEST_DIR}/old" "${UPGRADE_TEST_DIR}/new"; do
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

phase=${1:-}
[[ $# -gt 0 ]] && shift
case "${phase}" in
  doctor) cmd_doctor ;;
  build) cmd_build "$@" ;;
  old) cmd_old ;;
  fixtures) cmd_fixtures ;;
  # A phase run again replaces its earlier results, so a fixed FAIL goes away
  # and no check is counted twice.
  before|pending|upgrade|after|current|reapply|fresh)
    forget_results "${phase}"
    "cmd_${phase}" ;;
  report) cmd_report ;;
  all)
    cmd_doctor || die "doctor found problems; fix them before the test changes anything"
    for p in old fixtures before pending upgrade after current reapply fresh; do
      log "=== ${p}"
      "${SELF}" "${p}" || die "phase ${p} stopped; fix the cause and continue from ${p}"
    done
    cmd_report
    ;;
  cleanup) cmd_cleanup ;;
  purge) cmd_purge ;;
  osh) osh "$@" ;;
  db-dump) db_dump "$@" ;;
  probe-loop) cmd_probe_loop ;;
  status) gateways_table ;;
  *) sed -n '2,33p' "${BASH_SOURCE[0]}"; exit 2 ;;
esac

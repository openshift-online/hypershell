#!/usr/bin/env bash
# Service exposure phases of the live OpenShell upgrade test, beyond the active
# exposure probe in run.sh: legacy fixtures (CICD-UPQT-01, -02), the opt-out
# and inactive fixtures (CICD-UPQ-05, -07), protocols and TLS (CICD-UPQ-09),
# sign-in and access management (CICD-UPQ-10), supervisor restarts
# (CICD-UPQ-11), and restarts, expiry, withdrawal and isolation (CICD-UPQ-12).
# Sourced by run.sh after lib.sh.
#
# Every check that cannot run records SKIP with the reason, so the run is
# INCOMPLETE and never PASS (CICD-UPQ-14). Session cookies, tokens and
# passwords stay in this process or in PRIVATE_DIR (mode 700), which is never
# published and is removed by cleanup (CICD-UPQ-13).

PRIVATE_DIR="${UPGRADE_TEST_DIR}/private"
: "${UPGRADE_TEST_LEASE_GRACE_SECONDS:=30}"
: "${UPGRADE_TEST_INACTIVE_PLACEMENT:=}"
: "${UPGRADE_TEST_INACTIVE_CONTEXT:=}"
: "${UPGRADE_TEST_VIEWER_USER:=}"
: "${UPGRADE_TEST_VIEWER_PASSWORD:=}"
: "${UPGRADE_TEST_PLATFORM_ADMIN_USER:=}"
: "${UPGRADE_TEST_PLATFORM_ADMIN_PASSWORD:=}"
: "${UPGRADE_TEST_NO_BINDING_USER:=}"
: "${UPGRADE_TEST_NO_BINDING_PASSWORD:=}"
: "${UPGRADE_TEST_GATEWAY_ADMIN_USER:=}"
: "${UPGRADE_TEST_GATEWAY_ADMIN_PASSWORD:=}"
if [[ -z "${UPGRADE_TEST_BROKER_HOSTS+set}" ]]; then
  case "${UPGRADE_TEST_DRIVER}" in
    generic) UPGRADE_TEST_BROKER_HOSTS="login.infra.hypershell.app auth.redhat.com" ;;
    openshift-pr) UPGRADE_TEST_BROKER_HOSTS="github.com" ;;
    *) UPGRADE_TEST_BROKER_HOSTS="" ;;
  esac
fi

private_dir() {
  mkdir -p "${PRIVATE_DIR}" && chmod 700 "${PRIVATE_DIR}"
}

# ------------------------------------------------------------ API helpers

# token_as <user> <password>: a platform token for another test user, by the
# password grant. Prints nothing when it fails.
token_as() {
  curl -sS ${CURL_TLS[@]+"${CURL_TLS[@]}"} -m 10 -X POST "${UPGRADE_TEST_OIDC_ISSUER}/protocol/openid-connect/token" \
    -d grant_type=password -d "client_id=${UPGRADE_TEST_OIDC_CLIENT_ID}" \
    --data-urlencode "username=$1" --data-urlencode "password=$2" 2>/dev/null | jq -r '.access_token // empty' 2>/dev/null
}

# api_call <METHOD> <path> [<JSON body>]: sets API_CODE and API_BODY. Acts as
# the main test user, or as API_AS_USER with API_AS_PASSWORD when set.
api_call() {
  local method=$1 path=$2 body=${3-} tok f args=()
  if [[ -n "${API_AS_USER:-}" ]]; then tok=$(token_as "${API_AS_USER}" "${API_AS_PASSWORD:-}"); else tok=$(token); fi
  private_dir
  f=$(mktemp "${PRIVATE_DIR}/api.XXXXXX")
  [[ -n "${body}" ]] && args=(-d "${body}")
  API_CODE=$(curl -sS ${CURL_TLS[@]+"${CURL_TLS[@]}"} -m 30 -X "${method}" -H "Authorization: Bearer ${tok}" \
    -H 'Content-Type: application/json' ${args[@]+"${args[@]}"} -o "${f}" -w '%{http_code}' \
    "${UPGRADE_TEST_API_URL}/api/hypershell/v1${path}" 2>/dev/null) || API_CODE=${API_CODE:-000}
  API_BODY=$(cat "${f}" 2>/dev/null)
  rm -f "${f}"
}

services_json() { # services_json <gateway>: GET /gateways/{id}/services, or nothing
  local id
  id=$(gwfield "$1" '.id // empty')
  [[ -n "${id}" ]] || return 0
  api GET "/gateways/${id}/services?size=100" 2>/dev/null
}

service_item() { # service_item <gateway> <sandbox>: the item of service web on that sandbox
  services_json "$1" | jq -c --arg s "$2" --arg n "${ROUTE_SERVICE}" \
    '[.items[]? | select(.sandbox==$s and .name==$n)][0] // empty' 2>/dev/null
}

# set_discovery <gateway> <true|false>: PATCH service_discovery_enabled as the
# owner. Sets API_CODE and API_BODY.
set_discovery() {
  api_call PATCH "/gateways/$(gwfield "$1" .id)" "$(jq -n --argjson v "$2" '{service_discovery_enabled:$v}')"
}

# set_access <gateway> <sandbox> <authenticated|public>: change the access
# policy of service web as the current API caller. Sets API_CODE and API_BODY.
set_access() {
  local item sid ver
  item=$(service_item "$1" "$2")
  sid=$(jq -r '.id // empty' <<<"${item}" 2>/dev/null)
  ver=$(jq -r '.version // empty' <<<"${item}" 2>/dev/null)
  if [[ -z "${sid}" ]]; then API_CODE=000 API_BODY="service ${ROUTE_SERVICE} on $2 is not in the inventory"; return 0; fi
  api_call PATCH "/gateways/$(gwfield "$1" .id)/services/${sid}" \
    "$(jq -n --arg v "${ver}" --arg a "$3" '{version:$v,access:$a,confirm:true}')"
}

wait_access() { # wait_access <gateway> <sandbox> <access> <timeout>: applied and equal
  local deadline=$((SECONDS + $4))
  while (( SECONDS < deadline )); do
    [[ "$(service_item "$1" "$2" | jq -r --arg a "$3" '.access==$a and .applied==true' 2>/dev/null)" == true ]] && return 0
    sleep 3
  done
  return 1
}

grant_role() { # grant_role <gateway> <username> <owner|admin|user>
  api_call POST "/gateways/$(gwfield "$1" .id)/access" "$(jq -n --arg u "$2" --arg r "$3" '{username:$u,role:$r}')"
}

# --------------------------------------------------------- HTTP and TLS

service_url() { cat "${UPGRADE_TEST_DIR}/service-$1.url" 2>/dev/null; }
url_host() { sed -E 's#^https://([^/:]+).*#\1#' <<<"$1"; }

# session <url> <marker> <name>: sign in and save the session to PRIVATE_DIR.
# Prints the app_probe line; the cookie file is PRIVATE_DIR/<name>.jar.
session() {
  private_dir
  rm -f "${PRIVATE_DIR}/$3.jar"
  app_probe session "$1" "$2" "${PRIVATE_DIR}/$3.jar"
}
jar() { echo "${PRIVATE_DIR}/$1.jar"; }

# headers_of <app_probe get line>: the workload's /headers JSON from the body field.
headers_of() { sed -nE 's/.* body=(\{.*\})$/\1/p' <<<"$1"; }

openssl_hybrid() { # openssl_hybrid: the local openssl can offer X25519MLKEM768
  openssl s_client -help 2>&1 | grep -q -- '-groups' || return 1
  openssl list -kem-algorithms 2>/dev/null | grep -qi 'mlkem768' || openssl list -key-exchange-algorithms 2>/dev/null | grep -qi 'mlkem'
}

# tls_refused <tls_hello output>: the check result of a handshake that must be
# refused. 0 when the server refused it with a TLS alert or handshake failure, 1
# when it completed, skip when the server never answered: a timeout or a closed
# port is not a refusal.
tls_refused() {
  if [[ "$1" == connected=yes* ]]; then
    echo 1
  elif grep -qE 'reason=(alert_|handshake_failure|no_protocols_available|unsupported_protocol)' <<<"$1"; then
    echo 0
  else
    echo skip
  fi
}

# tls_hello <host> <port> <server name> [openssl args...]: one handshake.
# Prints "connected=<yes|no> protocol=<v> group=<g> verify=<result>
# san=<subjectAltName>".
tls_hello() {
  local host=$1 port=$2 sni=$3 out proto group verify san
  shift 3
  out=$(timeout 25 openssl s_client -connect "${host}:${port}" -servername "${sni}" "$@" </dev/null 2>&1)
  proto=$(sed -nE 's/^ *(Protocol version|Protocol) *: *(TLSv[0-9.]+).*/\2/p' <<<"${out}" | head -1)
  [[ -n "${proto}" ]] || proto=$(sed -nE 's/^New, (TLSv[0-9.]+),.*/\1/p' <<<"${out}" | head -1)
  group=$(sed -nE 's/^ *(Negotiated TLS1.3 group|Negotiated group|Server Temp Key): *([A-Za-z0-9_]+).*/\2/p' <<<"${out}" | head -1)
  verify=$(sed -nE 's/^ *Verif(ication|y return code): *(.*)$/\2/p' <<<"${out}" | head -1 | tr ' ' '_')
  san=$(timeout 25 openssl s_client -connect "${host}:${port}" -servername "${sni}" "$@" </dev/null 2>/dev/null \
    | openssl x509 -noout -ext subjectAltName 2>/dev/null | grep -oE 'DNS:[^, ]+' | paste -sd, -)
  if [[ -n "${proto}" && "${out}" != *"handshake failure"* && "${out}" != *":error:"* && "${proto}" != NONE ]] \
    && grep -qE 'CONNECTION ESTABLISHED|Cipher is [A-Z]|Ciphersuite: [A-Z]' <<<"${out}"; then
    echo "connected=yes protocol=${proto} group=${group:-unknown} verify=${verify:-unknown} san=${san:-none}"
  else
    echo "connected=no protocol=${proto:-none} reason=$(grep -m1 -oE '(alert [a-z ]+|handshake failure|no protocols available|unsupported protocol|Connection refused|timed out|errno=[0-9]+)' <<<"${out}" | tr ' ' '_')"
  fi
}

# in_ns_pod <namespace> <shell command>: run the command in a short-lived pod
# with the echo image in that namespace and print its output.
in_ns_pod() {
  local ns=$1 cmd=$2 pod
  pod="up-route-$(date +%s)-${RANDOM}"
  jq -n --arg pod "${pod}" --arg ns "${ns}" --arg img "${ECHO_IMAGE}" --arg c "${cmd}" \
    '{apiVersion:"v1",kind:"Pod",metadata:{name:$pod,namespace:$ns},spec:{restartPolicy:"Never",
      securityContext:{runAsNonRoot:true,seccompProfile:{type:"RuntimeDefault"}},
      containers:[{name:"probe",image:$img,command:["sh","-c",$c],
        securityContext:{allowPrivilegeEscalation:false,capabilities:{drop:["ALL"]}}}]}}' \
    | kubectl apply -f - >/dev/null 2>&1 || { echo "no pod: cannot create a pod in ${ns}"; return 0; }
  kubectl -n "${ns}" wait --for=jsonpath='{.status.phase}'=Succeeded "pod/${pod}" --timeout=180s >/dev/null 2>&1
  kubectl -n "${ns}" logs "${pod}" 2>&1
  kubectl -n "${ns}" delete pod "${pod}" --wait=false >/dev/null 2>&1
}

# supervisor_pod <gateway> <sandbox>: the ready supervisor pod of the sandbox.
supervisor_pod() {
  local ns
  ns=$(gwfield "$1" .namespace)
  kubectl -n "${ns}-default" get pods -o json 2>/dev/null | jq -r --arg sb "$2" '[.items[]
    | select(.metadata.labels["openshell.ai/boundary-role"]=="supervisor")
    | select((.metadata.name|startswith($sb)) or ([.metadata.labels[]?] | index($sb)))
    | select(.metadata.deletionTimestamp==null)
    | select(any(.status.conditions[]?; .type=="Ready" and .status=="True"))
    | .metadata.name][0] // empty'
}

# with_port_forward <namespace> <pod> <port> <function> [args...]: run the
# function with PF_PORT set to a local port forwarded to the pod. The
# authorized probe path of OSG-SVCX-27.06: it uses pods/portforward and does
# not widen any NetworkPolicy.
with_port_forward() {
  local ns=$1 pod=$2 port=$3 log pid rc=1
  shift 3
  private_dir
  log=$(mktemp "${PRIVATE_DIR}/pf.XXXXXX")
  kubectl -n "${ns}" port-forward "pod/${pod}" ":${port}" >"${log}" 2>&1 &
  pid=$!
  PF_PORT=""
  for _ in $(seq 1 30); do
    PF_PORT=$(sed -nE 's/^Forwarding from 127\.0\.0\.1:([0-9]+) .*/\1/p' "${log}" | head -1)
    [[ -n "${PF_PORT}" ]] && break
    sleep 1
  done
  if [[ -n "${PF_PORT}" ]]; then "$@"; rc=$?; fi
  kill "${pid}" 2>/dev/null
  wait "${pid}" 2>/dev/null
  rm -f "${log}"
  return "${rc}"
}

apps_config() { # apps_config <field>: a field of apps.json in the hypershell-services ConfigMap
  kubectl -n "${HYPERSHELL_NAMESPACE}" get cm hypershell-services -o jsonpath='{.data.apps\.json}' 2>/dev/null \
    | jq -r --arg f "$1" '.[$f] // empty' 2>/dev/null
}

# envoy_pod: the application Gateway's Envoy pod.
envoy_pod() {
  local gwns gwname
  gwns=$(apps_config GatewayNamespace)
  gwname=$(apps_config GatewayName)
  kubectl -n "${gwns:-openshift-ingress}" get pods -l "gateway.networking.k8s.io/gateway-name=${gwname:-none}" \
    -o jsonpath='{.items[0].metadata.name}' 2>/dev/null
}

routing_lines() { # routing_lines <namespace>: enable_gateway_service_routing lines of gateway.toml
  kubectl ${2:+--context "$2"} -n "$1" get cm openshell-gateway-config -o json 2>/dev/null \
    | jq -r '.data|to_entries[]|.value' | grep -E '^[[:space:]]*enable_gateway_service_routing' | tr -s ' \t' ' ' | sort -u | paste -sd';' -
}

app_resources() { # app_resources <namespace> [<context>]: application and authentication objects
  local ctx=() kinds="httproute,service,endpointslice,backendtlspolicy,deployment"
  [[ -n "${2:-}" ]] && ctx=(--context "$2")
  kubectl ${ctx[@]+"${ctx[@]}"} -n "$1" get "${kinds}" -l app.kubernetes.io/managed-by=hypershell-services \
    -o name 2>/dev/null | paste -sd, -
  kubectl ${ctx[@]+"${ctx[@]}"} -n "$1" get httproute -l hypershell.io/app-ingress=true -o name 2>/dev/null | paste -sd, -
}

# active_summary <gateway> <sandbox> <url>: the active exposure probe in one
# line for composite checks: "ok=<0|1|skip> <evidence>". Sign-in required,
# the run-unique value after sign-in, and a supervisor backend on 9443.
active_summary() {
  local gw=$1 sb=$2 url=$3 ns host anon r route port ip pod
  if [[ -z "${url}" ]]; then echo "ok=1 no service URL"; return 0; fi
  ns=$(gwfield "${gw}" .namespace)
  host=$(url_host "${url}")
  anon=""
  for _ in $(seq 1 40); do
    anon=$(app_probe anonymous "${url%/}/marker.txt")
    [[ "${anon}" =~ status=30[1278] || "${anon}" == status=200* ]] && break
    sleep 5
  done
  r=$(app_probe signin "${url%/}/marker.txt" "$(run_marker "${sb}")")
  route=$(kubectl -n "${ns}" get httproute -l "hypershell.io/app-host=${host%%.*}" -o json 2>/dev/null)
  port=$(jq -r '[.items[0].spec.rules[]? | select(any(.matches[]?; .path.value=="/")) | .backendRefs[0].port][0] // empty' <<<"${route}" 2>/dev/null)
  ip=$(kubectl -n "${ns}" get endpointslice -l "kubernetes.io/service-name=hsapp-${host%%.*}" -o json 2>/dev/null \
    | jq -r '[.items[].endpoints[]? | select(.conditions.ready!=false) | .addresses[]] | unique | join(",")')
  pod=$(kubectl -n "${ns}-default" get pods -o json 2>/dev/null | jq -r --arg ip "${ip:-none}" '[.items[]
    | select(.status.podIP==$ip) | select(.metadata.labels["openshell.ai/boundary-role"]=="supervisor") | .metadata.name] | join(",")')
  case "${anon} ${r}" in
    unreachable:*|*" unreachable:"*) echo "ok=skip application ingress unavailable: anonymous=${anon} signin=${r}"; return 0 ;;
    *" signin:"*) echo "ok=skip sign-in could not be completed: ${r#signin: }"; return 0 ;;
  esac
  echo "ok=$([[ "${anon}" == *" signin=yes"* && "${r}" == "status=200 marker=found"* && "${port}" == 9443 && -n "${pod}" && "${pod}" != *,* ]]; echo $?) url=${url} anonymous=[${anon}] signin=[${r%% body=*}] backend=${ip:-none}:${port:-none} supervisor-pod=${pod:-none}"
}

# check_summary <id> <active_summary line> [extra ok 0|1] [extra evidence]
check_summary() {
  local id=$1 line=$2 extra=${3:-0} ev=${4:-} ok
  ok=$(sed -nE 's/^ok=([^ ]+).*/\1/p' <<<"${line}")
  case "${ok}" in
    skip) check "${id}" skip "${line#ok=skip }${ev:+; ${ev}}" ;;
    0) check "${id}" "${extra}" "${line#ok=0 }${ev:+; ${ev}}" ;;
    *) check "${id}" 1 "${line#ok=* }${ev:+; ${ev}}" ;;
  esac
}

# denied_within <url> <deadline epoch> <marker>: poll an anonymous and a
# signed-in request until both are denied or the deadline passes. Only an
# explicit HTTP answer counts: an anonymous answer other than 200, and a
# signed-in answer without the run-unique value. A connection error or a
# sign-in that could not complete proves nothing. Prints
# "denied=<yes|no|unobserved> after=<seconds> anonymous=[...] signin=[...]".
denied_within() {
  local url=$1 deadline=$2 start=${SECONDS} a s marker=${3:-}
  while :; do
    a=$(app_probe anonymous "${url%/}/marker.txt")
    s=$(app_probe signin "${url%/}/marker.txt" "${marker:-no-marker}")
    if [[ "${a}" == status=* && "${a}" != status=200* && "${s}" == status=* && "${s}" != *"marker=found"* ]]; then
      echo "denied=yes after=$((SECONDS - start))s anonymous=[${a}] signin=[${s%% body=*}]"
      return 0
    fi
    (( $(date +%s) >= deadline )) && break
    sleep 5
  done
  if [[ "${a}" == status=200* || "${s}" == *"marker=found"* ]]; then
    echo "denied=no after=$((SECONDS - start))s anonymous=[${a}] signin=[${s%% body=*}]"
  else
    echo "denied=unobserved after=$((SECONDS - start))s anonymous=[${a}] signin=[${s%% body=*}]"
  fi
}

# served <url> <marker> <tries>: wait until a signed-in request returns the
# run-unique value; the positive control before a denial check. Prints the
# last answer; returns nonzero when the value never came back.
served() {
  local url=$1 marker=$2 tries=${3:-24} r=""
  for _ in $(seq 1 "${tries}"); do
    r=$(app_probe signin "${url%/}/marker.txt" "${marker}")
    [[ "${r}" == "status=200 marker=found"* ]] && { echo "${r%% body=*}"; return 0; }
    sleep 5
  done
  echo "${r%% body=*}"
  return 1
}

# denial_check <id> <served answer or ""> <denied_within output> <evidence>:
# PASS only after a served positive control and an explicit denial; SKIP when
# either could not be observed; FAIL when the service kept serving.
denial_check() {
  local id=$1 pos=$2 den=$3 ev=$4
  if [[ "${pos}" != "status=200 marker=found"* ]]; then
    check "${id}" skip "${ev}: the service never served the run-unique value before the change, so a denial proves nothing (positive control: ${pos:-none})"
  elif [[ "${den}" == denied=yes* ]]; then
    check "${id}" 0 "${ev}: served before (${pos}); ${den}"
  elif [[ "${den}" == denied=unobserved* ]]; then
    check "${id}" skip "${ev}: no explicit answer after the change; ${den}"
  else
    check "${id}" 1 "${ev}: served before (${pos}); ${den}"
  fi
}

# --------------------------------------------------------------- legacy

LEGACY_IDS=(exposure.legacy.l1.before exposure.legacy.l2.cutover)

legacy_skip_reason() { cat "${UPGRADE_TEST_DIR}/legacy-skipped" 2>/dev/null; }

# legacy_state <gateway> <sandbox>: L1 evidence of CICD-UPQT-01. Prints
# "ok=<0|1> <evidence>".
legacy_state() {
  local gw=$1 sb=$2 j ns lines probe res marker
  local OSH_GW=${gw}
  j=$(gwjson "${gw}")
  ns=$(jq -r '.namespace // empty' <<<"${j}")
  lines=$(routing_lines "${ns:-none}")
  marker=$(run_marker "${sb}")
  probe=$(route_probe "${sb}" | head -1)
  res=$(kubectl -n "${ns:-none}" get httproute -l hypershell.io/app-ingress=true -o name 2>/dev/null | paste -sd, -)
  echo "ok=$([[ "$(jq -r '.gateway_service_routing' <<<"${j}")" == legacy && "$(jq -r '.service_exposure_state' <<<"${j}")" == legacy_routing \
    && "${lines}" == *"= true"* && "${lines}" != *false* && "${probe}" == *"${marker}"* && -z "${res}" ]]; echo $?) record=$(jq -r '.gateway_service_routing // "null"' <<<"${j}") state=$(jq -r '.service_exposure_state // "absent"' <<<"${j}") toml=[${lines:-not rendered}] gateway-probe=[${probe:-no answer}] marker=${marker} app-routes=${res:-none}"
}

# cutover_off <gateway> <sandbox>: the cut-over evidence of CICD-UPQT-02.
# Prints "ok=<0|1> <evidence>".
cutover_off() {
  local gw=$1 sb=$2 j ns lines probe marker
  local OSH_GW=${gw}
  j=$(gwjson "${gw}")
  ns=$(jq -r '.namespace // empty' <<<"${j}")
  lines=$(routing_lines "${ns:-none}")
  marker=$(run_marker "${sb}")
  probe=$(route_probe "${sb}" | head -1)
  echo "ok=$([[ "$(jq -r '.gateway_service_routing' <<<"${j}")" == disabled && -n "${lines}" && "${lines}" != *true* && "${probe}" != *"${marker}"* ]]; echo $?) record=$(jq -r '.gateway_service_routing // "null"' <<<"${j}") toml=[${lines:-not rendered}] gateway-probe=[${probe:-no answer}]"
}

# cutover <gateway>: review, restart what the review lists, then a confirmed
# cutover as the owner (OSG-SVXT-02). Prints the evidence; returns 0 when the
# routing record became disabled.
cutover() {
  local gw=$1 id review ver sb
  id=$(gwfield "${gw}" .id)
  review=$(services_json "${gw}" | jq -c '.cutover // {}')
  for sb in $(jq -r '.restart_required[]?.sandbox // empty' <<<"${review}"); do
    restart_sandbox "${gw}" "${sb}" >/dev/null
  done
  review=$(services_json "${gw}" | jq -c '.cutover // {}')
  ver=$(jq -r '.version // empty' <<<"${review}")
  api_call POST "/gateways/${id}/services/cutover" "$(jq -n --arg v "${ver}" '{version:$v,confirm:true}')"
  echo "review=$(jq -c '{allowed,reason,affected_services,restart_required_total}' <<<"${review}") cutover=HTTP ${API_CODE} $(jq -c '{code,phase}' <<<"${API_BODY}" 2>/dev/null)"
  wait_gw "${gw}" '.gateway_service_routing=="disabled" and (.service_routing_cutover_phase=="completed" or .service_routing_cutover_phase==null)' 600
}

# restart_sandbox <gateway> <sandbox>: request a supervisor restart through
# OSG-SVCX-17 and wait for it to end. Prints "HTTP <code> <code> restart_state=<s>".
# Not "state=": redact treats a bare state= as an OAuth state value.
restart_sandbox() {
  local gw=$1 sb=$2 id entry ver state=""
  id=$(gwfield "${gw}" .id)
  entry=$(services_json "${gw}" | jq -c --arg s "${sb}" '[.missing_listeners[]? | select(.sandbox==$s)][0] // {}')
  ver=$(jq -r '.version // empty' <<<"${entry}")
  api_call POST "/gateways/${id}/services/restart" "$(jq -n --arg s "${sb}" --arg v "${ver}" '{sandbox:$s,version:$v,confirm:true}')"
  local code=${API_CODE} body=${API_BODY}
  if [[ "${code}" == 202 ]]; then
    # A restarted sandbox's pods change on purpose: the stability check skips it.
    printf '%s\n' "${sb}" >> "${UPGRADE_TEST_DIR}/restarted-sandboxes"
    for _ in $(seq 1 120); do
      state=$(services_json "${gw}" | jq -r --arg s "${sb}" 'if .restart.sandbox==$s then .restart.state else "none" end')
      [[ "${state}" == ready || "${state}" == failed ]] && break
      sleep 5
    done
  fi
  echo "HTTP ${code} $(jq -r '.code // empty' <<<"${body}" 2>/dev/null) restart_state=${state:-none} entry=${entry}"
}

# read_gateways: list every gateway of the installation into GATEWAYS_JSON and
# the names the run does not own into FOREIGN (comma-separated). Returns 1, with
# the reason in FOREIGN, when the list cannot be read completely: a caller that
# would change installation-wide state then treats the installation as shared.
read_gateways() {
  GATEWAYS_JSON=$(api GET '/gateways?size=500' 2>/dev/null) || GATEWAYS_JSON=""
  if ! jq -e '(.items | type) == "array" and ((.total // (.items | length)) <= (.items | length))' \
    <<<"${GATEWAYS_JSON}" >/dev/null 2>&1; then
    FOREIGN="cannot list every gateway of the installation (answer: $(jq -c '{code, total}' <<<"${GATEWAYS_JSON}" 2>/dev/null || echo 'no JSON'))"
    return 1
  fi
  FOREIGN=$(jq -r --arg own "$(run_gateways | paste -sd, -)" \
    '[.items[] | select(.name as $n | ($own | split(",") | index($n)) | not) | .name] | join(",")' <<<"${GATEWAYS_JSON}")
}

# shared_reason <what>: empty when the installation holds only this run's
# gateways; otherwise why <what> must not run on it.
shared_reason() {
  if ! read_gateways; then
    echo "${FOREIGN}; $1 changes installation-wide state, so it runs only when every gateway is known to belong to this run"
  elif [[ -n "${FOREIGN}" ]]; then
    echo "the installation has gateways this run does not own (${FOREIGN}); $1 would affect them, so it needs a disposable installation"
  fi
}

# restore_exposure_ids <original>: put HYPERSHELL_SERVICE_EXPOSURE_CLUSTER_IDS
# back to the value read before a phase changed it.
restore_exposure_ids() {
  if [[ "$1" == "<unset>" ]]; then exposure_ids_env --unset; else exposure_ids_env "$1"; fi
}

# cmd_legacy: create L1 and L2 with the legacy-origin stack, roll in the old
# stack, then cut over L2 (CICD-UPQT-01, -02).
cmd_legacy() {
  load_env
  rm -f "${UPGRADE_TEST_DIR}/legacy-skipped"
  local reason="" disabled="" n sb
  # The legacy-origin controller reconciles every gateway of the installation,
  # so it runs only on an installation with no gateway the run does not own,
  # and none whose routing record is already disabled. A gateway list that
  # cannot be read counts as a shared installation.
  if [[ -n "${LEGACY_UNAVAILABLE:-}" ]]; then
    reason="no legacy-origin stack: ${LEGACY_UNAVAILABLE}"
  else
    reason=$(shared_reason "the legacy-origin controller")
    [[ -z "${reason}" ]] && read_gateways \
      && disabled=$(jq -r '[.items[] | select(.gateway_service_routing=="disabled") | .name] | join(",")' <<<"${GATEWAYS_JSON}")
  fi
  if [[ -n "${reason}" ]]; then
    :
  elif [[ -n "${disabled}" ]]; then
    reason="the installation has gateways whose routing record is disabled (${disabled}); the legacy-origin stack must not run on it (CICD-UPQT-01.02)"
  fi
  if [[ -n "${reason}" ]]; then
    printf '%s\n' "${reason}" > "${UPGRADE_TEST_DIR}/legacy-skipped"
    check_skip_all "${reason}" "${LEGACY_IDS[@]}"
    return 0
  fi
  roll legacy
  for n in "${GW_L1}" "${GW_L2}"; do
    [[ -n "$(gwjson "${n}")" ]] && continue
    api POST /gateways -d "$(jq -n --arg n "${n}" --arg p "$(placement)" '{name:$n,placement:{selector:[$p]}}')" \
      | jq -c '{name,namespace,reason}' >&2
  done
  for n in "${GW_L1}" "${GW_L2}"; do
    wait_gw "${n}" '.phase=="Running" and .observed_generation==.generation' 600 \
      || { gateway_diagnostics "${n}"; die "legacy gateway ${n} did not become Running"; }
  done
  for n in "${GW_L1}" "${GW_L2}"; do
    sb="s-legacy"
    local OSH_GW=${n}
    make_sandbox "${sb}" --from "${SANDBOX_IMAGE_B}"
    route_start "${sb}"
    osh "${n}" service expose "${sb}" "${ROUTE_PORT}" "${ROUTE_SERVICE}" 2>&1 | quiet | tail -1 >&2
  done
  record_fixture_clusters "${GW_L1}" "${GW_L2}"
  roll old
  for n in "${GW_L1}" "${GW_L2}"; do
    set_target "${n}" "${OLD_BUNDLE}"
    wait_gw "${n}" ".deployed_bundle==\"${OLD_BUNDLE}\" and .phase==\"Running\" and .gateway_service_routing==\"legacy\"" 900 \
      || log "WARNING: ${n} did not reach the old bundle with routing record legacy"
  done
  for n in "${GW_L1}" "${GW_L2}"; do
    local OSH_GW=${n}
    route_start s-legacy
  done
  local line
  line=$(legacy_state "${GW_L1}" s-legacy)
  check exposure.legacy.l1.before "$(sed -nE 's/^ok=([01]).*/\1/p' <<<"${line}")" "${line#ok=? }"
  local ev
  ev=$(cutover "${GW_L2}")
  local off
  off=$(cutover_off "${GW_L2}" s-legacy)
  check_summary exposure.legacy.l2.cutover \
    "$(active_summary "${GW_L2}" s-legacy "$(legacy_app_url "${GW_L2}" s-legacy)")" \
    "$(sed -nE 's/^ok=([01]).*/\1/p' <<<"${off}")" "${ev}; ${off#ok=? }"
}

# legacy_app_url <gateway> <sandbox>: the application URL of service web after
# a cutover, from the services list (the item host).
legacy_app_url() {
  local host
  for _ in $(seq 1 40); do
    host=$(service_item "$1" "$2" | jq -r '.host // empty')
    [[ -n "${host}" ]] && break
    sleep 5
  done
  [[ -n "${host}" ]] && echo "https://${host}/"
}

# ---------------------------------------------------- opt-out, inactive

# optout_setup: the opt-out fixture on the old stack. Service web on s-opt is
# made public with confirmation, then the owner turns exposure off.
optout_setup() {
  local OSH_GW=${GW_OPTOUT} url
  make_sandbox s-opt --from "${SANDBOX_IMAGE_B}"
  allow_egress s-opt
  route_start s-opt
  url=$(osh "${GW_OPTOUT}" service expose s-opt "${ROUTE_PORT}" "${ROUTE_SERVICE}" 2>&1 | quiet | grep -oE 'https://[^[:space:]"]+' | tail -1)
  [[ -n "${url}" ]] && printf '%s\n' "${url}" > "${UPGRADE_TEST_DIR}/service-s-opt.url"
  for _ in $(seq 1 40); do [[ -n "$(service_item "${GW_OPTOUT}" s-opt)" ]] && break; sleep 5; done
  set_access "${GW_OPTOUT}" s-opt public
  log "opt-out fixture: public access HTTP ${API_CODE}"
  wait_access "${GW_OPTOUT}" s-opt public 180 || log "WARNING: the opt-out fixture service did not become public"
  set_discovery "${GW_OPTOUT}" false
  log "opt-out fixture: service_discovery_enabled=false HTTP ${API_CODE}"
}

# optout_state <check id>: CICD-UPQ-07 evidence of the opt-out fixture.
optout_state() {
  local id=$1 j ns url lines anon res inv
  j=$(gwjson "${GW_OPTOUT}")
  if [[ -z "${j}" ]]; then check "${id}" skip "the opt-out fixture does not exist: ${OPTOUT_SKIP:-it was not created}"; return 0; fi
  ns=$(jq -r '.namespace // empty' <<<"${j}")
  url=$(service_url s-opt)
  lines=$(routing_lines "${ns:-none}")
  res=$(kubectl -n "${ns:-none}" get httproute -l hypershell.io/app-ingress=true -o name 2>/dev/null | paste -sd, -)
  anon=$([[ -n "${url}" ]] && app_probe anonymous "${url%/}/marker.txt")
  inv=$(services_json "${GW_OPTOUT}" | jq -c '{state,exposure_enabled,public:[.items[]? | select(.access=="public") | .name]}' 2>/dev/null)
  if [[ -z "${url}" ]]; then check "${id}" 1 "the opt-out fixture has no recorded service URL; it never exposed service web"; return 0; fi
  if [[ "${anon}" == unreachable:* ]]; then
    # The host is denied; an unreachable listener is no proof of that.
    check "${id}" skip "application ingress unavailable: ${anon#unreachable: }"; return 0
  fi
  check "${id}" "$([[ "$(jq -r '.service_discovery_enabled' <<<"${j}")" == false && "$(jq -r '.service_exposure_state' <<<"${j}")" == disabled \
    && "${anon}" != status=200* && "${anon}" != status=30* && -z "${res}" && "${inv}" != *'"public":["'* \
    && -n "${lines}" && "${lines}" != *true* ]]; echo $?)" \
    "discovery=$(jq -r '.service_discovery_enabled // "absent"' <<<"${j}") state=$(jq -r '.service_exposure_state // "absent"' <<<"${j}") host=[${anon}] app-routes=${res:-none} inventory=${inv:-withheld} toml=[${lines:-not rendered}]"
}

inactive_ready() { [[ -n "${UPGRADE_TEST_INACTIVE_PLACEMENT}" && -n "$(gwjson "${GW_INACTIVE}")" ]]; }
inactive_reason() {
  if [[ -z "${UPGRADE_TEST_INACTIVE_PLACEMENT}" ]]; then
    echo "no inactive fixture: set UPGRADE_TEST_INACTIVE_PLACEMENT to a capability of a second allowed cluster that HYPERSHELL_SERVICE_EXPOSURE_CLUSTER_IDS does not permit, and UPGRADE_TEST_INACTIVE_CONTEXT to its kube context (CICD-UPQ-05)"
  else
    echo "the inactive fixture ${GW_INACTIVE} does not exist"
  fi
}

# inactive_off <check id> <gateway> [<routing value before>]: CICD-UPQ-05
# evidence: setting absent, inventory withheld, writes rejected, no resources,
# no service report, routing value unchanged.
inactive_off() {
  local id=$1 gw=$2 before=${3-} j ns lines res inv code_inv listed
  j=$(gwjson "${gw}")
  if [[ -z "${j}" ]]; then check "${id}" skip "$(inactive_reason)"; return 0; fi
  ns=$(jq -r '.namespace // empty' <<<"${j}")
  lines=$(routing_lines "${ns:-none}" "${UPGRADE_TEST_INACTIVE_CONTEXT}")
  res=$(app_resources "${ns:-none}" "${UPGRADE_TEST_INACTIVE_CONTEXT}" | paste -sd, - | sed 's/^,*//;s/,*$//')
  api_call GET "/gateways/$(jq -r .id <<<"${j}")/services"
  code_inv=${API_CODE}
  inv=$(jq -r '.code // empty' <<<"${API_BODY}" 2>/dev/null)
  set_discovery "${gw}" true
  local write=${API_CODE}
  listed=$(api GET '/services?size=500' | jq -r --arg g "$(jq -r .id <<<"${j}")" '[.items[]? | select(.gateway_id==$g)] | length')
  check "${id}" "$([[ "$(jq -r '.service_discovery_enabled' <<<"${j}")" == null && "${code_inv}" == 503 && "${write}" =~ ^4[0-9][0-9]$ \
    && -z "${res}" && "${listed:-0}" == 0 && -n "${lines}" && ( -z "${before}" || "${lines}" == "${before}" ) ]]; echo $?)" \
    "discovery=$(jq -r '.service_discovery_enabled // "absent"' <<<"${j}") state=$(jq -r '.service_exposure_state // "absent"' <<<"${j}") inventory=HTTP ${code_inv} ${inv} write=HTTP ${write} resources=${res:-none} reported-services=${listed:-0} toml=[${lines:-not rendered}]${before:+ before=[${before}]}"
}

inactive_setup() {
  local OSH_GW=${GW_INACTIVE} ns
  make_sandbox s-in --from "${SANDBOX_IMAGE_B}"
  route_start s-in
  osh "${GW_INACTIVE}" service expose s-in "${ROUTE_PORT}" "${ROUTE_SERVICE}" 2>&1 | quiet | tail -1 >&2
  ns=$(gwfield "${GW_INACTIVE}" .namespace)
  routing_lines "${ns}" "${UPGRADE_TEST_INACTIVE_CONTEXT}" > "${UPGRADE_TEST_DIR}/inactive-routing-before"
}

# exposure_ids_env [<value>|--unset]: read, or set and roll, the API server's
# HYPERSHELL_SERVICE_EXPOSURE_CLUSTER_IDS. The original Deployment is restored
# by cleanup.
exposure_ids_env() {
  if [[ $# -eq 0 ]]; then
    local entry
    entry=$(kubectl -n "${HYPERSHELL_NAMESPACE}" get deploy hypershell-api-server -o json \
      | jq -c '[.spec.template.spec.containers[] | select(.name=="api-server") | .env[]? | select(.name=="HYPERSHELL_SERVICE_EXPOSURE_CLUSTER_IDS")][0] // empty') \
      || die "cannot read the API server Deployment"
    [[ -z "${entry}" ]] && { echo "<unset>"; return 0; }
    # A valueFrom reference cannot be restored with set env: stop rather than
    # replace it with a literal.
    jq -e 'has("valueFrom") | not' <<<"${entry}" >/dev/null \
      || die "HYPERSHELL_SERVICE_EXPOSURE_CLUSTER_IDS comes from valueFrom; the harness does not change it"
    jq -r '.value // ""' <<<"${entry}"
    return 0
  fi
  save_originals
  if [[ "$1" == --unset ]]; then
    kubectl -n "${HYPERSHELL_NAMESPACE}" set env deploy/hypershell-api-server -c api-server HYPERSHELL_SERVICE_EXPOSURE_CLUSTER_IDS- >&2
  else
    kubectl -n "${HYPERSHELL_NAMESPACE}" set env deploy/hypershell-api-server -c api-server "HYPERSHELL_SERVICE_EXPOSURE_CLUSTER_IDS=$1" >&2
  fi
  kubectl -n "${HYPERSHELL_NAMESPACE}" rollout status deploy/hypershell-api-server --timeout=300s >&2
}

# ------------------------------------------------------------ protocols

# tls_service_checks <label> <gateway> <sandbox> <other gateway> <other sandbox>
# CICD-UPQ-09 for one active service. The other service names another host
# for the SNI mismatch, and the other gateway's root for supervisor identity.
tls_service_checks() {
  local l=$1 gw=$2 sb=$3 ogw=$4 osb=$5 p="exposure.tls.$1" url host ourl ohost marker domain r hdr h2 ws
  url=$(service_url "${sb}")
  ourl=$(service_url "${osb}")
  host=$(url_host "${url}")
  ohost=$(url_host "${ourl}")
  marker=$(run_marker "${sb}")
  domain=$(app_domain)
  if [[ -z "${url}" ]]; then
    check_skip_all "no service URL for ${sb}: the active exposure probe did not expose it" \
      "${p}.http1" "${p}.http2" "${p}.websocket" "${p}.edge-tls" "${p}.upstream-tls" "${p}.classical-rejected" \
      "${p}.tls12-rejected" "${p}.sni-mismatch" "${p}.supervisor-identity"
    return 0
  fi
  # HTTP/1.1, HTTP/2 and WebSocket after sign-in, with the workload's view.
  r=$(session "${url%/}/headers" "${marker}" "${l}")
  case "${r}" in
    unreachable:*|signin:*)
      check_skip_all "sign-in through the application path failed: ${r}" "${p}.http1" "${p}.http2" "${p}.websocket" ;;
    *)
      hdr=$(app_probe get "${url%/}/headers" "${marker}" "$(jar "${l}")")
      check "${p}.http1" "$([[ "${hdr}" == "status=200 marker=found"* ]]; echo $?)" \
        "edge=HTTP/1.1 workload=$(headers_of "${hdr}" | jq -r '.protocol // "-"' 2>/dev/null) ${hdr%% body=*} marker=${marker}"
      if curl -V 2>/dev/null | grep -qw HTTP2; then
        private_dir
        h2=$(curl -sS ${CURL_TLS[@]+"${CURL_TLS[@]}"} -m 20 --http2 -b "$(jar "${l}")" -o "${PRIVATE_DIR}/h2.body" \
          -w '%{http_code} %{http_version}' "${url%/}/headers" 2>&1)
        local proto
        proto=$(jq -r '.protocol // "-"' "${PRIVATE_DIR}/h2.body" 2>/dev/null)
        check "${p}.http2" "$([[ "${h2}" == "200 2" ]] && grep -qF -- "${marker}" "${PRIVATE_DIR}/h2.body"; echo $?)" \
          "edge=HTTP/${h2##* } status=${h2%% *} workload=${proto:-none} marker=$(grep -qF -- "${marker}" "${PRIVATE_DIR}/h2.body" && echo found || echo absent)"
        rm -f "${PRIVATE_DIR}/h2.body"
      else
        check "${p}.http2" skip "the local curl has no HTTP/2 support"
      fi
      ws=$(app_probe ws "${url%/}/ws" "$(jar "${l}")")
      check "${p}.websocket" "$([[ "${ws}" == "ws=echo status=101" ]]; echo $?)" "${ws}" ;;
  esac
  # The client edge: hybrid TLS 1.3 only, with the wildcard certificate.
  local edge classic tls12 verify_args=()
  [[ "${UPGRADE_TEST_INSECURE_TLS}" == true ]] || verify_args=(-verify_return_error)
  if ! openssl_hybrid; then
    check_skip_all "the local openssl cannot offer X25519MLKEM768 (OpenSSL 3.5 or later is needed): $(openssl version 2>&1)" \
      "${p}.edge-tls" "${p}.classical-rejected" "${p}.tls12-rejected"
  else
    edge=$(tls_hello "${host}" 443 "${host}" -groups X25519MLKEM768:X25519 ${verify_args[@]+"${verify_args[@]}"})
    check "${p}.edge-tls" "$([[ "${edge}" == "connected=yes protocol=TLSv1.3 group=X25519MLKEM768 "* && "${edge}" == *"DNS:*.${domain}"* \
      && ( "${UPGRADE_TEST_INSECURE_TLS}" == true || "${edge}" == *verify=OK* || "${edge}" == *"verify=0_(ok)"* ) ]]; echo $?)" \
      "${edge} domain=${domain:-unknown} certificate_verification=$([[ "${UPGRADE_TEST_INSECURE_TLS}" == true ]] && echo off || echo on)"
    if [[ "${edge}" != connected=yes* ]]; then
      check_skip_all "no positive control: the hybrid handshake itself did not complete (${edge})" "${p}.classical-rejected" "${p}.tls12-rejected"
    else
      classic=$(tls_hello "${host}" 443 "${host}" -groups X25519)
      check "${p}.classical-rejected" "$(tls_refused "${classic}")" "X25519 only: ${classic}; control: hybrid connected"
      tls12=$(tls_hello "${host}" 443 "${host}" -tls1_2)
      check "${p}.tls12-rejected" "$(tls_refused "${tls12}")" "TLS 1.2 only: ${tls12}; control: hybrid connected"
    fi
  fi
  # SNI of this service, Host and session of the other one.
  if [[ -z "${ourl}" ]]; then
    check "${p}.sni-mismatch" skip "no second service URL (${osb}) to name in the Host header"
  else
    local orr omarker sni
    omarker=$(run_marker "${osb}")
    orr=$(session "${ourl%/}/marker.txt" "${omarker}" "${l}-other")
    sni=$(app_probe sni "${url%/}/marker.txt" "${ohost}" "$(jar "${l}-other")")
    if [[ "${orr}" == unreachable:* || "${orr}" == signin:* ]]; then
      check "${p}.sni-mismatch" skip "no session for ${ohost}: ${orr}"
    elif [[ "${sni}" == *"${omarker}"* || "${sni}" =~ ^status=2 ]]; then
      check "${p}.sni-mismatch" 1 "sni=${host} host=${ohost}: ${sni}"
    elif [[ "${sni}" == rejected:* || "${sni}" =~ ^status=[345] ]]; then
      check "${p}.sni-mismatch" 0 "sni=${host} host=${ohost}: ${sni}"
    else
      check "${p}.sni-mismatch" skip "no answer from the gateway, so no rejection was observed: sni=${host} host=${ohost}: ${sni}"
    fi
  fi
  tls_upstream_checks "${p}" "${gw}" "${sb}" "${host}" "${ogw}"
}

# tls_upstream_checks <prefix> <gateway> <sandbox> <host> <other gateway>:
# the supervisor hop (OSG-SVCX-22, OSG-SVCX-23) through port-forward.
tls_upstream_checks() {
  local p=$1 gw=$2 sb=$3 host=$4 ogw=$5 ns ons pod envoy dump filter fok=1 cluster
  ns=$(gwfield "${gw}" .namespace)
  ons=$(gwfield "${ogw}" .namespace)
  pod=$(supervisor_pod "${gw}" "${sb}")
  private_dir
  kubectl -n "${ns}" get cm hsapp-ca -o jsonpath='{.data.ca\.crt}' > "${PRIVATE_DIR}/ca-own.crt" 2>/dev/null
  kubectl -n "${ons:-none}" get cm hsapp-ca -o jsonpath='{.data.ca\.crt}' > "${PRIVATE_DIR}/ca-other.crt" 2>/dev/null
  # Envoy enforcement for this gateway's upstreams.
  filter=$(kubectl -n "$(apps_config GatewayNamespace)" get envoyfilter "hsapp-upstream-${ns}" -o json 2>/dev/null)
  grep -q 'X25519MLKEM768' <<<"${filter}" && grep -q 'TLSv1_3' <<<"${filter}" && fok=0
  envoy=$(envoy_pod)
  cluster="hsapp-${host%%.*}.${ns}.svc"
  dump=""
  if [[ -n "${envoy}" ]]; then
    dump=$(kubectl -n "$(apps_config GatewayNamespace)" exec "${envoy}" -- pilot-agent request GET config_dump 2>/dev/null \
      | jq -c --arg c "${cluster}" '[.configs[]? | select((."@type"//"")|test("ClustersConfigDump")) | (.dynamic_active_clusters[]?.cluster)
        | select((.name//"")|contains($c)) | .transport_socket] | .[0] // empty' 2>/dev/null)
  fi
  if [[ -z "${pod}" ]] || ! openssl_hybrid; then
    check "${p}.upstream-tls" skip "supervisor-pod=${pod:-none}; $(openssl_hybrid || echo 'the local openssl cannot offer X25519MLKEM768; ')envoyfilter=$([[ ${fok} == 0 ]] && echo enforced || echo missing)"
    check "${p}.supervisor-identity" skip "no ready supervisor pod for ${sb}, or no hybrid-capable openssl"
    return 0
  fi
  _upstream() {
    UP_HELLO=$(tls_hello 127.0.0.1 "${PF_PORT}" "${host}" -groups X25519MLKEM768:X25519)
    UP_OWN=$(tls_hello 127.0.0.1 "${PF_PORT}" "${host}" -CAfile "${PRIVATE_DIR}/ca-own.crt" -verify_hostname "${host}" -verify_return_error)
    UP_OTHER=$(tls_hello 127.0.0.1 "${PF_PORT}" "${host}" -CAfile "${PRIVATE_DIR}/ca-other.crt" -verify_hostname "${host}" -verify_return_error)
    UP_NAME=$(tls_hello 127.0.0.1 "${PF_PORT}" "${host}" -CAfile "${PRIVATE_DIR}/ca-own.crt" -verify_hostname "wrong-host.invalid" -verify_return_error)
  }
  UP_HELLO="" UP_OWN="" UP_OTHER="" UP_NAME=""
  with_port_forward "${ns}-default" "${pod}" 9443 _upstream
  if [[ -z "${dump}" ]]; then
    check "${p}.upstream-tls" skip "supervisor: ${UP_HELLO:-no answer}; envoyfilter=$([[ ${fok} == 0 ]] && echo enforced || echo missing); the Envoy configuration of ${cluster} could not be read from ${envoy:-no Envoy pod}"
  else
    check "${p}.upstream-tls" "$([[ "${UP_HELLO}" == "connected=yes protocol=TLSv1.3 group=X25519MLKEM768 "* && ${fok} == 0 \
      && "${dump}" == *X25519MLKEM768* && "${dump}" == *TLSv1_3* ]]; echo $?)" \
      "supervisor: ${UP_HELLO:-no answer}; envoyfilter hsapp-upstream-${ns}=$([[ ${fok} == 0 ]] && echo enforced || echo missing); envoy ${cluster}: $(grep -oE 'X25519MLKEM768|TLSv1_3' <<<"${dump}" | sort -u | paste -sd, -)"
  fi
  if [[ ! -s "${PRIVATE_DIR}/ca-own.crt" || ! -s "${PRIVATE_DIR}/ca-other.crt" ]]; then
    check "${p}.supervisor-identity" skip "the hsapp-ca root of ${gw} or ${ogw} could not be read"
  else
    check "${p}.supervisor-identity" "$([[ "${UP_OWN}" == connected=yes* && "${UP_OTHER}" == connected=no* && "${UP_NAME}" == connected=no* ]]; echo $?)" \
      "own root and ${host}: ${UP_OWN:-no answer}; root of ${ogw}: ${UP_OTHER:-no answer}; hostname wrong-host.invalid: ${UP_NAME:-no answer}"
  fi
  rm -f "${PRIVATE_DIR}/ca-own.crt" "${PRIVATE_DIR}/ca-other.crt"
}

# hop_check <host>: hybrid-offering handshake to a sign-in hop. Prints the
# tls_hello line.
hop_check() { tls_hello "$1" 443 "$1" -groups X25519MLKEM768:X25519 -verify_return_error; }

cmd_protocols() {
  load_env
  tls_service_checks upgraded "${GW_MAIN}" s-web "${GW_FRESH}" s-new
  tls_service_checks fresh "${GW_FRESH}" s-fresh "${GW_MAIN}" s-web
  # The OAuth2 Proxy to Keycloak hop: the issuer the proxy is configured with.
  local ns issuer ihost r
  ns=$(gwfield "${GW_MAIN}" .namespace)
  issuer=$(kubectl -n "${ns}" get deploy hypershell-service-auth -o json 2>/dev/null \
    | jq -r '[.spec.template.spec.containers[].args[]? | select(startswith("--oidc-issuer-url=")) | sub("^--oidc-issuer-url=";"")][0] // empty')
  ihost=$(url_host "${issuer}")
  if [[ -z "${ihost}" ]]; then
    check exposure.tls.keycloak-hop skip "the OAuth2 Proxy of ${GW_MAIN} has no --oidc-issuer-url to probe"
  elif ! openssl_hybrid; then
    check exposure.tls.keycloak-hop skip "the local openssl cannot offer X25519MLKEM768: $(openssl version 2>&1)"
  else
    r=$(hop_check "${ihost}")
    check exposure.tls.keycloak-hop "$([[ "${r}" == "connected=yes protocol=TLSv1.3 group=X25519MLKEM768 "* ]]; echo $?)" "issuer=${ihost}: ${r}"
  fi
  # The sign-in broker hops. The shared broker exception applies only on a
  # qualification target (CICD-UPQ-09.02, -09.03).
  local h out="" ok=0 exception=no
  [[ "${UPGRADE_TEST_DRIVER}" == generic ]] && exception=yes
  if [[ -z "${UPGRADE_TEST_BROKER_HOSTS}" ]]; then
    check exposure.tls.broker-hops skip "no sign-in broker on this target (UPGRADE_TEST_BROKER_HOSTS is empty)"
  elif ! openssl_hybrid; then
    check exposure.tls.broker-hops skip "the local openssl cannot offer X25519MLKEM768: $(openssl version 2>&1)"
  else
    for h in ${UPGRADE_TEST_BROKER_HOSTS}; do
      r=$(hop_check "${h}")
      case "${r}" in
        "connected=yes protocol=TLSv1.3 group=X25519MLKEM768 "*) out+="${h}: ${r}; " ;;
        "connected=yes protocol=TLSv1.3 group=X25519 "*)
          if [[ "${exception}" == yes ]]; then out+="${h}: ${r} (approved shared broker exception, OSG-SVCX-15); "
          else out+="${h}: ${r} (classical; recorded as information); "; fi ;;
        *) ok=1; out+="${h}: ${r}; " ;;
      esac
    done
    check exposure.tls.broker-hops "${ok}" "${out%; }"
  fi
}

# --------------------------------------------------------------- signin

token_claims() { # token_claims <token>: the payload of a JWT as JSON
  python3 -c 'import base64,json,sys
p=sys.argv[1].split(".")[1]; p+="="*(-len(p)%4)
c=json.loads(base64.urlsafe_b64decode(p))
print(json.dumps({k:c.get(k) for k in ("sub","name","email","email_verified","preferred_username")}))' "$1" 2>/dev/null
}

# rbac_check <check id> <user> <password> <expected HTTP codes regex>
# <stored: yes|no> [<role to grant first>]: a policy change on service web of
# s-web as that user.
rbac_check() {
  local id=$1 user=$2 pw=$3 want=$4 stored=$5 role=${6:-} before after
  if [[ -z "${user}" || -z "${pw}" ]]; then
    check "${id}" skip "no test user for this role: set the matching UPGRADE_TEST_*_USER and _PASSWORD (CICD-UPQ-10)"
    return 0
  fi
  if [[ -n "${role}" ]]; then
    grant_role "${GW_MAIN}" "${user}" "${role}"
    [[ "${API_CODE}" =~ ^(201|409)$ ]] || { check "${id}" skip "cannot bind ${user} as ${role}: HTTP ${API_CODE} $(jq -r '.reason // empty' <<<"${API_BODY}" 2>/dev/null)"; return 0; }
  fi
  before=$(service_item "${GW_MAIN}" s-web | jq -r '.access // "none"')
  API_AS_USER=${user} API_AS_PASSWORD=${pw} set_access "${GW_MAIN}" s-web public
  local code=${API_CODE} reason
  reason=$(jq -r '.code // empty' <<<"${API_BODY}" 2>/dev/null)
  if [[ "${stored}" == yes ]]; then
    wait_access "${GW_MAIN}" s-web public 120
    after=$(service_item "${GW_MAIN}" s-web | jq -r '.access // "none"')
    check "${id}" "$([[ "${code}" =~ ^(${want})$ && "${after}" == public ]]; echo $?)" "HTTP ${code} ${reason} access ${before} -> ${after}"
  else
    sleep 3
    after=$(service_item "${GW_MAIN}" s-web | jq -r '.access // "none"')
    check "${id}" "$([[ "${code}" =~ ^(${want})$ && "${after}" == "${before}" ]]; echo $?)" "HTTP ${code} ${reason} access ${before} -> ${after}"
  fi
}

cmd_signin() {
  load_env
  local url marker r hdr claims ids tok
  url=$(service_url s-web)
  marker=$(run_marker s-web)
  local all=(exposure.signin.return-to-service exposure.signin.cookies exposure.signin.identity-headers
    exposure.signin.spoofed-stripped exposure.signin.rbac-viewer exposure.signin.rbac-platform-admin
    exposure.signin.rbac-no-binding exposure.signin.rbac-gateway-admin exposure.signin.public-anonymous
    exposure.signin.public-no-identity exposure.signin.restore-protection)
  if [[ -z "${url}" ]]; then check_skip_all "no service URL for s-web" "${all[@]}"; return 0; fi
  # Make sure service A requires sign-in before the run starts.
  set_access "${GW_MAIN}" s-web authenticated
  wait_access "${GW_MAIN}" s-web authenticated 120
  r=$(session "${url%/}/marker.txt?up=return" "${marker}" signin)
  case "${r}" in
    unreachable:*|signin:*)
      check_skip_all "sign-in through the application path failed: ${r}" exposure.signin.return-to-service \
        exposure.signin.cookies exposure.signin.identity-headers exposure.signin.spoofed-stripped ;;
    *)
      check exposure.signin.return-to-service "$([[ "${r}" == "status=200 marker=found"* && "${r}" == *" final=same "* ]]; echo $?)" "${r/ body=* final=/ final=}"
      # Every cookie of the service host: __Host-, Secure, HttpOnly, Path=/, no Domain.
      local cookies bad
      cookies=$(grep -oE 'cookie=[^ ]+ secure=[yn] httponly=[yn] path=[^ ]+ domain=[a-z]+' <<<"${r}")
      bad=$(grep -vE '^cookie=__Host-[^ ]+ secure=y httponly=y path=/ domain=unset$' <<<"${cookies}" | paste -sd';' -)
      check exposure.signin.cookies "$([[ -n "${cookies}" && -z "${bad}" ]]; echo $?)" \
        "$(paste -sd';' - <<<"${cookies:-cookie=none}")${bad:+; not compliant: ${bad}}"
      tok=$(token)
      claims=$(token_claims "${tok}")
      hdr=$(headers_of "$(app_probe get "${url%/}/headers" "${marker}" "$(jar signin)")")
      ids=$(jq -c '{id:(.headers["x-hypershell-user-id"]//[])[0],name:(.headers["x-hypershell-name"]//[])[0],email:(.headers["x-hypershell-email"]//[])[0]}' <<<"${hdr:-{\}}" 2>/dev/null)
      check exposure.signin.identity-headers "$(jq -e -n --argjson c "${claims:-{\}}" --argjson h "${ids:-{\}}" \
        '$c.sub != null and $h.id == $c.sub and ($c.name == null or $h.name == $c.name)
         and (if $c.email_verified == true then $h.email == $c.email else $h.email == null end)' >/dev/null 2>&1; echo $?)" \
        "workload=${ids:-no headers} token sub=$(jq -r '.sub // "-"' <<<"${claims:-{\}}") name=$(jq -r '.name // "-"' <<<"${claims:-{\}}") email_verified=$(jq -r '.email_verified // "-"' <<<"${claims:-{\}}")"
      # Spoofed identity headers, credentials and a platform cookie with the session.
      local sp bearer spj
      sp=$(app_probe get "${url%/}/headers" "${marker}" "$(jar signin)" \
        "X-HyperShell-User-ID: spoofed-user" "X-HyperShell-Name: Spoofed Name" "X-HyperShell-Email: spoofed@example.invalid" \
        "Proxy-Authorization: Basic c3Bvb2Y6c3Bvb2Y=" "X-Forwarded-Access-Token: spoofed" "X-Auth-Request-Access-Token: spoofed" \
        "X-Forwarded-User: spoofed" "X-Forwarded-Email: spoofed@example.invalid" "Cookie+: hypershell_session=spoofed")
      spj=$(headers_of "${sp}")
      bearer=$(app_probe get "${url%/}/headers" "${marker}" "$(jar signin)" "Authorization: Bearer spoofed-token")
      check exposure.signin.spoofed-stripped "$([[ "${sp}" == "status=200 marker=found"* ]] && jq -e --arg sub "$(jq -r '.sub // empty' <<<"${claims:-{\}}")" '
        (.headers["x-hypershell-user-id"] // []) == [$sub]
        and ((.headers["x-hypershell-name"] // []) | index("Spoofed Name") | not)
        and ((.headers["x-hypershell-email"] // []) | index("spoofed@example.invalid") | not)
        and (.headers | has("authorization") | not) and (.headers | has("proxy-authorization") | not)
        and (.headers | has("cookie") | not) and (.headers | has("x-forwarded-access-token") | not)
        and (.headers | has("x-auth-request-access-token") | not) and (.headers | has("x-forwarded-user") | not)
        and (.headers | has("x-forwarded-email") | not)' <<<"${spj:-{\}}" >/dev/null 2>&1 \
        && [[ "${bearer}" =~ ^status=40[13] || ( "${bearer}" == status=200* && "$(headers_of "${bearer}")" != *'"authorization"'* ) ]]; echo $?)" \
        "with session: ${sp%% body=*} workload-headers=$(jq -r '.headers | keys | join(",")' <<<"${spj:-{\}}" 2>/dev/null); with a caller bearer token: ${bearer%% body=*}" ;;
  esac
  # Access management (SEC-RBAC-40, SEC-RBAC-40.01).
  rbac_check exposure.signin.rbac-viewer "${UPGRADE_TEST_VIEWER_USER}" "${UPGRADE_TEST_VIEWER_PASSWORD}" 403 no user
  rbac_check exposure.signin.rbac-platform-admin "${UPGRADE_TEST_PLATFORM_ADMIN_USER}" "${UPGRADE_TEST_PLATFORM_ADMIN_PASSWORD}" 403 no
  rbac_check exposure.signin.rbac-no-binding "${UPGRADE_TEST_NO_BINDING_USER}" "${UPGRADE_TEST_NO_BINDING_PASSWORD}" 404 no
  rbac_check exposure.signin.rbac-gateway-admin "${UPGRADE_TEST_GATEWAY_ADMIN_USER}" "${UPGRADE_TEST_GATEWAY_ADMIN_PASSWORD}" 202 yes admin
  # Public mode: made public by the owner when no gateway admin user is set.
  [[ "$(service_item "${GW_MAIN}" s-web | jq -r '.access')" == public ]] || { set_access "${GW_MAIN}" s-web public; wait_access "${GW_MAIN}" s-web public 120; }
  local pub pubh
  pub=""
  for _ in $(seq 1 24); do
    pub=$(app_probe get "${url%/}/marker.txt" "${marker}")
    [[ "${pub}" == "status=200 marker=found"* ]] && break
    sleep 5
  done
  check exposure.signin.public-anonymous "$([[ "${pub}" == "status=200 marker=found"* ]]; echo $?)" "access=$(service_item "${GW_MAIN}" s-web | jq -r '.access') ${pub%% body=*}"
  pubh=$(app_probe get "${url%/}/headers" "${marker}" - "X-HyperShell-User-ID: spoofed-user" "X-HyperShell-Name: Spoofed Name" "X-HyperShell-Email: spoofed@example.invalid")
  check exposure.signin.public-no-identity "$([[ "${pubh}" == "status=200 marker=found"* ]] && jq -e '[.headers | keys[] | select(startswith("x-hypershell-"))] | length == 0' <<<"$(headers_of "${pubh}")" >/dev/null 2>&1; echo $?)" \
    "${pubh%% body=*} workload-headers=$(headers_of "${pubh}" | jq -r '.headers | keys | join(",")' 2>/dev/null)"
  set_access "${GW_MAIN}" s-web authenticated
  local code=${API_CODE} back=""
  wait_access "${GW_MAIN}" s-web authenticated 120
  for _ in $(seq 1 24); do
    back=$(app_probe anonymous "${url%/}/marker.txt")
    [[ "${back}" == *" signin=yes"* ]] && break
    sleep 5
  done
  check exposure.signin.restore-protection "$([[ "${back}" =~ ^status=30[1278] && "${back}" == *" signin=yes"* ]]; echo $?)" "PATCH HTTP ${code}; ${back}"
  rm -f "$(jar signin)"
}

# ------------------------------------------------------------ lifecycle

active_services() { printf '%s\n' "${GW_MAIN} s-web" "${GW_MAIN} s-new" "${GW_FRESH} s-fresh"; }

cmd_lifecycle() {
  load_env
  local gw sb url before after out ok unobserved
  # Controller restart shorter than the lease.
  before=$(for gw in "${GW_MAIN}" "${GW_FRESH}"; do services_json "${gw}" | jq -r '.items[]? | "\(.sandbox) \(.host) \(.access)"'; done | sort)
  kubectl -n "${HYPERSHELL_NAMESPACE}" rollout restart deploy/hypershell-controller >&2
  kubectl -n "${HYPERSHELL_NAMESPACE}" rollout status deploy/hypershell-controller --timeout=300s >&2
  ok=0 out="" unobserved=""
  while read -r gw sb; do
    url=$(service_url "${sb}")
    if [[ -z "${url}" ]]; then
      unobserved+="${sb} has no service URL; "
      continue
    fi
    local s=""
    s=$(served "${url}" "$(run_marker "${sb}")" 24) || {
      if [[ "${s}" == status=* ]]; then ok=1; else unobserved+="${sb}: ${s}; "; fi
    }
    out+="${sb}: ${s}; "
  done < <(active_services)
  after=$(for gw in "${GW_MAIN}" "${GW_FRESH}"; do services_json "${gw}" | jq -r '.items[]? | "\(.sandbox) \(.host) \(.access)"'; done | sort)
  [[ -n "${before}" && "${before}" == "${after}" ]] || ok=1
  out+="hosts and access $([[ "${before}" == "${after}" ]] && echo unchanged || echo "changed: $(diff <(echo "${before}") <(echo "${after}") | grep '^[<>]' | paste -sd' ' -)")"
  if [[ "${ok}" == 0 && -n "${unobserved}" ]]; then
    check exposure.lifecycle.controller-restart skip "${out}; not observed: ${unobserved%; }"
  else
    check exposure.lifecycle.controller-restart "${ok}" "${out}"
  fi

  # Expiry: the controller is stopped past the lease of service A.
  url=$(service_url s-web)
  local exp now deadline den back="" pos
  exp=$(service_item "${GW_MAIN}" s-web | jq -r '.expires_unix // empty')
  if [[ -z "${url}" || -z "${exp}" ]]; then
    check exposure.lifecycle.expiry skip "service A has no URL or no lease expiry (expires_unix) in the inventory"
  elif ! pos=$(served "${url}" "$(run_marker s-web)" 12); then
    check exposure.lifecycle.expiry skip "service A did not serve the run-unique value before the controller stopped, so a denial proves nothing: ${pos}"
  else
    kubectl -n "${HYPERSHELL_NAMESPACE}" scale deploy/hypershell-controller --replicas=0 >&2
    kubectl -n "${HYPERSHELL_NAMESPACE}" wait --for=delete pod -l app=hypershell-controller --timeout=120s >/dev/null 2>&1
    now=$(date +%s)
    deadline=$((exp + UPGRADE_TEST_LEASE_GRACE_SECONDS))
    (( deadline > now )) || deadline=$((now + UPGRADE_TEST_LEASE_GRACE_SECONDS))
    den=$(denied_within "${url}" "${deadline}" "$(run_marker s-web)")
    kubectl -n "${HYPERSHELL_NAMESPACE}" scale deploy/hypershell-controller --replicas=1 >&2
    kubectl -n "${HYPERSHELL_NAMESPACE}" rollout status deploy/hypershell-controller --timeout=300s >&2
    for _ in $(seq 1 36); do
      back=$(app_probe signin "${url%/}/marker.txt" "$(run_marker s-web)")
      [[ "${back}" == "status=200 marker=found"* ]] && break
      sleep 5
    done
    ok=$([[ "${den}" == denied=yes* && "${back}" == "status=200 marker=found"* ]]; echo $?)
    [[ "${den}" == denied=unobserved* ]] && ok=skip
    check exposure.lifecycle.expiry "${ok}" \
      "served before (${pos}); lease ends $(date -u -d "@${exp}" +%H:%M:%SZ 2>/dev/null || echo "${exp}"), grace ${UPGRADE_TEST_LEASE_GRACE_SECONDS}s: ${den}; after the controller returned: ${back%% body=*}"
  fi

  # Service B: public, deleted, exposed again (no stale grant); deleted again
  # (withdrawal); exposed again, then its sandbox is deleted (deletion).
  local OSH_GW=${GW_MAIN} burl nurl anon
  burl=$(service_url s-new)
  if [[ -z "${burl}" ]]; then
    check_skip_all "service B has no URL: the active exposure probe did not expose it" \
      exposure.lifecycle.no-stale-grant exposure.lifecycle.withdrawal exposure.lifecycle.deletion
  else
    set_access "${GW_MAIN}" s-new public
    wait_access "${GW_MAIN}" s-new public 120
    osh "${GW_MAIN}" service delete s-new "${ROUTE_SERVICE}" 2>&1 | quiet | tail -1 >&2
    for _ in $(seq 1 24); do [[ -z "$(service_item "${GW_MAIN}" s-new)" ]] && break; sleep 5; done
    route_start s-new
    nurl=$(osh "${GW_MAIN}" service expose s-new "${ROUTE_PORT}" "${ROUTE_SERVICE}" 2>&1 | quiet | grep -oE 'https://[^[:space:]"]+' | tail -1)
    anon=""
    for _ in $(seq 1 40); do
      anon=$(app_probe anonymous "${nurl%/}/marker.txt")
      [[ "${anon}" =~ status=30[1278] || "${anon}" == status=200* ]] && break
      sleep 5
    done
    check exposure.lifecycle.no-stale-grant "$([[ -n "${nurl}" && "${anon}" =~ ^status=30[1278] && "${anon}" == *" signin=yes"* ]]; echo $?)" \
      "re-exposed url=${nurl:-none} access=$(service_item "${GW_MAIN}" s-new | jq -r '.access // "none"'): ${anon}"
    [[ -n "${nurl}" ]] && burl=${nurl}
    pos=$(served "${burl}" "$(run_marker s-new)" 24)
    osh "${GW_MAIN}" service delete s-new "${ROUTE_SERVICE}" 2>&1 | quiet | tail -1 >&2
    den=$(denied_within "${burl}" $(( $(date +%s) + 60 + UPGRADE_TEST_LEASE_GRACE_SECONDS )) "$(run_marker s-new)")
    denial_check exposure.lifecycle.withdrawal "${pos}" "${den}" "service delete"
    nurl=$(osh "${GW_MAIN}" service expose s-new "${ROUTE_PORT}" "${ROUTE_SERVICE}" 2>&1 | quiet | grep -oE 'https://[^[:space:]"]+' | tail -1)
    pos=""
    [[ -n "${nurl}" ]] && pos=$(served "${nurl}" "$(run_marker s-new)" 40)
    osh "${GW_MAIN}" sandbox delete s-new 2>&1 | quiet | tail -1 >&2
    printf '%s\n' s-new >> "${UPGRADE_TEST_DIR}/deleted-sandboxes"
    if [[ -z "${nurl}" ]]; then
      check exposure.lifecycle.deletion skip "exposing service B again returned no URL: nothing to observe after the sandbox delete"
    else
      den=$(denied_within "${nurl}" $(( $(date +%s) + 60 + UPGRADE_TEST_LEASE_GRACE_SECONDS )) "$(run_marker s-new)")
      denial_check exposure.lifecycle.deletion "${pos}" "${den}" "sandbox delete, url=${nurl}"
    fi
  fi

  # Cross-gateway isolation between the main and the fresh gateway.
  local curl_ fresh_url fresh_name cs
  url=$(service_url s-web)
  fresh_url=$(service_url s-fresh)
  if [[ -z "${url}" || -z "${fresh_url}" ]]; then
    check_skip_all "service A or C has no URL" exposure.lifecycle.cross-gateway-session exposure.lifecycle.distinct-hosts
  else
    session "${url%/}/marker.txt" "$(run_marker s-web)" cross >/dev/null
    fresh_name="__Host-hs-$(gwfield "${GW_FRESH}" .namespace)"
    cs=$(app_probe replay "${url%/}/marker.txt" "$(jar cross)" "${fresh_url%/}/marker.txt" "$(run_marker s-fresh)" "${fresh_name}")
    if [[ "${cs}" != status=* ]]; then
      check exposure.lifecycle.cross-gateway-session skip "session of ${GW_MAIN} on ${GW_FRESH}'s host could not be observed: ${cs}"
    else
      check exposure.lifecycle.cross-gateway-session "$([[ "${cs}" == *"signin=yes"* || "${cs}" =~ status=40[13] ]] && [[ "${cs}" != *"marker=found"* ]]; echo $?)" \
        "session of ${GW_MAIN} on ${GW_FRESH}'s host: ${cs}"
    fi
    rm -f "$(jar cross)"
    local a c
    a=$(app_probe signin "${url%/}/marker.txt" "$(run_marker s-web)")
    c=$(app_probe signin "${fresh_url%/}/marker.txt" "$(run_marker s-fresh)")
    if [[ "${a}" != status=* || "${c}" != status=* ]]; then
      check exposure.lifecycle.distinct-hosts skip "a service could not be fetched: ${GW_MAIN} -> ${a%% body=*}; ${GW_FRESH} -> ${c%% body=*}"
    else
      check exposure.lifecycle.distinct-hosts "$([[ "$(url_host "${url}")" != "$(url_host "${fresh_url}")" && "${a}" == "status=200 marker=found"* && "${c}" == "status=200 marker=found"* \
        && "${a}" != *"$(run_marker s-fresh)"* && "${c}" != *"$(run_marker s-web)"* ]]; echo $?)" \
        "service ${ROUTE_SERVICE}: ${GW_MAIN} $(url_host "${url}") -> ${a%% body=*}; ${GW_FRESH} $(url_host "${fresh_url}") -> ${c%% body=*}"
    fi
  fi
  # A pod in the main gateway's namespace against the fresh gateway's
  # supervisor listener and OAuth2 Proxy (OSG-SVCX-09.01).
  local fns pod ip proxy res
  fns=$(gwfield "${GW_FRESH}" .namespace)
  pod=$(supervisor_pod "${GW_FRESH}" s-fresh)
  ip=$(kubectl -n "${fns}-default" get pod "${pod:-none}" -o jsonpath='{.status.podIP}' 2>/dev/null)
  proxy=$(kubectl -n "${fns}" get svc hypershell-service-auth -o jsonpath='{.spec.clusterIP}' 2>/dev/null)
  if [[ -z "${ip}" || -z "${proxy}" ]]; then
    check exposure.lifecycle.cross-gateway-network skip "the fresh gateway has no ready supervisor pod or no OAuth2 Proxy Service"
  else
    curl_='c() { curl -sk -m 8 -o /dev/null -w "%{http_code}" "https://$1/" >/dev/null 2>&1; echo $?; }'
    res=$(in_ns_pod "$(gwfield "${GW_MAIN}" .namespace)" "${curl_}; echo supervisor=\$(c ${ip}:9443) proxy=\$(c ${proxy}:4443)")
    check exposure.lifecycle.cross-gateway-network "$([[ "${res}" =~ supervisor=(7|28)\ proxy=(7|28) ]]; echo $?)" \
      "curl exit codes from ${GW_MAIN}'s namespace (7 refused, 28 dropped): $(tail -1 <<<"${res}")"
  fi
}

# ------------------------------------------------------------ reconcile

restart_controller() {
  kubectl -n "${HYPERSHELL_NAMESPACE}" rollout restart deploy/hypershell-controller >&2
  kubectl -n "${HYPERSHELL_NAMESPACE}" rollout status deploy/hypershell-controller --timeout=300s >&2
}

reapply() { # reapply <gateway>: a forced reapply with a #token, then wait
  local gen
  [[ -n "$(gwjson "$1")" ]] || return 0
  gen=$(gwfield "$1" .generation)
  set_target "$1" "${NEW_BUNDLE}#reapply-$(date +%s)"
  wait_gw "$1" ".generation > ${gen} and .observed_generation==.generation and .phase==\"Running\"" 600
}

# cmd_reconcile: forced reapply and controller restart on the candidate stack
# for L1, L2 and the opt-out fixture; then re-enable the opt-out fixture and
# cut over L1 (CICD-UPQ-07, CICD-UPQT-01, -02).
cmd_reconcile() {
  load_env
  local skip line off ev
  skip=$(legacy_skip_reason)
  reapply "${GW_OPTOUT}"
  [[ -z "${skip}" ]] && { reapply "${GW_L1}"; reapply "${GW_L2}"; }
  restart_controller
  sleep 30
  optout_state exposure.optout.reapply-restart
  if [[ -n "${skip}" ]]; then
    check_skip_all "${skip}" exposure.legacy.l1.reapply-restart exposure.legacy.l2.after exposure.legacy.l1.cutover \
      exposure.legacy.l1.cutover-reapply-restart
  else
    line=$(legacy_state "${GW_L1}" s-legacy)
    check exposure.legacy.l1.reapply-restart "$(sed -nE 's/^ok=([01]).*/\1/p' <<<"${line}")" "after reapply and controller restart: ${line#ok=? }"
    off=$(cutover_off "${GW_L2}" s-legacy)
    check_summary exposure.legacy.l2.after "$(active_summary "${GW_L2}" s-legacy "$(legacy_app_url "${GW_L2}" s-legacy)")" \
      "$(sed -nE 's/^ok=([01]).*/\1/p' <<<"${off}")" "through the upgrade, a reapply and a controller restart: ${off#ok=? }"
  fi
  # Re-enable the opt-out fixture: sign-in required, public grant not restored.
  local url anon item
  if [[ -z "$(gwjson "${GW_OPTOUT}")" ]]; then
    check_skip_all "the opt-out fixture does not exist" exposure.optout.reenable-signin exposure.optout.grant-not-restored
  else
    set_discovery "${GW_OPTOUT}" true
    local code=${API_CODE}
    wait_gw "${GW_OPTOUT}" '.service_exposure_state=="enabled"' 300
    url=""
    for _ in $(seq 1 40); do
      item=$(service_item "${GW_OPTOUT}" s-opt)
      url=$(jq -r '.host // empty' <<<"${item}")
      [[ -n "${url}" ]] && break
      sleep 5
    done
    [[ -n "${url}" ]] && url="https://${url}/"
    anon=""
    for _ in $(seq 1 40); do
      [[ -n "${url}" ]] || break
      anon=$(app_probe anonymous "${url%/}/marker.txt")
      [[ "${anon}" =~ status=30[1278] || "${anon}" == status=200* ]] && break
      sleep 5
    done
    if [[ "${anon}" == unreachable:* ]]; then
      check_skip_all "application ingress unavailable: ${anon#unreachable: }" exposure.optout.reenable-signin exposure.optout.grant-not-restored
    else
      check exposure.optout.reenable-signin "$([[ "${anon}" =~ ^status=30[1278] && "${anon}" == *" signin=yes"* ]]; echo $?)" \
        "PATCH service_discovery_enabled=true HTTP ${code}; url=${url:-none}: ${anon:-no answer}"
      check exposure.optout.grant-not-restored "$([[ -n "${item}" && "$(jq -r '.access' <<<"${item}")" == authenticated && "${anon}" != status=200* ]]; echo $?)" \
        "access=$(jq -r '.access // "none"' <<<"${item:-{\}}") anonymous=${anon:-no answer}"
    fi
  fi
  # L1 cutover on the candidate stack, then reapply and restart.
  if [[ -z "${skip}" ]]; then
    ev=$(cutover "${GW_L1}")
    off=$(cutover_off "${GW_L1}" s-legacy)
    check_summary exposure.legacy.l1.cutover "$(active_summary "${GW_L1}" s-legacy "$(legacy_app_url "${GW_L1}" s-legacy)")" \
      "$(sed -nE 's/^ok=([01]).*/\1/p' <<<"${off}")" "${ev}; ${off#ok=? }"
    reapply "${GW_L1}"
    restart_controller
    sleep 30
    off=$(cutover_off "${GW_L1}" s-legacy)
    check exposure.legacy.l1.cutover-reapply-restart "$(sed -nE 's/^ok=([01]).*/\1/p' <<<"${off}")" "after reapply and controller restart: ${off#ok=? }"
  fi
}

# ------------------------------------------------------------- inactive

cmd_inactive() {
  load_env
  local orig
  if ! inactive_ready; then
    check_skip_all "$(inactive_reason)" exposure.inactive.blank exposure.inactive.nonmatching exposure.inactive.fresh-no-legacy-url
    return 0
  fi
  local reason
  reason=$(shared_reason "changing the cluster allowlist")
  if [[ -n "${reason}" ]]; then
    check_skip_all "${reason}" exposure.inactive.blank exposure.inactive.nonmatching exposure.inactive.fresh-no-legacy-url
    return 0
  fi
  orig=$(exposure_ids_env) || {
    check_skip_all "the cluster allowlist of the API server cannot be read or restored" \
      exposure.inactive.blank exposure.inactive.nonmatching exposure.inactive.fresh-no-legacy-url
    return 0
  }
  # A phase that stops part way still puts the allowlist back.
  local prev_trap
  prev_trap=$(trap -p EXIT)
  # shellcheck disable=SC2064
  trap "restore_exposure_ids $(printf '%q' "${orig}")" EXIT
  local before
  before=$(cat "${UPGRADE_TEST_DIR}/inactive-routing-before" 2>/dev/null)
  # Each variant: a user exposes a service, then nothing may appear.
  exposure_ids_env " "
  OSH_GW=${GW_INACTIVE} osh "${GW_INACTIVE}" service expose s-in "${ROUTE_PORT}" blank 2>&1 | quiet | tail -1 >&2
  sleep 20
  inactive_off exposure.inactive.blank "${GW_INACTIVE}" "${before}"
  exposure_ids_env "up-nonmatching-$(cat "${run_identity_file}" 2>/dev/null)"
  OSH_GW=${GW_INACTIVE} osh "${GW_INACTIVE}" service expose s-in "${ROUTE_PORT}" nomatch 2>&1 | quiet | tail -1 >&2
  sleep 20
  inactive_off exposure.inactive.nonmatching "${GW_INACTIVE}" "${before}"
  # A fresh managed gateway while the cluster is not permitted.
  local gw=${GW_INACTIVE_FRESH} OSH_GW=${GW_INACTIVE_FRESH} ns lines item probe
  if [[ -z "$(gwjson "${gw}")" ]]; then
    api POST /gateways -d "$(jq -n --arg n "${gw}" --arg p "${UPGRADE_TEST_INACTIVE_PLACEMENT}" '{name:$n,placement:{selector:[$p]}}')" \
      | jq -c '{name,namespace,reason}' >&2
  fi
  if wait_gw "${gw}" '.phase=="Running" and .observed_generation==.generation' 600; then
    record_fixture_clusters "${gw}"
    make_sandbox s-infresh --from "${SANDBOX_IMAGE_B}"
    route_start s-infresh
    osh "${gw}" service expose s-infresh "${ROUTE_PORT}" "${ROUTE_SERVICE}" 2>&1 | quiet | tail -1 >&2
    ns=$(gwfield "${gw}" .namespace)
    lines=$(routing_lines "${ns}" "${UPGRADE_TEST_INACTIVE_CONTEXT}")
    item=$(api GET '/services?size=500' | jq -c --arg g "$(gwfield "${gw}" .id)" '[.items[]? | select(.gateway_id==$g)]')
    probe=$(route_probe_inactive s-infresh)
    check exposure.inactive.fresh-no-legacy-url "$([[ "${lines}" == *"= false"* && "${lines}" != *true* && "${item}" != *legacy_url* \
      && "${probe}" != *"$(run_marker s-infresh)"* ]]; echo $?)" \
      "routing=$(gwfield "${gw}" '.gateway_service_routing // "null"') toml=[${lines:-not rendered}] services=${item:-none} gateway-probe=[${probe:-no answer}]"
  else
    check exposure.inactive.fresh-no-legacy-url 1 "the gateway ${gw} did not become Running on the non-permitted cluster"
  fi
  if [[ -n "${prev_trap}" ]]; then eval "${prev_trap}"; else trap - EXIT; fi
  restore_exposure_ids "${orig}"
  wait_gw "${GW_MAIN}" '.service_exposure_state=="enabled"' 300 || log "WARNING: ${GW_MAIN} did not return to exposure enabled"
}

# route_probe_inactive <sandbox>: the gateway HTTP probe on the inactive cluster.
route_probe_inactive() {
  if [[ -n "${UPGRADE_TEST_INACTIVE_CONTEXT}" ]]; then
    # route_probe reads the gateway's Service with kubectl: on that cluster.
    ( kubectl() { command kubectl --context "${UPGRADE_TEST_INACTIVE_CONTEXT}" "$@"; }; OSH_GW=${GW_INACTIVE_FRESH}; route_probe "$1" | head -1 )
  else
    route_probe "$1" | head -1
  fi
}

# ----------------------------------------------------------- supervisor

cmd_supervisor() {
  load_env
  local orig cid entry r same ns dig0 dig1 url s
  # Stability: every sandbox pod from before the upgrade kept its UID and
  # images, except sandboxes the run deleted or restarted on purpose.
  local skip_re
  skip_re=$(sort -u "${UPGRADE_TEST_DIR}/deleted-sandboxes" "${UPGRADE_TEST_DIR}/restarted-sandboxes" 2>/dev/null | paste -sd'|' -)
  if [[ ! -f "${UPGRADE_TEST_DIR}/snap-before/pods.tsv" ]]; then
    check exposure.supervisor.stability skip "no before snapshot"
  else
    local now changed=""
    now=$(for n in $(env_namespaces all); do kubectl -n "${n}" get pods -o json 2>/dev/null | jq -r '.items[]
      | [.metadata.namespace,.metadata.name,.metadata.uid,"-",([.spec.containers[].image]|join(","))] | @tsv'; done | sort)
    changed=$(awk -F'\t' '$1 ~ /-default$/ {print $1 "\t" $2 "\t" $3 "\t" $5}' "${UPGRADE_TEST_DIR}/snap-before/pods.tsv" \
      | { if [[ -n "${skip_re}" ]]; then grep -vE $'\t'"(${skip_re})(-[^-]+)*"$'\t'; else cat; fi; } \
      | while IFS=$'\t' read -r pns pname puid pimg; do
          grep -qF -- "${pns}"$'\t'"${pname}"$'\t'"${puid}"$'\t-\t'"${pimg}" <<<"${now}" || echo "${pns}/${pname}"
        done | paste -sd, -)
    check exposure.supervisor.stability "$([[ -z "${changed}" ]]; echo $?)" \
      "$(awk -F'\t' '$1 ~ /-default$/' "${UPGRADE_TEST_DIR}/snap-before/pods.tsv" | wc -l | tr -d ' ') sandbox pods from before the upgrade${changed:+; changed: ${changed}}${skip_re:+; excluded on purpose: ${skip_re//|/,}}"
  fi
  if ! inactive_ready; then
    check_skip_all "$(inactive_reason); the restart cases use that fixture once its cluster is permitted (CICD-UPQ-05, -11)" \
      exposure.supervisor.same-image-restart exposure.supervisor.unverifiable-blocked
    return 0
  fi
  local reason
  reason=$(shared_reason "permitting the inactive fixture's cluster")
  if [[ -n "${reason}" ]]; then
    check_skip_all "${reason}" exposure.supervisor.same-image-restart exposure.supervisor.unverifiable-blocked
    return 0
  fi
  # Permit the inactive fixture's cluster, then turn exposure on there.
  orig=$(exposure_ids_env) || {
    check_skip_all "the cluster allowlist of the API server cannot be read or restored" \
      exposure.supervisor.same-image-restart exposure.supervisor.unverifiable-blocked
    return 0
  }
  local prev_trap
  prev_trap=$(trap -p EXIT)
  # shellcheck disable=SC2064
  trap "restore_exposure_ids $(printf '%q' "${orig}")" EXIT
  cid=$(gwfield "${GW_INACTIVE}" '.cluster_id // empty')
  if [[ "${orig}" == "<unset>" || -z "${orig// /}" ]]; then exposure_ids_env "${cid}"; else exposure_ids_env "${orig},${cid}"; fi
  set_discovery "${GW_INACTIVE}" true
  wait_gw "${GW_INACTIVE}" '.service_exposure_state=="enabled"' 300
  for _ in $(seq 1 40); do
    [[ "$(services_json "${GW_INACTIVE}" | jq -r '.missing_listeners_total // 0')" -gt 0 ]] && break
    sleep 5
  done
  local listed
  listed=$(services_json "${GW_INACTIVE}" | jq -c '[.missing_listeners[]? | {sandbox,restart_allowed,reason}]')
  ns=$(gwfield "${GW_INACTIVE}" .namespace)
  # Same-image restart: a listed sandbox with restart allowed.
  same=$(jq -r '[.[] | select(.restart_allowed==true) | .sandbox][0] // empty' <<<"${listed:-[]}")
  if [[ -z "${same}" ]]; then
    check exposure.supervisor.same-image-restart skip "no sandbox of ${GW_INACTIVE} is listed with restart allowed: missing_listeners=${listed:-none}"
  else
    dig0=$(kubectl --context "${UPGRADE_TEST_INACTIVE_CONTEXT:-$(kubectl config current-context)}" -n "${ns}-default" get pods -o json 2>/dev/null \
      | jq -r --arg sb "${same}" '[.items[] | select(.metadata.name|startswith($sb)) | .status.containerStatuses[]?.imageID] | sort | join(",")')
    r=$(restart_sandbox "${GW_INACTIVE}" "${same}")
    dig1=$(kubectl --context "${UPGRADE_TEST_INACTIVE_CONTEXT:-$(kubectl config current-context)}" -n "${ns}-default" get pods -o json 2>/dev/null \
      | jq -r --arg sb "${same}" '[.items[] | select(.metadata.name|startswith($sb)) | .status.containerStatuses[]?.imageID] | sort | join(",")')
    url=$(service_item "${GW_INACTIVE}" "${same}" | jq -r '.host // empty')
    s=""
    [[ -n "${url}" ]] && for _ in $(seq 1 24); do
      s=$(app_probe signin "https://${url}/marker.txt" "$(run_marker "${same}")")
      [[ "${s}" == "status=200 marker=found"* ]] && break
      sleep 5
    done
    check exposure.supervisor.same-image-restart "$([[ "${r}" == "HTTP 202 "*"restart_state=ready"* && -n "${dig0}" && "${dig0}" == "${dig1}" && "${s}" == "status=200 marker=found"* ]]; echo $?)" \
      "${same}: restart ${r%% entry=*}; digests $([[ "${dig0}" == "${dig1}" ]] && echo unchanged || echo "changed ${dig0} -> ${dig1}"); service: ${s%% body=*}"
  fi
  # Unverifiable supervisor image: listed as unsupported, the restart is refused.
  entry=$(jq -c '[.[] | select(.restart_allowed==false and .reason=="unsupported")][0] // empty' <<<"${listed:-[]}")
  if [[ -z "${entry}" ]]; then
    check exposure.supervisor.unverifiable-blocked skip "no sandbox of ${GW_INACTIVE} is listed with reason unsupported: missing_listeners=${listed:-none}"
  else
    local usb
    usb=$(jq -r .sandbox <<<"${entry}")
    r=$(restart_sandbox "${GW_INACTIVE}" "${usb}")
    api_call POST "/gateways/$(gwfield "${GW_INACTIVE}" .id)/services/restart" "$(jq -n --arg s "${usb}" '{sandbox:$s,version:"x",confirm:true}')"
    check exposure.supervisor.unverifiable-blocked "$([[ "${r}" == "HTTP 409 unsupported "* ]] && grep -qi 'compatible gateway' <<<"${API_BODY}"; echo $?)" \
      "${usb}: ${r%% entry=*}; guidance: $(jq -r '.reason // empty' <<<"${API_BODY}" 2>/dev/null)"
  fi
  if [[ -n "${prev_trap}" ]]; then eval "${prev_trap}"; else trap - EXIT; fi
  restore_exposure_ids "${orig}"
}

# ---------------------------------------------------------------- after

# exposure_after: the exposure fixtures after the candidate upgrade, called at
# the end of the after phase (CICD-UPQ-05, -07, CICD-UPQT-01).
exposure_after() {
  local n skip line
  for n in "${GW_OPTOUT}" "${GW_INACTIVE}" "${GW_L1}" "${GW_L2}"; do
    [[ -n "$(gwjson "${n}")" ]] || continue
    wait_gw "${n}" ".deployed_bundle==\"${NEW_BUNDLE}\" and .observed_generation==.generation and .phase==\"Running\"" 900 \
      || log "WARNING: ${n} did not reach the candidate bundle"
  done
  optout_state exposure.optout.after
  if inactive_ready; then
    # A service declared through the upgrade stays unexposed too.
    local OSH_GW=${GW_INACTIVE}
    osh "${GW_INACTIVE}" service expose s-in "${ROUTE_PORT}" after 2>&1 | quiet | tail -1 >&2
    sleep 20
  fi
  inactive_off exposure.inactive.after.off "${GW_INACTIVE}" "$(cat "${UPGRADE_TEST_DIR}/inactive-routing-before" 2>/dev/null)"
  skip=$(legacy_skip_reason)
  if [[ -n "${skip}" ]]; then
    check exposure.legacy.l1.after skip "${skip}"
  else
    line=$(legacy_state "${GW_L1}" s-legacy)
    check exposure.legacy.l1.after "$(sed -nE 's/^ok=([01]).*/\1/p' <<<"${line}")" "on the candidate stack: ${line#ok=? }"
  fi
}

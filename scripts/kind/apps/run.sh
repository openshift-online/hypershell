#!/usr/bin/env bash
# Run from the repo root. This script owns only its newly created Kind cluster.
set -euo pipefail
umask 077
lab=scripts/kind/apps
export KIND_EXPERIMENTAL_PROVIDER=docker
if kind get clusters | grep -qx hsapps; then
    echo "hsapps already exists. Leaving it untouched." >&2
    exit 1
fi
if [[ ${1:-} == --interactive ]]; then
    w="${XDG_RUNTIME_DIR:?}/hypershell-apps"
    mkdir -m 700 "$w"
else
    w=$(mktemp -d /tmp/hsapps.XXXXXX)
fi
relays=()
export KUBECONFIG="$w/config"
k=(kubectl --context=kind-hsapps --kubeconfig="$w/config")
started=false
pids=()
cleanup() {
    for pid in "${pids[@]}"; do kill "$pid" 2>/dev/null || true; done
    for relay in "${relays[@]}"; do docker rm -f "$relay" >/dev/null || true; done
    if "$started"; then kind delete cluster --name hsapps --kubeconfig "$w/config"; fi
    find "$w" -type f -exec shred -fu {} +
    find "$w" -depth -type d -empty -delete
}
trap cleanup EXIT
trap "exit 143" TERM
kind create cluster --name hsapps --kubeconfig "$w/config" --config "$lab/kind.yaml"
started=true
"${k[@]}" apply --server-side -f https://raw.githubusercontent.com/projectcalico/calico/v3.33.1/manifests/calico.yaml >/dev/null
"${k[@]}" apply -f https://github.com/kubernetes-sigs/agent-sandbox/releases/download/v0.5.6/sandbox.yaml
"${k[@]}" create ns apps
mkdir "$w/image" "$w/build"
(
    cd components/control-plane
    CGO_ENABLED=0 go build -o "$w/image/controller" ./cmd/hypershell-controller
    CGO_ENABLED=0 go build -o "$w/build/fixture" "../../$lab/fixture/main.go"
    go build -o "$w/probe" "../../$lab/probe/main.go"
)
chmod 755 "$w/image/controller" "$w/build/fixture"
printf 'FROM scratch\nCOPY controller /controller\nUSER 65532\nENTRYPOINT ["/controller"]\n' >"$w/image/Dockerfile"
printf 'FROM ubuntu:24.04\nCOPY fixture /usr/local/bin/fixture\n' >"$w/build/Dockerfile"
docker build -q -t hscontroller:kind-apps "$w/image"
docker build -q -t hsapps:kind-apps "$w/build"
# shellcheck source=OPENSHELL_VERSION
source OPENSHELL_VERSION
for img in "$OPENSHELL_GATEWAY_IMAGE:$OPENSHELL_TAG" "$OPENSHELL_SUPERVISOR_IMAGE:$OPENSHELL_TAG" \
    "$OPENSHELL_SANDBOX_RUNTIME_IMAGE:$OPENSHELL_TAG" "$OPENSHELL_CLI_IMAGE:$OPENSHELL_TAG" \
    envoyproxy/envoy:v1.37.4 quay.io/keycloak/keycloak:26.7.2 quay.io/oauth2-proxy/oauth2-proxy:v7.15.6; do
    docker image inspect "$img" >/dev/null 2>&1 || docker pull -q "$img"
    kind load docker-image --name hsapps "$img"
done
kind load docker-image --name hsapps hscontroller:kind-apps hsapps:kind-apps
container=$(docker create "$OPENSHELL_CLI_IMAGE:$OPENSHELL_TAG")
docker cp "$container":/usr/local/bin/openshell "$w/os"
docker rm "$container" >/dev/null
"${k[@]}" -n agent-sandbox-system rollout status deployment/agent-sandbox-controller --timeout=120s
"${k[@]}" -n kube-system rollout status daemonset/calico-node --timeout=120s
export XDG_CONFIG_HOME="$w/xdg" OPENSHELL_LOCAL_TLS_DIR="$w/no-package" XDG_STATE_HOME="$w/state"
issue() {
    openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -days 1 \
        -keyout "$w/$1.key" -out "$w/$1.crt" -subj "/CN=$1" -addext "subjectAltName=$2" \
        -addext basicConstraints=critical,CA:FALSE 2>/dev/null
}
issue edge 'DNS:*.apps.hypershell.localhost,DNS:sso.hypershell.localhost'
"${k[@]}" -n apps create secret tls edge --cert="$w/edge.crt" --key="$w/edge.key"
for g in blue green; do
    "${k[@]}" create namespace "$g"
    issue "$g" 'DNS:*.apps.hypershell.localhost'
    "${k[@]}" -n "$g" create secret tls openshell-app-tls --cert="$w/$g.crt" --key="$w/$g.key"
    args=()
    if [[ "$g" == blue ]]; then args+=(-f charts/openshell/ci/values-supervisor.yaml); fi
    helm install openshell charts/openshell --kubeconfig "$w/config" --kube-context kind-hsapps \
        -n "$g" -f "$lab/values.yaml" "${args[@]}" --set server.name="$g" --wait --timeout 120s
    d=$XDG_CONFIG_HOME/openshell/gateways/$g/mtls
    mkdir -p "$d"
    for f in tls.key tls.crt ca.crt; do
        "${k[@]}" -n "$g" get secret openshell-client-tls -o go-template="{{index .data \"$f\"}}" | base64 -d >"$d/$f"
    done
    bash "$lab/reader.sh" "$w" "$g"
    p=18081
    if [[ "$g" == green ]]; then p=18082; fi
    "${k[@]}" -n "$g" port-forward svc/openshell "$p:8080" >"$w/$g.port" 2>&1 &
    pids+=("$!")
    sleep 1
    kill -0 "$!"
    "$w/os" gateway add --local --name "$g" "https://localhost:$p"
done
"${k[@]}" -n apps create cm trust --from-file="$w/blue.crt" --from-file="$w/green.crt" --from-file="$w/edge.crt"
python3 -B "$lab/lab.py" "$w" hscontroller:kind-apps
"${k[@]}" apply -f "$lab/service.yaml"
"${k[@]}" -n apps rollout status deploy/ingress --timeout=120s
for g in blue green; do
    for attempt in {1..30}; do
        if timeout 100 "$w/os" -g "$g" sandbox create --name demo --from hsapps:kind-apps --detach -- /usr/local/bin/fixture "$g" >"$w/$g.create" 2>&1; then break; fi
        if ! grep -q "no shared supervisor" "$w/$g.create" || [[ $attempt == 30 ]]; then
            echo "Sandbox creation failed in $g" >&2
            exit 1
        fi
        sleep 3
    done
    "$w/os" -g "$g" service expose demo 8000 web
    "$w/os" -g "$g" service expose demo 9000 rpc --backend-http-version 2
    ip=$("${k[@]}" -n "$g" get pods -o json | jq -er '.items[]|select(.metadata.name|contains("supervisor"))|.status.podIP')
    "${k[@]}" run "negative-$g" --restart=Never --image=ubuntu:24.04 \
        --overrides='{"spec":{"securityContext":{"runAsNonRoot":true,"runAsUser":10001,"seccompProfile":{"type":"RuntimeDefault"}},"containers":[{"name":"probe","image":"ubuntu:24.04","command":["timeout","4","bash","-c","exec 3<>/dev/tcp/'"$ip"'/9443"],"securityContext":{"allowPrivilegeEscalation":false,"capabilities":{"drop":["ALL"]}}}]}}'
done
for g in blue green; do
    "${k[@]}" wait --for=jsonpath='{.status.containerStatuses[0].state.terminated.exitCode}'=124 "pod/negative-$g" --timeout=90s
done
python3 -Bu "$lab/check.py" "$w"
python3 -Bu "$lab/lifecycle.py" "$w"
if [[ ${1:-} == --interactive ]]; then
    node=$(docker inspect hsapps-control-plane --format '{{(index .NetworkSettings.Networks "kind").IPAddress}}')
    for mapping in 443:30443 8444:30444; do
        relay=$(docker run -d --network kind --user 65532 --cap-drop ALL --security-opt no-new-privileges --read-only \
            -p "127.0.0.1:${mapping%:*}:10443" alpine/socat:1.8.0.3 TCP-LISTEN:10443,reuseaddr,fork "TCP:$node:${mapping#*:}")
        relays+=("$relay")
    done
    touch "$w/ready"
    echo "Kind apps ready for interactive testing"
    sleep 21600 &
    pids+=("$!")
    wait "$!"
fi

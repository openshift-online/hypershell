#!/usr/bin/env bash
# Disposable Kind only. Never use an existing cluster, session or credential.
set -euo pipefail
umask 077
root=$(git rev-parse --show-toplevel)
src="$root/tests/e2e/codexservice"
dir=$(mktemp -d /tmp/hs-bearer.XXXXXXXX)
name="hs-bearer-$(openssl rand -hex 6)"
context="kind-$name"
ns=openshell-1529152915291529
workspace="$ns-default"
tag=v0.1.12-rhaiv.2
pids=()
created=false
container=
cleanup() {
    local result=$?
    trap - ERR
    set +e
    for pid in "${pids[@]}"; do kill "$pid" 2>/dev/null || true; done
    if [[ -n "$container" ]]; then docker rm "$container" >/dev/null; fi
    if "$created"; then
        kind delete cluster --name "$name" --kubeconfig "$KUBECONFIG" || result=1
        docker network rm "$KIND_EXPERIMENTAL_DOCKER_NETWORK" >/dev/null || result=1
    fi
    find "$dir" -type f \( -name '*.key' -o -name kubeconfig \) -exec shred -u {} +
    rm -rf "$dir" || result=1
    exit "$result"
}
trap cleanup EXIT
trap 'echo "Disposable lab failed near line $LINENO" >&2' ERR
(cd "$root/components/control-plane" && go test -mod=readonly -c -o "$dir/matrix.test" ./internal/apps)
(cd "$root/components/control-plane" && go test -mod=readonly -c -o "$dir/replica.test" ./internal/appsverifier)
cd "$dir"
mkdir testdata
cp "$root/components/control-plane/internal/appsverifier/testdata/loopback.yaml" testdata/
# Avoid inheriting login configuration or cloud endpoints.
export HOME="$dir/home" KUBECONFIG="$dir/kubeconfig" KIND_EXPERIMENTAL_PROVIDER=docker
export XDG_CONFIG_HOME="$HOME/.config" DOCKER_CONFIG="$dir/empty"
export KIND_EXPERIMENTAL_DOCKER_NETWORK="kind-$name"
unset DOCKER_HOST DOCKER_CONTEXT
mkdir -p "$HOME" "$DOCKER_CONFIG"
k() { kubectl --kubeconfig "$KUBECONFIG" --context "$context" "$@"; }
osh() { env -i "PATH=$PATH" "HOME=$HOME" ./openshell --color never -g lab "$@" 2>/dev/null; }
extract() {
    container=$(docker create --network none --pull never "$1")
    docker cp "$container:/usr/local/bin/$2" "./$2"
    docker rm "$container" >/dev/null
    container=
}
extract "quay.io/opendatahub/odh-openshell-cli:$tag" openshell
extract envoyproxy/envoy:v1.37.4 envoy
./envoy --version | grep -q '1.37.4'
docker network create --driver bridge "$KIND_EXPERIMENTAL_DOCKER_NETWORK" >/dev/null
created=true
kind create cluster --name "$name" --image kindest/node:v1.35.0 --kubeconfig "$KUBECONFIG" --wait 120s
kind load docker-image --name "$name" "quay.io/opendatahub/odh-openshell-gateway:$tag" \
    "quay.io/opendatahub/odh-openshell-supervisor:$tag" "quay.io/opendatahub/odh-openshell-sandbox:$tag" \
    registry.k8s.io/agent-sandbox/agent-sandbox-controller:v0.5.6 python:3.13-slim
curl -fsSL https://github.com/kubernetes-sigs/agent-sandbox/releases/download/v0.5.6/sandbox.yaml -o sandbox.yaml
echo 'f1127ab655a07de5f65991339fc8cd5200f471652f61d7ceeaa8e7c6cc252581  sandbox.yaml' | sha256sum -c -
k apply -f sandbox.yaml >/dev/null
k -n agent-sandbox-system rollout status deploy/agent-sandbox-controller --timeout=120s
k create ns "$ns"
helm --kubeconfig "$KUBECONFIG" --kube-context "$context" install openshell "$root/charts/openshell" \
    -n "$ns" -f "$src/kind/lab.yaml" --hide-notes --timeout 90s >/dev/null
k -n "$ns" rollout status sts/openshell --timeout=90s
k -n "$ns" get secret openshell-server-tls -o jsonpath='{.data.ca\.crt}' | base64 -d >server-ca.crt

# Independent one-run trust roots. Only the test CLI has a lab administrator identity.
pair() {
    local prefix=$1 subject=$2 usage=$3
    openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -days 1 \
        -subj "/CN=lab-$prefix" -addext basicConstraints=critical,CA:TRUE \
        -keyout "$prefix-ca.key" -out "$prefix-ca.crt" 2>/dev/null
    openssl req -new -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -subj "$subject" \
        -keyout "$prefix.key" -out "$prefix.csr" 2>/dev/null
    openssl x509 -req -in "$prefix.csr" -CA "$prefix-ca.crt" -CAkey "$prefix-ca.key" \
        -days 1 -out "$prefix.crt" -extfile <(printf '%s\n' "$usage") 2>/dev/null
}
pair cli /CN=openshell-client/OU=openshell-admin extendedKeyUsage=clientAuth
pair client /CN=envoy extendedKeyUsage=clientAuth
pair app '/CN=*.apps.example.invalid' $'extendedKeyUsage=serverAuth\nsubjectAltName=DNS:*.apps.example.invalid'
mv app-ca.crt ca.crt
cat server-ca.crt cli-ca.crt >bundle.crt
k -n "$ns" create secret generic lab-client-ca --from-file=ca.crt=bundle.crt
k -n "$ns" patch sts openshell --type=json -p '[{"op":"test","path":"/spec/template/spec/volumes/5/name","value":"tls-client-ca"},{"op":"replace","path":"/spec/template/spec/volumes/5/secret/secretName","value":"lab-client-ca"}]'
k -n "$ns" rollout status sts/openshell --timeout=90s
cfg="$XDG_CONFIG_HOME/openshell/gateways/lab"
mkdir -p "$cfg/mtls"
cp server-ca.crt "$cfg/mtls/ca.crt"
cp cli.crt "$cfg/mtls/tls.crt"
cp cli.key "$cfg/mtls/tls.key"

# Local TCP bridges to the disposable Kind pod. Only bind dynamic loopback ports.
forward() {
    rm -f "$dir/forward-$3"
    kubectl --context "$context" --kubeconfig "$KUBECONFIG" -n "$1" port-forward --address 127.0.0.1 \
        "$2" ":$3" >"$dir/forward-$3" 2>/dev/null &
    pids+=("$!")
    for _ in {1..50}; do
        kill -0 "$!"
        [[ -s "$dir/forward-$3" ]] || { sleep .2; continue; }
        port=$(sed -n 's/^Forwarding from 127\.0\.0\.1:\([0-9]*\) .*/\1/p' "$dir/forward-$3")
        if [[ "$port" =~ ^[0-9]+$ ]]; then return; fi
        sleep .2
    done
    exit 1
}
forward "$ns" svc/openshell 8080
env -i "PATH=$PATH" "HOME=$HOME" ./openshell gateway add --name lab --local "https://127.0.0.1:$port" >/dev/null 2>&1
osh whoami | grep -q 'Roles: openshell-admin'
osh sandbox create --name probe --from docker.io/library/python:3.13-slim --detach </dev/null >/dev/null &
creator=$!
for _ in {1..60}; do if k get ns "$workspace" >/dev/null 2>&1; then break; fi; sleep 1; done
k -n "$workspace" create secret tls openshell-app-tls --cert app.crt --key app.key
wait "$creator"
k -n "$workspace" wait --for=condition=Ready pod --all --timeout=100s
pod=$(k -n "$workspace" get pods -o name | grep /os-supervisor)
osh service expose probe 18080 stripped --authorization-mode strip >/dev/null
osh service expose probe 18081 bearer --authorization-mode bearer-passthrough >/dev/null
osh service list probe -o json >services.json
# A Ready supervisor may not have its route snapshot yet. An unknown SNI
# can reset the tunnel itself. Poll with a fresh tunnel until both direct,
# credential-free requests reach the supervisor. Before starting our probe,
# each must report 502 (no process yet bound to the declared port).
mapfile -t hosts < <(osh service list probe | awk '$2=="stripped" || $2=="bearer"{print $NF}' |
    sed -E 's#https://([a-z0-9]+.apps.example.invalid)/#\1#')
[[ ${#hosts[@]} == 2 ]]
for host in "${hosts[@]}"; do
    [[ "$host" =~ ^[a-z0-9]{16}\.apps\.example\.invalid$ ]]
done
await_routes() {
    local host
    for host in "${hosts[@]}"; do
        if ! printf 'GET /ready HTTP/1.1\r\nHost: %s\r\nConnection: close\r\n\r\n' "$host" |
            timeout 4 openssl s_client -quiet -ignore_unexpected_eof -connect "127.0.0.1:$port" \
                -servername "$host" -verify_hostname "$host" -verify_return_error -CAfile ca.crt \
                -tls1_3 -groups X25519MLKEM768 2>/dev/null | grep '^HTTP/1.1 502 ' >/dev/null; then
            return 1
        fi
    done
}
wait_for_services() {
    ready=false
    for _ in {1..24}; do
        forward "$workspace" "$pod" 9443
        if await_routes; then
            ready=true
            break
        fi
        kill "$!" 2>/dev/null || true
        sleep 1
    done
    "$ready"
    forward "$workspace" "$pod" 9443
}
wait_for_services
cp "$src/kind/lab-envoy.yaml" "$src/matrix_probe.py" .
env -i "PATH=$PATH" "HOME=$HOME" "HS_BEARER_PORT=$port" ./matrix.test -test.v -test.timeout=60s -test.run '^TestKindSSOBearer$'

# The controller process has exited. Retarget the same names to unused ports
# so a surviving first workload cannot satisfy the replica checks.
osh service expose probe 18082 stripped --authorization-mode strip >/dev/null
osh service expose probe 18083 bearer --authorization-mode bearer-passthrough >/dev/null
osh service list probe -o json >services.json
wait_for_services
ln -s app.crt tls.crt
ln -s app.key tls.key
env -i "PATH=$PATH" "HOME=$HOME" "HS_BEARER_PORT=$port" ./replica.test -test.v -test.timeout=60s -test.run '^TestKindReplicaSSOBearer$'

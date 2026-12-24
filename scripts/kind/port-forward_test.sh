#!/usr/bin/env bash
# Run the real repair entry point with two Kind gateways and no host changes.
set -euo pipefail
TEST_DIR=$(mktemp -d)
trap 'rm -rf "$TEST_DIR"' EXIT
export TEST_DIR
export KIND_SCRIPTS
KIND_SCRIPTS=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
cp "$KIND_SCRIPTS/port-forward.sh" "$TEST_DIR/"
cat > "$TEST_DIR/lib.sh" <<'FIXTURE'
SCRIPT_DIR=$KIND_SCRIPTS
source "$SCRIPT_DIR/lib.sh"
CPK_SHA_MARKER=$TEST_DIR/sha
CPK_LOG=$TEST_DIR/log
PATH="$TEST_DIR:$PATH"
calls=$TEST_DIR/calls
label=io.x-k8s.cloud-provider-kind.gateway.name
require_cluster() { [[ $KIND_EXPERIMENTAL_PROVIDER == docker ]]; }
kind() {
  echo "kind $*" >> "$calls"
  [[ $KUBECONFIG == "$TEST_DIR/"* ]] || return 1
  echo 'private config'
}
uname() { echo Darwin; }
ifconfig() { printf '  inet 127.0.0.1 netmask 0xff000000\n  inet 192.168.4.29 netmask 0xffffff00\n'; }
pgrep() {
  if [[ $CASE == multiple ]]; then printf '54321\n4321\n'
  elif [[ -e $TEST_DIR/started ]]; then echo 98765
  elif [[ -e $TEST_DIR/stopped ]]; then return 1
  else echo 54321; fi
}
sleep() { command sleep 0.01; }
kill() { return 1; }
sudo() {
  echo "sudo $*" >> "$calls"
  case "$*" in
    -v)
      if [[ $CASE == changed ]]; then touch "$TEST_DIR/started"; fi
      [[ $CASE != denied ]] ;;
    *'kill -TERM 54321') touch "$TEST_DIR/stopped" ;;
    *'--enable-lb-port-mapping') touch "$TEST_DIR/started" ;;
    *) return 1 ;;
  esac
}
docker() {
  echo "docker $*" >> "$calls"
  case "$1" in
    ps)
      case "$*" in
        *"label=$label=custom/test-ns/hypershell-gw")
          case "$CASE" in
            missing) return 0 ;;
            ambiguous) printf 'a1\na2\n' ;;
            failed) return 1 ;;
            *) if [[ -e $TEST_DIR/started ]]; then echo a3; else echo a1; fi ;;
          esac ;;
        *"label=$label") printf 'b1\na1\n' ;;
        *name=kindccm-gw*) printf 'b1\na1\n' ;;
        *) return 1 ;;
      esac ;;
    inspect)
      if [[ "$*" == *IPAddress* ]]; then
        if [[ -e $TEST_DIR/started ]]; then echo 172.18.0.9; else echo 172.18.0.7; fi
      else
        printf '    name: xds_cluster\n    load_assignment:\n      cluster_name: xds_cluster\n                address: %s\n                port_value: 62050\n' "$ADDRESS"
      fi ;;
    port)
      case "$2" in
        b1) echo 0.0.0.0:58940 ;;
        a1) printf '0.0.0.0:58941\n[::]:58941\n' ;;
        a3) echo 0.0.0.0:59001 ;;
      esac ;;
    context) echo unix:///test/docker.sock ;;
    rm) [[ -f $TEST_DIR/stopped ]] ;;
    *) return 1 ;;
  esac
}
kube() {
  if [[ $* == *--raw=/readyz* ]]; then [[ $CASE != private ]]; return; fi
  if [[ -f $TEST_DIR/queried && $CASE != timeout ]]; then echo 172.18.0.9
  else echo 172.18.0.7; fi
  if [[ -f $TEST_DIR/started ]]; then touch "$TEST_DIR/queried"; fi
}
curl() { echo "curl $*" >> "$calls"; [[ $CASE == reachable || ( $CASE != tls-failed && -f $TEST_DIR/started ) ]]; }
patch_cluster_coredns() { echo "dns $1" >> "$calls"; }
stop_port_forward() { echo flush >> "$calls"; }
start_port_forward() { echo "forward $1" >> "$calls"; PORT_FORWARD_ACTIVE=true; }
start_kubectl_port_forwards() { echo fallback >> "$calls"; }
FIXTURE
touch "$TEST_DIR/cloud-provider-kind"
chmod +x "$TEST_DIR/cloud-provider-kind"

failures=0
check() {
  local scenario=$1 expected=$2 line status=0 force=false no_sudo=false
  shift 2
  rm -f "$TEST_DIR"/{calls,stopped,started,queried}
  ADDRESS=192.168.4.29
  case "$scenario" in stale|timeout|tls-failed|denied|reachable|multiple|no-sudo|changed) ADDRESS=192.168.4.44 ;; esac
  if [[ $scenario == forced ]]; then force=true; fi
  if [[ $scenario == no-sudo ]]; then no_sudo=true; fi
  TMPDIR="$TEST_DIR" DOCKER_HOST="" \
    KIND_CLUSTER_NAME=custom KIND_NAMESPACE=test-ns CONTAINER_ENGINE=docker KIND_EXPERIMENTAL_PROVIDER=podman \
    KIND_RESTART_CPK="$force" KIND_NO_SUDO="$no_sudo" CASE="$scenario" ADDRESS="$ADDRESS" \
    "$BASH" "$TEST_DIR/port-forward.sh" >"$TEST_DIR/output" 2>&1 || status=$?
  if [[ ( $expected == ok && $status != 0 ) || ( $expected == fail && $status == 0 ) ]]; then
    echo "FAIL $scenario - unexpected exit status $status"
    cat "$TEST_DIR/output"
    failures=$((failures+1))
  fi
  for line in "$@"; do
    if [[ $line == '!'* ]]; then
      if ! grep -Fq -- "${line#!}" "$TEST_DIR/calls"; then continue; fi
    elif grep -Fq -- "$line" "$TEST_DIR/calls"; then continue
    fi
    echo "FAIL $scenario - expected $line"
    failures=$((failures+1))
  done
}
check healthy ok 'forward 58941' 'dns 172.18.0.7' '!kill' '!docker rm'
check private ok 'kind get kubeconfig --name custom' 'forward 58941'
check multiple fail '!kill' '!docker rm' '!flush'
check no-sudo fail '!sudo' '!docker rm' '!flush'
check forced ok 'kill -TERM 54321' 'forward 59001' 'dns 172.18.0.9'
check reachable ok 'forward 58941' '!kill' '!docker rm'
check stale ok 'kill -TERM 54321' 'docker rm -f b1 a1' 'DOCKER_HOST=unix:///test/docker.sock' '--enable-lb-port-mapping' 'forward 59001' 'dns 172.18.0.9' '!forward 58941'
check missing ok fallback '!forward ' '!flush'
check ambiguous fail '!forward ' '!flush' '!kill'
check failed fail '!fallback' '!flush'
check changed fail '!kill' '!docker rm' '!flush'
check denied fail '!kill' '!docker rm' '!flush'
check timeout fail '!flush' '!dns '
check tls-failed fail '!flush' '!dns '
[[ $failures == 0 ]] || exit 1
echo 'Kind gateway port repair tests passed.'

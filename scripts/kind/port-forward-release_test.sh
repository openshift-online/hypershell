#!/usr/bin/env bash
# Claiming host port 443 must release other clusters' rules, never the caller's.
set -euo pipefail
here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
TEST_DIR=$(mktemp -d)
trap 'rm -rf "$TEST_DIR"' EXIT
export TEST_DIR here
failures=0

run() {
  local os=$1
  : > "$TEST_DIR/calls"
  # shellcheck disable=SC2016 # the child shell expands these
  KIND_CLUSTER_NAME=hypershell-oce CONTAINER_ENGINE=docker OS="$os" "$BASH" -c '
    set -euo pipefail
    source "$here/lib.sh"
    uname() { echo "$OS"; }
    sudo() {
      echo "sudo $*" >> "$TEST_DIR/calls"
      case "$*" in
        "pfctl -a com.hypershell -s Anchors")
          printf "  com.hypershell/hypershell-dev\n  com.hypershell/hypershell-oce\n" ;;
        "iptables -t nat -S OUTPUT")
          printf -- "-P OUTPUT ACCEPT\n-A OUTPUT -j HS-hypershell-dev\n-A OUTPUT -j HS-hypershell-oce\n-A OUTPUT -j DOCKER\n" ;;
      esac
    }
    release_other_port_forwards
  ' > "$TEST_DIR/output" 2>&1 || { echo "FAIL $os - exit status $?"; cat "$TEST_DIR/output"; failures=$((failures+1)); }
}

expect() {
  local os=$1 line
  shift
  for line in "$@"; do
    if [[ $line == '!'* ]]; then
      ! grep -Fq -- "${line#!}" "$TEST_DIR/calls" && continue
    elif grep -Fq -- "$line" "$TEST_DIR/calls"; then continue
    fi
    echo "FAIL $os - expected $line"
    failures=$((failures+1))
  done
}

run Darwin
expect Darwin 'sudo pfctl -a com.hypershell/hypershell-dev -F all' '!com.hypershell/hypershell-oce -F'
run Linux
expect Linux 'sudo iptables -t nat -D OUTPUT -j HS-hypershell-dev' 'sudo iptables -t nat -X HS-hypershell-dev' \
  '!HS-hypershell-oce' '!DOCKER'
[[ $failures == 0 ]] || exit 1
echo 'Kind host port 443 release tests passed.'

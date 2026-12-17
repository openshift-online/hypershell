#!/usr/bin/env bash
# Check CLI installation with local release fixtures.
set -euo pipefail
ROOT=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
TEST_DIR=$(mktemp -d)
trap 'rm -rf "$TEST_DIR"' EXIT
mkdir -p "$TEST_DIR/bin" "$TEST_DIR/assets" "$TEST_DIR/source" "$TEST_DIR/install"
export TEST_DIR
cat > "$TEST_DIR/bin/uname" <<'MOCK'
#!/bin/sh
case "$1" in
  -s) printf '%s\n' "${TEST_OS:-Linux}" ;;
  -m) printf '%s\n' "${TEST_ARCH:-x86_64}" ;;
esac
MOCK
cat > "$TEST_DIR/bin/curl" <<'MOCK'
#!/bin/sh
while [ "$#" -gt 0 ]; do
  case "$1" in
    https://*) url=$1 ;;
    -o) shift; output=$1 ;;
  esac
  shift
done
cp "$TEST_DIR/assets/${url##*/}" "$output"
MOCK
cat > "$TEST_DIR/source/openshell" <<'MOCK'
#!/bin/sh
printf 'openshell 0.0.109\n'
MOCK
chmod +x "$TEST_DIR/bin/"* "$TEST_DIR/source/openshell"
for target in x86_64-unknown-linux-musl aarch64-unknown-linux-musl aarch64-apple-darwin; do
  tar -czf "$TEST_DIR/assets/openshell-${target}.tar.gz" -C "$TEST_DIR/source" openshell
done
(cd "$TEST_DIR/assets" && sha256sum ./*.tar.gz | sed 's|  ./|  |') > "$TEST_DIR/assets/openshell-checksums-sha256.txt"
export PATH="$TEST_DIR/bin:$PATH"
export OPENSHELL_VERSION=v0.0.109 OPENSHELL_INSTALL_DIR="$TEST_DIR/install"
for platform in Linux/x86_64 Linux/aarch64 Darwin/arm64; do
  TEST_OS=${platform%/*} TEST_ARCH=${platform#*/} sh "$ROOT/scripts/install-openshell.sh"
  [[ "$("$OPENSHELL_INSTALL_DIR/openshell" --version)" == 'openshell 0.0.109' ]]
done
expect_failure() {
  if "$@" > "$TEST_DIR/error.log" 2>&1; then
    echo 'Installer accepted invalid input or a damaged release'
    exit 1
  fi
  # Failure must preserve the existing CLI.
  [[ "$("$OPENSHELL_INSTALL_DIR/openshell" --version)" == 'openshell 0.0.109' ]]
}
expect_failure env OPENSHELL_VERSION='v0.0.109; false' sh "$ROOT/scripts/install-openshell.sh"
expect_failure env TEST_OS=Darwin TEST_ARCH=x86_64 sh "$ROOT/scripts/install-openshell.sh"
cp "$TEST_DIR/assets/openshell-checksums-sha256.txt" "$TEST_DIR/checksums"
printf 'damaged archive\n' > "$TEST_DIR/assets/openshell-x86_64-unknown-linux-musl.tar.gz"
expect_failure sh "$ROOT/scripts/install-openshell.sh"
grep -q 'Checksum mismatch' "$TEST_DIR/error.log"
: > "$TEST_DIR/assets/openshell-checksums-sha256.txt"
expect_failure sh "$ROOT/scripts/install-openshell.sh"
grep -q 'no unique checksum' "$TEST_DIR/error.log"
cat "$TEST_DIR/checksums" "$TEST_DIR/checksums" > "$TEST_DIR/assets/openshell-checksums-sha256.txt"
expect_failure sh "$ROOT/scripts/install-openshell.sh"
grep -q 'no unique checksum' "$TEST_DIR/error.log"

# A suffixed version (a downstream build) is pulled from the odh-openshell-cli
# image instead of a public GitHub release. Mock podman's create/cp/rm enough
# to prove the image reference is built correctly and the extracted binary is
# installed the same way as the release path.
cat > "$TEST_DIR/bin/podman" <<MOCK
#!/bin/sh
printf '%s\n' "\$*" >> "$TEST_DIR/podman.log"
case "\$1" in
  info) ;;
  create)
    shift
    while [ "\$#" -gt 0 ]; do
      case "\$1" in
        --name) shift; ctr_name=\$1 ;;
        quay.io/*) image=\$1 ;;
      esac
      shift
    done
    [ "\$image" = "quay.io/opendatahub/odh-openshell-cli:v0.0.116-rhaiv.6" ] || { echo "unexpected image: \$image" >&2; exit 1; }
    [ -n "\$ctr_name" ] || { echo "missing --name" >&2; exit 1; }
    ;;
  cp)
    shift
    dest=\$2
    cp "$TEST_DIR/source/openshell" "\$dest"
    ;;
  run)
    printf 'openshell 0.0.116-rhaiv.6\n'
    exit "\${TEST_RUN_STATUS:-0}"
    ;;
  rm) ;;
  *) echo "unexpected podman subcommand: \$1" >&2; exit 1 ;;
esac
MOCK
chmod +x "$TEST_DIR/bin/podman"
cat > "$TEST_DIR/source/openshell" <<'MOCK'
#!/bin/sh
printf 'openshell 0.0.116-rhaiv.6\n'
MOCK
chmod +x "$TEST_DIR/source/openshell"
OPENSHELL_VERSION=v0.0.116-rhaiv.6 sh "$ROOT/scripts/install-openshell.sh"
[[ "$("$OPENSHELL_INSTALL_DIR/openshell" --version)" == 'openshell 0.0.116-rhaiv.6' ]]

# Restore the plain-release fixtures (the checksum-mismatch tests above left
# openshell-checksums-sha256.txt corrupted) so downstream failure checks below
# observe a stable "existing CLI" baseline again.
cp "$TEST_DIR/checksums" "$TEST_DIR/assets/openshell-checksums-sha256.txt"
cat > "$TEST_DIR/source/openshell" <<'MOCK'
#!/bin/sh
printf 'openshell 0.0.109\n'
MOCK
chmod +x "$TEST_DIR/source/openshell"
for target in x86_64-unknown-linux-musl aarch64-unknown-linux-musl aarch64-apple-darwin; do
  tar -czf "$TEST_DIR/assets/openshell-${target}.tar.gz" -C "$TEST_DIR/source" openshell
done
(cd "$TEST_DIR/assets" && sha256sum ./*.tar.gz | sed 's|  ./|  |') > "$TEST_DIR/assets/openshell-checksums-sha256.txt"
OPENSHELL_VERSION=v0.0.109 sh "$ROOT/scripts/install-openshell.sh"

# A downstream CLI image contains a Linux binary, so Darwin installs a wrapper
# that runs the exact version-matched image instead of leaving an incompatible
# native CLI in place. The wrapper must preserve the OpenShell config, gcloud
# ADC, and current working directory used by normal CLI workflows.
mkdir -p "$TEST_DIR/home/.config/gcloud" "$TEST_DIR/work"
: > "$TEST_DIR/podman.log"
env TEST_OS=Darwin HOME="$TEST_DIR/home" \
  XDG_CONFIG_HOME="$TEST_DIR/home/.config" \
  CLOUDSDK_CONFIG="$TEST_DIR/home/.config/gcloud" \
  OPENSHELL_VERSION=v0.0.116-rhaiv.6 sh "$ROOT/scripts/install-openshell.sh"
[[ "$(env HOME="$TEST_DIR/home" \
  XDG_CONFIG_HOME="$TEST_DIR/home/.config" \
  CLOUDSDK_CONFIG="$TEST_DIR/home/.config/gcloud" \
  "$OPENSHELL_INSTALL_DIR/openshell" --version)" == 'openshell 0.0.116-rhaiv.6' ]]
(
  cd "$TEST_DIR/work"
  HOME="$TEST_DIR/home" \
    XDG_CONFIG_HOME="$TEST_DIR/home/.config" \
    CLOUDSDK_CONFIG="$TEST_DIR/home/.config/gcloud" \
    "$OPENSHELL_INSTALL_DIR/openshell" provider create --name test \
      --type google-vertex-ai --from-gcloud-adc
)
grep -Fq "$TEST_DIR/home/.config/openshell:/home/cli/.config/openshell" "$TEST_DIR/podman.log"
grep -Fq "$TEST_DIR/home/.config/gcloud:/home/cli/.config/gcloud:ro" "$TEST_DIR/podman.log"
grep -Fq "$TEST_DIR/work:$TEST_DIR/work" "$TEST_DIR/podman.log"
grep -Fq 'quay.io/opendatahub/odh-openshell-cli:v0.0.116-rhaiv.6' "$TEST_DIR/podman.log"
grep -Fq -- '--userns=keep-id' "$TEST_DIR/podman.log"

# The wrapper forwards login-related environment variables by name only, so
# the CLI sees the device-code flow switch (OPENSHELL_NO_BROWSER) and the CI
# client secret (OPENSHELL_OIDC_CLIENT_SECRET) when they are set, while their
# values never appear in the container process arguments.
(
  cd "$TEST_DIR/work"
  HOME="$TEST_DIR/home" \
    XDG_CONFIG_HOME="$TEST_DIR/home/.config" \
    CLOUDSDK_CONFIG="$TEST_DIR/home/.config/gcloud" \
    OPENSHELL_NO_BROWSER=1 \
    OPENSHELL_OIDC_CLIENT_SECRET=dummy-secret-value \
    "$OPENSHELL_INSTALL_DIR/openshell" gateway list
)
grep -Fq -- '-e OPENSHELL_NO_BROWSER' "$TEST_DIR/podman.log"
grep -Fq -- '-e OPENSHELL_OIDC_CLIENT_SECRET' "$TEST_DIR/podman.log"
if grep -Fq 'dummy-secret-value' "$TEST_DIR/podman.log"; then
  echo 'The wrapper leaked an environment variable value into the container command line'
  exit 1
fi

# Browser login needs the CLI's callback listener to be reachable from the
# host browser. The wrapper pins and publishes the port on host loopback,
# and binds 0.0.0.0 in the container, for browser-capable invocations.
run_wrapper() {
  : > "$TEST_DIR/podman.log"
  (
    cd "$TEST_DIR/work"
    env HOME="$TEST_DIR/home" \
      XDG_CONFIG_HOME="$TEST_DIR/home/.config" \
      CLOUDSDK_CONFIG="$TEST_DIR/home/.config/gcloud" \
      "$@"
  )
}
expect_callback_port() {
  grep -Fq -- "-p 127.0.0.1:$1:$1 -e OPENSHELL_CALLBACK_PORT=$1 -e OPENSHELL_CALLBACK_BIND_ADDRESS=0.0.0.0" "$TEST_DIR/podman.log"
}
expect_no_published_port() {
  if grep -Eq -- ' -p |OPENSHELL_CALLBACK' "$TEST_DIR/podman.log"; then
    echo 'The wrapper published a callback port for a command that does not need one'
    exit 1
  fi
}
run_wrapper "$OPENSHELL_INSTALL_DIR/openshell" gateway login
expect_callback_port 18080
grep -Fq -- '-v '"$TEST_DIR/home/.config/gcloud"':/home/cli/.config/gcloud:ro' "$TEST_DIR/podman.log"
run_wrapper "$OPENSHELL_INSTALL_DIR/openshell" --gateway-insecure -g dev gw login
expect_callback_port 18080
run_wrapper OPENSHELL_CALLBACK_PORT=19876 "$OPENSHELL_INSTALL_DIR/openshell" gateway add https://gw.example.com
expect_callback_port 19876
run_wrapper OPENSHELL_CALLBACK_PORT=65535 "$OPENSHELL_INSTALL_DIR/openshell" gateway --workspace add login
expect_callback_port 65535
run_wrapper "$OPENSHELL_INSTALL_DIR/openshell" gateway add --local http://gw.example.com --oidc-issuer=https://issuer.example.com
expect_callback_port 18080
run_wrapper "$OPENSHELL_INSTALL_DIR/openshell" gateway list
expect_no_published_port
run_wrapper "$OPENSHELL_INSTALL_DIR/openshell" sandbox connect add
expect_no_published_port
run_wrapper "$OPENSHELL_INSTALL_DIR/openshell" -g gateway sandbox connect add
expect_no_published_port
run_wrapper "$OPENSHELL_INSTALL_DIR/openshell" gateway select login
expect_no_published_port
run_wrapper "$OPENSHELL_INSTALL_DIR/openshell" gateway login --help
expect_no_published_port
run_wrapper "$OPENSHELL_INSTALL_DIR/openshell" gateway add http://gw.example.com
expect_no_published_port
run_wrapper "$OPENSHELL_INSTALL_DIR/openshell" gateway add https://gw.example.com --local
expect_no_published_port
run_wrapper "$OPENSHELL_INSTALL_DIR/openshell" gateway add --remote user@gw.example.com https://gw.example.com
expect_no_published_port
run_wrapper "$OPENSHELL_INSTALL_DIR/openshell" gateway add ssh://user@gw.example.com:8080
expect_no_published_port
run_wrapper OPENSHELL_OIDC_CLIENT_SECRET=dummy-secret-value "$OPENSHELL_INSTALL_DIR/openshell" \
  gateway add https://gw.example.com --oidc-issuer https://issuer.example.com
expect_no_published_port
run_wrapper OPENSHELL_NO_BROWSER=1 "$OPENSHELL_INSTALL_DIR/openshell" gateway login
expect_no_published_port
grep -Fq -- '-e OPENSHELL_NO_BROWSER' "$TEST_DIR/podman.log"
run_wrapper OPENSHELL_NO_BROWSER=TrUe "$OPENSHELL_INSTALL_DIR/openshell" gateway login
expect_no_published_port
run_wrapper OPENSHELL_NO_BROWSER=0 "$OPENSHELL_INSTALL_DIR/openshell" gateway login
expect_callback_port 18080
for bad_port in 0 65536 08080 abc 999999999999999999999999; do
  if run_wrapper OPENSHELL_CALLBACK_PORT="$bad_port" "$OPENSHELL_INSTALL_DIR/openshell" gateway login 2> "$TEST_DIR/error.log"; then
    echo "The wrapper accepted OPENSHELL_CALLBACK_PORT=$bad_port"
    exit 1
  fi
  grep -q 'OPENSHELL_CALLBACK_PORT must be a port number' "$TEST_DIR/error.log"
  if grep -q '^run ' "$TEST_DIR/podman.log"; then
    echo 'The wrapper started the container with an invalid callback port'
    exit 1
  fi
done
# When the engine cannot start the container because the port is in use
# (docker exits 125, rootless podman with pasta 126), the wrapper keeps the
# status and says how to recover.
for engine_status in 125 126; do
  status=0
  run_wrapper TEST_RUN_STATUS="$engine_status" "$OPENSHELL_INSTALL_DIR/openshell" gateway login 2> "$TEST_DIR/error.log" || status=$?
  [[ "$status" -eq "$engine_status" ]]
  grep -q 'set OPENSHELL_CALLBACK_PORT to a free port' "$TEST_DIR/error.log"
done
status=0
run_wrapper TEST_RUN_STATUS=3 "$OPENSHELL_INSTALL_DIR/openshell" gateway login 2> "$TEST_DIR/error.log" || status=$?
[[ "$status" -eq 3 ]]
if grep -q 'OPENSHELL_CALLBACK_PORT' "$TEST_DIR/error.log"; then
  echo 'The wrapper blamed the callback port for a CLI failure'
  exit 1
fi

# OPENSHELL_FORWARD_ENV names more caller variables for the CLI, such as the
# provider credential that provider create --from-existing reads. The web
# console's EnMaaS provider command sets it to ANTHROPIC_API_KEY. Names are
# forwarded by name only, and invalid names fail before the container starts.
: > "$TEST_DIR/podman.log"
(
  cd "$TEST_DIR/work"
  HOME="$TEST_DIR/home" \
    XDG_CONFIG_HOME="$TEST_DIR/home/.config" \
    CLOUDSDK_CONFIG="$TEST_DIR/home/.config/gcloud" \
    ANTHROPIC_API_KEY=dummy-provider-key \
    OPENSHELL_FORWARD_ENV='ANTHROPIC_API_KEY,EXTRA_ONE EXTRA_TWO' \
    "$OPENSHELL_INSTALL_DIR/openshell" provider create --name p --type enmaas --from-existing
)
for name in ANTHROPIC_API_KEY EXTRA_ONE EXTRA_TWO; do
  grep -Fq -- "-e $name " "$TEST_DIR/podman.log"
done
if grep -Fq 'dummy-provider-key' "$TEST_DIR/podman.log"; then
  echo 'The wrapper leaked a forwarded variable value into the container command line'
  exit 1
fi
: > "$TEST_DIR/podman.log"
(
  cd "$TEST_DIR/work"
  HOME="$TEST_DIR/home" "$OPENSHELL_INSTALL_DIR/openshell" gateway list
)
if grep -Fq 'ANTHROPIC_API_KEY' "$TEST_DIR/podman.log"; then
  echo 'The wrapper forwarded ANTHROPIC_API_KEY without OPENSHELL_FORWARD_ENV'
  exit 1
fi
for names in 'ANTHROPIC_API_KEY=dummy-provider-key' '1ABC' '*' 'OK,BAD-NAME'; do
  : > "$TEST_DIR/podman.log"
  if (cd "$TEST_DIR/work" && HOME="$TEST_DIR/home" OPENSHELL_FORWARD_ENV=$names \
    "$OPENSHELL_INSTALL_DIR/openshell" gateway list) > "$TEST_DIR/error.log" 2>&1; then
    echo "The wrapper accepted an invalid OPENSHELL_FORWARD_ENV: $names"
    exit 1
  fi
  grep -Fq 'OPENSHELL_FORWARD_ENV must list environment variable names' "$TEST_DIR/error.log"
  if grep -Fq 'dummy-provider-key' "$TEST_DIR/error.log"; then
    echo 'The wrapper leaked a value from a malformed forwarding list'
    exit 1
  fi
  if grep -q '^run ' "$TEST_DIR/podman.log"; then
    echo "The wrapper started the container for an invalid OPENSHELL_FORWARD_ENV: $names"
    exit 1
  fi
done

# Restore the native baseline so the failure-atomicity helper below can prove
# that a missing container engine does not replace an existing installation.
OPENSHELL_VERSION=v0.0.109 sh "$ROOT/scripts/install-openshell.sh"

# Without podman or docker on PATH, the downstream path fails clearly instead
# of silently falling back to the (incompatible) GitHub release path. Use a
# PATH built only from the coreutils the script needs before that check, so a
# real podman/docker elsewhere on this machine's PATH can't mask the failure.
mkdir -p "$TEST_DIR/bin-empty"
for tool in sh grep mkdir mktemp rm uname; do
  ln -s "$(command -v "$tool")" "$TEST_DIR/bin-empty/$tool"
done
expect_failure env PATH="$TEST_DIR/bin-empty" TEST_OS=Windows \
  OPENSHELL_VERSION=v0.0.116-rhaiv.6 sh "$ROOT/scripts/install-openshell.sh"
grep -q 'supported installer hosts are Linux and macOS' "$TEST_DIR/error.log"
expect_failure env PATH="$TEST_DIR/bin-empty" OPENSHELL_VERSION=v0.0.116-rhaiv.6 sh "$ROOT/scripts/install-openshell.sh"
grep -q 'Start podman or docker' "$TEST_DIR/error.log"

echo 'CLI archive installation tests passed'

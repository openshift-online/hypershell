#!/usr/bin/env bash
# Run locally with OpenSSL 3.5 or later.
set -euo pipefail
umask 077
dir=$(mktemp -d)
server=
cleanup() {
  if [[ -n $server ]]; then
    kill "$server" 2>/dev/null || true
    wait "$server" 2>/dev/null || true
  fi
  find "$dir" -type f -exec shred -u {} +
  rmdir "$dir"
}
trap cleanup EXIT
for name in current other; do
  openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -days 1 \
    -subj /CN=lab.apps.invalid -addext subjectAltName=DNS:lab.apps.invalid \
    -keyout "$dir/$name.key" -out "$dir/$name.crt" 2>/dev/null
done
probe="$(dirname "$0")/verify-supervisor-certificate.sh"
serve() {
  address=$(python3 -c 'import socket
with socket.socket() as s:
    s.bind(("127.0.0.1", 0))
    print("127.0.0.1:%d" % s.getsockname()[1])')
  openssl s_server -accept "$address" -cert "$dir/current.crt" -key "$dir/current.key" \
    -www "$@" >/dev/null 2>&1 &
  server=$!
  for _ in {1..50}; do
    if (echo >/dev/tcp/127.0.0.1/"${address##*:}") 2>/dev/null; then return; fi
    sleep 0.05
  done
  echo "Local TLS test listener failed to start." >&2
  exit 1
}
deny() {
  if "$probe" "$address" "$@" >/dev/null 2>&1; then
    echo "Expected certificate probe to reject this listener." >&2
    exit 1
  fi
}
ca="$dir/current.crt"
other="$dir/other.crt"
host=lab.apps.invalid
serve -tls1_3 -groups X25519MLKEM768
"$probe" "$address" "$host" "$ca" "$ca" 60
deny "$host" "$ca" "$other" 60
deny "$host" "$other" "$ca" 60
deny wrong.apps.invalid "$ca" "$ca" 60
deny "$host" "$ca" "$ca" 172800
kill "$server"
wait "$server" || true
serve -tls1_3 -groups X25519
deny "$host" "$ca" "$ca" 60
echo "Mismatch, wrong root, wrong hostname, expiry and classical-only checks passed."

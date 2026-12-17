#!/usr/bin/env bash
# Verifies OSG-SVCX-23 and OSG-SVCX-25 for a single supervisor during rotation.
# Use only from an authorized test path. The probe sends no application data.
set -euo pipefail
if [[ $# -ne 5 ]]; then
  echo "usage: $0 ADDRESS:PORT SERVICE_HOST GATEWAY_CA_PEM EXPECTED_LEAF_PEM MIN_VALID_SECONDS" >&2
  exit 2
fi
address=$1
host=$2
roots=$3
leaf=$4
seconds=$5
if [[ ! $seconds =~ ^[0-9]{1,9}$ || ! $host =~ ^[a-z0-9][a-z0-9.-]*$ ]]; then
  echo "Supply a DNS hostname and a nonnegative lifetime in seconds." >&2
  exit 2
fi
# A fresh process has no cached session. Ignore system trust and offer only
# the required TLS version and hybrid group. Retain only the peer leaf.
if ! peer=$(timeout 10s openssl s_client -connect "$address" -servername "$host" \
    -verify_hostname "$host" -verify_return_error -no-CAfile -no-CApath -no-CAstore \
    -verifyCAfile "$roots" -tls1_3 -groups X25519MLKEM768 -alpn h2,http/1.1 \
    </dev/null 2>/dev/null | awk '/^-----BEGIN CERTIFICATE-----$/{copying=!seen;seen=1}
                                 copying {print}
                                 /^-----END CERTIFICATE-----$/{copying=0}'); then
  echo "Supervisor handshake or certificate verification failed." >&2
  exit 1
fi
actual=$(openssl x509 -noout -sha256 -fingerprint <<<"$peer")
expected=$(openssl x509 -noout -sha256 -fingerprint -in "$leaf")
if [[ "$actual" != "$expected" ]]; then
  echo "Supervisor is serving a different certificate." >&2
  exit 1
fi
if ! openssl x509 -noout -checkend "$seconds" <<<"$peer" >/dev/null; then
  echo "Supervisor certificate expires inside the required window." >&2
  exit 1
fi
printf '%s verified TLS 1.3 X25519MLKEM768 %s\n' "$host" "$actual"

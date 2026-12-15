#!/usr/bin/env bash
# One short-lived, fingerprint-bound reader per disposable gateway.
set -euo pipefail
umask 077
w=$1
g=$2
k=(kubectl --context=kind-hsapps --kubeconfig="$w/config")
d=$w/reader-$g
mkdir -p "$d"
cp "$w/xdg/openshell/gateways/$g/mtls/ca.crt" "$d/ca.crt"
openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -days 1 \
    -keyout "$w/$g-issuer.key" -out "$w/$g-issuer.crt" -subj "/CN=apps-reader-$g" \
    -addext basicConstraints=critical,CA:TRUE 2>/dev/null
openssl req -new -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes \
    -keyout "$d/tls.key" -subj "/CN=apps-$g/OU=discovery" 2>/dev/null |
    openssl x509 -req -days 1 -CA "$w/$g-issuer.crt" -CAkey "$w/$g-issuer.key" \
    -extfile <(printf 'extendedKeyUsage=clientAuth\nbasicConstraints=critical,CA:FALSE\n') -out "$d/tls.crt"
shred -u "$w/$g-issuer.key"
cat "$d/ca.crt" "$w/$g-issuer.crt" > "$w/$g-bundle.crt"
fingerprint=$(openssl x509 -in "$d/tls.crt" -outform der | sha256sum | cut -d' ' -f1)
printf '{"readers":[{"certificate_sha256":"%s","all_workspaces":true}]}' "$fingerprint" > "$w/$g-grants.json"
"${k[@]}" -n "$g" create secret generic apps-ca --from-file=ca.crt="$w/$g-bundle.crt" --dry-run=client -o yaml | "${k[@]}" apply --server-side -f -
"${k[@]}" -n "$g" create configmap grants --from-file=grants.json="$w/$g-grants.json" --dry-run=client -o yaml | "${k[@]}" apply --server-side -f -
"${k[@]}" -n apps create secret generic "reader-$g" --from-file="$d" --dry-run=client -o yaml | "${k[@]}" apply --server-side -f -
args=()
if [[ "$g" == blue ]]; then args+=(-f charts/openshell/ci/values-supervisor.yaml); fi
helm upgrade openshell charts/openshell --kubeconfig "$w/config" --kube-context kind-hsapps -n "$g" \
    -f scripts/kind/apps/values.yaml "${args[@]}" --set server.name="$g" -f scripts/kind/apps/reader.yaml --wait --timeout 2m

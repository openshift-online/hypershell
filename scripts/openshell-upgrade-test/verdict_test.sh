#!/usr/bin/env bash
# Unit tests of the OpenShell upgrade qualification verdict (CICD-UPQ-17):
# verdict rules, run completeness, target kind, redaction and the cluster
# allowlist. No cluster is needed: every case works on saved results.
set -euo pipefail
root=$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)
dir="${root}/scripts/openshell-upgrade-test"
tmp=$(mktemp -d)
trap '[[ -n "${KEEP_TMP-}" ]] || rm -rf "${tmp}"' EXIT
export UPGRADE_TEST_DIR="${tmp}/base" UPGRADE_TEST_DRIVER=generic
mkdir -p "${UPGRADE_TEST_DIR}"
source "${dir}/lib.sh"

fail() { echo "verdict test failed: $*" >&2; exit 1; }

# Evidence that matches the required evidence of every check.
evidence="HTTP 200 url=https://web.apps.example proxy=uid status=302 marker=route-x :9443 gateway-probe=404 service_exposure_state=enabled enable_gateway_service_routing = false longest gap 3s X25519MLKEM768 uid=abc"
phases=(old legacy fixtures before pending upgrade after current reapply fresh protocols signin lifecycle reconcile inactive supervisor)

# A complete, passing run on an approved qualification cluster.
printf '%s\n' 0123456789 > "${UPGRADE_TEST_DIR}/identity"
cat > "${UPGRADE_TEST_DIR}/env" <<EOF
OLD_TAG=v0.1.12
NEW_TAG=v0.1.13
OLD_BUNDLE=openshell-v0.1.12
NEW_BUNDLE=openshell-v0.1.13
BASE_SHA=1111111111111111111111111111111111111111
HEAD_SHA=2222222222222222222222222222222222222222
BUILD_ID=build-1
EOF
printf 'RUN_DRIVER=generic\n' > "${UPGRADE_TEST_DIR}/run"
for p in "${phases[@]}"; do printf '%s\tall:run-1\tbuild-1\tverified\n' "${p}"; done > "${UPGRADE_TEST_DIR}/phases.log"
for p in upgrade fresh; do
  printf '{"gateway":"sha256:g","controller":"sha256:c","api":"sha256:a"}\n' > "${UPGRADE_TEST_DIR}/digests-${p}.json"
done
printf 'hyp0-spoke1\n' > "${UPGRADE_TEST_DIR}/fixture-clusters"
while read -r id; do
  check "${id}" 0 "${evidence}" 2>/dev/null
done < <(grep -v '^#' "${CHECKS_FILE}" | cut -f1)

# case <name>: a copy of the passing run to change.
case_dir() { rm -rf "${tmp:?}/$1"; cp -r "${UPGRADE_TEST_DIR}" "${tmp}/$1"; echo "${tmp}/$1"; }
# verdict_of <state dir>: run `run.sh verdict` on saved results; prints the exit status.
verdict_of() {
  local rc=0
  UPGRADE_TEST_DIR="$1" bash "${dir}/run.sh" verdict > "$1/verdict.out" 2>&1 || rc=$?
  echo "${rc}"
}
expect() { # expect <state dir> <exit status> <jq assertion>
  local rc
  rc=$(verdict_of "$1")
  [[ "${rc}" == "$2" ]] || { cat "$1/verdict.out" >&2; fail "$(basename "$1"): exit ${rc}, expected $2"; }
  jq -e "$3" "$1/verdict.json" >/dev/null || { cat "$1/verdict.json" >&2; fail "$(basename "$1"): $3"; }
}

# Complete pass on a qualification target qualifies.
d=$(case_dir pass)
expect "${d}" 0 '.overall=="PASS" and .upgrade=="PASS" and .exposure=="PASS" and .complete and .qualifies
  and .target_kind=="qualification" and .fixture_clusters==["hyp0-spoke1"] and .run_identity=="0123456789"
  and .candidate_version=="v0.1.13" and .head_commit=="2222222222222222222222222222222222222222"
  and .candidate_digests.gateway=="sha256:g" and .driver=="generic"'

# An explicit FAIL wins over everything.
d=$(case_dir explicit-fail)
sed -i -E 's/^PASS(\tmandatory\texposure\.active\.after\.a\.app-response\t)/FAIL\1/' "${d}/results.tsv"
grep -v -F 'before.marker' "${d}/results.tsv" > "${d}/r" && mv "${d}/r" "${d}/results.tsv"
expect "${d}" 1 '.overall=="FAIL" and .exposure=="FAIL" and .upgrade=="INCOMPLETE" and (.failed|index("exposure.active.after.a.app-response")) and (.qualifies|not)'

# A skipped mandatory check makes the run INCOMPLETE, with the reason.
d=$(case_dir skipped-mandatory)
sed -i -E 's/^PASS(\tmandatory\texposure\.fresh\.c\.signin-required\t([^\t]*\t){4})[^\t]*\t[^\t]*$/SKIP\1application ingress unavailable\tapplication ingress unavailable/' "${d}/results.tsv"
expect "${d}" 3 '.overall=="INCOMPLETE" and .exposure=="INCOMPLETE" and .upgrade=="PASS"
  and any(.incomplete[]; .id=="exposure.fresh.c.signin-required" and (.reason|test("^skip: application ingress unavailable")))'

# An absent mandatory row makes the run INCOMPLETE.
d=$(case_dir absent-mandatory)
grep -v -F 'upgrade.outage' "${d}/results.tsv" > "${d}/r" && mv "${d}/r" "${d}/results.tsv"
expect "${d}" 3 '.overall=="INCOMPLETE" and .upgrade=="INCOMPLETE" and any(.incomplete[]; .id=="upgrade.outage" and (.reason|startswith("absent")))'

# A PASS without the required evidence does not count.
d=$(case_dir evidence-missing)
sed -i -E 's/^(PASS\tmandatory\texposure\.active\.before\.a\.backend\t([^\t]*\t){5})[^\t]*$/\1backend looked fine/' "${d}/results.tsv"
expect "${d}" 3 'any(.incomplete[]; .id=="exposure.active.before.a.backend" and (.reason|startswith("evidence missing")))'

# An optional check may be skipped.
d=$(case_dir optional-skip)
sed -i -E 's/^PASS(\toptional\tafter\.database\t)/SKIP\1/' "${d}/results.tsv"
expect "${d}" 0 '.overall=="PASS" and .qualifies'

# A phase run alone, or run again, makes the run partial.
d=$(case_dir partial)
printf 'fresh\tsingle\tbuild-1\tverified\n' >> "${d}/phases.log"
expect "${d}" 3 '.overall=="INCOMPLETE" and (.complete|not) and (.qualifies|not) and (.partial_reasons|length>0)'
d=$(case_dir other-build)
sed -i 's/^BUILD_ID=build-1$/BUILD_ID=build-2/' "${d}/env"
expect "${d}" 3 '(.complete|not) and any(.partial_reasons[]; test("different build"))'
d=$(case_dir digests-changed)
printf '{"gateway":"sha256:other","controller":"sha256:c","api":"sha256:a"}\n' > "${d}/digests-fresh.json"
expect "${d}" 3 '(.complete|not) and any(.partial_reasons[]; test("digests changed"))'

# A diagnostic target may pass but never qualifies; broker hops are optional there.
d=$(case_dir diagnostic)
printf 'RUN_DRIVER=openshift-pr\n' > "${d}/run"
grep -v -F 'exposure.tls.broker-hops' "${d}/results.tsv" > "${d}/r" && mv "${d}/r" "${d}/results.tsv"
expect "${d}" 0 '.overall=="PASS" and .target_kind=="diagnostic" and (.qualifies|not)'
d=$(case_dir unapproved-cluster)
printf 'some-other-cluster\n' > "${d}/fixture-clusters"
expect "${d}" 0 '.target_kind=="diagnostic" and (.qualifies|not)'
# A failed broker hop on a diagnostic target is information only (CICD-UPQ-09.03).
d=$(case_dir diagnostic-broker-fail)
printf 'RUN_DRIVER=openshift-pr\n' > "${d}/run"
grep -v -F 'exposure.tls.broker-hops' "${d}/results.tsv" > "${d}/r" && mv "${d}/r" "${d}/results.tsv"
UPGRADE_TEST_DIR="${d}" bash -c 'source "$1/lib.sh"; check exposure.tls.broker-hops 1 "classical X25519 to github.com"' _ "${dir}" 2>/dev/null
expect "${d}" 0 '.overall=="PASS" and (.failed|length)==0'
# On a qualification target the broker hops are mandatory, and a FAIL counts.
d=$(case_dir broker-fail)
grep -v -F 'exposure.tls.broker-hops' "${d}/results.tsv" > "${d}/r" && mv "${d}/r" "${d}/results.tsv"
UPGRADE_TEST_DIR="${d}" bash -c 'source "$1/lib.sh"; check exposure.tls.broker-hops 1 "classical X25519 to github.com"' _ "${dir}" 2>/dev/null
expect "${d}" 1 '.exposure=="FAIL" and (.failed|index("exposure.tls.broker-hops"))'
# On a qualification target the broker hops are mandatory.
d=$(case_dir broker-hops)
grep -v -F 'exposure.tls.broker-hops' "${d}/results.tsv" > "${d}/r" && mv "${d}/r" "${d}/results.tsv"
expect "${d}" 3 'any(.incomplete[]; .id=="exposure.tls.broker-hops")'

# A phase run without certificate verification cannot qualify (CICD-UPQ-09).
d=$(case_dir insecure-tls)
sed -i -E 's/^(signin\t.*)\tverified$/\1\tinsecure/' "${d}/phases.log"
expect "${d}" 0 '.overall=="PASS" and (.qualifies|not) and .target_kind=="diagnostic" and .unverified_tls_phases==["signin"]'
d=$(case_dir tls-unrecorded)
sed -i -E 's/\tverified$//' "${d}/phases.log"
expect "${d}" 0 '(.qualifies|not) and .target_kind=="diagnostic" and (.unverified_tls_phases|length)==16'

# An unlisted check id is a harness bug and fails.
d=$(case_dir unlisted)
UPGRADE_TEST_DIR="${d}" bash -c 'set -u; source "$1/lib.sh"; check no.such.check 0 fine' _ "${dir}" 2>/dev/null
expect "${d}" 1 '.overall=="FAIL" and (.unlisted_results|index("no.such.check"))'

# No results at all: INCOMPLETE, never PASS.
d=$(case_dir empty)
: > "${d}/results.tsv"
rm -f "${d}/phases.log"
expect "${d}" 3 '.overall=="INCOMPLETE" and .exposure=="INCOMPLETE" and (.incomplete|length)==(.required_checks - 1)'

# Redaction (CICD-UPQ-13): credentials go, names and run-unique values stay.
d=$(case_dir redaction)
jwt="eyJhbGciOiJSUzI1NiJ9.eyJzdWIiOiJ1c2VyIn0.c2lnbmF0dXJl"
UPGRADE_TEST_DIR="${d}" bash -c 'source "$1/lib.sh"; check exposure.signin.cookies 0 "$2"' _ "${dir}" \
  "Set-Cookie: __Host-hs_session=s3ss10nvalue; Path=/; Secure; HttpOnly; status=302 marker=route-s-web-0123456789 service_exposure_state=enabled state=0auth5tate" 2>/dev/null
UPGRADE_TEST_DIR="${d}" bash -c 'source "$1/lib.sh"; check exposure.signin.spoofed-stripped 0 "$2"' _ "${dir}" \
  "Authorization: Bearer ${jwt} Cookie: _oauth2_proxy=c00k1e access_token=t0k3n client_secret=cl13nt X-HyperShell-User-ID: u1" 2>/dev/null
UPGRADE_TEST_DIR="${d}" bash -c 'source "$1/lib.sh"; check exposure.signin.identity-headers 0 "$2"' _ "${dir}" \
  "proxy-authorization: basic dXNlcjpwYXNz x-forwarded-access-token: 0paqu3 X-Auth-Request-Access-Token: 4ccess token: r4wt0k client_secret: s3cr3tv" 2>/dev/null
for leaked in 0auth5tate s3ss10nvalue "${jwt}" c00k1e t0k3n cl13nt dXNlcjpwYXNz 0paqu3 4ccess r4wt0k s3cr3tv; do
  if grep -qF -- "${leaked}" "${d}/results.tsv"; then fail "redaction left a credential in results.tsv"; fi
done
for kept in '__Host-hs_session=[REDACTED]' 'Secure; HttpOnly' 'status=302' 'marker=route-s-web-0123456789' \
  'service_exposure_state=enabled' 'Authorization: [REDACTED]' 'Cookie: [REDACTED]' 'access_token=[REDACTED]' 'X-HyperShell-User-ID: u1'; do
  grep -qF -- "${kept}" "${d}/results.tsv" || fail "redaction removed ${kept}"
done
key="PRIVATE KEY"
printf -- '-----BEGIN EC %s-----\nAAAA\n-----END EC %s-----\nsha256 fingerprint AB:CD\n' "${key}" "${key}" | redact > "${tmp}/pem"
grep -q 'AAAA' "${tmp}/pem" && fail "redaction left a private key"
grep -q 'fingerprint AB:CD' "${tmp}/pem" || fail "redaction removed a fingerprint"

# Report rendering shows the verdicts and never claims a pass the verdict lacks.
for c in pass skipped-mandatory diagnostic; do
  python3 "${dir}/render.py" "${tmp}/${c}" >/dev/null 2>&1 || fail "render.py failed on ${c}"
done
grep -q 'Service exposure: PASS' "${tmp}/pass/comment.md" || fail "comment.md lacks the service exposure verdict"
grep -q 'qualifies this bump' "${tmp}/pass/comment.md" || fail "comment.md lacks the qualification statement"
grep -q 'INCOMPLETE' "${tmp}/skipped-mandatory/comment.md" || fail "comment.md hides an INCOMPLETE verdict"
grep -q 'exposure.fresh.c.signin-required' "${tmp}/skipped-mandatory/comment.md" || fail "comment.md lacks the incomplete check"
grep -q 'diagnostic' "${tmp}/diagnostic/comment.md" || fail "comment.md lacks the target kind"
grep -q 'Service exposure' "${tmp}/pass/report.html" || fail "report.html lacks the service exposure verdict"

# Cluster allowlist (CICD-UPQ-04).
mcs='{"items":[{"name":"hyp0-spoke1","capabilities":["cloud/aws"]},{"name":"hyp0-spoke2","capabilities":["cloud/aws"]},{"name":"other","capabilities":["cloud/gcp"]}]}'
scope() { # scope <driver> <allowed> [placement]
  UPGRADE_TEST_DRIVER=$1 UPGRADE_TEST_ALLOWED_CLUSTERS=$2 UPGRADE_TEST_PLACEMENT=${3:-} cluster_scope_problems "${mcs}"
}
[[ -n "$(scope generic '')" ]] || fail "a blank allowlist was accepted"
[[ -n "$(scope generic '  ')" ]] || fail "a whitespace allowlist was accepted"
[[ "$(scope generic 'hyp0-spoke1' cloud/aws)" == *"selects cluster hyp0-spoke2"* ]] || fail "placement outside the allowlist was accepted"
[[ "$(scope generic 'hyp0-spoke1,other' cloud/aws)" == *"other, which is not an approved"* ]] || fail "an unapproved generic cluster was accepted"
[[ -z "$(scope generic 'hyp0-spoke1, hyp0-spoke2' cloud/aws)" ]] || fail "a valid allowlist was refused"
[[ "$(scope openshift-pr 'pr-cluster')" == *"not registered"* ]] || fail "an unregistered PR cluster was accepted"
[[ -z "$(scope openshift-pr 'other' cloud/gcp)" ]] || fail "a registered PR cluster was refused"
[[ -z "$(scope kind '')" ]] || fail "Kind needs no allowlist"

echo 'upgrade-test verdict: passed'

#!/usr/bin/env bash
# Tests for .hypershell/execute-sdlc/ci-broker-exchange.sh with a fake curl:
# Verifies: SDLC-HOST-08.06
# transient failures are retried with a fresh GitHub OIDC token each time, a 4xx
# denial is not retried, a 403 has its own exit code, tokens never reach stdout,
# and the request goes only to the CI token broker.
set -euo pipefail
root="$(cd "$(dirname "$0")/.." && pwd)"
tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
mkdir -p "$tmp/bin"
cat > "$tmp/bin/curl" <<'SH'
#!/usr/bin/env bash
# Fake curl. SCENARIO: comma-separated outcomes consumed in order per call:
#   down = connection failure (exit 7), 503, 400, 403, ok
out=""; url=""; data=""
while [ $# -gt 0 ]; do case "$1" in -o) out=$2; shift 2;; --data) data=$2; shift 2;; -w|-H|-X|--connect-timeout|--max-time) shift 2;; -*) shift;; *) url=$1; shift;; esac; done
n=$(cat "$STATE" 2>/dev/null || echo 0); echo $((n+1)) > "$STATE"
echo "$url" >> "$STATE.urls"
case "$data" in @*) cp "${data#@}" "$STATE.last-request"; jq -r .subject_token "${data#@}" >> "$STATE.used";; esac
outcome=$(echo "$SCENARIO" | cut -d, -f$((n+1)))
case "$outcome" in
  down) echo "Failed to connect" >&2; printf '000'; exit 7;;
  503) echo '{"kind":"Error","code":"ci_broker_unavailable","reason":"busy"}' > "$out"; printf '503';;
  400) echo '{"kind":"Error","code":"ci_token_request_invalid","reason":"bad audience"}' > "$out"; printf '400';;
  403) echo '{"kind":"Error","code":"ci_token_rejected","reason":"denied"}' > "$out"; printf '403';;
  ok) case "$url" in *audience=*) echo "{\"value\":\"SUBJECTJWT$n\"}" > "$out";;
        *) echo '{"access_token":"ACCESSTOKEN","token_type":"Bearer","expires_in":180,"audience":"hypershell-api"}' > "$out";; esac; printf '200';;
esac
SH
chmod +x "$tmp/bin/curl"
export PATH="$tmp/bin:$PATH" ACTIONS_ID_TOKEN_REQUEST_URL='https://gh/token?x=1' ACTIONS_ID_TOKEN_REQUEST_TOKEN=req \
  FLEET_AUD=openshell-fleet HYPERSHELL_API_URL=https://api.example.com/ CI_PROVIDER=github-actions \
  BROKER_AUDIENCE=hypershell-api BROKER_SERVICE_ACCOUNT=fullsend-hosted FULLSEND_EXCHANGE_DELAY=0
script="$root/.hypershell/execute-sdlc/ci-broker-exchange.sh"
run() {
  : > "$tmp/state"; : > "$tmp/state.used"; : > "$tmp/state.urls"; rm -f "$tmp/state.last-request"
  STATE="$tmp/state" SCENARIO=$1 bash "$script" "$tmp/out" >"$tmp/stdout" 2>"$tmp/stderr"
}

# Transient: OIDC call down once, then two broker 503s, then success. Every
# broker attempt mints a fresh OIDC token (the broker accepts a token once).
rm -f "$tmp/out"; run "down,ok,503,ok,503,ok,ok" || { echo "FAIL: transient failures not retried"; cat "$tmp/stderr"; exit 1; }
[ "$(cat "$tmp/out")" = ACCESSTOKEN ] || { echo "FAIL: token not written"; exit 1; }
[ "$(stat -c %a "$tmp/out")" = 600 ] || { echo "FAIL: token file not mode 600"; exit 1; }
grep -q 'retrying' "$tmp/stderr" || { echo "FAIL: retries not reported"; exit 1; }
! grep -v '::add-mask::' "$tmp/stdout" | grep -q -E 'ACCESSTOKEN|SUBJECTJWT' || { echo "FAIL: token printed"; exit 1; }
[ "$(cat "$tmp/state")" = 7 ] || { echo "FAIL: expected 7 calls"; exit 1; }
[ "$(wc -l < "$tmp/state.used")" = 3 ] || { echo "FAIL: expected 3 broker attempts"; exit 1; }
[ "$(sort -u "$tmp/state.used" | wc -l)" = 3 ] || { echo "FAIL: a retry resent an OIDC token"; cat "$tmp/state.used"; exit 1; }
[ "$(tail -n1 "$tmp/state.used")" = SUBJECTJWT5 ] || { echo "FAIL: the written token is not from the third attempt"; exit 1; }
# Only the GitHub token endpoint and the broker are called.
[ "$(grep -v -c -e '^https://gh/token?x=1&audience=openshell-fleet$' -e '^https://api.example.com/api/hypershell/v1/ci/token$' "$tmp/state.urls")" = 0 ] \
  || { echo "FAIL: unexpected URL"; cat "$tmp/state.urls"; exit 1; }
# The broker request carries the provider, audience, and service account.
jq -e '.provider == "github-actions" and .audience == "hypershell-api" and .service_account == "fullsend-hosted" and (keys | length) == 4' \
  "$tmp/state.last-request" >/dev/null || { echo "FAIL: broker request body"; cat "$tmp/state.last-request"; exit 1; }

# A CITrust exchange sends no service_account.
rm -f "$tmp/out"; BROKER_SERVICE_ACCOUNT="" BROKER_AUDIENCE=gw-1 run "ok,ok" || { echo "FAIL: CITrust exchange"; cat "$tmp/stderr"; exit 1; }
jq -e '.audience == "gw-1" and (has("service_account") | not)' "$tmp/state.last-request" >/dev/null \
  || { echo "FAIL: CITrust request body"; cat "$tmp/state.last-request"; exit 1; }

# Denial: a 400 fails at once with the broker's code, and is not retried.
rm -f "$tmp/out"; rc=0; run "ok,400,ok" || rc=$?
[ "$rc" = 1 ] || { echo "FAIL: 400 exit ${rc}, want 1"; exit 1; }
[ "$(cat "$tmp/state")" = 2 ] || { echo "FAIL: 4xx was retried"; exit 1; }
grep -q 'ci_token_request_invalid' "$tmp/stderr" || { echo "FAIL: broker error not shown"; exit 1; }
[ ! -e "$tmp/out" ] || { echo "FAIL: token file written on denial"; exit 1; }

# Refusal: a 403 exits 3 so the workflow can report the disabled or untrusting account.
rm -f "$tmp/out"; rc=0; run "ok,403,ok" || rc=$?
[ "$rc" = 3 ] || { echo "FAIL: 403 exit ${rc}, want 3"; exit 1; }
[ "$(cat "$tmp/state")" = 2 ] || { echo "FAIL: 403 was retried"; exit 1; }
grep -q 'ci_token_rejected' "$tmp/stderr" || { echo "FAIL: broker refusal not shown"; exit 1; }
! grep -q 'SUBJECTJWT' "$tmp/stderr" || { echo "FAIL: token in the error"; exit 1; }

# Exhaustion: the broker down every time fails after the configured attempts.
rc=0; FULLSEND_EXCHANGE_ATTEMPTS=3 run "ok,down,ok,down,ok,down,ok" || rc=$?
[ "$rc" = 2 ] || { echo "FAIL: exhausted retries exit ${rc}, want 2"; exit 1; }
grep -q 'CI token broker request failed after 3 attempts' "$tmp/stderr" || { echo "FAIL: exhaustion not reported"; cat "$tmp/stderr"; exit 1; }

# A missing setting fails before any call.
rc=0; CI_PROVIDER="" run "ok,ok" || rc=$?
[ "$rc" = 1 ] || { echo "FAIL: missing CI_PROVIDER exit ${rc}, want 1"; exit 1; }
[ ! -s "$tmp/state" ] || { echo "FAIL: a call was made before the missing setting was rejected"; exit 1; }
grep -q 'CI_PROVIDER is not set' "$tmp/stderr" || { echo "FAIL: missing setting not named"; exit 1; }
echo "ci broker exchange retry: ok"

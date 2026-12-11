#!/usr/bin/env bash
# Tests for .hypershell/execute-sdlc/keyless-exchange.sh with a fake curl:
# Verifies: SDLC-HOST-08.06
# transient failures are retried, a 4xx denial is not, tokens never reach stdout.
set -euo pipefail
root="$(cd "$(dirname "$0")/.." && pwd)"
tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
mkdir -p "$tmp/bin"
cat > "$tmp/bin/curl" <<'SH'
#!/usr/bin/env bash
# Fake curl. SCENARIO: comma-separated outcomes consumed in order per call:
#   down = connection failure (exit 7), 503, 400, ok
out=""; url=""; data=""
while [ $# -gt 0 ]; do case "$1" in -o) out=$2; shift 2;; --data) data=$2; shift 2;; -w|-H|-X|--connect-timeout|--max-time) shift 2;; -*) shift;; *) url=$1; shift;; esac; done
n=$(cat "$STATE" 2>/dev/null || echo 0); echo $((n+1)) > "$STATE"
case "$data" in @*) { sed -n 's/.*subject_token=\([^&]*\).*/\1/p' "${data#@}"; echo; } >> "$STATE.used";; esac
outcome=$(echo "$SCENARIO" | cut -d, -f$((n+1)))
case "$outcome" in
  down) echo "Failed to connect" >&2; printf '000'; exit 7;;
  503) echo '{}' > "$out"; printf '503';;
  400) echo '{"error":"invalid_grant","error_description":"denied"}' > "$out"; printf '400';;
  ok) case "$url" in *audience*) echo "{\"value\":\"SUBJECTJWT$n\"}" > "$out";; *) echo '{"access_token":"ACCESSTOKEN"}' > "$out";; esac; printf '200';;
esac
SH
chmod +x "$tmp/bin/curl"
export PATH="$tmp/bin:$PATH" ACTIONS_ID_TOKEN_REQUEST_URL='https://gh/token?x=1' ACTIONS_ID_TOKEN_REQUEST_TOKEN=req \
  FLEET_AUD=aud KEYCLOAK_URL=https://kc REALM=r REQUESTER=ci-federation IDP_ALIAS=github-actions FULLSEND_EXCHANGE_DELAY=0
run() { : > "$tmp/state"; : > "$tmp/state.used"; STATE="$tmp/state" SCENARIO=$1 bash "$root/.hypershell/execute-sdlc/keyless-exchange.sh" "$tmp/out" >"$tmp/stdout" 2>"$tmp/stderr"; }

# Transient: OIDC call down once, then two Keycloak 503s, then success. Every
# exchange attempt mints a fresh OIDC token (the broker accepts a token once).
rm -f "$tmp/out"; run "down,ok,503,ok,503,ok,ok" || { echo "FAIL: transient failures not retried"; cat "$tmp/stderr"; exit 1; }
[ "$(cat "$tmp/out")" = ACCESSTOKEN ] || { echo "FAIL: token not written"; exit 1; }
[ "$(stat -c %a "$tmp/out")" = 600 ] || { echo "FAIL: token file not mode 600"; exit 1; }
grep -q 'retrying' "$tmp/stderr" || { echo "FAIL: retries not reported"; exit 1; }
! grep -v '::add-mask::' "$tmp/stdout" | grep -q -E 'ACCESSTOKEN|SUBJECTJWT' || { echo "FAIL: token printed"; exit 1; }
[ "$(cat "$tmp/state")" = 7 ] || { echo "FAIL: expected 7 calls"; exit 1; }
[ "$(wc -l < "$tmp/state.used")" = 3 ] || { echo "FAIL: expected 3 exchange attempts"; exit 1; }
[ "$(sort -u "$tmp/state.used" | wc -l)" = 3 ] || { echo "FAIL: a retry resent an OIDC token"; cat "$tmp/state.used"; exit 1; }

# Denial: a 4xx exchange fails at once with Keycloak's reason.
rm -f "$tmp/out"; if run "ok,400,ok"; then echo "FAIL: 4xx accepted"; exit 1; fi
[ "$(cat "$tmp/state")" = 2 ] || { echo "FAIL: 4xx was retried"; exit 1; }
grep -q 'invalid_grant' "$tmp/stderr" || { echo "FAIL: Keycloak error not shown"; exit 1; }
[ ! -e "$tmp/out" ] || { echo "FAIL: token file written on denial"; exit 1; }

# Exhaustion: Keycloak down every time fails after the configured attempts.
if FULLSEND_EXCHANGE_ATTEMPTS=3 run "ok,down,ok,down,ok,down,ok"; then echo "FAIL: exhausted retries succeeded"; exit 1; fi
grep -q 'Keycloak token exchange failed after 3 attempts' "$tmp/stderr" || { echo "FAIL: exhaustion not reported"; cat "$tmp/stderr"; exit 1; }
echo "keyless exchange retry: ok"

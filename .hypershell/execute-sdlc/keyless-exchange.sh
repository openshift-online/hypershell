#!/usr/bin/env bash
# Keyless CI exchange for the hosted Fullsend workflow (SDLC-HOST-08).
#
# Mints the job's GitHub OIDC token and exchanges it at the platform Keycloak,
# writing the access token to OUT_FILE (mode 600). Transient failures (network
# errors, HTTP 5xx and 429) are retried with exponential backoff, so a short
# Keycloak or GitHub outage does not fail the run. A 4xx answer is a real denial:
# it fails at once and prints Keycloak's error and error_description (a failed
# exchange carries no token). Tokens are masked in the Actions log and never
# printed.
#
# Usage: keyless-exchange.sh OUT_FILE
# Env:   ACTIONS_ID_TOKEN_REQUEST_URL, ACTIONS_ID_TOKEN_REQUEST_TOKEN, FLEET_AUD,
#        KEYCLOAK_URL, REALM, REQUESTER, IDP_ALIAS
#        FULLSEND_EXCHANGE_ATTEMPTS (default 5), FULLSEND_EXCHANGE_DELAY (first
#        backoff in seconds, default 5; doubles each retry)
set -uo pipefail

out=${1:?usage: keyless-exchange.sh OUT_FILE}
attempts=${FULLSEND_EXCHANGE_ATTEMPTS:-5}
delay=${FULLSEND_EXCHANGE_DELAY:-5}
work=$(mktemp -d)
chmod 700 "$work"
trap 'rm -rf "$work"' EXIT

# request NAME URL [curl args...]: one HTTP call with retries for transient
# failures. Leaves the body in $work/body and the status in $status.
request() {
  local name=$1 url=$2; shift 2
  local try=1 wait=$delay code
  while :; do
    code=$(curl -sS --connect-timeout 10 --max-time 30 -o "$work/body" -w '%{http_code}' "$@" "$url" 2>"$work/err")
    local rc=$?
    status=$code
    if [ "$rc" -eq 0 ] && [ "${code:0:1}" != 5 ] && [ "$code" != 429 ]; then
      return 0
    fi
    local why="HTTP ${code}"
    [ "$rc" -ne 0 ] && why="curl exit ${rc}: $(tr -d '\n' < "$work/err" | cut -c1-160)"
    if [ "$try" -ge "$attempts" ]; then
      echo "${name} failed after ${try} attempts (${why})" >&2
      return 1
    fi
    echo "${name} attempt ${try}/${attempts} failed (${why}); retrying in ${wait}s" >&2
    sleep "$wait"
    try=$((try + 1)); wait=$((wait * 2))
  done
}

request "GitHub OIDC token" "${ACTIONS_ID_TOKEN_REQUEST_URL}&audience=${FLEET_AUD}" \
  -H "Authorization: bearer ${ACTIONS_ID_TOKEN_REQUEST_TOKEN}" || exit 1
subject=$(jq -r '.value // empty' "$work/body" 2>/dev/null)
[ -n "$subject" ] || { echo "GitHub OIDC token request returned HTTP ${status} with no token" >&2; exit 1; }
echo "::add-mask::${subject}"

printf 'grant_type=%s&client_id=%s&subject_issuer=%s&subject_token_type=%s&subject_token=%s' \
  'urn%3Aietf%3Aparams%3Aoauth%3Agrant-type%3Atoken-exchange' "${REQUESTER}" "${IDP_ALIAS}" \
  'urn%3Aietf%3Aparams%3Aoauth%3Atoken-type%3Ajwt' "${subject}" > "$work/form"
request "Keycloak token exchange" "${KEYCLOAK_URL}/realms/${REALM}/protocol/openid-connect/token" \
  -X POST -H 'Content-Type: application/x-www-form-urlencoded' --data @"$work/form" || exit 1
access=$(jq -r '.access_token // empty' "$work/body" 2>/dev/null)
if [ -z "$access" ]; then
  echo "keyless token exchange failed (HTTP ${status}): $(jq -c '{error, error_description}' "$work/body" 2>/dev/null || echo 'non-JSON response')" >&2
  exit 1
fi
echo "::add-mask::${access}"
umask 077
printf '%s' "$access" > "$out"

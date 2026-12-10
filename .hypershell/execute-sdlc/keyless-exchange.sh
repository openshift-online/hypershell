#!/usr/bin/env bash
# Keyless CI exchange for the hosted Fullsend workflow (SDLC-HOST-08).
#
# Mints the job's GitHub OIDC token and exchanges it at the platform Keycloak,
# writing the access token to OUT_FILE (mode 600). Transient failures (network
# errors, HTTP 5xx and 429) are retried with exponential backoff, so a short
# Keycloak or GitHub outage does not fail the run. Every attempt mints a FRESH
# GitHub OIDC token: the CI token broker accepts each token once (#1294
# Decision 23), so a retry must never resend a token that was already presented.
# A 4xx answer is a real denial: it fails at once and prints Keycloak's error and
# error_description (a failed exchange carries no token). Tokens are masked in
# the Actions log and never printed.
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

# call URL [curl args...]: one HTTP call. Leaves the body in $work/body, the
# status in $status, and a reason in $why. Returns 0 on an answer (2xx-4xx except
# 429), 2 on a transient failure (network error, 5xx, 429).
call() {
  local url=$1; shift
  status=$(curl -sS --connect-timeout 10 --max-time 30 -o "$work/body" -w '%{http_code}' "$@" "$url" 2>"$work/err")
  local rc=$?
  why="HTTP ${status}"
  [ "$rc" -ne 0 ] && why="curl exit ${rc}: $(tr -d '\n' < "$work/err" | cut -c1-160)"
  if [ "$rc" -eq 0 ] && [ "${status:0:1}" != 5 ] && [ "$status" != 429 ]; then
    return 0
  fi
  return 2
}

# attempt: mint a fresh GitHub OIDC token, then exchange it. Returns 0 with the
# access token in $access, 1 on a real denial, 2 on a transient failure.
attempt() {
  step="GitHub OIDC token"
  call "${ACTIONS_ID_TOKEN_REQUEST_URL}&audience=${FLEET_AUD}" \
    -H "Authorization: bearer ${ACTIONS_ID_TOKEN_REQUEST_TOKEN}" || return 2
  local subject
  subject=$(jq -r '.value // empty' "$work/body" 2>/dev/null)
  if [ -z "$subject" ]; then
    echo "GitHub OIDC token request returned HTTP ${status} with no token" >&2
    return 1
  fi
  echo "::add-mask::${subject}"

  step="Keycloak token exchange"
  printf 'grant_type=%s&client_id=%s&subject_issuer=%s&subject_token_type=%s&subject_token=%s' \
    'urn%3Aietf%3Aparams%3Aoauth%3Agrant-type%3Atoken-exchange' "${REQUESTER}" "${IDP_ALIAS}" \
    'urn%3Aietf%3Aparams%3Aoauth%3Atoken-type%3Ajwt' "${subject}" > "$work/form"
  call "${KEYCLOAK_URL}/realms/${REALM}/protocol/openid-connect/token" \
    -X POST -H 'Content-Type: application/x-www-form-urlencoded' --data @"$work/form" || return 2
  rm -f "$work/form"
  access=$(jq -r '.access_token // empty' "$work/body" 2>/dev/null)
  if [ -z "$access" ]; then
    echo "keyless token exchange failed (HTTP ${status}): $(jq -c '{error, error_description}' "$work/body" 2>/dev/null || echo 'non-JSON response')" >&2
    return 1
  fi
  return 0
}

try=1; wait=$delay
while :; do
  attempt; rc=$?
  [ "$rc" -eq 0 ] && break
  [ "$rc" -eq 1 ] && exit 1
  if [ "$try" -ge "$attempts" ]; then
    echo "${step} failed after ${try} attempts (${why})" >&2
    exit 1
  fi
  echo "${step} attempt ${try}/${attempts} failed (${why}); retrying in ${wait}s with a fresh GitHub OIDC token" >&2
  sleep "$wait"
  try=$((try + 1)); wait=$((wait * 2))
done

echo "::add-mask::${access}"
umask 077
printf '%s' "$access" > "$out"

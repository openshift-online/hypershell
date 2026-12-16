#!/usr/bin/env bash
# CI token broker exchange for GitHub Actions (PLAT-CITR-17, PLAT-CITR-22).
#
# Mints the job's GitHub OIDC token and posts it to the HyperShell CI token
# broker, POST ${HYPERSHELL_API_URL}/api/hypershell/v1/ci/token, writing the
# access token to OUT_FILE (mode 600). This is the only way the hosted Fullsend
# workflow (SDLC-HOST-08) and the CI federation test workflows get a HyperShell or
# gateway token; there is no fallback to a direct Keycloak exchange.
#
# Transient failures (network errors, HTTP 5xx and 429) are retried with
# exponential backoff and a per-request timeout, so a short broker or GitHub
# outage does not fail the run. Every attempt mints a FRESH GitHub OIDC token:
# the broker accepts each CI token once (#1294 Decision 23), so a retry never
# resends a token that was already presented. A 4xx answer is a denial: it fails
# at once and prints the broker's error code and reason (a refused request
# carries no token). Tokens are masked in the Actions log and never printed.
# A broker token lives at most 180 seconds and has no refresh token: run this
# again for a new one.
#
# Usage: ci-broker-exchange.sh OUT_FILE
# Env:   ACTIONS_ID_TOKEN_REQUEST_URL, ACTIONS_ID_TOKEN_REQUEST_TOKEN
#        HYPERSHELL_API_URL      public API URL of the broker
#        CI_PROVIDER             CIProvider name (for example github-actions)
#        FLEET_AUD               audience of the GitHub OIDC token (the CIProvider audience)
#        BROKER_AUDIENCE         hypershell-api, hypershell-sdlc-telemetry, or a gateway ID
#        BROKER_SERVICE_ACCOUNT  optional PlatformServiceAccount name (PLAT-PSA-25);
#                                unset for a CITrust exchange
#        FULLSEND_EXCHANGE_ATTEMPTS (default 5), FULLSEND_EXCHANGE_DELAY (first
#        backoff in seconds, default 5; doubles each retry)
# Exit:  0 token written; 3 the broker refused with 403 (the account is disabled
#        or does not trust the run); 1 any other denial, invalid answer, or missing
#        setting; 2 transient failures on every attempt.
set -uo pipefail

out=${1:?usage: ci-broker-exchange.sh OUT_FILE}
for name in ACTIONS_ID_TOKEN_REQUEST_URL ACTIONS_ID_TOKEN_REQUEST_TOKEN HYPERSHELL_API_URL CI_PROVIDER FLEET_AUD BROKER_AUDIENCE; do
  if [ -z "${!name:-}" ]; then
    echo "ci-broker-exchange: ${name} is not set" >&2
    exit 1
  fi
done
attempts=${FULLSEND_EXCHANGE_ATTEMPTS:-5}
delay=${FULLSEND_EXCHANGE_DELAY:-5}
broker="${HYPERSHELL_API_URL%/}/api/hypershell/v1/ci/token"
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

# attempt: mint a fresh GitHub OIDC token, then post it to the broker. Returns 0
# with the access token in $access, 1 or 3 on a denial, 2 on a transient failure.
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

  step="CI token broker request"
  # The token goes through the environment, not the command line.
  SUBJECT_TOKEN="$subject" jq -n \
    --arg provider "$CI_PROVIDER" --arg audience "$BROKER_AUDIENCE" --arg sa "${BROKER_SERVICE_ACCOUNT:-}" \
    '{provider: $provider, subject_token: env.SUBJECT_TOKEN, audience: $audience}
     + (if $sa != "" then {service_account: $sa} else {} end)' > "$work/request"
  call "$broker" -X POST -H 'Content-Type: application/json' -H 'Accept: application/json' \
    --data @"$work/request"
  local sent=$?
  # The broker accepts each CI token once: empty the request file at once, on
  # success and failure, so the presented token does not stay on disk until exit.
  : > "$work/request"
  [ "$sent" -ne 0 ] && return 2
  access=$(jq -r 'select(type == "object") | .access_token // empty' "$work/body" 2>/dev/null)
  if [ -n "$access" ] && [ "${status:0:1}" = 2 ]; then
    return 0
  fi
  access=""
  echo "the CI token broker refused the ${BROKER_AUDIENCE} token (HTTP ${status}): $(jq -c 'select(type == "object") | {code, reason}' "$work/body" 2>/dev/null || echo 'non-JSON response')" >&2
  [ "$status" = 403 ] && return 3
  return 1
}

try=1; wait=$delay
while :; do
  attempt; rc=$?
  [ "$rc" -eq 0 ] && break
  [ "$rc" -ne 2 ] && exit "$rc"
  if [ "$try" -ge "$attempts" ]; then
    echo "${step} failed after ${try} attempts (${why})" >&2
    exit 2
  fi
  echo "${step} attempt ${try}/${attempts} failed (${why}); retrying in ${wait}s with a fresh GitHub OIDC token" >&2
  sleep "$wait"
  try=$((try + 1)); wait=$((wait * 2))
done

echo "::add-mask::${access}"
umask 077
printf '%s' "$access" > "$out"

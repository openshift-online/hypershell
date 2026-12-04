#!/usr/bin/env bash
# Stage hosted-Fullsend GitHub App keys from AWS Secrets Manager (SDLC-HOST-07).
# Usage: hosted-keys.sh <role>...   (requires AWS credentials from OIDC -> STS)
#
# For each role it reads the secret ${FULLSEND_AWS_SECRET_PREFIX}<role>
# ({app_id, client_id, slug, private_key}), writes the key to
# ${KEY_DIR}/<role>.pem (mode 0600), and exports
# FULLSEND_<ROLE>_APP_CLIENT_ID and FULLSEND_<ROLE>_APP_KEY_FILE to later steps.
# A role whose secret does not exist is skipped (the run validates what it
# needs). The key value is never printed.
set -euo pipefail

: "${FULLSEND_AWS_SECRET_PREFIX:?FULLSEND_AWS_SECRET_PREFIX must be set}"
: "${KEY_DIR:?KEY_DIR must be set}"
umask 077
mkdir -p "${KEY_DIR}"

for role in "$@"; do
  upper="$(tr '[:lower:]' '[:upper:]' <<<"${role}")"
  secret="${FULLSEND_AWS_SECRET_PREFIX}${role}"
  if ! value="$(aws secretsmanager get-secret-value --secret-id "${secret}" --query SecretString --output text 2>"${KEY_DIR}/.err")"; then
    if grep -q ResourceNotFoundException "${KEY_DIR}/.err"; then
      echo "no secret ${secret}; ${role} App not configured"
      continue
    fi
    echo "::error::reading ${secret} failed: $(head -c 300 "${KEY_DIR}/.err")"
    exit 1
  fi
  client_id="$(jq -r '.client_id // empty' <<<"${value}")"
  jq -r '.private_key // empty' <<<"${value}" > "${KEY_DIR}/${role}.pem"
  unset value
  if [ -z "${client_id}" ] || [ ! -s "${KEY_DIR}/${role}.pem" ]; then
    echo "::error::${secret} lacks client_id or private_key"
    exit 1
  fi
  {
    echo "FULLSEND_${upper}_APP_CLIENT_ID=${client_id}"
    echo "FULLSEND_${upper}_APP_KEY_FILE=${KEY_DIR}/${role}.pem"
  } >> "${GITHUB_ENV:-/dev/null}"
  export "FULLSEND_${upper}_APP_CLIENT_ID=${client_id}" "FULLSEND_${upper}_APP_KEY_FILE=${KEY_DIR}/${role}.pem"
  echo "staged ${role} App key (client ${client_id})"
done
rm -f "${KEY_DIR}/.err"

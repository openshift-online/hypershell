#!/usr/bin/env bash
# Stage hosted-Fullsend credentials from AWS Secrets Manager on the runner
# (SDLC-HOST-07/09/10). Requires AWS credentials from GitHub OIDC -> STS.
# Usage: hosted-keys.sh <name>...
#
#   triage|coder|review|dispatch
#       Secret ${FULLSEND_AWS_SECRET_PREFIX}<role> ({app_id, client_id, slug,
#       private_key}). Writes ${KEY_DIR}/<role>.pem and exports
#       FULLSEND_<ROLE>_APP_CLIENT_ID / FULLSEND_<ROLE>_APP_KEY_FILE.
#   vertex
#       Secret ${FULLSEND_AWS_SECRET_ROOT}vertex (a Google service-account key
#       JSON). Writes ${KEY_DIR}/vertex.json and exports
#       HYPERSHELL_VERTEX_CREDENTIALS_FILE. The file is loaded into the
#       gateway's Vertex provider as refresh material; it never enters a sandbox.
#   jira
#       Secret ${FULLSEND_AWS_SECRET_ROOT}jira ({email, api_token}). Writes the
#       token to ${KEY_DIR}/jira-token and exports JIRA_EMAIL,
#       JIRA_API_BASE_URL (https://api.atlassian.com/ex/jira/<cloudId>; set
#       JIRA_CLOUD_ID to skip the lookup) and HYPERSHELL_JIRA_TOKEN_FILE. The
#       token reaches the gateway's Jira provider only; the sandbox sees a
#       placeholder.
#
# A missing secret is skipped (the run validates what it needs). Secret values
# are never printed. KEY_DIR is removed by the workflow when the job ends.
set -euo pipefail

: "${FULLSEND_AWS_SECRET_PREFIX:?FULLSEND_AWS_SECRET_PREFIX must be set}"
: "${KEY_DIR:?KEY_DIR must be set}"
SECRET_ROOT="${FULLSEND_AWS_SECRET_ROOT:-hypershell/fullsend/}"
umask 077
mkdir -p "${KEY_DIR}"
errors="${KEY_DIR}/.aws-error"

export_var() {
  echo "$1=$2" >> "${GITHUB_ENV:-/dev/null}"
  export "$1=$2"
}

read_secret() { # name -> stdout; returns 3 when the secret does not exist
  if aws secretsmanager get-secret-value --secret-id "$1" --query SecretString --output text 2>"${errors}"; then
    return 0
  fi
  if grep -q -E 'ResourceNotFoundException|can.t find the specified secret value' "${errors}"; then
    return 3
  fi
  echo "::error::reading $1 failed: $(head -c 300 "${errors}")" >&2
  return 1
}

for name in "$@"; do
  upper="$(tr '[:lower:]' '[:upper:]' <<<"${name}")"
  case "${name}" in
    vertex|jira) secret="${SECRET_ROOT}${name}" ;;
    *) secret="${FULLSEND_AWS_SECRET_PREFIX}${name}" ;;
  esac
  rc=0
  value="$(read_secret "${secret}")" || rc=$?
  if [ "${rc}" -eq 3 ]; then
    echo "no value in ${secret}; ${name} not configured"
    continue
  elif [ "${rc}" -ne 0 ]; then
    exit 1
  fi
  case "${name}" in
    vertex)
      printf '%s' "${value}" > "${KEY_DIR}/vertex.json"
      unset value
      if [ "$(jq -r '.type // empty' "${KEY_DIR}/vertex.json")" != service_account ]; then
        echo "::error::${secret} is not a Google service-account key"
        exit 1
      fi
      export_var HYPERSHELL_VERTEX_CREDENTIALS_FILE "${KEY_DIR}/vertex.json"
      echo "staged Vertex refresh material ($(jq -r .client_email "${KEY_DIR}/vertex.json"))"
      ;;
    jira)
      email="$(jq -r '.email // empty' <<<"${value}")"
      jq -r '.api_token // empty' <<<"${value}" > "${KEY_DIR}/jira-token"
      unset value
      if [ -z "${email}" ] || [ ! -s "${KEY_DIR}/jira-token" ]; then
        echo "::error::${secret} lacks email or api_token"
        exit 1
      fi
      # The scoped service-account token is accepted only on the Atlassian API
      # gateway, addressed by the site's (public) cloud ID.
      site="${JIRA_SITE_URL:-https://redhat.atlassian.net}"
      cloud_id="${JIRA_CLOUD_ID:-}"
      [ -n "${cloud_id}" ] || cloud_id="$(curl -fsS "${site}/_edge/tenant_info" | jq -r '.cloudId // empty')"
      [ -n "${cloud_id}" ] || { echo "::error::cannot resolve the Jira cloud ID for ${site}"; exit 1; }
      export_var JIRA_EMAIL "${email}"
      export_var JIRA_API_BASE_URL "https://api.atlassian.com/ex/jira/${cloud_id}"
      export_var HYPERSHELL_JIRA_TOKEN_FILE "${KEY_DIR}/jira-token"
      echo "staged Jira credential (${email}, cloud ${cloud_id})"
      ;;
    *)
      client_id="$(jq -r '.client_id // empty' <<<"${value}")"
      jq -r '.private_key // empty' <<<"${value}" > "${KEY_DIR}/${name}.pem"
      unset value
      if [ -z "${client_id}" ] || [ ! -s "${KEY_DIR}/${name}.pem" ]; then
        echo "::error::${secret} lacks client_id or private_key"
        exit 1
      fi
      export_var "FULLSEND_${upper}_APP_CLIENT_ID" "${client_id}"
      export_var "FULLSEND_${upper}_APP_KEY_FILE" "${KEY_DIR}/${name}.pem"
      echo "staged ${name} App key (client ${client_id})"
      ;;
  esac
done

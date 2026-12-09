#!/usr/bin/env bash
# Verifies: SDLC-HOST-02, SDLC-HOST-07, SDLC-HOST-09, SDLC-HOST-10
# Hosted Fullsend dispatch unit tests. No network, gateways, or forge writes.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."
PYTHONDONTWRITEBYTECODE=1 python3 -m unittest discover -s scripts -p test_hosted_dispatch.py
PYTHONDONTWRITEBYTECODE=1 python3 -m unittest discover -s scripts -p test_sdlc_metrics.py
PYTHONDONTWRITEBYTECODE=1 python3 -m unittest discover -s scripts -p test_github_provider.py
PYTHONDONTWRITEBYTECODE=1 python3 -m unittest discover -s scripts -p test_vertex_provider.py

# SDLC-HOST-07: lifecycle hooks prefer a renewed token file over GH_TOKEN, and
# leave GH_TOKEN alone when the variable is unset (local dispatch).
tmp="$(mktemp -d)"
trap 'rm -rf "${tmp}"' EXIT
printf 'renewed' > "${tmp}/token"
got="$(GH_TOKEN=stale FULLSEND_GH_TOKEN_FILE="${tmp}/token" bash -c '. .fullsend/scripts/lib/github.sh; printf %s "${GH_TOKEN}"')"
[ "${got}" = renewed ] || { echo "FAIL: token file not adopted (got ${got})"; exit 1; }
got="$(GH_TOKEN=local bash -c 'unset FULLSEND_GH_TOKEN_FILE; . .fullsend/scripts/lib/github.sh; printf %s "${GH_TOKEN}"')"
[ "${got}" = local ] || { echo "FAIL: GH_TOKEN changed without a token file"; exit 1; }
: > "${tmp}/empty"
got="$(GH_TOKEN=kept FULLSEND_GH_TOKEN_FILE="${tmp}/empty" bash -c '. .fullsend/scripts/lib/github.sh; printf %s "${GH_TOKEN}"')"
[ "${got}" = kept ] || { echo "FAIL: empty token file replaced GH_TOKEN"; exit 1; }
echo "token file adoption: ok"

# SDLC-HOST-07: App keys are staged from AWS Secrets Manager (fake aws CLI).
fake="${tmp}/bin"; mkdir -p "${fake}"
cat > "${fake}/aws" <<'FAKE'
#!/usr/bin/env bash
case "$*" in
  *"--secret-id p/dispatch"*) printf '%s\n' '{"app_id":1,"client_id":"Iv1.d","slug":"s","private_key":"-----BEGIN KEY-----\nabc\n-----END KEY-----\n"}' ;;
  *"--secret-id r/vertex"*) printf '%s\n' '{"type":"service_account","client_email":"v@p.iam.gserviceaccount.com","private_key":"VPK"}' ;;
  *"--secret-id r/jira"*) printf '%s\n' '{"email":"bot@example.com","api_token":"JIRATOK"}' ;;
  *) echo "An error occurred (ResourceNotFoundException)" >&2; exit 254 ;;
esac
FAKE
chmod +x "${fake}/aws"
env_file="${tmp}/github_env"; : > "${env_file}"
out="$(PATH="${fake}:${PATH}" FULLSEND_AWS_SECRET_PREFIX=p/ FULLSEND_AWS_SECRET_ROOT=r/ JIRA_CLOUD_ID=cloud-123 KEY_DIR="${tmp}/keys" GITHUB_ENV="${env_file}" \
  bash .hypershell/execute-sdlc/hosted-keys.sh dispatch coder vertex jira)"
grep -q 'FULLSEND_DISPATCH_APP_CLIENT_ID=Iv1.d' "${env_file}" || { echo "FAIL: client id not exported"; exit 1; }
grep -q 'BEGIN KEY' "${tmp}/keys/dispatch.pem" || { echo "FAIL: key not staged"; exit 1; }
[ "$(stat -c %a "${tmp}/keys/dispatch.pem")" = 600 ] || { echo "FAIL: key file not private"; exit 1; }
grep -q 'coder not configured' <<<"${out}" || { echo "FAIL: missing secret not skipped"; exit 1; }
! grep -q -E 'abc|VPK|JIRATOK' <<<"${out}" || { echo "FAIL: secret printed"; exit 1; }
grep -q '"type":"service_account"' "${tmp}/keys/vertex.json" || { echo "FAIL: vertex key not staged"; exit 1; }
grep -q "HYPERSHELL_VERTEX_CREDENTIALS_FILE=${tmp}/keys/vertex.json" "${env_file}" || { echo "FAIL: vertex path not exported"; exit 1; }
[ "$(cat "${tmp}/keys/jira-token")" = JIRATOK ] || { echo "FAIL: jira token not staged"; exit 1; }
grep -q 'JIRA_EMAIL=bot@example.com' "${env_file}" || { echo "FAIL: jira email not exported"; exit 1; }
grep -q 'JIRA_API_BASE_URL=https://api.atlassian.com/ex/jira/cloud-123' "${env_file}" || { echo "FAIL: jira API base not exported"; exit 1; }
! grep -q JIRATOK "${env_file}" || { echo "FAIL: jira token leaked into GITHUB_ENV"; exit 1; }
echo "AWS key staging: ok"

# SDLC-HOST-09: the runner exports GOOGLE_APPLICATION_CREDENTIALS only to satisfy
# fullsend's host-side Vertex check. No harness may mount or forward it into a sandbox.
root="$(cd "$(dirname "$0")/.." && pwd)"
! grep -n 'GOOGLE_APPLICATION_CREDENTIALS' "${root}"/.fullsend/harness/*.yaml || { echo "FAIL: a harness forwards GOOGLE_APPLICATION_CREDENTIALS into the sandbox"; exit 1; }
# ...and the variable the runner passes to fullsend names a placeholder, never the staged key.
! grep -n 'GOOGLE_APPLICATION_CREDENTIALS="${HYPERSHELL_VERTEX_CREDENTIALS_FILE}"' "${root}/.github/workflows/fullsend.yml" || { echo "FAIL: fullsend run receives the real Vertex key"; exit 1; }
grep -q 'GOOGLE_APPLICATION_CREDENTIALS="${gac_placeholder}"' "${root}/.github/workflows/fullsend.yml" || { echo "FAIL: fullsend run does not receive the placeholder"; exit 1; }
# The agent's exit status must be captured immediately after fullsend run.
grep -A1 -E '^\s+fullsend run "\$\{agent\}"' "${root}/.github/workflows/fullsend.yml" | grep -q 'agent_rc=\$?' || { echo "FAIL: agent_rc is not captured right after fullsend run"; exit 1; }
echo "Harness credential isolation and exit status: ok"

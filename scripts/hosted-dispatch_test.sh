#!/usr/bin/env bash
# Verifies: SDLC-HOST-02, SDLC-HOST-07
# Hosted Fullsend dispatch unit tests. No network, gateways, or forge writes.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."
PYTHONDONTWRITEBYTECODE=1 python3 -m unittest discover -s scripts -p test_hosted_dispatch.py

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
  *) echo "An error occurred (ResourceNotFoundException)" >&2; exit 254 ;;
esac
FAKE
chmod +x "${fake}/aws"
env_file="${tmp}/github_env"; : > "${env_file}"
out="$(PATH="${fake}:${PATH}" FULLSEND_AWS_SECRET_PREFIX=p/ KEY_DIR="${tmp}/keys" GITHUB_ENV="${env_file}" \
  bash .hypershell/execute-sdlc/hosted-keys.sh dispatch coder)"
grep -q 'FULLSEND_DISPATCH_APP_CLIENT_ID=Iv1.d' "${env_file}" || { echo "FAIL: client id not exported"; exit 1; }
grep -q 'BEGIN KEY' "${tmp}/keys/dispatch.pem" || { echo "FAIL: key not staged"; exit 1; }
[ "$(stat -c %a "${tmp}/keys/dispatch.pem")" = 600 ] || { echo "FAIL: key file not private"; exit 1; }
grep -q 'coder App not configured' <<<"${out}" || { echo "FAIL: missing secret not skipped"; exit 1; }
! grep -q 'abc' <<<"${out}" || { echo "FAIL: key printed"; exit 1; }
echo "AWS key staging: ok"

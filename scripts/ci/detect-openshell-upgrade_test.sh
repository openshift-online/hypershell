#!/usr/bin/env bash
set -euo pipefail
script="$(cd "$(dirname "$0")" && pwd)/detect-openshell-upgrade.sh"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
git -C "$tmp" init -q
git -C "$tmp" config user.email test@example.com
git -C "$tmp" config user.name test
printf 'OPENSHELL_TAG=v1\n' > "$tmp/OPENSHELL_VERSION"
git -C "$tmp" add OPENSHELL_VERSION
git -C "$tmp" commit -qm base
base=$(git -C "$tmp" rev-parse HEAD)
printf '# comment\nOPENSHELL_TAG=v1\n' > "$tmp/OPENSHELL_VERSION"
git -C "$tmp" commit -qam unchanged
[[ $(cd "$tmp" && "$script" "$base" HEAD) == changed=false ]]
printf 'OPENSHELL_TAG=v2\n' > "$tmp/OPENSHELL_VERSION"
git -C "$tmp" commit -qam upgrade
[[ $(cd "$tmp" && "$script" "$base" HEAD) == changed=true ]]
printf 'INVALID=v2\n' > "$tmp/OPENSHELL_VERSION"
git -C "$tmp" commit -qam invalid
if (cd "$tmp" && "$script" "$base" HEAD); then
  echo 'missing version must fail' >&2
  exit 1
fi
echo 'OpenShell upgrade detection: passed'

# The automatic path must run inside the same locked job and after E2E, so
# neither a new deploy nor teardown can interleave with the upgrade.
python3 - "$(cd "$(dirname "$script")/../.." && pwd)/.github/workflows/e2e.yml" <<'PY'
import sys
import yaml

with open(sys.argv[1], encoding='utf-8') as stream:
    workflow = yaml.safe_load(stream)
job = workflow['jobs']['e2e-openshift']
steps = job['steps']
names = [step['name'] for step in steps]
assert names.index('Run OpenShift e2e suite') < names.index('Test OpenShell upgrade')
assert names.index('Test OpenShell upgrade') < names.index('Clean up OpenShell upgrade fixtures')
assert names.index('Clean up OpenShell upgrade fixtures') < names.index('Destroy unretained environment')
assert "openshell_upgrade == 'true'" in steps[names.index('Test OpenShell upgrade')]['if']
assert 'pr-env-' in job['concurrency']['group']
assert 'Publish the report on the pull request' not in names
print('OpenShift E2E upgrade handoff: passed')
PY

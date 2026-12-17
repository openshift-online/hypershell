#!/usr/bin/env bash
# OpenShift diagnostics must be collected and uploaded after the suite fails.
set -euo pipefail
root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
python3 - "${root}/.github/workflows/e2e.yml" <<'PY'
import sys
import yaml
with open(sys.argv[1], encoding='utf-8') as stream:
    workflow = yaml.safe_load(stream)
steps = {step['name']: step for step in workflow['jobs']['e2e-openshift']['steps']}
for name in ('Collect diagnostics after early suite failure', 'Upload diagnostics'):
    condition = steps[name]['if']
    assert 'failure()' in condition and "steps.e2e-suite.outcome == 'failure'" in condition, (name, condition)
print('OpenShift failure diagnostics: passed')
PY

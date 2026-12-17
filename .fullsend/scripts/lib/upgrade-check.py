#!/usr/bin/env python3
"""Read the automatic OpenShell upgrade test state for a PR's exact head."""
import json
import re
import subprocess
import sys


def api(path, paginate=False):
    command = ['gh', 'api', path]
    if paginate:
        command += ['--paginate', '--slurp']
    return json.loads(subprocess.check_output(command, text=True, timeout=60))


def upgrade_state(repo, number, sha, get=api):
    if (not re.fullmatch(r'[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+', repo)
            or any(part in ('.', '..') for part in repo.split('/'))
            or not str(number).isdigit() or not re.fullmatch(r'[0-9a-f]{7,40}', sha)):
        return 'pending'
    pages = get(f'repos/{repo}/pulls/{number}/files', True)
    if not isinstance(pages, list) or not all(isinstance(page, list) for page in pages):
        return 'pending'
    files = [entry for page in pages for entry in page]
    if not all(isinstance(entry, dict) for entry in files):
        return 'pending'
    versions = [entry for entry in files if entry.get('filename') == 'OPENSHELL_VERSION']
    if not versions:
        return 'not-applicable'
    patch = versions[0].get('patch')
    if not isinstance(patch, str):
        return 'pending'
    if not re.search(r'(?m)^[+-]OPENSHELL_TAG=', patch):
        return 'not-applicable'
    before = get(f'repos/{repo}/pulls/{number}')
    if before.get('head', {}).get('sha') != sha:
        return 'pending'
    pages = get(f'repos/{repo}/commits/{sha}/check-runs', True)
    if not isinstance(pages, list) or not all(isinstance(page, dict) for page in pages):
        return 'pending'
    runs = [run for page in pages for run in page.get('check_runs', [])
            if run.get('name') == 'E2E / OpenShift']
    if not runs:
        return 'pending'
    run = max(runs, key=lambda item: item['id'])
    if run.get('status') != 'completed':
        return 'pending'
    if run.get('conclusion') != 'success':
        return 'failing'
    match = re.search(r'/actions/runs/\d+/job/(\d+)(?:\?.*)?$', run.get('details_url') or '')
    if not match:
        return 'pending'
    job = get(f'repos/{repo}/actions/jobs/{match.group(1)}')
    if (job.get('head_sha') != sha or job.get('status') != 'completed'
            or job.get('conclusion') != 'success'):
        return 'pending'
    run_id = job.get('run_id')
    if not isinstance(run_id, int):
        return 'pending'
    workflow = get(f'repos/{repo}/actions/runs/{run_id}')
    matches = [item for item in workflow.get('pull_requests', [])
               if item.get('number') == int(number)]
    if (workflow.get('event') != 'pull_request' or len(matches) != 1
            or matches[0].get('head', {}).get('sha') != sha
            or matches[0].get('base', {}).get('sha') != before.get('base', {}).get('sha')):
        return 'pending'
    after = get(f'repos/{repo}/pulls/{number}')
    if (after.get('head', {}).get('sha') != sha
            or after.get('base', {}).get('sha') != before.get('base', {}).get('sha')):
        return 'pending'
    steps = {step.get('name'): step.get('conclusion') for step in job.get('steps', [])}
    return 'green' if (steps.get('Run OpenShift e2e suite') == 'success'
                       and steps.get('Test OpenShell upgrade') == 'success') else 'failing'


def main():
    try:
        print(upgrade_state(*sys.argv[1:4]))
    except (ValueError, KeyError, TypeError, AttributeError, IndexError, subprocess.SubprocessError, OSError):
        print('pending')


if __name__ == '__main__':
    main()

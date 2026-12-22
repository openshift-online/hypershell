#!/usr/bin/env python3
"""Refresh code eligibility from live PR state, usable by any trusted scheduler."""
import argparse
import importlib.util
import json
import os
from pathlib import Path
import re
import subprocess
from urllib.parse import quote


def run(*args, input=None):
    return subprocess.check_output(args, input=input, text=True, timeout=120)


def api(path, *args):
    return json.loads(run('gh', 'api', path, *args))


def observe(repo, pr):
    library = str(Path(__file__).resolve().parent/'lib/github.sh')
    return json.loads(run('bash', '-c', '. "$1"; gh_pr_code_state "$2" "$3"',
                          'code-state', library, repo, str(pr)))


def failed_check_list(repo, sha):
    """Name the failed checks for the recovery comment (SDLC-HOOK-17)."""
    try:
        spec = importlib.util.spec_from_file_location(
            'ci_failures', Path(__file__).resolve().parent/'lib/ci-failures.py')
        module = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(module)
        return module.summary(repo, sha)
    except (OSError, ValueError, KeyError, TypeError, AttributeError, subprocess.SubprocessError):
        return ''


def auto_merge_enabled():
    policy = os.environ.get('FULLSEND_AUTO_MERGE', 'enabled').lower()
    if policy in ('enabled', 'true', '1'):
        return True
    if policy in ('disabled', 'false', '0'):
        return False
    raise ValueError('FULLSEND_AUTO_MERGE must be enabled, true, 1, disabled, false, or 0')


def labels_for(repo, number):
    return {label['name'] for label in api(f'repos/{repo}/issues/{number}/labels')}


def add_label(repo, number, label):
    run('gh', 'api', '-X', 'POST', f'repos/{repo}/issues/{number}/labels',
        '-f', f'labels[]={label}')


def remove_label(repo, number, label):
    if label in labels_for(repo, number):
        run('gh', 'api', '-X', 'DELETE',
            f'repos/{repo}/issues/{number}/labels/{quote(label, safe="")}')


def refresh(repo, number, pr_number, scope, inspect=False):
    item = api(f'repos/{repo}/issues/{number}')
    pr = api(f'repos/{repo}/pulls/{pr_number}')
    url = f'https://github.com/{repo}/issues/{number}'
    pr_url = f'https://github.com/{repo}/pull/{pr_number}'
    closes = rf'\b(?:close[sd]?|fix(?:e[sd])?|resolve[sd]?):?\s+(?:#{number}|{re.escape(repo)}#{number}|{re.escape(url)})(?![\w/])'
    explicit = re.search(re.escape(pr_url)+r'(?![\w/])', item.get('body') or '')
    if not explicit and not re.search(closes, pr.get('body') or '', re.I):
        raise ValueError('PR is not explicitly linked to the execution record')
    state = observe(repo, pr_number)
    state['changed'] = False
    labels = {label['name'] for label in item['labels']}
    dry_run = (os.environ.get('DRY_RUN', '').lower() in ('1', 'true', 'yes')
               or os.environ.get('AGENT_DRY_RUN', '').lower() in ('1', 'true', 'yes'))
    if (inspect or dry_run or item['state'] != 'open' or state['state'] != 'open'
            or not {'agent/allowed', scope} <= labels or 'agent/blocked' in labels):
        return state
    merge_policy_on = auto_merge_enabled()
    pr_eligible = (state['state'] == 'open' and state['draft'] is False
                   and state['mergeable'] is True and state['checks'] == 'green')

    def sync_pr_merge_label():
        changed = False
        if 'agent/review-code-approved' not in labels:
            return changed
        current = api(f'repos/{repo}/issues/{number}')
        live = api(f'repos/{repo}/pulls/{pr_number}')
        current_labels = {label['name'] for label in current['labels']}
        if (current['state'] != 'open' or live['state'] != 'open'
                or not {'agent/allowed', scope} <= current_labels
                or 'agent/blocked' in current_labels
                or live['head']['sha'] != state['head_sha']
                or live['base']['sha'] != state['base_sha']):
            raise ValueError('Code state changed during PR merge-label sync')
        pr_labels = labels_for(repo, pr_number)
        if merge_policy_on and pr_eligible:
            if 'agent/review-code-approved' not in pr_labels:
                add_label(repo, pr_number, 'agent/review-code-approved')
                changed = True
                if 'agent/review-code-approved' not in labels_for(repo, pr_number):
                    raise ValueError('PR approval repair verification failed')
        elif 'agent/review-code-approved' in pr_labels:
            remove_label(repo, pr_number, 'agent/review-code-approved')
            changed = True
        return changed

    conflicted = state['mergeable'] is False and state['mergeable_state'] == 'dirty'
    # Conflicts invalidate both an existing approval and an in-progress review.
    # A separate phase label avoids counting this as a model review rejection.
    failed = state['checks'] == 'failing'
    reason = 'conflicts' if conflicted else 'ci-failed' if failed else 'waiting'
    reviewing = bool(labels.intersection({
        'agent/reviewable-code', 'agent/review-code-approved', 'agent/review-code-rejected'}))
    approval_ineligible = ('agent/review-code-approved' in labels and
                           (state['checks'] != 'green' or state['draft']
                            or state['mergeable'] is not True))
    needs_recovery = conflicted or (failed and reviewing) or approval_ineligible
    if not labels.intersection({'agent/review-code-approved', 'agent/reviewable-code',
                                'agent/review-code-rejected', 'agent/code-conflicts',
                                'agent/review-spec-approved'}):
        return state
    if not needs_recovery:
        state['changed'] = sync_pr_merge_label()
        return state
    # Re-read authorization and head/base before writes; an unknown or changing
    # snapshot must never trigger edits based on an earlier observation.
    current = api(f'repos/{repo}/issues/{number}')
    live = api(f'repos/{repo}/pulls/{pr_number}')
    current_labels = {label['name'] for label in current['labels']}
    if (current['state'] != 'open' or live['state'] != 'open'
            or not {'agent/allowed', scope} <= current_labels or 'agent/blocked' in current_labels
            or live['head']['sha'] != state['head_sha'] or live['base']['sha'] != state['base_sha']):
        raise ValueError('Code state changed during refresh; retry discovery')
    if conflicted and not (live.get('mergeable') is False and live.get('mergeable_state') == 'dirty'):
        raise ValueError('Conflict state changed during refresh; retry discovery')
    if failed and not conflicted:
        latest = observe(repo, pr_number)
        if (latest['checks'] != 'failing' or latest['state'] != 'open'
                or latest['head_sha'] != state['head_sha'] or latest['base_sha'] != state['base_sha']):
            raise ValueError('CI state changed during refresh; retry discovery')
    block = False
    if failed and not conflicted:
        # Share the timeline-based retry budget with the review post-script.
        events = api(f'repos/{repo}/issues/{number}/timeline', '--paginate', '--slurp')
        if events and isinstance(events[0], list):
            events = [entry for page in events for entry in page]
        logic = str(Path(__file__).resolve().parent/'lib/lifecycle-logic.sh')
        contract = str(Path(__file__).resolve().parent/'lib/lifecycle-contract.sh')
        rejection, threshold = run('bash', '-c', '. "$1"; lifecycle_block_rule code-review',
                                  'code-state', contract).split()
        prior = int(run('bash', '-c', '. "$1"; lifecycle_count_rejections "$2"',
                        'code-state', logic, rejection, input=json.dumps(events)))
        block = prior + (rejection not in current_labels) >= int(threshold)
    # Revoke PR queue eligibility first; subsequent interrupted writes converge.
    def remove(number, label):
        existing = api(f'repos/{repo}/issues/{number}/labels', '--paginate', '--slurp')
        if existing and isinstance(existing[0], list):
            existing = [entry for page in existing for entry in page]
        if any(entry['name'] == label for entry in existing):
            run('gh', 'api', '-X', 'DELETE', f'repos/{repo}/issues/{number}/labels/{quote(label, safe="")}')
    remove(pr_number, 'agent/review-code-approved')
    library = str(Path(__file__).resolve().parent/'lib/lifecycle-contract.sh')
    transition = dict(line.split('=', 1) for line in run(
        'bash', '-c', '. "$1"; lifecycle_transition code-recovery "$2"',
        'code-state', library, reason).splitlines())
    target = transition['add']
    if failed and not conflicted:
        library = str(Path(__file__).resolve().parent/'lib/github.sh')
        names = failed_check_list(repo, state['head_sha'])
        listing = f'Failed checks:\n\n{names}\n\n' if names else ''
        body = (f'**Required CI failed - code implementation requested.**\n\n'
                f'{pr_url} at `{state["head_sha"]}` has failing required checks.\n\n'
                f'{listing}'
                'Inspect the failing checks, fix the cause or rerun a transient infrastructure failure, '
                'then return the item for review. Merge approval has been revoked.')
        if target not in current_labels:
            run('bash', '-c', '. "$1"; gh_post_sticky_comment "$2" "$3" "$4" "$5"',
                'code-state', library, repo, str(number), '<!-- fullsend:code-ci-recovery -->', body)
    if target not in current_labels:
        library = str(Path(__file__).resolve().parent/'lib/github.sh')
        run('bash', '-c', '. "$1"; gh_add_labels "$2" "$3" "$4"',
            'code-state', library, repo, str(number), target)
    if block and 'agent/blocked' not in current_labels:
        library = str(Path(__file__).resolve().parent/'lib/github.sh')
        run('bash', '-c', '. "$1"; gh_add_labels "$2" "$3" "$4"',
            'code-state', library, repo, str(number), 'agent/blocked')
    for label in transition['remove'].split():
        remove(number, label)
    final = api(f'repos/{repo}/issues/{number}')
    final_labels = {label['name'] for label in final['labels']}
    if (target not in final_labels or (block and 'agent/blocked' not in final_labels)
            or final_labels.intersection(transition['remove'].split())):
        raise ValueError('Code recovery label verification failed; retry discovery')
    state['changed'] = current_labels != final_labels
    return state


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--issue-url', required=True)
    parser.add_argument('--pr', type=int, required=True)
    parser.add_argument('--scope', required=True)
    parser.add_argument('--inspect', action='store_true')
    args = parser.parse_args()
    match = re.fullmatch(r'https://github\.com/([\w.-]+/[\w.-]+)/issues/([1-9][0-9]*)', args.issue_url)
    if not match or args.pr <= 0 or not args.scope.startswith('agent/scope/'):
        parser.error('Use an exact GitHub issue URL, positive PR number, and explicit scope label')
    print(json.dumps(refresh(match[1], int(match[2]), args.pr, args.scope, args.inspect)))


if __name__ == '__main__':
    main()

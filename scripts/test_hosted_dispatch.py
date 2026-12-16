# Verifies: SDLC-HOST-02, SDLC-HOST-03, SDLC-HOST-04, SDLC-HOST-06, SDLC-HOST-07, SDLC-HOST-08, SDLC-HOST-11, SDLC-HOST-13, SDLC-HOST-14
"""Unit tests for .hypershell/execute-sdlc/hosted_dispatch.py (no network)."""
from pathlib import Path
import ast
import json
import os
import shutil
import subprocess
import sys
import tempfile
import time
import unittest
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).resolve().parents[1]/'.hypershell/execute-sdlc'))
import hosted_dispatch as hd  # noqa: E402

REPO = 'o/r'
SCOPE = 'agent/scope/hyp0'
ROOT = Path(__file__).resolve().parents[1]


def issue(number, labels, state='open', body=''):
    return dict(number=number, state=state, labels=[dict(name=label) for label in labels],
                html_url=f'https://github.com/{REPO}/issues/{number}', title=f'item {number}', body=body)


def grant(login='alice', kind='User', event_id=10, label=hd.ALLOWED, at='2026-12-01T00:00:00Z', event='labeled'):
    return dict(id=event_id, event=event, label=dict(name=label), actor=dict(login=login, type=kind), created_at=at)


def marker_comment(agent, at, login='hypershell-dispatch[bot]'):
    body = f'<!-- {hd.MARKER} {json.dumps(dict(agent=agent, outcome="failure", run="u", phase=[]))} -->\nfailed'
    return dict(body=body, created_at=at, user=dict(login=login))


class FakeForge(hd.Forge):
    def __init__(self, items=None, events=None, permissions=None, prs=None, comments=None, classify=None):
        super().__init__(REPO, SCOPE, str(ROOT/'.fullsend'))
        self.items = {item['number']: item for item in (items or [])}
        self._events = events or {}
        self._permissions = permissions or {}
        self._prs = prs or []
        self._comments = comments or {}
        self._classify = classify or {}
        self.writes = []

    def pages(self, resource, **fields):
        if resource == 'issues':
            wanted = set(fields['labels'].split(','))
            return [i for i in self.items.values() if i['state'] == 'open'
                    and wanted <= set(self.labels(i))]
        if resource == 'pulls':
            return self._prs
        number = int(resource.split('/')[1])
        if resource.endswith('/events'):
            return self._events.get(number, [])
        if resource.endswith('/comments'):
            return self._comments.get(number, [])
        raise AssertionError(resource)

    def current(self, number):
        return self.items[int(number)]

    def permission(self, login):
        return dict(user=dict(permissions=self._permissions.get(login, {})))

    def classify(self, item):
        if callable(self._classify):
            return self._classify(set(self.labels(item)))
        return self._classify.get(item['number'], [])

    def pull(self, number):
        return next(pr for pr in self._prs if pr['number'] == int(number))

    def api(self, path, method='GET', fields=None):
        if method != 'GET':
            self.writes.append((method, path, fields))
        if '/issues/comments/' in path:
            comment_id = int(path.rsplit('/', 1)[1])
            comment = next(c for found in self._comments.values() for c in found if c.get('id') == comment_id)
            if method == 'PATCH':
                comment['body'] = fields['body']
            return comment
        if method == 'POST' and path.endswith('/comments'):
            number = int(path.split('/')[-2])
            comment = dict(id=1000 + len(self.writes), body=fields['body'], created_at=hd.iso(time.time()),
                           user=dict(login=DISPATCH))
            self._comments.setdefault(number, []).append(comment)
            return dict(comment)
        return {}

    def relabel(self, number, labels, at):
        """A label write by DISPATCH (the code-state hook), with its label events."""
        item = self.items[number]
        before = set(self.labels(item))
        for label in sorted(set(labels) - before):
            self._events.setdefault(number, []).append(grant(DISPATCH, 'Bot', 900 + len(before), label, at))
        item['labels'] = [dict(name=label) for label in labels]


WRITER = {'alice': dict(push=True)}
DISPATCH = 'hypershell-dispatch[bot]'
# The phase harness triggers (.fullsend/harness/*.yaml), as a label -> agent table.
TRIGGERS = {'agent/workable': 'spec-implementation', 'agent/review-spec-rejected': 'spec-implementation',
            'agent/reviewable-spec': 'spec-review', 'agent/review-spec-approved': 'code-implementation',
            'agent/review-code-rejected': 'code-implementation', 'agent/code-conflicts': 'code-implementation',
            'agent/reviewable-code': 'code-review'}


def by_labels(labels):
    """State routing for unit tests: the agents the live labels trigger."""
    if labels & {'agent/reviewable-code', 'agent/review-code-approved'}:
        return ['code-review'] if 'agent/reviewable-code' in labels else []
    return sorted({TRIGGERS[label] for label in labels if label in TRIGGERS})


def ago(seconds):
    return hd.iso(time.time() - seconds)


def claim_comment(agent, phase, seconds_ago, login=DISPATCH, outcome=None, run='https://ci/run/1', comment_id=1):
    claim = dict(agent=agent, phase=sorted(phase), run=run, started=ago(seconds_ago), outcome=outcome)
    return dict(id=comment_id, body=hd.claim_body(claim), created_at=ago(seconds_ago), user=dict(login=login))


class GateTests(unittest.TestCase):
    def test_authorized_item_passes(self):
        forge = FakeForge([issue(1, [SCOPE, hd.ALLOWED])], {1: [grant()]}, WRITER)
        self.assertIsNone(hd.gate(forge, forge.current(1)))

    def test_missing_allowed_scope_or_closed_is_skipped(self):
        forge = FakeForge([issue(1, [SCOPE]), issue(2, [hd.ALLOWED]), issue(3, [SCOPE, hd.ALLOWED], state='closed')],
                          {n: [grant()] for n in (1, 2, 3)}, WRITER)
        self.assertIn('agent/allowed', hd.gate(forge, forge.current(1)))
        self.assertIn('scope', hd.gate(forge, forge.current(2)))
        self.assertIn('closed', hd.gate(forge, forge.current(3)))

    def test_other_scope_is_ignored(self):
        forge = FakeForge([issue(1, ['agent/scope/jsell/fullsend', hd.ALLOWED])], {1: [grant()]}, WRITER)
        self.assertIn('not in scope', hd.gate(forge, forge.current(1)))

    def test_grant_by_bot_is_rejected(self):
        events = [grant(), grant('fullsend-coder[bot]', 'Bot', event_id=20)]
        forge = FakeForge([issue(1, [SCOPE, hd.ALLOWED])], {1: events}, WRITER)
        self.assertIn('non-human', hd.gate(forge, forge.current(1)))

    def test_grant_without_write_permission_is_rejected(self):
        forge = FakeForge([issue(1, [SCOPE, hd.ALLOWED])], {1: [grant('bob')]}, {'bob': dict(triage=True)})
        self.assertIn('lacks write', hd.gate(forge, forge.current(1)))

    def test_pull_request_is_not_a_work_item(self):
        item = dict(issue(1, [SCOPE, hd.ALLOWED]), pull_request={})
        self.assertEqual(hd.gate(FakeForge(), item), 'not an issue')


class FailureTests(unittest.TestCase):
    def test_markers_since_last_phase_transition_count(self):
        events = [grant(at='2026-12-01T00:00:00Z'),
                  grant(label='agent/workable', at='2026-12-02T00:00:00Z', event_id=11)]
        comments = [marker_comment('spec-implementation', '2026-12-01T12:00:00Z'),
                    marker_comment('spec-implementation', '2026-12-02T12:00:00Z'),
                    marker_comment('spec-implementation', '2026-12-03T12:00:00Z'),
                    marker_comment('spec-review', '2026-12-03T13:00:00Z'),
                    marker_comment('spec-implementation', '2026-12-03T14:00:00Z', login='mallory')]
        found = hd.failures(comments, events, 'spec-implementation', 'hypershell-dispatch[bot]')
        self.assertEqual(len(found), 2)  # pre-transition, other-agent and forged markers ignored

    def test_removing_blocked_resets_the_failure_count(self):
        # Verifies: SDLC-HOST-06.03
        events = [grant(at='2026-12-01T00:00:00Z'),
                  grant(label=hd.BLOCKED, at='2026-12-03T03:00:00Z', event_id=11, login=DISPATCH, kind='Bot'),
                  grant(label=hd.BLOCKED, at='2026-12-03T04:00:00Z', event_id=12, event='unlabeled')]
        comments = [marker_comment('code-review', f'2026-12-03T0{hour}:00:00Z') for hour in (0, 1, 2)]
        self.assertEqual(hd.failures(comments, events, 'code-review', DISPATCH), [])
        later = comments + [marker_comment('code-review', '2026-12-03T05:00:00Z')]
        self.assertEqual(len(hd.failures(later, events, 'code-review', DISPATCH)), 1)
        # Adding agent/blocked is not a reset: the block itself keeps the count.
        self.assertEqual(len(hd.failures(comments, events[:2], 'code-review', DISPATCH)), 3)

    def test_backoff_doubles_from_one_sweep_interval(self):
        self.assertEqual(hd.backoff_until([]), 0)
        self.assertEqual(hd.backoff_until([100.0]), 100.0 + hd.SWEEP_SECONDS)
        self.assertEqual(hd.backoff_until([50.0, 100.0]), 100.0 + 2 * hd.SWEEP_SECONDS)

    def test_authorization_labels_are_not_phase_transitions(self):
        self.assertFalse(hd.is_phase_label(hd.ALLOWED))
        self.assertFalse(hd.is_phase_label(SCOPE))
        self.assertTrue(hd.is_phase_label('agent/reviewable-code'))

    def test_repeated_failure_blocks_the_item(self):
        events = {1: [grant()]}
        forge = FakeForge([issue(1, [SCOPE, hd.ALLOWED, 'agent/workable'])], events, WRITER,
                          comments={1: [marker_comment('spec-implementation', '2026-12-03T00:00:00Z'),
                                        marker_comment('spec-implementation', '2026-12-03T01:00:00Z')]})
        args = hd.parse_args(['--bot-login', 'hypershell-dispatch[bot]', 'record-failure', '--item', '1',
                              '--agent', 'spec-implementation', '--run-url', 'https://run/3', '--max-failures', '3'])
        result = hd.cmd_record_failure(args, forge)
        self.assertTrue(result['blocked'])
        self.assertIn(('POST', f'repos/{REPO}/issues/1/labels', {'labels[]': hd.BLOCKED}), forge.writes)

    def test_dry_run_records_nothing(self):
        forge = FakeForge([issue(1, [SCOPE, hd.ALLOWED])], {1: [grant()]}, WRITER)
        args = hd.parse_args(['--dry-run', 'record-failure', '--item', '1', '--agent', 'x', '--run-url', 'u'])
        self.assertEqual(hd.cmd_record_failure(args, forge), dict(recorded=False, blocked=False))
        self.assertEqual(forge.writes, [])


class PlanTests(unittest.TestCase):
    def plan(self, forge, event_name, event=None, **extra):
        with tempfile.NamedTemporaryFile('w', suffix='.json', delete=False) as handle:
            json.dump(event or {}, handle)
        self.addCleanup(os.unlink, handle.name)
        argv = ['--dry-run', 'plan', '--event-name', event_name, '--event-path', handle.name]
        for key, value in extra.items():
            argv += [f'--{key}', value]
        return hd.cmd_plan(hd.parse_args(argv), forge)

    def test_sweep_plans_only_items_that_select_agents(self):
        items = [issue(1, [SCOPE, hd.ALLOWED]), issue(2, [SCOPE, hd.ALLOWED, 'agent/workable']),
                 issue(3, [SCOPE])]
        forge = FakeForge(items, {n: [grant()] for n in (1, 2, 3)}, WRITER,
                          classify={1: ['issue-triage'], 2: []})
        result = self.plan(forge, 'schedule')
        self.assertEqual(result['matrix']['include'], [dict(item=1, mode='state', agent='')])

    def test_sweep_holds_items_in_backoff(self):
        forge = FakeForge([issue(1, [SCOPE, hd.ALLOWED])], {1: [grant()]}, WRITER,
                          comments={1: [marker_comment('issue-triage', '2099-01-01T00:00:00Z')]},
                          classify={1: ['issue-triage']})
        result = self.plan(forge, 'schedule')
        self.assertEqual(result['matrix']['include'], [])
        self.assertEqual(result['summary'][0]['held'], 'issue-triage')

    def test_label_event_routes_through_fullsend_dispatch(self):
        forge = FakeForge([issue(7, [SCOPE, hd.ALLOWED, 'agent/workable'])], {7: [grant()]}, WRITER)
        event = dict(action='labeled', issue=dict(number=7), label=dict(name='agent/workable'))
        with patch.object(hd, 'dispatch_native', return_value=['spec-implementation']) as native:
            result = self.plan(forge, 'issues', event)
        native.assert_called_once()
        self.assertEqual(result['matrix']['include'], [dict(item=7, mode='event', agent='')])

    def test_stale_label_event_plans_by_state(self):
        # Verifies: SDLC-HOST-03.05
        forge = FakeForge([issue(7, [SCOPE, hd.ALLOWED, 'agent/reviewable-spec'])], {7: [grant()]}, WRITER,
                          classify=by_labels)
        event = dict(action='labeled', issue=dict(number=7), label=dict(name='agent/workable'))
        with patch.object(hd, 'dispatch_native') as native:
            result = self.plan(forge, 'issues', event)
        native.assert_not_called()
        self.assertEqual(result['matrix']['include'], [dict(item=7, mode='event', agent='')])
        self.assertEqual(result['summary'][0]['agents'], ['spec-review'])

    def test_label_event_queued_behind_a_failed_attempt_is_held(self):
        # Verifies: SDLC-HOST-03.06
        events = [grant(), grant(DISPATCH, 'Bot', 20, 'agent/code-conflicts', ago(600))]
        forge = FakeForge([issue(1, CONFLICTS)], {1: events}, WRITER, prs=[PR50],
                          comments={1: [marker_comment('code-implementation', ago(60))]})
        event = dict(action='labeled', issue=dict(number=1), label=dict(name='agent/code-conflicts'))
        with patch.object(hd, 'dispatch_native', return_value=['code-implementation']):
            result = self.plan(forge, 'issues', event)
        self.assertEqual(result['matrix']['include'], [])
        self.assertEqual(result['summary'][0]['held'], 'code-implementation')

    def test_refresh_plans_code_stage_items_for_convergence(self):
        # Verifies: SDLC-HOST-11.02
        labels = [SCOPE, hd.ALLOWED, 'agent/review-spec-approved', 'agent/code-conflicts']
        forge = FakeForge([issue(1, labels)], {1: [grant()]}, WRITER, prs=[PR50], classify=by_labels)
        result = self.plan(forge, 'push')
        self.assertEqual(result['matrix']['include'], [dict(item=1, mode='refresh', agent='')])
        row = result['summary'][0]
        self.assertEqual((row['mode'], row['labels']), ('refresh', sorted(labels)))

    def test_unmatched_label_event_creates_no_job(self):
        forge = FakeForge([issue(7, [SCOPE, hd.ALLOWED, 'bug'])], {7: [grant()]}, WRITER)
        event = dict(action='labeled', issue=dict(number=7), label=dict(name='bug'))
        with patch.object(hd, 'dispatch_native', return_value=[]):
            result = self.plan(forge, 'issues', event)
        self.assertEqual(result['matrix']['include'], [])

    def test_unauthorized_label_event_never_reaches_dispatch(self):
        forge = FakeForge([issue(7, [SCOPE, 'agent/workable'])], {7: []}, WRITER)
        event = dict(action='labeled', issue=dict(number=7), label=dict(name='agent/workable'))
        with patch.object(hd, 'dispatch_native') as native:
            result = self.plan(forge, 'issues', event)
        native.assert_not_called()
        self.assertEqual(result['matrix']['include'], [])

    def test_pr_event_refreshes_only_linked_code_stage_records(self):
        pr = dict(number=50, state='open', html_url=f'https://github.com/{REPO}/pull/50', body='Fixes #1')
        items = [issue(1, [SCOPE, hd.ALLOWED, 'agent/review-code-approved']),
                 issue(2, [SCOPE, hd.ALLOWED, 'agent/review-code-approved']),
                 issue(3, [SCOPE, hd.ALLOWED, 'agent/workable'])]
        forge = FakeForge(items, {n: [grant()] for n in (1, 2, 3)}, WRITER, prs=[pr])
        result = self.plan(forge, 'workflow_run', dict(action='completed', workflow_run=dict(pull_requests=[dict(number=50)])))
        self.assertEqual(result['matrix']['include'], [dict(item=1, mode='refresh', agent='')])

    def test_pull_request_target_is_not_a_trigger(self):
        pr = dict(number=50, state='open', html_url=f'https://github.com/{REPO}/pull/50', body='Fixes #1')
        forge = FakeForge([issue(1, [SCOPE, hd.ALLOWED, 'agent/review-code-approved'])], {1: [grant()]}, WRITER, prs=[pr])
        result = self.plan(forge, 'pull_request_target', dict(action='synchronize', pull_request=pr))
        self.assertEqual(result['matrix']['include'], [])

    def test_ambiguous_or_closed_pr_links_are_skipped(self):
        prs = [dict(number=50, state='open', html_url=f'https://github.com/{REPO}/pull/50', body='Fixes #1'),
               dict(number=51, state='open', html_url=f'https://github.com/{REPO}/pull/51', body='Fixes #1'),
               dict(number=52, state='closed', merged_at='x', html_url=f'https://github.com/{REPO}/pull/52', body='Fixes #2')]
        items = [issue(1, [SCOPE, hd.ALLOWED, 'agent/reviewable-code']),
                 issue(2, [SCOPE, hd.ALLOWED, 'agent/reviewable-code'])]
        forge = FakeForge(items, {n: [grant()] for n in (1, 2)}, WRITER, prs=prs)
        result = self.plan(forge, 'push')
        self.assertEqual(result['matrix']['include'], [])
        reasons = {row['item']: row['skipped'] for row in result['summary']}
        self.assertIn('#50, #51', reasons[1])
        self.assertIn('merged', reasons[2])

    def unblock(self, forge, label=hd.BLOCKED, sender='User', number=7):
        event = dict(action='unlabeled', issue=dict(number=number), label=dict(name=label),
                     sender=dict(login='alice' if sender == 'User' else DISPATCH, type=sender))
        with patch.object(hd, 'dispatch_native') as native:
            result = self.plan(forge, 'issues', event)
        native.assert_not_called()  # an unblock routes the live labels by state
        return result

    def test_removing_blocked_starts_the_next_phase(self):
        # Verifies: SDLC-HOST-14.01
        forge = FakeForge([issue(7, [SCOPE, hd.ALLOWED, 'agent/workable'])], {7: [grant()]}, WRITER,
                          classify=by_labels)
        result = self.unblock(forge)
        self.assertEqual(result['matrix']['include'], [dict(item=7, mode='state', agent='')])
        row = result['summary'][0]
        self.assertEqual((row['mode'], row['agents']), ('state', ['spec-implementation']))

    def test_removing_needs_input_starts_triage(self):
        # Verifies: SDLC-HOST-14.02
        forge = FakeForge([issue(7, [SCOPE, hd.ALLOWED])], {7: [grant()]}, WRITER,
                          classify={7: ['issue-triage']})
        result = self.unblock(forge, label=hd.NEEDS_INPUT)
        self.assertEqual(result['matrix']['include'], [dict(item=7, mode='state', agent='')])
        self.assertEqual(result['summary'][0]['agents'], ['issue-triage'])

    def test_removing_another_label_selects_no_item(self):
        # Verifies: SDLC-HOST-14.03
        forge = FakeForge([issue(7, [SCOPE, hd.ALLOWED, 'agent/workable'])], {7: [grant()]}, WRITER,
                          classify=by_labels)
        for label in ('bug', 'agent/review-spec-approved', hd.ALLOWED, SCOPE):
            with self.subTest(label=label):
                self.assertEqual(self.unblock(forge, label=label), dict(matrix={'include': []}, summary=[]))

    def test_removal_by_an_app_selects_no_item(self):
        # Verifies: SDLC-HOST-14.04
        forge = FakeForge([issue(7, [SCOPE, hd.ALLOWED, 'agent/workable'])], {7: [grant()]}, WRITER,
                          classify=by_labels)
        for label in hd.UNBLOCK_LABELS:
            with self.subTest(label=label):
                self.assertEqual(self.unblock(forge, label=label, sender='Bot'),
                                 dict(matrix={'include': []}, summary=[]))
        # The next sweep routes the same live labels.
        self.assertEqual(self.plan(forge, 'schedule')['matrix']['include'], [dict(item=7, mode='state', agent='')])

    def test_unblock_of_an_unauthorized_item_is_skipped(self):
        # Verifies: SDLC-HOST-14.05
        items = [issue(7, [SCOPE, 'agent/workable']), issue(8, [hd.ALLOWED, 'agent/workable'])]
        forge = FakeForge(items, {7: [], 8: [grant()]}, WRITER, classify=by_labels)
        for number in (7, 8):
            with self.subTest(item=number):
                result = self.unblock(forge, number=number)
                self.assertEqual(result['matrix']['include'], [])
                self.assertIn('skipped', result['summary'][0])

    def test_unblock_after_repeated_failures_is_not_held(self):
        # Verifies: SDLC-HOST-06.03
        events = [grant(), grant(DISPATCH, 'Bot', 20, 'agent/workable', ago(9000)),
                  grant(DISPATCH, 'Bot', 21, hd.BLOCKED, ago(3500)),
                  grant('alice', 'User', 22, hd.BLOCKED, ago(30), event='unlabeled')]
        comments = [marker_comment('spec-implementation', ago(seconds)) for seconds in (8000, 6000, 4000)]
        forge = FakeForge([issue(7, [SCOPE, hd.ALLOWED, 'agent/workable'])], {7: events}, WRITER,
                          comments={7: comments}, classify=by_labels)
        result = self.unblock(forge)
        self.assertEqual(result['matrix']['include'], [dict(item=7, mode='state', agent='')])
        self.assertEqual(result['summary'][0]['agents'], ['spec-implementation'])

    def test_operator_run_forces_agent_but_keeps_gate(self):
        forge = FakeForge([issue(9, [SCOPE])], {9: []}, WRITER)
        result = self.plan(forge, 'workflow_dispatch', issue='9', agent='issue-triage')
        self.assertEqual(result['matrix']['include'], [])


PR50 = dict(number=50, state='open', html_url=f'https://github.com/{REPO}/pull/50', body='Fixes #1')


def converge_to(forge, labels, at=None):
    """A fake refresh-code-state.py: rewrites the item's labels when they differ."""
    def code_state(item, pr, inspect=True):
        number = item['number']
        changed = set(forge.labels(forge.items[number])) != set(labels)
        if changed and not inspect:
            forge.relabel(number, labels, at or ago(1))
        result = dict(changed=changed, head='abc')
        forge.code_states[str(number)] = result
        return result
    return code_state


def code_state_current(forge):
    def code_state(item, pr, inspect=True):
        result = dict(changed=False, head='abc')
        forge.code_states[str(item['number'])] = result
        return result
    return code_state


def select(forge, *argv):
    return hd.cmd_select(hd.parse_args(['--bot-login', DISPATCH, 'select', '--event-path', '', *argv]), forge)


class SelectTests(unittest.TestCase):
    def test_converged_state_with_no_agent_due_gives_the_reason(self):
        # Verifies: SDLC-HOST-04.04
        labels = [SCOPE, hd.ALLOWED, 'agent/review-spec-approved']
        forge = FakeForge([issue(1, labels + ['agent/reviewable-code'])], {1: [grant()]}, WRITER,
                          prs=[PR50], classify=by_labels)
        with patch.object(hd.Forge, 'code_state', side_effect=converge_to(forge, labels + ['agent/review-code-approved'])):
            result = select(forge, '--item', '1', '--mode', 'refresh')
        self.assertEqual(result['agents'], [])
        self.assertIn('agent/review-code-approved', result['labels'])
        self.assertIn('code state converged', result['reason'])
        self.assertIn('no harness matched the current labels', result['reason'])
        self.assertEqual(result['notes'], [])

    def test_superseded_label_event_starts_code_implementation(self):
        # Verifies: SDLC-HOST-03.03, SDLC-HOST-11.03
        # Replays #1302: the hook labeled the item agent/code-conflicts, and a CI
        # completion run replaced the pending issues.labeled run.
        labels = [SCOPE, hd.ALLOWED, 'agent/review-spec-approved', 'agent/code-conflicts']
        events = [grant(), grant(DISPATCH, 'Bot', 20, 'agent/code-conflicts', ago(10))]
        forge = FakeForge([issue(1, labels)], {1: events}, WRITER, prs=[PR50], classify=by_labels)
        with patch.object(hd.Forge, 'code_state', side_effect=code_state_current(forge)), \
                patch.object(hd, 'log') as logged:
            result = select(forge, '--item', '1', '--mode', 'refresh')
        self.assertEqual([entry['agent'] for entry in result['agents']], ['code-implementation'])
        self.assertEqual(result['agents'][0]['pr_number'], '50')
        self.assertEqual(result['route'], 'state')
        self.assertEqual(len(result['notes']), 1)
        note = result['notes'][0]
        self.assertTrue(note.startswith(hd.SUPERSEDED + ': agent/code-conflicts applied '), note)
        age = int(note.split(' applied ')[1].split('s ago')[0])
        self.assertTrue(9 <= age <= 15, note)
        logged.assert_any_call(note)

    def test_dry_run_refresh_reports_no_superseded_dispatch(self):
        # Verifies: SDLC-HOST-11.01
        labels = [SCOPE, hd.ALLOWED, 'agent/review-spec-approved', 'agent/code-conflicts']
        events = [grant(), grant(DISPATCH, 'Bot', 20, 'agent/code-conflicts', ago(10))]
        forge = FakeForge([issue(1, labels)], {1: events}, WRITER, prs=[PR50], classify=by_labels)
        with patch.object(hd.Forge, 'code_state', side_effect=code_state_current(forge)), \
                patch.object(hd, 'log') as logged:
            result = hd.cmd_select(hd.parse_args(['--dry-run', '--bot-login', DISPATCH, 'select', '--event-path', '',
                                                  '--item', '1', '--mode', 'refresh']), forge)
        self.assertEqual([entry['agent'] for entry in result['agents']], ['code-implementation'])
        self.assertEqual(result['notes'], [])
        logged.assert_not_called()

    def test_label_event_queued_behind_a_failed_attempt_does_not_repeat_it(self):
        # Verifies: SDLC-HOST-03.06
        # A refresh run wrote agent/code-conflicts, started code-implementation in
        # the same run, and the attempt failed. The queued label-event run follows.
        events = [grant(), grant(DISPATCH, 'Bot', 20, 'agent/code-conflicts', ago(600))]
        comments = [claim_comment('code-implementation', CONFLICT_PHASE, 590, outcome='failure', comment_id=3),
                    marker_comment('code-implementation', ago(60))]
        forge = FakeForge([issue(1, CONFLICTS)], {1: events}, WRITER, prs=[PR50], comments={1: comments})
        with patch.object(hd, 'dispatch_native', return_value=['code-implementation']):
            result = select(forge, '--item', '1', '--mode', 'event', '--event-label', 'agent/code-conflicts')
        self.assertEqual(result['route'], 'native')
        self.assertEqual(result['agents'], [])
        self.assertIn('code-implementation: failure backoff until', result['reason'])

    def test_base_movement_conflict_starts_code_implementation_in_the_same_run(self):
        # Verifies: SDLC-HOST-04.01
        labels = [SCOPE, hd.ALLOWED, 'agent/review-spec-approved']
        forge = FakeForge([issue(1, labels + ['agent/review-code-approved'])], {1: [grant()]}, WRITER,
                          prs=[PR50], classify=by_labels)
        with patch.object(hd.Forge, 'code_state', side_effect=converge_to(forge, labels + ['agent/code-conflicts'])):
            result = select(forge, '--item', '1', '--mode', 'refresh')
        self.assertEqual([entry['agent'] for entry in result['agents']], ['code-implementation'])
        self.assertIn('code state converged', result['reason'])
        self.assertEqual(result['notes'], [], 'the run wrote the label itself')

    def test_failed_ci_requests_implementation_in_the_same_run(self):
        # Verifies: SDLC-HOST-04.03
        labels = [SCOPE, hd.ALLOWED, 'agent/review-spec-approved']
        forge = FakeForge([issue(1, labels + ['agent/reviewable-code'])], {1: [grant()]}, WRITER,
                          prs=[PR50], classify=by_labels)
        with patch.object(hd.Forge, 'code_state',
                          side_effect=converge_to(forge, labels + ['agent/review-code-rejected'])):
            result = select(forge, '--item', '1', '--mode', 'refresh')
        self.assertEqual([entry['agent'] for entry in result['agents']], ['code-implementation'])
        self.assertTrue(result['agents'][0]['pr_number'])

    def test_refresh_summary_shows_trigger_labels_and_reason(self):
        # Verifies: SDLC-HOST-11.02
        labels = [SCOPE, hd.ALLOWED, 'agent/review-spec-approved', 'agent/review-code-approved']
        forge = FakeForge([issue(1, labels)], {1: [grant()]}, WRITER, prs=[PR50], classify=by_labels)
        with patch.object(hd.Forge, 'code_state', side_effect=code_state_current(forge)):
            result = select(forge, '--item', '1', '--mode', 'refresh')
        self.assertEqual(result['trigger'], 'refresh')
        self.assertEqual(sorted(result['labels']), sorted(labels))
        self.assertEqual(result['agents'], [])
        self.assertEqual(result['reason'], 'no harness matched the current labels')

    def test_stale_label_event_routes_the_live_labels(self):
        # Verifies: SDLC-HOST-03.05
        forge = FakeForge([issue(1, [SCOPE, hd.ALLOWED, 'agent/reviewable-spec'])], {1: [grant()]}, WRITER,
                          prs=[PR50], classify=by_labels)
        with patch.object(hd, 'dispatch_native') as native:
            result = select(forge, '--item', '1', '--mode', 'event', '--event-label', 'agent/workable')
        native.assert_not_called()
        self.assertEqual(result['route'], 'state')
        self.assertEqual([entry['agent'] for entry in result['agents']], ['spec-review'])

    def test_live_label_event_routes_natively(self):
        forge = FakeForge([issue(1, [SCOPE, hd.ALLOWED, 'agent/reviewable-spec'])], {1: [grant()]}, WRITER,
                          prs=[PR50], classify=by_labels)
        with tempfile.NamedTemporaryFile('w', suffix='.json', delete=False) as handle:
            json.dump(dict(action='labeled', label=dict(name='agent/reviewable-spec')), handle)
        self.addCleanup(os.unlink, handle.name)
        with patch.object(hd, 'dispatch_native', return_value=['spec-review']) as native:
            result = hd.cmd_select(hd.parse_args(['--bot-login', DISPATCH, 'select', '--item', '1',
                                                  '--mode', 'event', '--event-path', handle.name]), forge)
        native.assert_called_once()
        self.assertEqual(result['route'], 'native')
        self.assertEqual([entry['agent'] for entry in result['agents']], ['spec-review'])

    def test_selected_agents_carry_their_harness_role_and_linked_pr(self):
        pr = dict(number=50, state='open', html_url=f'https://github.com/{REPO}/pull/50', body='Fixes #1')
        forge = FakeForge([issue(1, [SCOPE, hd.ALLOWED, 'agent/reviewable-spec'])], {1: [grant()]}, WRITER,
                          prs=[pr], classify={1: ['spec-review']})
        result = hd.cmd_select(hd.parse_args(['select', '--item', '1', '--mode', 'state']), forge)
        self.assertEqual(result['agents'], [dict(agent='spec-review', role='review', pr_number='50',
                                                 pr_url=f'https://github.com/{REPO}/pull/50')])

    def test_review_without_a_single_linked_open_pr_is_skipped(self):
        forge = FakeForge([issue(1, [SCOPE, hd.ALLOWED, 'agent/reviewable-spec'])], {1: [grant()]}, WRITER,
                          classify={1: ['spec-review']})
        result = hd.cmd_select(hd.parse_args(['select', '--item', '1', '--mode', 'state']), forge)
        self.assertEqual(result['agents'], [])
        self.assertIn('spec-review', result['reason'])
        self.assertIn('linked, open PR', result['reason'])

    def test_triage_needs_no_pr(self):
        forge = FakeForge([issue(1, [SCOPE, hd.ALLOWED])], {1: [grant()]}, WRITER, classify={1: ['issue-triage']})
        result = hd.cmd_select(hd.parse_args(['select', '--item', '1', '--mode', 'state']), forge)
        self.assertEqual(result['agents'], [dict(agent='issue-triage', role='triage', pr_number='', pr_url='')])

    def test_lifecycle_agents_cannot_be_forced(self):
        forge = FakeForge([issue(1, [SCOPE, hd.ALLOWED])], {1: [grant()]}, WRITER)
        with self.assertRaises(hd.HostedError):
            hd.cmd_select(hd.parse_args(['select', '--item', '1', '--mode', 'state', '--agent', 'ingest']), forge)


CONFLICTS = [SCOPE, hd.ALLOWED, 'agent/review-spec-approved', 'agent/code-conflicts']
CONFLICT_PHASE = ['agent/code-conflicts', 'agent/review-spec-approved']


class ClaimTests(unittest.TestCase):
    def refresh(self, comments):
        forge = FakeForge([issue(1, CONFLICTS)], {1: [grant()]}, WRITER, prs=[PR50],
                          comments={1: comments}, classify=by_labels)
        with patch.object(hd.Forge, 'code_state', side_effect=code_state_current(forge)):
            return forge, select(forge, '--item', '1', '--mode', 'refresh')

    def test_in_flight_attempt_blocks_a_second_start(self):
        # Verifies: SDLC-HOST-13.01
        forge, result = self.refresh([claim_comment('code-implementation', CONFLICT_PHASE, 20 * 60,
                                                    run='https://ci/run/7')])
        self.assertEqual(result['agents'], [])
        self.assertIn('code-implementation: attempt claimed by https://ci/run/7', result['reason'])
        self.assertEqual(forge.writes, [])

    def test_expired_claim_does_not_hold(self):
        # Verifies: SDLC-HOST-13.02
        timeout = hd.harness_timeouts(str(ROOT/'.fullsend'))['code-implementation']
        forge, result = self.refresh([claim_comment('code-implementation', CONFLICT_PHASE, timeout * 60 + 5)])
        self.assertEqual([entry['agent'] for entry in result['agents']], ['code-implementation'])
        claimed = hd.cmd_claim(hd.parse_args(['--bot-login', DISPATCH, 'claim', '--item', '1', '--agent',
                                              'code-implementation', '--run-url', 'https://ci/run/9']), forge)
        self.assertTrue(claimed['claimed'])
        self.assertTrue(claimed['recorded'])

    def test_finished_attempt_releases_its_claim(self):
        # Verifies: SDLC-HOST-13.03
        labels = [SCOPE, hd.ALLOWED, 'agent/review-spec-approved', 'agent/reviewable-code']
        phase = ['agent/review-spec-approved', 'agent/reviewable-code']
        forge = FakeForge([issue(1, labels)], {1: [grant(), grant(DISPATCH, 'Bot', 30, 'agent/reviewable-code')]},
                          WRITER, prs=[PR50], comments={1: [claim_comment('code-review', phase, 60, comment_id=5)]},
                          classify=by_labels)
        args = ['--bot-login', DISPATCH]
        with patch.object(hd.Forge, 'code_state', side_effect=code_state_current(forge)):
            self.assertEqual(select(forge, '--item', '1', '--mode', 'state')['agents'], [])
            released = hd.cmd_release(hd.parse_args(args + ['release', '--comment-id', '5',
                                                            '--outcome', 'success']), forge)
            self.assertTrue(released['released'])
            self.assertIn('"outcome":"success"', forge._comments[1][0]['body'])
            result = select(forge, '--item', '1', '--mode', 'state')
        self.assertEqual([entry['agent'] for entry in result['agents']], ['code-review'])

    def test_claim_by_another_identity_is_ignored(self):
        # Verifies: SDLC-HOST-13.04
        _, result = self.refresh([claim_comment('code-implementation', CONFLICT_PHASE, 60, login='alice')])
        self.assertEqual([entry['agent'] for entry in result['agents']], ['code-implementation'])

    def test_claim_from_an_earlier_phase_does_not_hold(self):
        _, result = self.refresh([claim_comment('code-implementation', ['agent/review-spec-approved'], 60)])
        self.assertEqual([entry['agent'] for entry in result['agents']], ['code-implementation'])

    def test_claim_records_phase_run_and_start_then_holds(self):
        forge = FakeForge([issue(1, CONFLICTS)], {1: [grant()]}, WRITER)
        argv = ['--bot-login', DISPATCH, 'claim', '--item', '1', '--agent', 'code-implementation',
                '--run-url', 'https://ci/run/3']
        first = hd.cmd_claim(hd.parse_args(argv), forge)
        self.assertTrue(first['claimed'])
        match = hd.CLAIM_RE.search(forge._comments[1][0]['body'])
        claim = json.loads(match.group(1))
        self.assertEqual(claim['agent'], 'code-implementation')
        self.assertEqual(claim['phase'], CONFLICT_PHASE)
        self.assertEqual(claim['run'], 'https://ci/run/3')
        self.assertIsNone(claim['outcome'])
        self.assertTrue(claim['started'])
        second = hd.cmd_claim(hd.parse_args(argv[:-1] + ['https://ci/run/4']), forge)
        self.assertFalse(second['claimed'])
        self.assertIn('https://ci/run/3', second['reason'])

    def test_claim_is_not_a_failure(self):
        comments = [claim_comment('code-implementation', CONFLICT_PHASE, 60, outcome='failure')]
        self.assertEqual(hd.failures(comments, [grant()], 'code-implementation', DISPATCH), [])

    def test_release_rejects_a_comment_that_is_not_a_dispatch_claim(self):
        forge = FakeForge([issue(1, CONFLICTS)], {1: [grant()]}, WRITER,
                          comments={1: [claim_comment('code-review', [], 60, login='alice', comment_id=8)]})
        with self.assertRaises(hd.HostedError):
            hd.cmd_release(hd.parse_args(['--bot-login', DISPATCH, 'release', '--comment-id', '8',
                                          '--outcome', 'success']), forge)
        self.assertEqual(forge.writes, [])

    def test_dry_run_records_no_claim(self):
        # Verifies: SDLC-HOST-11.01
        forge = FakeForge([issue(1, CONFLICTS)], {1: [grant()]}, WRITER,
                          comments={1: [claim_comment('code-review', [], 60, outcome=None, comment_id=6)]})
        args = ['--dry-run', '--bot-login', DISPATCH]
        claimed = hd.cmd_claim(hd.parse_args(args + ['claim', '--item', '1', '--agent', 'code-implementation',
                                                     '--run-url', 'u']), forge)
        released = hd.cmd_release(hd.parse_args(args + ['release', '--comment-id', '6', '--outcome', 'x']), forge)
        self.assertTrue(claimed['claimed'])
        self.assertFalse(claimed['recorded'])
        self.assertFalse(released['released'])
        self.assertEqual(forge.writes, [])

    def test_harness_trigger_labels_and_timeouts(self):
        fullsend = str(ROOT/'.fullsend')
        triggers = hd.harness_trigger_labels(fullsend)
        self.assertEqual(triggers['code-implementation'],
                         {'agent/review-spec-approved', 'agent/review-code-rejected', 'agent/code-conflicts'})
        self.assertEqual(triggers['issue-triage'], {hd.ALLOWED})
        self.assertGreater(hd.harness_timeouts(fullsend)['code-implementation'], 20)


def workflow_step_script(name):
    """The run script of the named step in .github/workflows/fullsend.yml."""
    lines = (ROOT/'.github/workflows/fullsend.yml').read_text().splitlines()
    start = next(i for i, line in enumerate(lines) if line.strip() == f'- name: {name}')
    run = next(i for i in range(start + 1, len(lines)) if lines[i].strip() == 'run: |')
    indent = len(lines[run]) - len(lines[run].lstrip()) + 2
    body = []
    for line in lines[run + 1:]:
        if line.strip() and len(line) - len(line.lstrip()) < indent:
            break
        body.append(line[indent:])
    return '\n'.join(body) + '\n'


def plan_job_if():
    """The plan job's folded `if:` expression in .github/workflows/fullsend.yml."""
    lines = (ROOT/'.github/workflows/fullsend.yml').read_text().splitlines()
    start = lines.index('  plan:')
    at = next(i for i in range(start + 1, len(lines)) if lines[i].strip() == 'if: >-')
    body = []
    for line in lines[at + 1:]:
        if len(line) - len(line.lstrip()) <= 4:
            break
        body.append(line.strip())
    return ' '.join(body)


def evaluate_if(expression, event, repository='openshift-online/hypershell'):
    """Evaluate a GitHub Actions `if:` built from ==, !=, &&, ||, startsWith() and contexts."""
    context = dict(github=dict(repository=repository, event=event))

    def value(node):
        if isinstance(node, ast.BoolOp):
            values = [value(child) for child in node.values]
            return all(values) if isinstance(node.op, ast.And) else any(values)
        if isinstance(node, ast.Compare) and len(node.ops) == 1:
            left, right = value(node.left), value(node.comparators[0])
            # GitHub compares strings without regard to case.
            left, right = (v.lower() if isinstance(v, str) else v for v in (left, right))
            if isinstance(node.ops[0], ast.Eq):
                return left == right
            if isinstance(node.ops[0], ast.NotEq):
                return left != right
        if isinstance(node, ast.Call) and getattr(node.func, 'id', '') == 'startsWith':
            text, prefix = (value(arg) for arg in node.args)
            return isinstance(text, str) and text.lower().startswith(prefix.lower())
        if isinstance(node, ast.Constant):
            return node.value
        if isinstance(node, ast.Name):
            return context.get(node.id)
        if isinstance(node, ast.Attribute):
            parent = value(node.value)
            return parent.get(node.attr) if isinstance(parent, dict) else None
        raise AssertionError(f'unsupported expression: {ast.dump(node)}')

    tree = ast.parse(expression.replace('&&', ' and ').replace('||', ' or '), mode='eval')
    return bool(value(tree.body))


class WorkflowTriggerTests(unittest.TestCase):
    """The plan job `if:` and hosted_dispatch.candidates() apply one rule (SDLC-HOST-14)."""

    def event(self, action, label, sender='User'):
        return dict(action=action, issue=dict(number=7), label=dict(name=label),
                    sender=dict(login='alice' if sender == 'User' else DISPATCH, type=sender))

    def runs(self, event):
        return evaluate_if(plan_job_if(), event)

    def selects(self, event):
        forge = FakeForge([issue(7, [SCOPE, hd.ALLOWED])], {7: [grant()]}, WRITER)
        return hd.candidates(forge, 'issues', event, '') != []

    def test_workflow_subscribes_to_unlabeled(self):
        # Verifies: SDLC-HOST-01
        text = (ROOT/'.github/workflows/fullsend.yml').read_text()
        self.assertRegex(text, r'(?m)^    types: \[labeled, unlabeled, reopened\]')

    def test_human_unblock_passes_the_job_filter(self):
        # Verifies: SDLC-HOST-14.01, SDLC-HOST-14.02
        for label in hd.UNBLOCK_LABELS:
            with self.subTest(label=label):
                event = self.event('unlabeled', label)
                self.assertTrue(self.runs(event))
                self.assertTrue(self.selects(event))

    def test_other_removals_and_app_removals_stop_at_the_job_filter(self):
        # Verifies: SDLC-HOST-14.03, SDLC-HOST-14.04
        cases = [self.event('unlabeled', label) for label in
                 ('bug', 'agent/review-spec-approved', 'agent/allowed', SCOPE)]
        cases += [self.event('unlabeled', label, sender='Bot') for label in hd.UNBLOCK_LABELS]
        cases.append(dict(action='unlabeled', issue=dict(number=7), label=dict(name=hd.BLOCKED)))
        for event in cases:
            with self.subTest(event=event):
                self.assertFalse(self.runs(event))
                self.assertFalse(self.selects(event))

    def test_unblock_runs_in_the_serialized_item_group(self):
        # Verifies: SDLC-HOST-05, SDLC-HOST-14.06
        # An unblock run plans the item like any other trigger; its item job joins the
        # item's concurrency group, which replaces a pending run and never cancels an active one.
        text = (ROOT/'.github/workflows/fullsend.yml').read_text()
        item_job = text[text.index('\n  item:\n'):]
        self.assertIn('    concurrency:\n      group: fullsend-item-${{ github.repository }}-'
                      "${{ vars.FULLSEND_SCOPE || 'agent/scope/hyp0' }}-${{ matrix.item }}\n"
                      '      cancel-in-progress: false\n', item_job)
        self.assertNotIn('concurrency:', text[:text.index('\n  item:\n')])

    def test_other_triggers_keep_their_filter(self):
        self.assertTrue(self.runs(self.event('labeled', 'agent/workable', sender='Bot')))
        self.assertFalse(self.runs(self.event('labeled', 'bug')))
        self.assertTrue(self.runs(dict(action='reopened', issue=dict(number=7))))
        self.assertTrue(self.runs(dict(action='completed', workflow_run={})))
        self.assertTrue(self.runs({}))  # push, schedule and workflow_dispatch carry no action
        self.assertFalse(evaluate_if(plan_job_if(), self.event('unlabeled', hd.BLOCKED), 'fork/hypershell'))


STUB_DISPATCH = """#!/usr/bin/env bash
printf '%s\\n' "$*" >> "${STUB_LOG}"
if [ "$1" = app-token ]; then
  while [ $# -gt 0 ]; do [ "$1" = --out ] && printf tok > "$2"; shift; done
fi
"""


class WorkflowClaimTests(unittest.TestCase):
    """The always() step that closes the claims a failed or cancelled run step left open."""

    def run_step(self, job_outcome, claims):
        tmp = Path(tempfile.mkdtemp())
        self.addCleanup(shutil.rmtree, tmp)
        stub = tmp/'dispatch'
        stub.write_text(STUB_DISPATCH)
        stub.chmod(0o755)
        lines = []
        for claim_id, agent, outcome, recorded in claims:
            lines.append(f'{claim_id} {agent}')
            if outcome:
                (tmp/f'claim-{claim_id}.outcome').write_text(outcome + '\n')
            if recorded:
                (tmp/f'claim-{claim_id}.failure-recorded').write_text('')
        (tmp/'open-claims').write_text('\n'.join(lines) + '\n')
        env = dict(os.environ, DISPATCH=str(stub), RUNNER_TEMP=str(tmp), STUB_LOG=str(tmp/'log'),
                   OUTCOME=job_outcome, ITEM='7', RUN_URL='https://ci/run/9')
        result = subprocess.run(['bash', '-c', workflow_step_script('Record unfinished attempt outcomes (always)')],
                                env=env, capture_output=True, text=True)
        self.assertEqual(result.returncode, 0, result.stderr)
        return [line for line in (tmp/'log').read_text().splitlines() if not line.startswith('app-token')]

    def test_interrupted_attempt_records_its_outcome_and_a_failure_marker(self):
        # Verifies: SDLC-HOST-13.05
        calls = self.run_step('interrupted', [('103', 'code-implementation', None, False)])
        self.assertEqual(calls, ['release --comment-id 103 --outcome interrupted',
                                 'record-failure --item 7 --agent code-implementation --run-url https://ci/run/9'])

    def test_cancelled_attempt_records_no_failure_marker(self):
        calls = self.run_step('cancelled', [('103', 'code-implementation', None, False)])
        self.assertEqual(calls, ['release --comment-id 103 --outcome cancelled'])

    def test_ended_attempts_keep_their_outcome_and_record_one_marker(self):
        calls = self.run_step('interrupted', [('101', 'code-review', 'failure', True),
                                              ('102', 'spec-review', 'failure', False),
                                              ('104', 'issue-triage', 'success', False)])
        self.assertEqual(calls, ['release --comment-id 101 --outcome failure',
                                 'release --comment-id 102 --outcome failure',
                                 'record-failure --item 7 --agent spec-review --run-url https://ci/run/9',
                                 'release --comment-id 104 --outcome success'])


@unittest.skipUnless(shutil.which('fullsend'), 'fullsend CLI is not installed')
class RouteAgreementTests(unittest.TestCase):
    def test_native_and_state_routes_agree_for_every_trigger_label(self):
        # Verifies: SDLC-HOST-03.04
        fullsend = str(ROOT/'.fullsend')
        forge = FakeForge()
        trigger_labels = set().union(*(labels for agent, labels in hd.harness_trigger_labels(fullsend).items()
                                       if agent not in hd.LIFECYCLE_AGENTS))
        self.assertIn('agent/code-conflicts', trigger_labels)
        for label in sorted(trigger_labels):
            # Code-stage labels arrive on top of the approved spec; others stand alone.
            extras = [[], ['agent/review-spec-approved']] if label in hd.CODE_LABELS else [[]]
            for extra in extras:
                labels = sorted({hd.ALLOWED, SCOPE, label, *extra})
                with self.subTest(label=label, labels=labels):
                    item = issue(868, labels)
                    event = dict(action='labeled', label=dict(name=label), issue=item,
                                 repository=dict(full_name=REPO, id=1),
                                 sender=dict(login='alice', id=1, type='User'))
                    with tempfile.NamedTemporaryFile('w', suffix='.json', delete=False) as handle:
                        json.dump(event, handle)
                    self.addCleanup(os.unlink, handle.name)
                    env = dict(GITHUB_EVENT_NAME='issues', GITHUB_EVENT_PATH=handle.name, GITHUB_REPOSITORY=REPO)
                    with patch.dict(os.environ, env):
                        native = hd.dispatch_native(fullsend)
                    state = hd.Forge.classify(forge, dict(item, labels=labels))
                    self.assertEqual(native, state)


class RoleTokenTests(unittest.TestCase):
    def test_harness_roles_map_to_app_roles(self):
        roles = hd.harness_roles(ROOT/'.fullsend')
        self.assertEqual(roles['issue-triage'], 'triage')
        self.assertEqual(roles['code-implementation'], 'coder')
        self.assertEqual(roles['code-review'], 'review')
        self.assertTrue(set(roles.values()) <= set(hd.ROLES))

    def test_app_jwt_is_rs256_signed_by_the_key(self):
        with tempfile.TemporaryDirectory() as tmp:
            key = Path(tmp)/'k.pem'
            subprocess.run(['openssl', 'genrsa', '-out', str(key), '2048'], check=True, capture_output=True)
            token = hd.app_jwt('Iv1.client', str(key))
            header, claims, _ = token.split('.')
            pad = lambda s: s + '=' * (-len(s) % 4)  # noqa: E731
            self.assertEqual(json.loads(hd.base64.urlsafe_b64decode(pad(header)))['alg'], 'RS256')
            body = json.loads(hd.base64.urlsafe_b64decode(pad(claims)))
            self.assertEqual(body['iss'], 'Iv1.client')
            self.assertLessEqual(body['exp'] - body['iat'], 600)

    def test_missing_role_credentials_name_the_setting(self):
        with patch.dict(os.environ, {}, clear=True):
            with self.assertRaisesRegex(hd.HostedError, 'FULLSEND_REVIEW_APP_KEY_FILE'):
                hd.role_credentials('review')

    def test_app_token_json_is_the_last_line_under_actions(self):
        """Under GitHub Actions an ::add-mask:: line precedes the JSON result; callers read the last line."""
        import io, contextlib
        with tempfile.TemporaryDirectory() as tmp, patch.dict(os.environ, {'GITHUB_ACTIONS': 'true'}), \
                patch.object(hd, 'mint', return_value=('ghs_SECRET', '2026-12-07T23:00:00Z', 'app[bot]')):
            out = io.StringIO()
            with contextlib.redirect_stdout(out):
                rc = hd.main(['app-token', '--role', 'dispatch', '--out', str(Path(tmp)/'tok')])
            lines = out.getvalue().strip().splitlines()
            self.assertEqual(rc, 0)
            self.assertTrue(lines[0].startswith('::add-mask::'))
            self.assertEqual(json.loads(lines[-1])['login'], 'app[bot]')
            self.assertNotIn('ghs_SECRET', lines[-1])

    def test_token_file_is_private_and_atomic(self):
        with tempfile.TemporaryDirectory() as tmp:
            path = Path(tmp)/'tok'
            hd.write_secret(path, 'abc')
            self.assertEqual(path.read_text(), 'abc')
            self.assertEqual(path.stat().st_mode & 0o777, 0o600)


class GatewayLoginTests(unittest.TestCase):
    """SDLC-HOST-08: the gateway CLI login uses a CI token broker gateway token."""

    RECORD = dict(id='gw-123', name='fs-1', phase='Running', status='Healthy',
                  route_address='grpcs://fs-1.gw.example.com:443',
                  oidc=json.dumps(dict(issuer='https://kc/realms/r', client_id='gw-123', audience='gw-123')))

    def test_writes_cli_config_with_private_token(self):
        audiences = []
        with tempfile.TemporaryDirectory() as home, patch.dict(os.environ, {'HOME': home}):
            got = hd.gateway_login('fs-1', dict(self.RECORD), token_fn=lambda gid: audiences.append(gid) or 'tok')
            self.assertEqual(got, 'gw-123')
            self.assertEqual(audiences, ['gw-123'])
            gw = Path(home, '.config/openshell/gateways/fs-1')
            token = json.loads((gw/'oidc_token.json').read_text())
            self.assertEqual(token, dict(access_token='tok', issuer='https://kc/realms/r', client_id='gw-123'))
            self.assertEqual((gw/'oidc_token.json').stat().st_mode & 0o777, 0o600)
            metadata = json.loads((gw/'metadata.json').read_text())
            self.assertEqual(metadata['gateway_endpoint'], 'https://fs-1.gw.example.com:443')
            self.assertEqual((metadata['oidc_issuer'], metadata['oidc_client_id'], metadata['oidc_audience']),
                             ('https://kc/realms/r', 'gw-123', 'gw-123'))
            self.assertNotIn('tok', (gw/'metadata.json').read_text())
            self.assertEqual(Path(home, '.config/openshell/active_gateway').read_text(), 'fs-1')

    def test_gateway_without_route_or_oidc_is_not_ready(self):
        for drop in ('route_address', 'oidc'):
            record = {k: v for k, v in self.RECORD.items() if k != drop}
            with self.assertRaisesRegex(hd.HostedError, f'gateway not ready .*{drop}' if drop == 'route_address' else 'gateway not ready .*issuer'):
                hd.gateway_login('fs-1', record, token_fn=lambda gid: self.fail('no token before the gateway is ready'))

    def test_endpoint_follows_the_route_scheme(self):
        self.assertEqual(hd.gateway_endpoint('grpc://gw:80'), 'http://gw:80')
        self.assertEqual(hd.gateway_endpoint(' https://gw '), 'https://gw')

    def _gateway_file(self, tmp):
        path = Path(tmp, 'gw.json')
        path.write_text(json.dumps(self.RECORD))
        return str(path)

    def test_plain_login_logs_in_once(self):
        calls = []
        with tempfile.TemporaryDirectory() as tmp:
            args = hd.parse_args(['gateway-login', '--gateway', 'fs-1', '--gateway-file', self._gateway_file(tmp)])
            got = hd.cmd_gateway_login(args, None, sleep=lambda s: self.fail('a plain login does not wait'),
                                       login=lambda name, record: calls.append(name) or 'gw-123')
        self.assertEqual(got, dict(gateway='fs-1', gateway_id='gw-123'))
        self.assertEqual(calls, ['fs-1'])

    # Verifies: SDLC-HOST-08.05
    def test_loop_renews_the_token_before_it_expires(self):
        calls, waits = [], []

        class Stop(Exception):
            pass

        def login(name, record, token_fn):
            calls.append(token_fn)
            # The first renewal fails: the loop keeps going instead of exiting.
            if len(calls) == 1:
                raise hd.HostedError('broker busy')
            return 'gw-123'

        def sleep(seconds):
            waits.append(seconds)
            if len(waits) == 4:
                raise Stop

        with tempfile.TemporaryDirectory() as tmp:
            args = hd.parse_args(['gateway-login', '--gateway', 'fs-1', '--gateway-file', self._gateway_file(tmp),
                                  '--loop', '120'])
            with self.assertRaises(Stop):
                hd.cmd_gateway_login(args, None, sleep=sleep, login=login)
        # The loop runs after a plain login, so it waits before its first renewal;
        # then every 120s (a broker token lives at most 180s), sooner after a failure.
        self.assertEqual(waits, [120, 15, 120, 120])
        self.assertEqual(len(calls), 3)
        self.assertTrue(all(fn is hd.renewal_token for fn in calls))

    def test_loop_survives_a_refusal(self):
        waits = []

        class Stop(Exception):
            pass

        def login(name, record, token_fn):
            raise hd.BrokerRefused('refused')

        def sleep(seconds):
            waits.append(seconds)
            if len(waits) == 3:
                raise Stop

        with tempfile.TemporaryDirectory() as tmp:
            args = hd.parse_args(['gateway-login', '--gateway', 'fs-1', '--gateway-file', self._gateway_file(tmp),
                                  '--loop', '120'])
            with self.assertRaises(Stop):
                hd.cmd_gateway_login(args, None, sleep=sleep, login=login)
        self.assertEqual(waits, [120, 15, 15])

    def test_renewal_fits_in_the_token_lifetime(self):
        seen = {}

        def fake_run(cmd, env, timeout):
            seen.update(env=env, timeout=timeout)
            Path(cmd[-1]).write_text('gwtok')
            return subprocess.CompletedProcess(cmd, 0)

        with patch.object(hd.subprocess, 'run', side_effect=fake_run):
            self.assertEqual(hd.renewal_token('gw-123'), 'gwtok')
        self.assertEqual((seen['env']['FULLSEND_EXCHANGE_ATTEMPTS'], seen['env']['FULLSEND_EXCHANGE_DELAY']), ('2', '2'))
        # A renewal that starts 120s after the last token ends before that token expires at 180s.
        self.assertLess(hd.GATEWAY_RENEW_SECONDS + seen['timeout'], 180)

    def test_broker_gateway_token_asks_for_the_gateway_audience(self):
        seen = {}

        def fake_run(cmd, env, timeout):
            seen.update(cmd=cmd, env=env)
            Path(cmd[-1]).write_text('gwtok')
            return subprocess.CompletedProcess(cmd, 0)

        with patch.object(hd.subprocess, 'run', side_effect=fake_run), \
                patch.dict(os.environ, {'FULLSEND_SERVICE_ACCOUNT': 'fullsend-hosted', 'FULLSEND_CI_PROVIDER': 'github-actions'}):
            self.assertEqual(hd.broker_gateway_token('gw-123'), 'gwtok')
        self.assertEqual(Path(seen['cmd'][1]).name, 'ci-broker-exchange.sh')
        self.assertEqual((seen['env']['BROKER_AUDIENCE'], seen['env']['BROKER_SERVICE_ACCOUNT'], seen['env']['CI_PROVIDER']),
                         ('gw-123', 'fullsend-hosted', 'github-actions'))

    def test_broker_refusal_is_reported(self):
        with patch.object(hd.subprocess, 'run', return_value=subprocess.CompletedProcess([], 3)):
            with self.assertRaisesRegex(hd.BrokerRefused, '403.*disabled or does not trust this run'):
                hd.broker_gateway_token('gw-123')
        with patch.object(hd.subprocess, 'run', return_value=subprocess.CompletedProcess([], 2)):
            with self.assertRaisesRegex(hd.HostedError, 'exit 2'):
                hd.broker_gateway_token('gw-123')

    def test_refused_login_exits_3(self):
        import io, contextlib
        with tempfile.TemporaryDirectory() as tmp, tempfile.TemporaryDirectory() as home, \
                patch.dict(os.environ, {'HOME': home}), \
                patch.object(hd.subprocess, 'run', return_value=subprocess.CompletedProcess([], 3)):
            err = io.StringIO()
            with contextlib.redirect_stderr(err), contextlib.redirect_stdout(io.StringIO()):
                rc = hd.main(['gateway-login', '--gateway', 'fs-1', '--gateway-file', self._gateway_file(tmp)])
        self.assertEqual(rc, 3)


if __name__ == '__main__':
    unittest.main()

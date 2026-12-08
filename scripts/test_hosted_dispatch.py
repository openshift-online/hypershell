# Verifies: SDLC-HOST-02, SDLC-HOST-03, SDLC-HOST-04, SDLC-HOST-06, SDLC-HOST-07, SDLC-HOST-08
"""Unit tests for .hypershell/execute-sdlc/hosted_dispatch.py (no network)."""
from pathlib import Path
import json
import os
import subprocess
import sys
import tempfile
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
        return self._classify.get(item['number'], [])

    def pull(self, number):
        return next(pr for pr in self._prs if pr['number'] == int(number))

    def api(self, path, method='GET', fields=None):
        self.writes.append((method, path, fields))
        if method == 'POST' and path.endswith('/comments'):
            number = int(path.split('/')[-2])
            self._comments.setdefault(number, []).append(
                dict(body=fields['body'], created_at='2026-12-04T00:00:00Z', user=dict(login='hypershell-dispatch[bot]')))
        return {}


WRITER = {'alice': dict(push=True)}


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

    def test_operator_run_forces_agent_but_keeps_gate(self):
        forge = FakeForge([issue(9, [SCOPE])], {9: []}, WRITER)
        result = self.plan(forge, 'workflow_dispatch', issue='9', agent='issue-triage')
        self.assertEqual(result['matrix']['include'], [])


class SelectTests(unittest.TestCase):
    def test_converged_code_state_ends_the_run(self):
        pr = dict(number=50, state='open', html_url=f'https://github.com/{REPO}/pull/50', body='Fixes #1')
        forge = FakeForge([issue(1, [SCOPE, hd.ALLOWED, 'agent/review-code-approved'])], {1: [grant()]},
                          WRITER, prs=[pr])
        with patch.object(hd.Forge, 'code_state', return_value=dict(changed=True)):
            result = hd.cmd_select(hd.parse_args(['select', '--item', '1', '--mode', 'state']), forge)
        self.assertEqual(result['agents'], [])
        self.assertIn('converged', result['reason'])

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
    def test_writes_cli_config_with_private_token(self):
        bundle = dict(credential=dict(gateway_endpoint='https://gw:443', issuer='https://kc/realms/r',
                                      token_endpoint='https://kc/token', client_id='sa', client_secret='s3cret'))
        class Response:
            def __enter__(self): return self
            def __exit__(self, *a): return False
            def read(self): return json.dumps(dict(access_token='tok')).encode()
        with tempfile.TemporaryDirectory() as home, patch.dict(os.environ, {'HOME': home}):
            Path(home, 'b.json').write_text(json.dumps(bundle))
            with patch.object(hd, 'urlopen', return_value=Response()) as opened:
                hd.gateway_login(Path(home, 'b.json'), 'fs-1')
            sent = opened.call_args[0][0].data.decode()
            self.assertIn('grant_type=client_credentials', sent)
            gw = Path(home, '.config/openshell/gateways/fs-1')
            self.assertEqual(json.loads((gw/'oidc_token.json').read_text())['access_token'], 'tok')
            self.assertEqual((gw/'oidc_token.json').stat().st_mode & 0o777, 0o600)
            self.assertNotIn('s3cret', (gw/'metadata.json').read_text())
            self.assertEqual(Path(home, '.config/openshell/active_gateway').read_text(), 'fs-1')

    def test_incomplete_bundle_is_rejected(self):
        with tempfile.TemporaryDirectory() as home:
            Path(home, 'b.json').write_text(json.dumps(dict(credential=dict(client_id='sa'))))
            with self.assertRaisesRegex(hd.HostedError, 'lacks'):
                hd.gateway_login(Path(home, 'b.json'), 'fs-1')


if __name__ == '__main__':
    unittest.main()

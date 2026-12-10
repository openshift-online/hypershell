"""Tests for the hosted Fullsend telemetry producer (SDLC-AGT-18)."""

import io
import json
import sys
import unittest
from contextlib import redirect_stdout
from pathlib import Path
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).resolve().parent.parent / '.hypershell' / 'execute-sdlc'))
import sdlc_metrics as sm  # noqa: E402

ENV = dict(FULLSEND_SCOPE='agent/scope/hyp0', FLEET_AUD='openshell-fleet', REQUESTER='ci-federation',
           IDP_ALIAS='github-actions', KEYCLOAK_URL='https://kc.example', REALM='hypershell')


def args(agent='spec-review', status=1, outcome=None):
    return type('A', (), dict(agent=agent, status=status, outcome=outcome, replica='1'))()


def series(body):
    out = {}
    for m in body['resourceMetrics'][0]['scopeMetrics'][0]['metrics']:
        for p in m['gauge']['dataPoints']:
            labels = {a['key']: a['value']['stringValue'] for a in p['attributes']}
            out[(m['name'], labels.get('name'), labels.get('env'))] = int(p['asInt'])
    return out


class PayloadTests(unittest.TestCase):
    # Verifies: SDLC-AGT-18.01
    def test_start_reports_running_and_freshness_with_board_labels(self):
        body = sm.payload(sm.samples('issue-triage', 'hyp0', 1, None, 1700000000, '1'), 'agent/scope/hyp0', 1700000000)
        s = series(body)
        self.assertEqual(s[('sdlc_agent', 'triage', 'hyp0')], 1)
        self.assertEqual(s[('sdlc_agent_last_report_timestamp_seconds', 'triage', 'hyp0')], 1700000000)
        self.assertNotIn(('sdlc_items_processed', 'triage', 'hyp0'), s)

    # Verifies: SDLC-AGT-18.01
    def test_finish_reports_outcome(self):
        ok = series(sm.payload(sm.samples('code-review', 'hyp0', 0, 'success', 1, '1'), '', 1))
        self.assertEqual((ok[('sdlc_agent', 'code-review', 'hyp0')], ok[('sdlc_items_processed', 'code-review', 'hyp0')],
                          ok[('sdlc_items_failed', 'code-review', 'hyp0')]), (0, 1, 0))
        bad = series(sm.payload(sm.samples('code-review', 'hyp0', 0, 'failure', 1, '1'), '', 1))
        self.assertEqual((bad[('sdlc_items_processed', 'code-review', 'hyp0')], bad[('sdlc_items_failed', 'code-review', 'hyp0')]), (0, 1))

    def test_env_is_the_scope_suffix(self):
        self.assertEqual(sm.metric_env('agent/scope/hyp0'), 'hyp0')


class PushTests(unittest.TestCase):
    # Verifies: SDLC-AGT-18.01
    def test_push_sends_bearer_token_and_only_sdlc_metrics(self):
        sent = {}

        def fake(url, data=None, headers=None, method=None):
            sent.update(url=url, body=json.loads(data), auth=headers['Authorization'])
            return 200, b'{}'
        with patch.object(sm, '_request', fake):
            sm.push(args(), ENV, now=5, token_fn=lambda env: 'TOKEN123')
        self.assertEqual(sent['url'], sm.DEFAULT_URL)
        self.assertEqual(sent['auth'], 'Bearer TOKEN123')
        self.assertTrue(all(name.startswith('sdlc_') for name, _, _ in series(sent['body'])))

    # Verifies: SDLC-AGT-18.03
    def test_failures_never_fail_the_step_or_print_tokens(self):
        def boom(url, data=None, headers=None, method=None):
            return 401, b'{"error":"unauthorized"}'
        out = io.StringIO()
        with patch.object(sm, '_request', boom), patch.object(sm, 'access_token', lambda env: 'SECRETTOKEN'), redirect_stdout(out):
            rc = sm.main(['push', '--agent', 'spec-review', '--status', '1'], env=ENV)
        self.assertEqual(rc, 0)
        self.assertIn('::warning::', out.getvalue())
        self.assertNotIn('SECRETTOKEN', out.getvalue())

    def test_missing_oidc_is_a_warning(self):
        out = io.StringIO()
        with redirect_stdout(out):
            self.assertEqual(sm.main(['push', '--agent', 'x', '--status', '0'], env=ENV), 0)
        self.assertIn('no GitHub OIDC token', out.getvalue())

    def test_disabled(self):
        self.assertEqual(sm.push(args(), dict(ENV, FULLSEND_TELEMETRY_URL='none')), 'telemetry disabled')


if __name__ == '__main__':
    unittest.main()

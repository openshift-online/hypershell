"""The review gate must wait for the real upgrade step on the current head."""
import importlib.util
from pathlib import Path
import unittest

spec = importlib.util.spec_from_file_location('upgrade_check', Path(__file__).parent.parent / 'lib/upgrade-check.py')
module = importlib.util.module_from_spec(spec)
spec.loader.exec_module(module)


class UpgradeCheckTest(unittest.TestCase):
    def setUp(self):
        self.files = [[{'filename': 'OPENSHELL_VERSION', 'patch': '-OPENSHELL_TAG=v1\n+OPENSHELL_TAG=v2'}]]
        self.runs = [{'check_runs': []}]
        self.job = {'head_sha': 'abcdef0', 'run_id': 77, 'status': 'completed', 'conclusion': 'success', 'steps': []}
        self.workflow = {'event': 'pull_request', 'pull_requests': [
            {'number': 5, 'head': {'sha': 'abcdef0'}, 'base': {'sha': 'base'}}]}

    def get(self, path, paginate=False):
        if path.endswith('/pulls/5'):
            return {'head': {'sha': 'abcdef0'}, 'base': {'sha': 'base'}}
        if path.endswith('/files'):
            return self.files
        if path.endswith('/check-runs'):
            self.assertIn('/commits/abcdef0/', path)
            return self.runs
        if path.endswith('/actions/runs/77'):
            return self.workflow
        if path.endswith('/actions/jobs/123'):
            return self.job
        self.fail(f'unexpected API path: {path}')

    def state(self):
        return module.upgrade_state('org/repo', 5, 'abcdef0', self.get)

    def set_run(self, conclusion='success', status='completed'):
        self.runs = [{'check_runs': [{'id': 8, 'name': 'E2E / OpenShift', 'status': status,
                                     'conclusion': conclusion,
                                     'details_url': 'https://github.com/org/repo/actions/runs/77/job/123'}]}]

    def test_invalid_identifiers_fail_closed_without_api(self):
        for args in [('org/repo;bad', 5, 'abcdef0'), ('../..', 5, 'abcdef0'),
                     ('org/repo', '5x', 'abcdef0'),
                     ('org/repo', 5, 'bad-commit')]:
            self.assertEqual('pending', module.upgrade_state(*args, self.get))

    def test_irrelevant_and_missing_patch(self):
        self.files = [[]]
        self.assertEqual('not-applicable', self.state())
        self.files = [[{'filename': 'OPENSHELL_VERSION'}]]
        self.assertEqual('pending', self.state())
        self.files = [[{'filename': 'OPENSHELL_VERSION', 'patch': '-COMMENT=old\n+COMMENT=new'}]]
        self.assertEqual('not-applicable', self.state())

    def test_malformed_api_response_is_pending(self):
        self.files = {'message': 'failed'}
        self.assertEqual('pending', self.state())

    def test_pending_failure_and_success(self):
        self.assertEqual('pending', self.state())
        self.set_run(status='in_progress')
        self.assertEqual('pending', self.state())
        self.set_run(conclusion='failure')
        self.assertEqual('failing', self.state())
        self.set_run()
        self.assertEqual('failing', self.state())  # success without upgrade is not evidence
        self.job['steps'] = [{'name': 'Run OpenShift e2e suite', 'conclusion': 'success'},
                             {'name': 'Test OpenShell upgrade', 'conclusion': 'success'}]
        self.assertEqual('green', self.state())
        self.job['head_sha'] = 'other'
        self.assertEqual('pending', self.state())
        self.job['head_sha'] = 'abcdef0'
        self.workflow['pull_requests'][0]['base']['sha'] = 'old-base'
        self.assertEqual('pending', self.state())

    def test_newest_attempt_wins(self):
        self.set_run()
        self.runs[0]['check_runs'].append({'id': 9, 'name': 'E2E / OpenShift', 'status': 'queued'})
        self.assertEqual('pending', self.state())


if __name__ == '__main__':
    unittest.main()

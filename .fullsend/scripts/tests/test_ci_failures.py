import importlib.util
from pathlib import Path
import subprocess
import unittest
from unittest.mock import patch

spec = importlib.util.spec_from_file_location(
    'ci_failures', Path(__file__).resolve().parents[1]/'lib/ci-failures.py')
ci = importlib.util.module_from_spec(spec)
spec.loader.exec_module(ci)


def check(name, conclusion='failure', **extra):
    return dict(dict(id=7, name=name, status='completed', conclusion=conclusion,
                     html_url='https://github.com/test/repo/runs/7',
                     details_url='https://github.com/test/repo/actions/runs/1/job/7'), **extra)


def pages(*runs):
    return lambda path: [{'check_runs': list(runs)}]


class CIFailuresTests(unittest.TestCase):
    def test_gates_and_passing_checks_are_left_out(self):
        get = pages(check('Tests CI Gate'), check('Unit / Go'), check('Lint', 'success'),
                    check('Docs', 'skipped'), check('Slow', None, status='in_progress'))
        self.assertEqual([run['name'] for run in ci.failed_checks('test/repo', 'abc', get)], ['Unit / Go'])

    def test_gate_is_listed_when_it_is_the_only_failure(self):
        self.assertIn('Tests CI Gate', ci.summary('test/repo', 'abc', pages(check('Tests CI Gate'))))

    def test_no_failure_gives_no_report(self):
        self.assertEqual(ci.report('test/repo', 'abc', pages(check('Lint', 'success'))), '')

    def test_report_keeps_the_log_up_to_the_last_error(self):
        log = '\n'.join(['2026-01-01T00:00:00.1Z noise'] * 400
                        + ['2026-01-01T00:00:01.1Z \x1b[31mboom\x1b[0m', '##[error]exit 1']
                        + ['cleanup'] * 50)
        body = ci.report('test/repo', 'abc', pages(check('Unit / Go')), lambda path: log)
        self.assertIn('boom\n##[error]exit 1', body)
        self.assertNotIn('\x1b', body)
        self.assertNotIn('2026-01-01T', body)
        self.assertEqual(body.count('cleanup'), 4)

    def test_unreadable_log_is_stated(self):
        def text(path):
            raise subprocess.CalledProcessError(1, 'gh')
        body = ci.report('test/repo', 'abc', pages(check('Unit / Go')), text)
        self.assertIn('Unit / Go', body)
        self.assertIn('Job log: could not be read.', body)

    def test_job_log_works_with_and_without_the_escape_flag(self):
        def old_gh(*args):
            if '--allow-escape-sequences' in args:
                raise subprocess.CalledProcessError(1, 'gh')
            return 'log'
        with patch.object(ci, 'gh', old_gh):
            self.assertEqual(ci.job_log('path'), 'log')
        with patch.object(ci, 'gh', lambda *args: ' '.join(args)):
            self.assertEqual(ci.job_log('path'), 'path --allow-escape-sequences')

    def test_names_and_logs_cannot_break_out_of_their_markup(self):
        get = pages(check('bad`\n@team', html_url='javascript:x', details_url=''))
        self.assertEqual(ci.summary('test/repo', 'abc', get), '- `bad @team` (failure)')
        self.assertNotIn('~~~~', ci.clean('~~~~\ntext'))


if __name__ == '__main__':
    unittest.main()

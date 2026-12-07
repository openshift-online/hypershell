import fcntl
import hashlib
import sqlite3
import importlib.util
import json
import os
import pty
import select
import struct
import termios
import threading
from pathlib import Path
import subprocess
import sys
import tempfile
import time
import unittest
from unittest.mock import patch, Mock

ROOT = Path(__file__).resolve().parents[1]
ENTRY = ROOT/'.hypershell/execute-sdlc/funnel-dispatch.sh'
sys.path.insert(0, str(ENTRY.parent))
spec = importlib.util.spec_from_file_location('funnel', ENTRY.with_name('funnel_dispatch.py'))
funnel = importlib.util.module_from_spec(spec)
spec.loader.exec_module(funnel)
from reconcile_probe import ReconcileProbe, ProbeError


def issue(number=1, **kwargs):
    return dict(number=number, html_url=f'https://github.com/test/repo/issues/{number}',
                labels=['agent/scope/test', 'agent/allowed'], state='open', title='test', body='', **kwargs)


def pr(number=10, body='Fixes #1'):
    return dict(number=number, html_url=f'https://github.com/test/repo/pull/{number}',
                body=body, state='open', head={'sha': 'abc'})


class SharedAgentTests(unittest.TestCase):
    def test_local_harness_keeps_shared_agents_and_hosted_config_unchanged(self):
        from local_harness import prepare
        import shutil
        import yaml
        source = ROOT/'.fullsend'
        original = (source/'harness/ingest.yaml').read_bytes()
        for agent in ('ingest', 'reconcile'):
            directory = Path(prepare(source, agent))
            try:
                config = yaml.safe_load((directory/'config.yaml').read_text())
                entries = [entry for entry in config['agents'] if entry['name'] == agent]
                self.assertEqual(len(entries), 1)
                harness = yaml.safe_load((directory/entries[0]['source']).read_text())
                self.assertEqual(harness['agent'], f'agents/{agent}.md')
                self.assertEqual(harness['trigger'], 'false')
                self.assertEqual((directory/harness['agent']).read_bytes(),
                                 (source/harness['agent']).read_bytes())
                self.assertNotIn('JIRA_API_TOKEN', harness['env']['sandbox'])
                self.assertEqual(harness['env']['sandbox']['JIRA_CREDENTIALS_FILE'], '/tmp/.local-dispatch-jira.json')
            finally:
                shutil.rmtree(directory)
        self.assertEqual((source/'harness/ingest.yaml').read_bytes(), original)
        self.assertFalse((source/'agents/funnel-ingest.md').exists())

    # Verifies: SDLC-LOC-03.01
    def test_canonical_changes_flow_through_runtime_overrides(self):
        import shutil
        import yaml
        from local_harness import prepare
        with tempfile.TemporaryDirectory() as tmp:
            source = Path(tmp)/'source'
            shutil.copytree(ROOT/'.fullsend', source)
            path = source/'harness/reconcile.yaml'
            canonical = yaml.safe_load(path.read_text())
            canonical.update(model='new-model', timeout_minutes=91, role='custom-role',
                             image='example/image:changed', effort='low')
            canonical['providers'].append('custom-provider')
            canonical['openshell'] = {'profiles': ['custom-profile']}
            canonical['env']['sandbox']['CUSTOM_INPUT'] = '${CUSTOM_INPUT}'
            path.write_text(yaml.safe_dump(canonical))
            original = path.read_bytes()
            target = Path(prepare(source, 'reconcile'))
            try:
                effective = yaml.safe_load((target/'harness/reconcile.yaml').read_text())
                for field in ('model','timeout_minutes','role','image','effort','agent','validation_loop'):
                    self.assertEqual(effective[field], canonical[field])
                self.assertEqual(effective['env']['sandbox']['CUSTOM_INPUT'], '${CUSTOM_INPUT}')
                # Local runs replace the hosted-only Jira provider (SDLC-HOST-10) with the local snapshot.
                hosted_only = 'providers/hypershell-jira.yaml'
                self.assertEqual(effective['providers'],
                                 [p for p in canonical['providers'] if p != hosted_only] + ['providers/local-dispatch-jira.yaml'])
                self.assertEqual(effective['openshell']['profiles'], ['custom-profile','profiles/local-dispatch-jira.yaml'])
                provider = yaml.safe_load((target/'providers/local-dispatch-jira.yaml').read_text())
                profile = yaml.safe_load((target/'profiles/local-dispatch-jira.yaml').read_text())
                self.assertEqual(provider['type'], profile['id'])
                self.assertEqual(provider['name'], 'local-dispatch-jira')
                self.assertEqual(path.read_bytes(), original)
            finally:
                shutil.rmtree(target)
        self.assertFalse(list((ROOT/'.fullsend/harness').glob('local-*.yaml')))

    def test_agent_instructions_do_not_depend_on_execution_environment(self):
        for path in (ROOT/'.fullsend/agents').glob('*.md'):
            text = path.read_text()
            for phrase in ('local dispatcher', 'FUNNEL_', '/tmp/funnel-',
                           'OAuth refresh stays on the host', 'Sandbox checkout and build tools'):
                self.assertNotIn(phrase, text, str(path))

    def test_renamed_lifecycle_jobs_retain_persisted_keys(self):
        self.assertEqual(funnel.make_job('scope', 'reconcile', issue())['key'], '1:funnel-reconcile')


class InferenceTests(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.root = Path(self.tmp.name)
        (self.root/'harness').mkdir()
        (self.root/'harness/test.yaml').write_text('CLAUDE_CODE_USE_VERTEX: "1"')
        self.adc = self.root/'application_default_credentials.json'
        self.adc.write_text('{}')
        env = patch.dict(os.environ, {'CLOUDSDK_CONFIG': str(self.root),
                         'ANTHROPIC_VERTEX_PROJECT_ID': 'test-project',
                         'ANTHROPIC_VERTEX_REGION': 'test-region'}, clear=True)
        env.start()
        self.addCleanup(env.stop)

    def test_standard_adc_and_region_fallback(self):
        funnel.prepare_inference(self.root)
        self.assertEqual(os.environ['GOOGLE_APPLICATION_CREDENTIALS'], str(self.adc))
        self.assertEqual(os.environ['CLOUD_ML_REGION'], 'test-region')

    def test_explicit_missing_file_never_falls_back(self):
        os.environ['GOOGLE_APPLICATION_CREDENTIALS'] = str(self.root/'missing')
        with self.assertRaisesRegex(funnel.DispatchError, 'readable credentials file'):
            funnel.prepare_inference(self.root)

    def test_missing_project_fails_before_launch(self):
        del os.environ['ANTHROPIC_VERTEX_PROJECT_ID']
        with self.assertRaisesRegex(funnel.DispatchError, 'ANTHROPIC_VERTEX_PROJECT_ID'):
            funnel.prepare_inference(self.root)

    def test_non_vertex_harness_needs_no_adc(self):
        (self.root/'harness/test.yaml').write_text('providers: [anthropic]')
        self.adc.unlink()
        funnel.prepare_inference(self.root)
        self.assertNotIn('GOOGLE_APPLICATION_CREDENTIALS', os.environ)


class StoreTests(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.path = Path(self.tmp.name)/'state.db'
        self.store = funnel.Store(self.path)
        self.job = funnel.make_job('agent/scope/test', 'triage', issue())

    def test_backoff_is_per_item_persistent_exponential_and_capped(self):
        for now, delay in [(100, 60), (160, 120), (280, 200), (480, 200)]:
            run = self.store.start(self.job, 'run.log', now)
            self.store.finish(self.job['key'], run, 1, 60, 200, now=now)
            other = funnel.Store(self.path)
            self.assertFalse(other.eligible(self.job, now + delay - 1))
            self.assertTrue(other.eligible(self.job, now + delay))
            self.assertTrue(other.eligible(funnel.make_job('scope', 'triage', issue(2)), now))
            other.db.close()

    def test_success_deduplicates_restart_but_allows_changed_inputs(self):
        run = self.store.start(self.job, 'run.log', 100)
        self.store.finish(self.job['key'], run, 0, 60, 200, now=100)
        reopened = funnel.Store(self.path)
        self.assertFalse(reopened.eligible(self.job, 1000))
        self.assertTrue(reopened.eligible(dict(self.job, fingerprint='new-inputs'), 1000))
        reopened.db.close()

    def test_uncertain_outcome_requires_explicit_recovery(self):
        self.store.start(self.job, 'run.log', 100)
        self.assertEqual(self.store.recover(), [self.job['key']])
        self.assertFalse(self.store.eligible(self.job, 10000))
        self.assertFalse(self.store.eligible(funnel.make_job('scope', 'another-phase', issue()), 10000))
        self.store.retry_uncertain(self.job['key'])
        self.assertTrue(self.store.eligible(self.job, 10000))

    def test_stale_worker_cannot_overwrite_new_attempt(self):
        old = self.store.start(self.job, 'old.log', 100)
        self.store.start(self.job, 'new.log', 200)
        with self.assertRaises(funnel.DispatchError):
            self.store.finish(self.job['key'], old, 0, 60, 200)


class DiscoveryTests(unittest.TestCase):
    def setUp(self):
        observation = patch.object(funnel.GitHub, 'code_state', return_value=None)
        observation.start()
        self.addCleanup(observation.stop)
        self.github = funnel.GitHub('test/repo', 'agent/scope/test', '.fullsend')

    @patch.object(funnel, 'json_command')
    def test_pagination_includes_more_than_200_and_filters_prs_and_unauthorized(self, run):
        items = [issue(i) for i in range(1, 252)]
        items += [issue(252, pull_request={})]
        unauthorized = issue(253)
        unauthorized['labels'] = ['agent/scope/test']
        items.append(unauthorized)
        run.return_value = [items[:100], items[100:200], items[200:]]
        self.assertEqual(len(self.github.discover()), 251)
        args = run.call_args.args[0]
        self.assertIn('--paginate', args)
        self.assertIn('--slurp', args)
        self.assertIn('state=all', args)

    @patch.object(funnel, 'json_command')
    def test_hosted_lifecycle_agents_are_not_dispatched_as_phases(self, run):
        run.return_value = [{'agent': agent} for agent in
                            ('ingest', 'reconcile', 'code-implementation')]
        self.assertEqual(self.github.classify(issue()), ['code-implementation'])

    def test_pr_requires_exact_link_and_rejects_ambiguity(self):
        self.assertEqual(self.github.review_pr(issue(), [pr()])['number'], 10)
        for prs in ([pr(10), pr(11)], [pr(body='Fixes #11')], [pr(body='mentions #1')], []):
            with self.subTest(prs=prs), self.assertRaises(funnel.DispatchError):
                self.github.review_pr(issue(), prs)
        item = issue()
        item['body'] = 'Implementation: https://github.com/test/repo/pull/10'
        self.assertEqual(self.github.review_pr(item, [pr(body='no closing link')])['number'], 10)

    def test_pr_head_changes_fingerprint(self):
        before = funnel.make_job('scope', 'code-review', issue(), pr())
        changed = pr()
        changed['head']['sha'] = 'new-sha'
        self.assertNotEqual(before['fingerprint'], funnel.make_job('scope', 'code-review', issue(), changed)['fingerprint'])

    @patch.object(funnel, 'json_command', side_effect=funnel.DispatchError('CEL failed'))
    def test_classification_failure_is_not_silently_empty(self, _):
        with self.assertRaises(funnel.DispatchError):
            self.github.classify(issue())


class ImplementationCycleTests(unittest.TestCase):
    def setUp(self):
        observation = patch.object(funnel.GitHub, 'code_state', return_value=None)
        observation.start()
        self.addCleanup(observation.stop)
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.store = funnel.Store(Path(self.tmp.name)/'state.db')
        self.addCleanup(self.store.db.close)
        args = funnel.parse_args(['agent/scope/test', '--dry-run', '--lifecycle', 'github-only', '--target-repo', self.tmp.name])
        self.coordinator = funnel.Coordinator(args, self.store, -1)
        self.github = self.coordinator.github

    # Verifies: SDLC-LOC-05.01
    def test_repeated_rejections_distinct_but_polling_and_restart_stable(self):
        for phase in ('code', 'spec'):
            agent = phase+'-implementation'
            item = issue()
            label = f'agent/review-{phase}-rejected'
            item['labels'] += ['agent/review-spec-approved', label]
            events = [dict(id=10, event='labeled', label=dict(name=label))]
            pull = pr()
            def pages(resource, **fields):
                return [pull] if resource == 'pulls' else events
            with patch.object(self.github, 'pages', side_effect=pages), patch.object(self.github, 'discover', return_value=[item]), patch.object(self.github, 'classify', return_value=[agent]), patch.object(self.github, 'current', return_value=item):
                self.coordinator.discover()
                first = self.coordinator.candidates[0]
                run = self.store.start(first, 'run.log', 100)
                self.store.finish(first['key'], run, 0, 60, 200, now=110)
                self.assertFalse(self.store.eligible(self.github.phase_job('agent/scope/test', agent, item), 200))
                # Unrelated issue activity must not defeat deduplication.
                events.append(dict(id=11, event='labeled', label=dict(name='unrelated')))
                self.assertEqual(first['fingerprint'], self.github.phase_job('agent/scope/test', agent, item)['fingerprint'])
                # Labels and PR head can be identical after a second review.
                events.append(dict(id=12, event='labeled', label=dict(name=label)))
                self.assertFalse(self.coordinator.authorized(first))
                self.coordinator.discover()
                second = self.coordinator.candidates[0]
                self.assertNotEqual(first['fingerprint'], second['fingerprint'])
                self.assertTrue(self.store.eligible(second, 200))
                self.assertTrue(self.coordinator.authorized(second))
                run = self.store.start(second, 'run.log', 200)
                self.store.finish(second['key'], run, 0, 60, 200, now=210)
                reopened = funnel.Store(Path(self.tmp.name)/'state.db')
                try:
                    self.assertFalse(reopened.eligible(self.github.phase_job('agent/scope/test', agent, item), 300))
                finally:
                    reopened.db.close()
                pull['head']['sha'] = 'new-commit'
                self.assertFalse(self.coordinator.authorized(second))
                self.assertTrue(self.store.eligible(self.github.phase_job('agent/scope/test', agent, item), 300))

    def test_initial_implementation_allows_no_pr_but_rejection_requires_evidence(self):
        item = issue()
        with patch.object(self.github, 'pages', return_value=[]):
            self.assertEqual(self.github.phase_job('scope', 'spec-implementation', item)['pr_number'], '')
            item['labels'].append('agent/review-spec-rejected')
            with self.assertRaises(funnel.DispatchError):
                self.github.phase_job('scope', 'spec-implementation', item)
        with patch.object(self.github, 'pages', return_value=[]):
            with self.assertRaises(funnel.DispatchError):
                self.github.phase_job('scope', 'spec-implementation', item, [pr()])
        with self.assertRaises(funnel.DispatchError):
            self.github.phase_job('scope', 'spec-implementation', item, [pr(), pr(11)])


class PendingTriageTests(unittest.TestCase):
    def test_unlinked_authorized_issues_are_normal_queue_status(self):
        with tempfile.TemporaryDirectory() as tmp:
            args=funnel.parse_args(['agent/scope/test','--dry-run','--lifecycle','jira'])
            store=funnel.Store(Path(tmp)/'state.db');self.addCleanup(store.db.close)
            coordinator=funnel.Coordinator(args,store,-1)
            record=issue(708)
            blocked=issue(709);blocked['labels'].append('agent/blocked')
            closed=issue(710);closed['state']='closed'
            with patch.object(coordinator.github,'discover',return_value=[record,blocked,closed]):
                # First intake launch must already expose the normal queue count.
                coordinator.discover()
                self.assertEqual([i['number'] for i in coordinator.waiting_for_triage],[708])
                self.assertEqual(coordinator.errors,[])
                ingest=coordinator.candidates[0]
                self.assertIn(ingest['agent'],('ingest','funnel-ingest'))
                run=store.start(ingest,'intake.log',time.time())
                store.finish(ingest['key'],run,0,60,3600)
                # The cached/no-new-launch path is also informational, not an error.
                coordinator.discover()
                self.assertEqual(coordinator.errors,[])
                self.assertEqual(len(coordinator.waiting_for_triage),1)
                self.assertFalse(any(j['agent']=='issue-triage' for j in coordinator.candidates))
            record['labels'].append('agent/execution-record')
            reconcile=funnel.make_job(args.scope,'reconcile',record)
            with patch.object(coordinator.github,'discover',return_value=[record]), patch.object(coordinator.github,'pages',return_value=[]), patch.object(coordinator,'reconcile_job',return_value=reconcile):
                coordinator.discover()
                self.assertEqual(coordinator.waiting_for_triage,[])
                self.assertEqual(coordinator.errors,[])
                self.assertTrue(any(j['agent']=='reconcile' for j in coordinator.candidates))
class ReviewRequestCycleTests(unittest.TestCase):
    # Verifies: SDLC-LOC-05
    def test_return_to_identical_review_state_is_a_new_request(self):
        for phase in ('code','spec'):
            with self.subTest(phase=phase), tempfile.TemporaryDirectory() as tmp:
                args=funnel.parse_args(['agent/scope/test','--dry-run','--lifecycle','github-only'])
                store=funnel.Store(Path(tmp)/'state.db');self.addCleanup(store.db.close)
                coordinator=funnel.Coordinator(args,store,-1)
                github=coordinator.github
                agent=phase+'-review';label='agent/reviewable-'+phase
                item=issue();item['labels'].append(label)
                pull=pr()
                state=dict(head_sha='abc',base_sha='base',state='open',checks='green',draft=False,mergeable=True,mergeable_state='clean',changed=False)
                events=[dict(id=10,event='labeled',label=dict(name=label),created_at='1970-01-01T00:00:01Z')]
                def pages(resource,**fields):return [pull] if resource=='pulls' else list(events)
                with patch.object(github,'pages',side_effect=pages), patch.object(github,'discover',return_value=[item]), patch.object(github,'classify',return_value=[agent]), patch.object(github,'current',return_value=item), patch.object(github,'code_state',return_value=state):
                    first=github.phase_job(args.scope,agent,item,[pull])
                    run=store.start(first,'old.log',100);store.finish(first['key'],run,0,60,200,now=110)
                    events.append(dict(id=11,event='labeled',label=dict(name='unrelated')))
                    self.assertEqual(first['fingerprint'],github.phase_job(args.scope,agent,item,[pull])['fingerprint'])
                    # Approval was revoked and the identical phase label was restored.
                    events.append(dict(id=12,event='labeled',label=dict(name=label),created_at='1970-01-01T00:03:00Z'))
                    self.assertFalse(coordinator.authorized(first))
                    coordinator.discover()
                    second=coordinator.candidates[0]
                    if phase=='code':
                        saved=json.loads(store.get(first['key'])['payload'])
                        self.assertFalse(saved['code_readiness']['review_current'])
                        self.assertEqual(saved['review_request_event'],'10')
                    self.assertNotEqual(first['fingerprint'],second['fingerprint'])
                    self.assertEqual(second['review_request_event'],'12')
                    self.assertTrue(store.eligible(second,200))
                    run=store.start(second,'new.log',200);store.finish(second['key'],run,0,60,400,now=210)
                    coordinator.discover()
                    self.assertFalse(store.eligible(coordinator.candidates[0],400))
                    # A new dispatcher observes the same identity after restart.
                    other=funnel.GitHub(args.repo,args.scope,args.fullsend_dir)
                    with patch.object(other,'pages',side_effect=pages), patch.object(other,'code_state',return_value=state):
                        self.assertEqual(second['fingerprint'],other.phase_job(args.scope,agent,item,[pull])['fingerprint'])

    def test_unreadable_or_missing_review_event_fails_closed(self):
        github=funnel.GitHub('test/repo','agent/scope/test','.fullsend')
        item=issue();item['labels'].append('agent/reviewable-code')
        for result in ([],[dict(id=1,event='labeled',label=dict(name='other'))]):
            with patch.object(github,'pages',return_value=result):
                with self.assertRaises(funnel.DispatchError):github.phase_job(github.scope,'code-review',item,[pr()])
        with patch.object(github,'pages',side_effect=funnel.DispatchError('API unavailable')):
            with self.assertRaises(funnel.DispatchError):github.phase_job(github.scope,'code-review',item,[pr()])

class CodeReadinessTests(unittest.TestCase):
    def setUp(self):
        # Older completed-run fixtures predate review-request identity.
        request = patch.object(funnel.GitHub, 'review_request', return_value=None)
        request.start();self.addCleanup(request.stop)

    def test_watch_observes_approved_issues_and_respects_worker_ownership(self):
        with tempfile.TemporaryDirectory() as tmp:
            args = funnel.parse_args(['agent/scope/test', '--dry-run', '--lifecycle', 'github-only'])
            args.refresh_code_state = True
            store = funnel.Store(Path(tmp)/'state.db')
            self.addCleanup(store.db.close)
            coordinator = funnel.Coordinator(args,store,-1)
            item = issue()
            approved = ['agent/scope/test','agent/allowed','agent/review-code-approved']
            item['labels'] = approved.copy()
            inspections = []
            def observe(record, pull, inspect=True):
                inspections.append(inspect)
                if not inspect:
                    item['labels'] = ['agent/scope/test','agent/allowed','agent/code-conflicts']
                return dict(changed=not inspect, mergeable=False, checks='green')
            with patch.object(coordinator.github,'discover',return_value=[item]), patch.object(coordinator.github,'pages',return_value=[pr()]), patch.object(coordinator.github,'current',side_effect=lambda n:item), patch.object(coordinator.github,'code_state',side_effect=observe), patch.object(coordinator.github,'classify',side_effect=lambda row:['code-implementation'] if 'agent/code-conflicts' in row['labels'] else []):
                coordinator.discover()
                self.assertFalse(inspections[0])
                self.assertEqual([job['agent'] for job in coordinator.candidates],['code-implementation'])
                item['labels'] = approved.copy()
                inspections.clear()
                active = funnel.make_job(args.scope,'code-review',item)
                store.start(active,'active.log',100)
                coordinator.discover()
                self.assertEqual(inspections,[True])
                self.assertEqual(item['labels'],approved)
                self.assertEqual(coordinator.candidates,[])

    # Verifies: SDLC-HOOK-14.01
    def test_pending_to_green_and_mergeability_changes_release_deduplication(self):
        github = funnel.GitHub('test/repo','agent/scope/test','.fullsend')
        item = issue()
        item['labels'].append('agent/reviewable-code')
        state = dict(checks='pending', state='open', head_sha='abc', base_sha='base',
                     mergeable=True, mergeable_state='clean', draft=False, changed=False)
        with tempfile.TemporaryDirectory() as tmp, patch.object(github,'code_state',side_effect=lambda *args:dict(state)):
            store = funnel.Store(Path(tmp)/'state.db')
            try:
                pending = github.phase_job(github.scope,'code-review',item,[pr()])
                run = store.start(pending,'run.log',100)
                store.finish(pending['key'],run,0,60,200,now=101)
                self.assertFalse(store.eligible(github.phase_job(github.scope,'code-review',item,[pr()]),200))
                state['checks']='green'
                green = github.phase_job(github.scope,'code-review',item,[pr()])
                self.assertTrue(store.eligible(green,200))
                state['base_sha']='new-base'
                state.update(mergeable=False,mergeable_state='dirty')
                conflict = github.phase_job(github.scope,'code-review',item,[pr()])
                self.assertNotEqual(green['fingerprint'],conflict['fingerprint'])
            finally:
                store.db.close()


class LocalLaunchTests(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.root = Path(self.tmp.name)
        (self.root/'.hypershell').mkdir()
        (self.root/'.hypershell/execute-sdlc').symlink_to(ENTRY.parent, target_is_directory=True)
        self.fake = self.root/'capture'
        self.fake.write_text('#!/usr/bin/env python3\nimport json,os,sys\nprint(json.dumps(dict(args=sys.argv[1:],model=os.environ.get("FULLSEND_MODEL"),concurrency=os.environ.get("CONCURRENCY"),project=os.environ.get("ANTHROPIC_VERTEX_PROJECT_ID"),intake=os.environ.get("FULLSEND_INTAKE_INTERVAL"))))\n')
        self.fake.chmod(0o755)
        self.env = dict(os.environ, FUNNEL_DISPATCH_BINARY=str(self.fake), FULLSEND_CONFIG_FILE=str(self.root/'settings.json'))
        tools = self.root/'bin'
        tools.mkdir()
        gh = tools/'gh'
        gh.write_text('#!/usr/bin/env python3\nimport json,os,sys,urllib.parse\nmode=os.environ.get("TEST_SCOPE_LOOKUP", "ok")\nif mode == "error": sys.exit(1)\nprint(json.dumps({"name": "wrong-label" if mode == "wrong" else urllib.parse.unquote(sys.argv[-1].split("/labels/")[-1])}))\n')
        gh.chmod(0o755)
        self.env['PATH'] = str(tools)+os.pathsep+self.env['PATH']

        for key in ('SCOPE','MODEL','ENV_FILE','CONCURRENCY','FULLSEND_SCOPE','FULLSEND_MODEL','FULLSEND_LIFECYCLE','FULLSEND_LAUNCH_SCOPE','FULLSEND_LAUNCH_MODEL','FULLSEND_LAUNCH_ENV_FILE','FULLSEND_LAUNCH_CONCURRENCY'):
            self.env.pop(key, None)

    def invoke(self, target='fullsend', *values):
        return subprocess.run(['make','--no-print-directory','-s','-f',str(ROOT/'Makefile'),target,*values],cwd=self.root,env=self.env,text=True,capture_output=True,timeout=15)

    # Verifies: SDLC-LOC-02.01
    def test_local_config_make_overrides_and_action_modes(self):
        (self.root/'.hypershell/fullsend.env').write_text('FULLSEND_SCOPE=agent/scope/local\nFULLSEND_MODEL=file-model\nCONCURRENCY=2\n')
        self.env['CONCURRENCY']='7'
        for target, flag in [('fullsend','--watch'),('fullsend-status','--status')]:
            result=self.invoke(target)
            self.assertEqual(result.returncode,0,result.stderr)
            value=json.loads(result.stdout)
            self.assertEqual(value['args'],['agent/scope/local',flag])
            self.assertEqual(value['model'],'file-model')
            self.assertEqual(value['concurrency'],'2')
        result=self.invoke('fullsend','SCOPE=agent/scope/override','MODEL=chosen-model','CONCURRENCY=10')
        self.assertEqual(result.returncode,0,result.stderr)
        self.assertEqual(json.loads(result.stdout)['args'],['agent/scope/override','--model','chosen-model','--concurrency','10','--watch'])

    # Verifies: SDLC-LOC-06.03
    def test_make_intake_interval_overrides_file_and_inherited_environment(self):
        self.env['FULLSEND_INTAKE_INTERVAL']='600'
        (self.root/'.hypershell/fullsend.env').write_text('FULLSEND_SCOPE=agent/scope/local\nFULLSEND_INTAKE_INTERVAL=300\n')
        result=self.invoke('fullsend','INTAKE_INTERVAL=60')
        self.assertEqual(result.returncode,0,result.stderr)
        value=json.loads(result.stdout)
        self.assertEqual(value['intake'],'300')
        self.assertEqual(value['args'],['agent/scope/local','--intake-interval','60','--watch'])

    # Verifies: SDLC-LOC-12
    def test_saved_scope_is_reused_and_explicit_make_scope_wins(self):
        (self.root/'settings.json').write_text(json.dumps({'version':1,'values':{'scope':'agent/scope/saved'}}))
        result=self.invoke()
        self.assertEqual(result.returncode,0,result.stderr)
        self.assertEqual(json.loads(result.stdout)['args'][0],'agent/scope/saved')
        result=self.invoke('fullsend','SCOPE=agent/scope/explicit')
        self.assertEqual(result.returncode,0,result.stderr)
        self.assertEqual(json.loads(result.stdout)['args'][0],'agent/scope/explicit')

    def test_external_file_with_spaces_and_literal_arguments(self):
        path=self.root/'existing inference.env'
        path.write_text('FULLSEND_SCOPE=agent/scope/external\nANTHROPIC_VERTEX_PROJECT_ID=existing-project\n')
        result=self.invoke('fullsend','ENV_FILE='+str(path),"MODEL=model; touch SHOULD_NOT_EXIST")
        self.assertEqual(result.returncode,0,result.stderr)
        value=json.loads(result.stdout)
        self.assertIn('model; touch SHOULD_NOT_EXIST',value['args'])
        self.assertEqual(value['project'],'existing-project')
        self.assertFalse((self.root/'SHOULD_NOT_EXIST').exists())

    def test_missing_scope_and_explicit_file_fail_before_launch(self):
        result=self.invoke()
        self.assertNotEqual(result.returncode,0)
        self.assertIn('set FULLSEND_SCOPE',result.stderr)
        result=self.invoke('fullsend','ENV_FILE=missing.env','SCOPE=agent/scope/test')
        self.assertNotEqual(result.returncode,0)
        self.assertIn('ENV_FILE does not exist',result.stderr)

    def test_exported_environment_and_help_without_config(self):
        self.env.update(FULLSEND_SCOPE='agent/scope/shell',FULLSEND_MODEL='shell-model')
        result=self.invoke()
        self.assertEqual(result.returncode,0,result.stderr)
        self.assertEqual(json.loads(result.stdout)['args'],['agent/scope/shell','--watch'])
        self.env.pop('FULLSEND_SCOPE')
        result=self.invoke('fullsend-help')
        self.assertEqual(result.returncode,0,result.stderr)
        self.assertIn('make fullsend-status',result.stdout)
        self.assertNotIn('usage:',result.stdout)

    # Verifies: SDLC-LOC-01.01
    def test_unregistered_or_unverifiable_scope_blocks_start_but_not_status(self):
        self.env['FULLSEND_SCOPE'] = 'agent/scope/test'
        for mode in ('error', 'wrong'):
            self.env['TEST_SCOPE_LOOKUP'] = mode
            result = self.invoke()
            self.assertNotEqual(result.returncode, 0)
            self.assertIn('cannot verify registered scope', result.stderr)
            self.assertEqual(result.stdout, '')
            self.assertEqual(self.invoke('fullsend-status').returncode, 0)

    def test_doctor_reports_setup_without_launching_or_leaking_tokens(self):
        spec=importlib.util.spec_from_file_location('local_doctor',ENTRY.with_name('local_doctor.py'))
        doctor=importlib.util.module_from_spec(spec)
        spec.loader.exec_module(doctor)
        import contextlib
        import io
        output=io.StringIO()
        with patch.object(doctor.shutil,'which',return_value='/fake/tool'), patch.object(doctor,'prepare_inference'), patch.object(doctor,'selected_auth',return_value=dict(mode='acli',site_url='https://example.atlassian.net')), patch.object(doctor,'read_keyring',return_value=dict(authorization='SECRET_NEVER_PRINT')), patch.dict(os.environ,{},clear=True), contextlib.redirect_stdout(output):
            self.assertEqual(doctor.main(),0)
        self.assertNotIn('SECRET_NEVER_PRINT',output.getvalue())
        output=io.StringIO()
        with patch.object(doctor.shutil,'which',return_value=None), patch.object(doctor,'prepare_inference',side_effect=doctor.DispatchError('missing ADC')), patch.object(doctor,'selected_auth',side_effect=doctor.JiraAuthError('missing Jira profile')), contextlib.redirect_stdout(output):
            self.assertEqual(doctor.main(),1)
        self.assertIn('missing ADC',output.getvalue())
        self.assertIn('missing Jira profile',output.getvalue())


class AuthTests(unittest.TestCase):
    @patch.object(funnel, 'command', side_effect=[funnel.DispatchError('cached OIDC token has expired'), '{}'])
    @patch.object(funnel.sys.stdin, 'isatty', return_value=False)
    @patch.object(funnel.subprocess, 'Popen')
    def test_headless_waits_and_recovers_without_login(self, launch, _, probe):
        auth = funnel.GatewayAuth(30)
        self.assertFalse(auth.ready(100))
        self.assertFalse(auth.ready(129))
        self.assertTrue(auth.ready(130))
        self.assertEqual(probe.call_count, 2)
        launch.assert_not_called()


    @patch.object(funnel, 'command', side_effect=[funnel.DispatchError('Unauthenticated'), funnel.DispatchError('Unauthenticated'), '{}'])
    @patch.object(funnel.sys.stdin, 'isatty', return_value=True)
    @patch.object(funnel.sys.stderr, 'isatty', return_value=True)
    @patch.object(funnel.subprocess, 'Popen')
    def test_failed_interactive_login_keeps_retrying_and_rechecks(self, launch, _a, _b, probe):
        login = Mock()
        login.poll.side_effect = [None, 1, 0]
        launch.return_value = login
        auth = funnel.GatewayAuth(30)
        self.assertFalse(auth.ready(100))
        self.assertFalse(auth.ready(101))
        self.assertFalse(auth.ready(102))
        self.assertFalse(auth.ready(132))
        self.assertTrue(auth.ready(162))
        self.assertEqual(launch.call_count, 2)
        self.assertEqual(probe.call_count, 3)

    @patch.object(funnel, 'command', side_effect=[funnel.DispatchError('connection refused'), '{}'])
    @patch.object(funnel.subprocess, 'Popen')
    def test_network_failure_retries_without_browser(self, launch, _):
        auth = funnel.GatewayAuth(1)
        self.assertFalse(auth.ready(100))
        self.assertTrue(auth.ready(101))
        launch.assert_not_called()


class ReconcileScheduleTests(unittest.TestCase):
    def setUp(self):
        self.tmp=tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.store=funnel.Store(Path(self.tmp.name)/'state.db')
        self.addCleanup(self.store.db.close)
        args=funnel.parse_args(['agent/scope/test','--dry-run','--target-repo',self.tmp.name])
        self.coordinator=funnel.Coordinator(args,self.store,-1)

    def job(self, now, item=None, prs=None):
        with patch.object(funnel.time,'time',return_value=now):
            return self.coordinator.reconcile_job(item or issue(), prs or [])

    def complete(self, job, started=1000, finished=1100):
        run=self.store.start(job,'/tmp/sync.log',started)
        self.store.finish(job['key'],run,0,60,3600,now=finished)

    def test_unchanged_sync_does_not_repeat_at_clock_boundary(self):
        first=self.job(1000)
        self.complete(first)
        for now in (1801,3601,10000):
            self.assertEqual(self.job(now)['fingerprint'],first['fingerprint'])

    def test_unchanged_closed_sync_does_not_repeat_after_six_hours(self):
        closed=issue()
        closed['state']='closed'
        first=self.job(1000,closed)
        self.complete(first)
        for now in (21601,86400,1000000):
            self.assertEqual(self.job(now,closed)['fingerprint'],first['fingerprint'])

    def test_issue_and_pr_changes_sync_immediately(self):
        first=self.job(1000,prs=[pr()])
        self.complete(first)
        changed=issue()
        changed['title']='Changed title'
        self.assertNotEqual(self.job(1101,changed,[pr()])['fingerprint'],first['fingerprint'])
        changed_pr=pr()
        changed_pr['head']['sha']='changed-head'
        self.assertNotEqual(self.job(1101,prs=[changed_pr])['fingerprint'],first['fingerprint'])

    def test_worker_completion_triggers_sync_immediately(self):
        first=self.job(1000)
        self.complete(first)
        worker=funnel.make_job('agent/scope/test','code-implementation',issue())
        run=self.store.start(worker,'/tmp/work.log',1101)
        self.store.finish(worker['key'],run,1,60,3600,now=1102)
        self.assertNotEqual(self.job(1103)['fingerprint'],first['fingerprint'])

    def test_old_successful_clock_fingerprint_is_reused_on_upgrade(self):
        legacy=self.job(1000)
        legacy.pop('source_fingerprint')
        legacy['fingerprint']=funnel.fingerprint([
            funnel.make_job('agent/scope/test','reconcile',issue())['fingerprint'],[],None,1])
        self.complete(legacy)
        self.assertEqual(self.job(4000)['fingerprint'],legacy['fingerprint'])


    # Verifies: SDLC-LOC-06.02
    def test_jira_probes_only_launch_on_content_changes_and_survive_restart(self):
        read=Mock(return_value=('original','1970-01-01T00:00:00Z'))
        self.coordinator.reconcile_probe=ReconcileProbe(self.store.db,read)
        item=issue();item['state']='closed';item['body']='HYPERSHELL-123'
        first=self.job(1000,item);self.complete(first)
        for now in (1101,10000,22600,45000):
            self.assertEqual(self.job(now,item)['fingerprint'],first['fingerprint'])
        self.assertEqual(read.call_count,3)
        read.return_value=('edited','1970-01-02T00:00:00Z')
        changed=self.job(70000,item)
        self.assertNotEqual(changed['fingerprint'],first['fingerprint'])
        self.assertEqual(self.job(70001,item)['fingerprint'],changed['fingerprint'])
        self.complete(changed,started=70001,finished=70100)
        self.coordinator.reconcile_probe=ReconcileProbe(self.store.db,read)
        self.assertEqual(self.job(70200,item)['fingerprint'],changed['fingerprint'])
        # A successful agent's own Jira writes become the new baseline.
        read.return_value=('agent-writes','1970-01-01T00:00:00Z')
        self.coordinator.reconcile_probe.generation(changed['key'],item['body'],None,0,now=70300,baseline=True)
        self.assertEqual(self.job(100000,item)['fingerprint'],changed['fingerprint'])

    # Verifies: SDLC-LOC-06.02
    def test_jira_failure_is_not_no_drift_and_retries_without_agent(self):
        read=Mock(side_effect=ProbeError('unavailable'))
        self.coordinator.reconcile_probe=ReconcileProbe(self.store.db,read)
        item=issue();item['body']='HYPERSHELL-123'
        with self.assertRaises(ProbeError):self.job(1000,item)
        with self.assertRaises(ProbeError):self.job(1001,item)
        self.assertEqual(read.call_count,1)
        self.assertEqual(self.store.db.execute('SELECT count(*) FROM runs').fetchone()[0],0)
        read.side_effect=None;read.return_value=('restored','1970-01-01T00:00:00Z')
        self.job(1061,item)
        self.assertEqual(read.call_count,2)

    def test_upgrade_uses_jira_edit_timestamp_without_blanket_replay(self):
        item=issue();item['state']='closed';item['body']='HYPERSHELL-123'
        old=self.job(1000,item);self.complete(old)
        read=Mock(return_value=('baseline','1970-01-01T00:00:00Z'))
        self.coordinator.reconcile_probe=ReconcileProbe(self.store.db,read)
        self.assertEqual(self.job(80000,item)['fingerprint'],old['fingerprint'])
        self.store.db.execute('DELETE FROM reconcile_observations');self.store.db.commit()
        read.return_value=('changed','1970-01-02T00:00:00Z')
        self.assertNotEqual(self.job(80001,item)['fingerprint'],old['fingerprint'])


class AuthorizationTests(unittest.TestCase):
    def setUp(self):
        # Older completed-run fixtures predate review-request identity.
        request = patch.object(funnel.GitHub, 'review_request', return_value=None)
        request.start();self.addCleanup(request.stop)
        observation = patch.object(funnel.GitHub, 'code_state', return_value=None)
        observation.start()
        self.addCleanup(observation.stop)

    def test_removed_authorization_and_stale_labels_cannot_launch(self):
        args=funnel.parse_args(['agent/scope/test','--lifecycle','github-only','--dry-run'])
        store=Mock()
        store.db.execute.return_value=[]
        coordinator=funnel.Coordinator(args, store, -1)
        job=funnel.make_job(args.scope,'issue-triage',issue())
        for labels in (['agent/scope/test'], ['agent/allowed'],
                       ['agent/scope/test','agent/allowed','agent/blocked']):
            changed=issue()
            changed['labels']=labels
            with patch.object(coordinator.github, 'current', return_value=changed):
                self.assertFalse(coordinator.authorized(job))

    def test_discovery_persists_live_readiness_without_changing_completed_run(self):
        with tempfile.TemporaryDirectory() as tmp:
            args=funnel.parse_args(['agent/scope/test','--dry-run','--lifecycle','github-only','--target-repo',tmp])
            store=funnel.Store(Path(tmp)/'state.db')
            self.addCleanup(store.db.close)
            coordinator=funnel.Coordinator(args,store,-1)
            item=issue();item['labels'].append('agent/reviewable-code')
            job=funnel.make_job(args.scope,'code-review',item,pr())
            job['repo']='test/repo'
            run_id=store.start(job,'review.log',time.time()-60)
            store.finish(job['key'],run_id,0,60,3600)
            state=dict(head_sha='abc',checks='pending',state='open',draft=False,mergeable=True,changed=False)
            with patch.object(coordinator.github,'discover',return_value=[item]), patch.object(coordinator.github,'pages',return_value=[pr()]), patch.object(coordinator.github,'classify',return_value=['code-review']), patch.object(coordinator.github,'code_state',return_value=state):
                coordinator.discover()
            row=store.get(job['key'])
            self.assertEqual(row['status'],'succeeded')
            self.assertEqual(row['fingerprint'],job['fingerprint'])
            payload=json.loads(row['payload'])
            self.assertEqual(payload['code_readiness']['checks'],'pending')
            self.assertTrue(payload['code_readiness']['review_current'])
            self.assertNotIn('review_current',state)
            self.assertEqual(payload['pr_head_sha'],'abc')
            # New PR commits must never inherit the old review's waiting status.
            state['head_sha']='new-head'
            with patch.object(coordinator.github,'discover',return_value=[item]), patch.object(coordinator.github,'pages',return_value=[pr()]), patch.object(coordinator.github,'classify',return_value=['code-review']), patch.object(coordinator.github,'code_state',return_value=state):
                coordinator.discover()
            payload=json.loads(store.get(job['key'])['payload'])
            self.assertFalse(payload['code_readiness']['review_current'])
            self.assertEqual(payload['pr_head_sha'],'abc')
            self.assertIn('agent/reviewable-code',payload['labels'])

    def test_matching_legacy_review_remembers_head_when_ci_changes(self):
        with tempfile.TemporaryDirectory() as tmp:
            args=funnel.parse_args(['agent/scope/test','--dry-run','--lifecycle','github-only','--target-repo',tmp])
            store=funnel.Store(Path(tmp)/'state.db');self.addCleanup(store.db.close)
            coordinator=funnel.Coordinator(args,store,-1)
            item=issue();item['labels'].append('agent/reviewable-code')
            state=dict(head_sha='abc',checks='pending',state='open',draft=False,mergeable=True,changed=False)
            job=funnel.make_job(args.scope,'code-review',item,pr());job.pop('pr_head_sha');job['repo']='test/repo'
            job['fingerprint']=funnel.fingerprint([job['fingerprint'],{k:v for k,v in state.items() if k!='changed'}])
            run=store.start(job,'review.log',time.time()-60);store.finish(job['key'],run,0,60,3600)
            for checks in ('pending','green'):
                state['checks']=checks
                with patch.object(coordinator.github,'discover',return_value=[item]), patch.object(coordinator.github,'pages',return_value=[pr()]), patch.object(coordinator.github,'classify',return_value=['code-review']), patch.object(coordinator.github,'code_state',return_value=state):
                    coordinator.discover()
                payload=json.loads(store.get(job['key'])['payload'])
                self.assertEqual(payload['pr_head_sha'],'abc')
                self.assertTrue(payload['code_readiness']['review_current'])

    def test_changed_review_head_requires_rediscovery(self):
        args=funnel.parse_args(['agent/scope/test','--lifecycle','github-only','--dry-run'])
        store=Mock()
        store.db.execute.return_value=[]
        coordinator=funnel.Coordinator(args, store, -1)
        job=funnel.make_job(args.scope,'code-review',issue(),pr())
        changed=pr()
        changed['head']['sha']='new-sha'
        with patch.object(coordinator.github, 'current', return_value=issue()), patch.object(coordinator.github, 'pages', return_value=[changed]):
            self.assertFalse(coordinator.authorized(job))



MOCK_CLI = r'''#!/usr/bin/python3
import gzip, json, os, sys, time
from datetime import datetime, timedelta, timezone
from pathlib import Path
root=Path(os.environ['MOCK_STATE'])
name=Path(sys.argv[0]).name
args=sys.argv[1:]
def record(event):
    with (root/'calls').open('a') as f:
        f.write(json.dumps(dict(cmd=name,args=args,event=event,item=os.environ.get('ISSUE_NUMBER'),time=time.time(),gateway=os.environ.get('OPENSHELL_GATEWAY'),endpoint=os.environ.get('OPENSHELL_GATEWAY_ENDPOINT')))+'\n')
record('start')
if name=='acli':
    print('0')
elif name=='secret-tool':
    token=dict(access_token='test-access-token',refresh_token='NEVER-COPY-REFRESH',token_type='Bearer',expiry=(datetime.now(timezone.utc)+timedelta(hours=1)).isoformat())
    sys.stdout.buffer.write(gzip.compress(json.dumps(token).encode()))
elif name=='gh':
    def item(i):
        labels=['agent/allowed','agent/scope/test']
        if os.environ.get('MOCK_JIRA'):
            labels.append('agent/execution-record')
        if (root/('triaged-'+str(i))).exists():
            labels.append('agent/workable')
        return dict(number=i,html_url=f'https://github.com/test/repo/issues/{i}',labels=labels,state='closed' if os.environ.get('MOCK_JIRA') and i==2 else 'open',body='',title='test')
    if args[-1].split('/')[-1].isdigit():
        print(json.dumps(item(int(args[-1].split('/')[-1]))))
    elif 'issues' in ' '.join(args):
        time.sleep(float(os.environ.get('MOCK_DISCOVERY_DELAY','0')))
        p=root/'discovered'
        count=int(p.read_text())+1 if p.exists() else 1
        p.write_text(str(count))
        n=3 if os.environ.get('MOCK_NEW_ITEM') and count>1 else 2
        print(json.dumps([[item(i) for i in range(1,n+1)]]))
    else:
        print('[]')
elif name=='fullsend':
    if args[0]=='dispatch':
        event=json.load(sys.stdin)
        print('[]' if os.environ.get('MOCK_GATEWAY_TEST') or 'agent/workable' in event['state']['labels'] else '[{"agent":"issue-triage"}]')
    else:
        checkout=Path(args[args.index('--target-repo')+1])
        if checkout != root:  # Legacy Python workers still use the original path.
            assert (checkout/'.git').is_dir(), 'worker needs independent Git checkout'
        delays=json.loads(os.environ.get('MOCK_DELAYS','{}'))
        time.sleep(delays.get(os.environ.get('ISSUE_NUMBER'),0.05))
        if os.environ.get('MOCK_JIRA') and args[1]=='issue-triage':
            (root/('triaged-'+os.environ['ISSUE_NUMBER'])).touch()
        if args[1] in ('ingest','reconcile'):
            credentials=json.loads(Path(os.environ['LOCAL_DISPATCH_JIRA_CREDENTIALS_FILE']).read_text())
            assert credentials['version']==1 and credentials['authorization']
            assert 'refresh_token' not in credentials
            assert 'NEVER-COPY-REFRESH' not in json.dumps(credentials)
            if os.environ.get('MOCK_EXPECTED_JIRA_URL'):
                assert credentials['site_url']==os.environ['MOCK_EXPECTED_JIRA_URL']
            if os.environ.get('MOCK_EXPECTED_JIRA_AUTH'):
                assert credentials['mode']==os.environ['MOCK_EXPECTED_JIRA_AUTH']
        record('end')
        sys.exit(int(os.environ.get('MOCK_RECONCILE_EXIT','0') if args[1]=='reconcile' else os.environ.get('MOCK_EXIT','0')))
elif name=='hsctl':
    gateway=dict(id='gateway-test',name='test-gateway',phase='running',
                 route_address='grpcs://gateway.example.test:443',
                 oidc=dict(issuer='https://issuer.example.test',client_id='public-client',audience='test'))
    if args[:2]==['list','gateways'] and os.environ.get('MOCK_API_EXPIRED')=='1' and not (root/'api-signed-in').exists():
        print('session expired',file=sys.stderr)
        sys.exit(1)
    if args[0]=='login':
        (root/'api-signed-in').touch()
        print('MOCK_API_SIGNED_IN')
    elif args[0]=='config':
        print('API URL: https://api.hyp0.infra.hypershell.app')
    elif args[:2]==['list','managedClusters']:
        print(json.dumps(dict(items=[dict(id='cluster-test',name='test-cluster',capabilities=['provider/kind'])])))
    elif args[:2]==['create','gateway']:
        gateway['name']=args[args.index('--name')+1]
        print(json.dumps(gateway))
    elif args[0]=='get':
        print(json.dumps(gateway))
    else:
        print('{}')
elif name=='openshell':
    if os.environ.get('MOCK_GATEWAY_TEST'):
        if args[0]=='whoami' and not (root/'signed-in').exists():
            print('token expired',file=sys.stderr)
            sys.exit(1)
        if args[:2]==['gateway','list']:
            print('[]')
        elif args[:2] in (['gateway','add'],['gateway','login']):
            (root/'signed-in').touch()
            print('MOCK_GATEWAY_SIGNED_IN',flush=True)
        else:
            print('{}')
    else:
        print('{}')
'''


class ProcessTests(unittest.TestCase):
    def setUp(self):
        observation = patch.object(funnel.GitHub, 'code_state', return_value=None)
        observation.start()
        self.addCleanup(observation.stop)
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.root = Path(self.tmp.name)
        subprocess.run(['git', 'init', '-q', str(self.root)], check=True)
        subprocess.run(['git', '-C', str(self.root), '-c', 'user.name=Test',
                        '-c', 'user.email=test@example.com', '-c', 'core.hooksPath=/dev/null', 'commit', '--allow-empty', '-qm', 'initial'], check=True)
        (self.root/'.gitignore').write_text('*\n')
        harnesses = self.root/'.fullsend/harness'
        harnesses.mkdir(parents=True)
        for agent in ('ingest', 'reconcile'):
            (harnesses/f'{agent}.yaml').write_text(f'agent: agents/{agent}.md\ntrigger: "false"\n')

        bindir = self.root/'bin'
        bindir.mkdir()
        for name in ('gh', 'fullsend', 'openshell', 'acli', 'secret-tool', 'hsctl'):
            path = bindir/name
            path.write_text(MOCK_CLI)
            path.chmod(0o755)
        # Stub HTTP within child Python interpreters; fake Jira credentials must
        # never leave this integration fixture for a real tenant.
        (bindir/'sitecustomize.py').write_text("""import io, json, urllib.request
class JiraFixture:
 def open(self, request, timeout=30):
  if '/rest/api/3/search/jql' not in request.full_url:
   raise RuntimeError('Unexpected HTTP in fixture')
  return io.BytesIO(json.dumps({'issues': [], 'isLast': True}).encode())
urllib.request.build_opener = lambda *args: JiraFixture()
""")
        self.env = dict(os.environ, PATH=str(bindir)+':/usr/bin:/bin', GH_TOKEN='test', MOCK_STATE=str(self.root), PYTHONPATH=str(bindir), FULLSEND_CONFIG_FILE=str(self.root/'settings.json'))
        self.cmd = ['bash', str(ENTRY), 'agent/scope/test', '--repo', 'test/repo', '--state-dir', str(self.root/'state'),
                    '--concurrency', '2', '--poll-interval', '1', '--lifecycle', 'github-only']
        self.processes = []
        self.addCleanup(self.cleanup)

    def test_worker_keeps_ownership_until_result_is_saved(self):
        proc = self.start(MOCK_DELAYS='{"1":2,"2":2}')
        self.wait_for(lambda: len(self.runs()) == 2)
        rows = self.rows()
        self.assertEqual(len(rows), 2)
        dbpath = next((self.root/'state').glob('*/state.sqlite3'))
        connection = sqlite3.connect(dbpath)
        try:
            connection.execute('BEGIN IMMEDIATE')
            self.wait_for(lambda: len(self.calls('fullsend', 'end')) == 2)
            time.sleep(.2)
            for row in rows:
                digest = hashlib.sha256(json.dumps(row['run_id']).encode()).hexdigest()
                with (dbpath.parent/'workers'/(digest+'.lock')).open('a') as lock:
                    with self.assertRaises(BlockingIOError):
                        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        finally:
            connection.rollback()
            connection.close()
        self.assertEqual(proc.wait(timeout=8), 0)
        self.assertTrue(all(row['status']=='succeeded' for row in self.rows()))
        self.assertEqual(len(self.runs()), 2)

    def test_worker_uses_private_checkout_and_cleans_it_up(self):
        self.assertEqual(self.start().wait(timeout=8), 0)
        runs = [c for c in self.calls('fullsend') if c['args'][0] == 'run']
        self.assertTrue(runs)
        for call in runs:
            args = call['args']
            checkout = Path(args[args.index('--target-repo')+1])
            self.assertNotEqual(checkout, self.root)
            self.assertFalse(checkout.exists())

    def cleanup(self):
        for proc in self.processes:
            if proc.poll() is None:
                proc.terminate()
                proc.wait(timeout=5)
        deadline = time.time()+8
        while time.time()<deadline:
            rows = self.rows()
            if not any(row['status']=='running' for row in rows):
                break
            time.sleep(.1)

    def start(self, *args, **env):
        output = (self.root/f'output-{len(self.processes)}').open('w')
        proc = subprocess.Popen(self.cmd+list(args), env=dict(self.env, **env), cwd=self.root,
                                stdin=subprocess.DEVNULL, stdout=output, stderr=subprocess.STDOUT)
        output.close()
        self.processes.append(proc)
        return proc

    def calls(self, cmd=None, event=None):
        path = self.root/'calls'
        calls = [json.loads(line) for line in path.read_text().splitlines()] if path.exists() else []
        return [c for c in calls if (cmd is None or c['cmd']==cmd) and (event is None or c['event']==event)]

    def rows(self):
        files = list((self.root/'state').glob('*/state.sqlite3'))
        if not files:
            return []
        store = funnel.Store(files[0])
        rows = [dict(row) for row in store.db.execute('SELECT * FROM jobs')]
        store.db.close()
        return rows

    def wait_for(self, predicate, timeout=8):
        deadline = time.time()+timeout
        while time.time()<deadline:
            if predicate():
                return
            time.sleep(.05)
        self.fail('condition timed out: '+repr([p.read_text() for p in self.root.glob('output-*')]))

    def runs(self):
        return [c for c in self.calls('fullsend','start') if c['args'][0]=='run']

    def test_restart_deduplicates_completed_jobs_and_gateway_override(self):
        (self.root/'gateway.env').write_text('OPENSHELL_GATEWAY=wrong\nOPENSHELL_GATEWAY_ENDPOINT=https://wrong.example.test\n')
        self.assertEqual(self.start('--env-file', 'gateway.env', '--gateway', 'correct').wait(timeout=8), 0)
        self.assertEqual(self.start().wait(timeout=8), 0)
        self.assertEqual(sorted(c['item'] for c in self.runs()), ['1','2'])
        self.assertTrue(all(c['gateway']=='correct' and c['endpoint'] is None for c in self.runs()))

    def test_watch_discovers_new_work_before_slow_worker_finishes(self):
        proc = self.start('--watch', MOCK_DELAYS='{"1":4,"2":0.1,"3":0.1}', MOCK_NEW_ITEM='1')
        self.wait_for(lambda: any(c['item']=='3' for c in self.runs()))
        self.assertFalse(any(c['item']=='1' for c in self.calls('fullsend','end')))
        proc.terminate()
        proc.wait(timeout=5)

    def test_second_dispatcher_cannot_duplicate_surviving_workers(self):
        proc = self.start(MOCK_DELAYS='{"1":2,"2":2}')
        self.wait_for(lambda: len(self.runs())==2)
        proc.kill()
        proc.wait(timeout=5)
        second = self.start()
        time.sleep(.3)
        self.assertEqual(len(self.runs()), 2)
        self.wait_for(lambda: '2/2 running' in (self.root/'output-1').read_text())
        second.terminate()
        second.wait(timeout=5)
        self.wait_for(lambda: all(r['status']=='succeeded' for r in self.rows()))
        self.assertEqual(self.start().wait(timeout=8), 0)
        self.assertEqual(len(self.runs()), 2)

    # Verifies: SDLC-LOC-04.01
    def test_restart_uses_free_capacity_while_adopted_worker_runs(self):
        first = self.start('--watch', MOCK_DELAYS='{"1":5,"2":0.1}')
        self.wait_for(lambda: any(row['item']=='2' and row['status']=='succeeded' for row in self.rows()))
        first.terminate()
        first.wait(timeout=5)
        second = self.start('--watch', MOCK_NEW_ITEM='1')
        self.wait_for(lambda: any(call['item']=='3' for call in self.runs()))
        self.assertFalse(any(call['item']=='1' for call in self.calls('fullsend','end')))
        self.assertEqual(sum(call['item']=='1' for call in self.runs()), 1)
        second.terminate()
        second.wait(timeout=5)

    def test_live_second_dispatcher_monitors_without_duplicate_launches(self):
        first = self.start('--watch', MOCK_DELAYS='{"1":2,"2":2}')
        self.wait_for(lambda: len(self.runs())==2)
        second = self.start('--watch')
        self.wait_for(lambda: 'Monitoring existing work' in (self.root/'output-1').read_text())
        self.assertEqual(len(self.runs()), 2)
        first.terminate()
        first.wait(timeout=5)
        self.wait_for(lambda: '2/2 running' in (self.root/'output-1').read_text())
        second.terminate()
        second.wait(timeout=5)

    def test_legacy_worker_lock_shows_logs_and_resumes_after_release(self):
        directory = self.root/'state'/funnel.fingerprint('test/repo')[:16]
        store = funnel.Store(directory/'state.sqlite3')
        self.addCleanup(store.db.close)
        job = funnel.make_job('agent/scope/test', 'issue-triage', issue())
        run = store.start(job, '/tmp/legacy-worker.log', time.time())
        with (directory/'dispatcher.lock').open('a') as lock:
            fcntl.flock(lock, fcntl.LOCK_EX)
            second = self.start()
            self.wait_for(lambda: 'issue-triage | running' in (self.root/'output-0').read_text())
            self.assertFalse(self.runs())
            second.terminate()
            second.wait(timeout=5)
            self.assertIn('/tmp/legacy-worker.log', (self.root/'output-0').read_text().splitlines())
            third = self.start()
            self.wait_for(lambda: 'Monitoring existing work' in (self.root/'output-1').read_text())
            store.finish(job['key'], run, 0, 60, 3600)
        self.assertEqual(third.wait(timeout=8), 0)
        self.assertEqual([call['item'] for call in self.runs()], ['2'])

    # Verifies: SDLC-LOC-07
    def test_auth_refresh_continues_when_all_worker_slots_are_busy(self):
        proc = self.start('--watch', '--auth-check-interval', '1', MOCK_DELAYS='{"1":5,"2":5}')
        self.wait_for(lambda: len(self.runs())==2)
        initial = len(self.calls('openshell', 'start'))
        self.wait_for(lambda: len(self.calls('openshell', 'start')) >= initial+2)
        self.assertFalse(self.calls('fullsend', 'end'))
        proc.terminate()
        proc.wait(timeout=5)

    def test_go_runner_adopts_a_python_worker(self):
        output = (self.root/'output-0').open('w')
        first = subprocess.Popen([sys.executable, str(ENTRY.with_name('funnel_dispatch.py'))]+self.cmd[2:],
                                 env=dict(self.env, MOCK_DELAYS='{"1":4,"2":4}'), cwd=self.root,
                                 stdin=subprocess.DEVNULL, stdout=output, stderr=subprocess.STDOUT)
        output.close()
        self.processes.append(first)
        self.wait_for(lambda: len(self.runs())==2)
        first.terminate()
        first.wait(timeout=5)
        second = self.start()
        self.wait_for(lambda: '2/2 running' in (self.root/'output-1').read_text())
        self.assertEqual(second.wait(timeout=8), 0)
        self.assertEqual(len(self.runs()), 2)

    def test_auth_checks_continue_during_slow_discovery(self):
        proc = self.start('--watch', '--auth-check-interval', '1', MOCK_DISCOVERY_DELAY='4')
        self.wait_for(lambda: len(self.calls('openshell', 'start'))>=3)
        self.assertFalse(self.runs())
        proc.terminate()
        proc.wait(timeout=5)

    # Verifies: SDLC-LOC-12
    def test_tui_configuration_save_updates_disk_and_live_limit(self):
        master,slave=pty.openpty()
        self.addCleanup(os.close,master)
        fcntl.ioctl(slave,termios.TIOCSWINSZ,struct.pack('HHHH',32,140,0,0))
        proc=subprocess.Popen(self.cmd+['--watch'],env=dict(self.env,TERM='xterm-256color',NO_COLOR='1',MOCK_DELAYS='{"1":6,"2":6}'),
                              cwd=self.root,stdin=slave,stdout=slave,stderr=slave)
        os.close(slave);self.processes.append(proc)
        output=[];stop=threading.Event()
        def drain():
            while not stop.is_set():
                if select.select([master],[],[],.05)[0]:
                    try:
                        chunk=os.read(master,65536)
                        if not chunk:break
                        output.append(chunk)
                    except OSError:break
        reader=threading.Thread(target=drain,daemon=True);reader.start()
        self.addCleanup(lambda:(stop.set(),reader.join(timeout=2)))
        self.wait_for(lambda:b'2/2 running' in b''.join(output))
        os.write(master,b'\t\t')
        self.wait_for(lambda:b'SETTINGS FILE' in b''.join(output))
        os.write(master,b'\r')
        self.wait_for(lambda:b'enter save to disk' in b''.join(output))
        os.write(master,b'\x151\r')
        prefs=self.root/'settings.json'
        self.wait_for(lambda:prefs.exists() and json.loads(prefs.read_text())['values'].get('concurrency')==1)
        self.wait_for(lambda:b'2/1 running' in b''.join(output))
        self.assertTrue(all(row['status']=='running' for row in self.rows()))
        os.write(master,b'q')
        self.assertEqual(proc.wait(timeout=5),130)

    def test_tui_navigation_and_detach_keep_workers_alive(self):
        master, slave = pty.openpty()
        self.addCleanup(os.close, master)
        fcntl.ioctl(slave, termios.TIOCSWINSZ, struct.pack('HHHH', 24, 100, 0, 0))
        proc = subprocess.Popen(self.cmd+['--watch'], env=dict(self.env, TERM='xterm-256color', NO_COLOR='1', MOCK_DELAYS='{"1":4,"2":4}'),
                                cwd=self.root, stdin=slave, stdout=slave, stderr=slave)
        os.close(slave)
        self.processes.append(proc)
        # Drain the pty continuously into one buffer. If nobody reads while the
        # TUI renders, the pty fills and the render write blocks, so the TUI
        # stops processing keystrokes (it hangs instead of detaching).
        captured = bytearray()
        def pump(timeout):
            while select.select([master], [], [], timeout)[0]:
                try:
                    chunk = os.read(master, 65536)
                except OSError:
                    return
                if not chunk:
                    return
                captured.extend(chunk)
                timeout = 0
        def wait_for_frame(needle, since=0, timeout=8):
            deadline = time.time()+timeout
            while needle not in captured[since:] and time.time() < deadline:
                pump(.1)
            return needle in captured[since:]
        # Drain while waiting too, so startup frames cannot fill the pty before
        # the first keystroke.
        startup = time.time()+8
        while len(self.runs()) < 2 and time.time() < startup:
            pump(.1)
        self.assertEqual(len(self.runs()), 2, 'workers did not start')
        # The dispatcher records a running worker in SQLite before the TUI's
        # 400ms tick folds it into the on-screen list, so Enter can arrive while
        # the list is still empty and open nothing. Re-send "select next, open
        # logs" until the logs view renders its "h back" hint, rather than
        # asserting against a single raced snapshot.
        deadline = time.time()+8
        while time.time() < deadline:
            os.write(master, b'\x1b[B\r')
            if wait_for_frame(b'h back', timeout=1):
                break
        self.assertIn(b'h back', captured, 'logs view never rendered its back hint')
        back = len(captured)
        os.write(master, b'\x1b')   # back to the list ("H history" is list-only)
        self.assertTrue(wait_for_frame(b'H history', since=back), 'did not return to the list')
        os.write(master, b'q')      # detach
        # Keep draining through the quit: the detach line is written to the pty
        # just before the process exits, and macOS discards any bytes still
        # buffered once the slave side closes.
        self.assertTrue(wait_for_frame(b'Detached. Workers keep running.', since=back, timeout=5),
                        'dispatcher did not detach')
        self.assertEqual(proc.wait(timeout=5), 130)
        output=bytes(captured)
        self.assertIn(b'FULLSEND',output)
        self.assertIn(b'h back',output)
        self.assertTrue(any(row['status']=='running' for row in self.rows()))
        self.assertEqual(self.start().wait(timeout=8), 0)
        self.assertEqual(len(self.runs()), 2)

    def gateway_prompt_with_controlling_terminal(self, choice, expired=False):
        state=self.root/'.hypershell/.funnel-gateway.json'
        state.parent.mkdir()
        state.write_text(json.dumps(dict(version=1,id='gateway-test',name='test-gateway',
                                        api_url='https://api.hyp0.infra.hypershell.app')))
        master,slave=pty.openpty()
        self.addCleanup(os.close,master)
        fcntl.ioctl(slave,termios.TIOCSWINSZ,struct.pack('HHHH',24,100,0,0))
        def foreground_terminal():
            os.setsid()
            fcntl.ioctl(0,termios.TIOCSCTTY,0)
        proc=subprocess.Popen(self.cmd+['--watch'],cwd=self.root,
                              env=dict(self.env,TERM='xterm-256color',MOCK_GATEWAY_TEST='1',MOCK_API_EXPIRED='1' if expired else '0'),
                              stdin=slave,stdout=slave,stderr=slave,preexec_fn=foreground_terminal)
        os.close(slave)
        self.processes.append(proc)
        pending=b''
        def read_until(needle):
            nonlocal pending
            deadline=time.time()+8
            marker=needle.encode()
            while time.time()<deadline:
                if marker in pending:
                    _,pending=pending.split(marker,1)
                    return
                if select.select([master],[],[],.1)[0]:
                    pending+=os.read(master,65536)
            self.fail('terminal did not reach '+needle+': '+repr(pending))
        read_until('FULLSEND')
        os.write(master,b's')
        read_until('Connect your gateway')
        if choice == 'cancel':
            os.write(master, b'\x1b')
            read_until('Sign-in cancelled')
            os.write(master, b'q')
            self.assertEqual(proc.wait(timeout=5), 130)
            self.assertFalse((self.root/'signed-in').exists())
            self.assertFalse(self.runs())
            return
        os.write(master,(b'\x1b[B' if choice == '2' else b'')+b'\r')
        if expired:
            read_until('hsctl authentication failed. Log in again?')
            os.write(master,b'y\n')
        if choice=='2':
            read_until('Select a cluster')
            os.write(master,b'1\n')
            read_until('New gateway name')
            os.write(master,b'test-gateway\n')
            read_until('Create this gateway?')
            os.write(master,b'y\n')
        read_until('Gateway access verified.')
        os.write(master,b'q')
        self.assertEqual(proc.wait(timeout=5),130)
        self.assertTrue((self.root/'signed-in').exists())
        creates=[call for call in self.calls('hsctl','start') if call['args'][:2]==['create','gateway']]
        self.assertEqual(len(creates),int(choice=='2'))
        self.assertFalse(self.runs())

    def test_embedded_signin_cancellation_returns_control(self):
        self.gateway_prompt_with_controlling_terminal('cancel')

    def test_gateway_reconnect_reads_choice_in_foreground(self):
        self.gateway_prompt_with_controlling_terminal('1')

    def test_gateway_create_reads_all_prompts_in_foreground(self):
        self.gateway_prompt_with_controlling_terminal('2')

    def test_gateway_reconnect_renews_expired_api_session(self):
        self.gateway_prompt_with_controlling_terminal('1', expired=True)
        self.assertTrue((self.root/'api-signed-in').exists())

    def test_manual_retry_command_is_picked_up_by_running_dispatcher(self):
        first=self.start('--watch',MOCK_EXIT='7')
        self.wait_for(lambda: len(self.rows())==2 and all(r['status']=='failed' for r in self.rows()))
        self.assertEqual(self.start('--retry','1:issue-triage').wait(timeout=5),0)
        self.wait_for(lambda: len(self.runs())==3)
        self.assertEqual(sum(c['item']=='1' for c in self.runs()),2)
        self.assertEqual(sum(c['item']=='2' for c in self.runs()),1)
        first.terminate()
        first.wait(timeout=5)

    def test_failure_backoff_survives_restart(self):
        self.assertEqual(self.start(MOCK_EXIT='7').wait(timeout=8), 1)
        self.assertEqual(self.start(MOCK_EXIT='7').wait(timeout=8), 1)
        self.assertEqual(len(self.runs()), 2)
        self.assertTrue(all(row['failures']==1 for row in self.rows()))

    def test_dry_run_does_not_login_or_run_agents(self):
        self.assertEqual(self.start('--dry-run').wait(timeout=8), 0)
        self.assertFalse(self.calls('openshell'))
        self.assertFalse(self.runs())

    def test_jira_lifecycle_orders_intake_reconcile_work_and_reconciles_closed_records(self):
        self.env.pop('JIRA_BASE_URL', None)
        proc = self.start('--lifecycle', 'jira', MOCK_JIRA='1', MOCK_EXPECTED_JIRA_URL='https://redhat.atlassian.net',
                          JIRA_USER_EMAIL='test@example.test', JIRA_TOKEN='not-a-real-token')
        self.assertEqual(proc.wait(timeout=12), 0)
        runs=self.runs()
        self.assertEqual(runs[0]['args'][1], 'ingest')
        for number in ('1','2'):
            self.assertTrue(any(c['item']==number and c['args'][1]=='reconcile' for c in runs))
        phases=[c for c in runs if c['args'][1]=='issue-triage']
        self.assertEqual([c['item'] for c in phases], ['1'])
        reconciles=[c for c in runs if c['item']=='1' and c['args'][1]=='reconcile']
        self.assertEqual(len(reconciles), 2)
        self.assertLess(reconciles[0]['time'], phases[0]['time'])
        self.assertGreater(reconciles[1]['time'], phases[0]['time'])
        self.assertNotIn('not-a-real-token', repr(self.rows()))

    def test_failed_reconcile_does_not_dispatch_phase(self):
        proc=self.start('--lifecycle', 'jira', MOCK_JIRA='1', MOCK_RECONCILE_EXIT='1',
                        JIRA_BASE_URL='https://test.atlassian.net', MOCK_EXPECTED_JIRA_URL='https://test.atlassian.net',
                        JIRA_USER_EMAIL='test@example.test', JIRA_TOKEN='fake')
        self.assertEqual(proc.wait(timeout=12), 1)
        self.assertEqual(next(row['status'] for row in self.rows() if row['agent']=='ingest'), 'succeeded')
        self.assertFalse(any(c['args'][1]=='issue-triage' for c in self.runs()))

    def test_missing_jira_credentials_fail_before_any_external_command(self):
        proc=self.start('--lifecycle', 'jira', '--jira-auth', 'api-token', JIRA_TOKEN='')
        self.assertEqual(proc.wait(timeout=8), 1)
        self.assertFalse(self.calls())

    def test_acli_session_reaches_workers_without_api_or_refresh_tokens(self):
        config=self.root/'acli'
        config.mkdir()
        (config/'jira_config.yaml').write_text(json.dumps(dict(current_profile='cloud:account',profiles=[
            dict(site='redhat.atlassian.net',cloud_id='cloud',account_id='account',auth_type='oauth_global')
        ])))
        for key in ('JIRA_BASE_URL','JIRA_USER_EMAIL','JIRA_TOKEN','JIRA_AUTH_MODE'):
            self.env.pop(key,None)
        proc=self.start('--lifecycle','jira',MOCK_JIRA='1',MOCK_EXPECTED_JIRA_AUTH='acli',
                        ACLI_CONFIG_DIR=str(config),XDG_STATE_HOME=str(self.root/'xdg-state'))
        self.assertEqual(proc.wait(timeout=12),0)
        self.assertTrue(self.calls('acli'))
        self.assertTrue(self.calls('secret-tool'))
        self.assertTrue(any(c['args'][1]=='reconcile' for c in self.runs()))
        self.assertNotIn('NEVER-COPY-REFRESH',repr(self.rows()))
        self.assertNotIn('test-access-token',repr(self.rows()))


class LifecycleValidationTests(unittest.TestCase):
    # Verifies: SDLC-LOC-06
    def test_partial_failures_and_missing_results_are_rejected(self):
        with tempfile.TemporaryDirectory() as tmp:
            (Path(tmp)/'output').mkdir()
            path=Path(tmp)/'output/result.json'
            for result, expected in (({'status':'success','errors':[],'records':[]},0),
                                     ({'status':'success','errors':['failed write'],'records':[]},1),
                                     ({'status':'failed','errors':[],'records':[]},1)):
                path.write_text(json.dumps(result))
                proc=subprocess.run(['bash',str(ROOT/'.fullsend/scripts/validate-lifecycle.sh')],cwd=tmp,capture_output=True)
                self.assertEqual(proc.returncode==0,expected==0)

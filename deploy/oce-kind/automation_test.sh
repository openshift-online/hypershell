#!/usr/bin/env bash
# Exercise the make entrypoint and OCE API workflow without Docker or real credentials.
set -euo pipefail
python3 - "$(dirname -- "${BASH_SOURCE[0]}")" <<'PY'
import fcntl
import errno
import json
import os
from pathlib import Path
import pty
import re
import select
import shutil
import subprocess
import sys
import tempfile
import unittest

helpers = Path(sys.argv.pop()).resolve()

TOOLS = r'''#!/usr/bin/env python3
import json, os, sys, yaml
from pathlib import Path
name, args = Path(sys.argv[0]).name, sys.argv[1:]
infra = Path(os.environ['OCE_TEST_INFRA'])
state = Path(os.environ.get('OCE_KIND_STATE') or infra)
with (infra / 'calls').open('a') as log: log.write(json.dumps([name, *args]) + '\n')
if name == 'kind':
    if args == ['get', 'clusters']:
        if (infra / 'cluster-exists').exists(): print('hypershell-oce')
    elif args[:2] == ['get', 'kubeconfig']:
        print('live cluster kubeconfig')
    else:
        assert args[:2] == ['create', 'cluster']
        (infra / 'cluster-exists').touch()
        (state / 'kubeconfig').write_text('private kubeconfig')
elif name == 'kubectl':
    if 'current-context' in args: print('kind-hypershell-oce')
    elif 'kube-system' in args and 'namespace' in args:
        if os.environ.get('TEST_DISCOVERY_FAILURE'): sys.exit(42)
        print(os.environ.get('TEST_CLUSTER_UID', 'cluster-one'))
    elif 'keycloak' in args and 'get' in args:
        print(json.dumps({'spec': {'template': {'spec': {'containers': [{'env': [
            {'name': 'KC_HOSTNAME', 'value': 'https://keycloak.hypershell.localhost:32443'}]}]}}}}))
    elif 'openshell-gateway' in args and 'grpcroute' in args:
        print('{"spec":{"hostnames":["gw-openshell-0123456789abcdef.hypershell.localhost"]}}')
    elif 'hypershell-gw' in args:
        print('{"status":{"addresses":[{"type":"IPAddress","value":"172.18.0.3"}]}}')
    elif 'openshell-gateway' in args and 'service' in args:
        print('{"metadata":{"namespace":"openshell-0123456789abcdef"},"spec":{"selector":{"app":"gateway"}}}')
    elif 'hypershell-ca-secret' in args: print('{"data":{"ca.crt":"Y2VydA=="}}')
    elif 'metadata.name=openshell-gateway' in args:
        print('{"items":[{"metadata":{"namespace":"openshell-0123456789abcdef"}}]}')
    elif 'get' in args and 'ns' in args: print('{"items":[{"metadata":{"name":"tenant-one"}}]}')
    elif 'nodes' in args: print('arm64')
    elif 'envoyproxy' in args:
        print('{"spec":{"provider":{"kubernetes":{"envoyDeployment":{"container":{"image":"envoy:pinned"}}}}}}')
    elif 'port-forward' in args: sys.exit('unexpected port forward')
elif name == 'docker':
    assert args == ['info'], args
elif name == 'go':
    assert args[0] == '-C' and args[1].endswith('/components/control-plane/tools/helm'), args
    assert args[2] == 'build' and args[-1] == 'helm.sh/helm/v3/cmd/helm', args
    if os.environ.get('TEST_FAIL') == 'helm-build': sys.exit(42)
    target = Path(args[args.index('-o') + 1]); target.write_text('#!/bin/sh\necho v3.14.0\n'); target.chmod(0o700)
elif name == 'make':
    assert os.environ['KUBECONFIG'] == str(state / 'kubeconfig')
    # macOS bring-ups need sudo for cloud-provider-kind; Linux runs without it.
    assert os.environ.get('KIND_NO_SUDO') == (None if sys.platform == 'darwin' else 'true')
    if args[0] == 'kind-up':
        assert 'SKIP_SEED=true' in args
        settings = dict(os.environ)
        settings.update(arg.split('=', 1) for arg in args[1:] if '=' in arg)
        for key in ('LOCAL_IMAGES', 'BUILD_SOURCE', 'KIND_SKIP_BUILD', 'KIND_COVERAGE'):
            assert settings.get(key, '') == os.environ.get('TEST_EXPECT_' + key, ''), key
    elif args[0] == 'kind-fix-ports':
        assert sys.platform == 'darwin'
        assert 'KIND_CLUSTER_NAME=hypershell-oce' in args and 'CONTAINER_ENGINE=docker' in args
    elif args[0] == 'kind-seed':
        assert 'SEED_STRICT=true' in args
        assert not any(arg.startswith('SEED_OPERATOR') for arg in args), args
        calls = [json.loads(line) for line in (infra / 'calls').read_text().splitlines()]
        patches = [yaml.safe_load(call[-1]) for call in calls if 'patch' in call]
        by_name = {p['metadata']['name']: p for p in patches}
        assert set(by_name) == {'hypershell-controller'}, by_name
        settings = {e['name']: e['value'] for e in by_name['hypershell-controller']['spec']['template']['spec']['containers'][0]['env']}
        # OSG-CORE-21: the managed dev-gateway takes its sandbox Pod label allowlist
        # from this deployment-wide setting; no operator settings remain.
        assert settings == {'GATEWAY_ALLOWED_POD_LABELS': 'openclaw.dev/*,app.kubernetes.io/name,app.kubernetes.io/managed-by'}, settings
        assert calls.index(['prepare-oce']) < len(calls) - 1
    else: raise AssertionError(args)
    if os.environ.get('TEST_FAIL') == args[0]: sys.exit(42)
elif name == 'curl':
    if '--dump-header' in args:
        Path(args[args.index('--dump-header') + 1]).write_text('HTTP/2 200\r\ngrpc-status: ' + ('14' if os.environ.get('TEST_FAIL') == 'health' else '0') + '\r\n')
    print('{"data":null}')
elif name == 'sleep': pass
elif name == 'sudo':
    assert sys.platform == 'darwin' and args == ['-v'], args
else:
    raise AssertionError([name, args])
'''

API = r'''import json, os, re, sys
from pathlib import Path
state = Path(os.environ['OCE_KIND_STATE'])
method, path = sys.argv[1:3]
extra = sys.argv[3:]
body = (json.load(sys.stdin) if extra == ['--data-binary', '@-'] else
        json.loads(extra[1]) if extra[:1] == ['--data'] else None)
with (state / 'api-calls').open('a') as log: log.write(json.dumps([method, path, body]) + '\n')
namespace = 'ns_one'
base = '/namespaces/' + namespace
store = state / 'api-store.json'
db = json.loads(store.read_text()) if store.exists() else {}
failure = os.environ.get('TEST_FAIL', '')
if method == 'GET':
    if path == base: data = {'status': 'ready'}
    else: data = db[path]
else:
    assert (state / 'provider-ready').exists(), 'provider must be installed before credentials'
    agent_path = base + '/agents/agt_one'
    if path == agent_path + '/deploy':
        if failure == 'deployment': sys.exit(42)
        data = {'id': 'rev_one'}
    elif path == agent_path + '/runtime-credentials':
        data = {'transport': 'ready'}
    else:
        idents = {'/connection-templates': 'tpl_one', base + '/credential-sources': 'src_one',
                  base + '/configurations': 'cfg_one', base + '/agents': 'agt_one',
                  base + '/iam/roles': 'role_one', base + '/iam/access-bindings': 'bind_one'}
        assert path in idents, path
        ident = idents[path]
        if path == '/connection-templates':
            assert body == {'mode': 'static', 'displayName': 'kind-codex-enmaas', 'namespaceId': namespace,
                            'destinations': [{'host': 'api.enmaas.devshift.net', 'port': 443,
                                              'path': '/v1/responses', 'method': 'POST'}]}, body
        elif path.endswith('/credential-sources'):
            assert body['type'] == 'static' and body['connectionTemplateId'] == 'tpl_one', body
        elif path.endswith('/agents'):
            assert body['name'] == 'codex-test' and body['nativeAdmin'] is True
            assert body['executionMode'] == 'dedicated' and body['gatewayManagedMode'] is True
            assert body['configurationId'] == 'cfg_one' and body['expectedConfigurationGeneration'] == 1
            assert body['harnessAuth'] == {'method': 'credential_source', 'sourceId': 'src_one'}
            assert body['credentialSources'] == [{'sourceId': 'src_one'}]
        elif path.endswith('/configurations'):
            assert body['values']['agents']['defaults']['model'] == 'codex/gpt-6-luna'
        elif path.endswith('/access-bindings'):
            assert body == {'subjectKind': 'identity', 'subjectId': 'sp_one', 'roleId': 'role_one',
                            'resourceKind': 'credential_source', 'resourceId': 'src_one'}, body
        assert path + '/' + ident not in db, 'duplicate mutation'
        data = {**body, 'id': ident, 'namespaceId': namespace, 'state': 'ready', 'generation': 1,
                'servicePrincipalId': 'sp_one'}
        data.pop('secret', None)
        db[path + '/' + ident] = data
    store.write_text(json.dumps(db))
    marker = state / ('lost-' + failure)
    if ((failure == 'lost-source' and path.endswith('/credential-sources')) or
        (failure == 'lost-agent' and path == base + '/agents')) and not marker.exists():
        marker.touch(); sys.exit(42)
print(json.dumps({'data': data}))
'''


class AutomationTest(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        # Resolve symlinked temporary directories, such as /var on macOS.
        self.root = Path(self.temp.name).resolve()
        self.repo, self.oce, self.state, self.bin = [self.root / p for p in
                                                    ('HyperShell repo', 'OCE repo', 'private state', 'bin')]
        for path in (self.repo, self.oce, self.state, self.bin): path.mkdir()
        self.infra = self.root / 'infrastructure'
        self.infra.mkdir()
        self.state_home = self.root / 'state home'
        self.state_home.mkdir()
        self.key = self.root / 'api key'
        self.key.write_text('fake-key-$-"-\\\n')
        self.env = dict(os.environ, PATH=str(self.bin) + os.pathsep + os.environ['PATH'],
                        OCE_KIND_STATE=str(self.state), OCE_REPO=str(self.oce),
                        XDG_STATE_HOME=str(self.state_home), OCE_TEST_INFRA=str(self.infra),
                        ENMAAS_API_KEY_FILE=str(self.key), TEST_FAIL='')
        for name in ('GATEWAY_NAMESPACE', 'MAKEFLAGS', 'MFLAGS', 'MAKEOVERRIDES',
                     'LOCAL_IMAGES', 'BUILD_SOURCE', 'KIND_SKIP_BUILD', 'KIND_COVERAGE', 'CONTROL_PLANE_IMAGE'):
            self.env.pop(name, None)
        for tool in ('kind', 'kubectl', 'docker', 'go', 'make', 'sleep', 'curl', 'sudo'):
            stub = self.bin / tool; stub.write_text(TOOLS); stub.chmod(0o700)
        self.assets = self.oce / 'docs/snippets/openshell-quickstart'
        (self.assets / 'kubernetes').mkdir(parents=True)

    def run_script(self, path, **env):
        return subprocess.run(['bash', str(path)], env=dict(self.env, **env),
                              capture_output=True, text=True, timeout=20)

    def calls(self, file='calls'):
        path = (self.infra if file == 'calls' else self.state) / file
        return [json.loads(line) for line in path.read_text().splitlines()] if path.exists() else []

    def prepare_up(self):
        target = self.repo / 'deploy/oce-kind'; target.mkdir(parents=True)
        for file in ('up.sh', 'lock.sh', 'select-state.py', 'kind.yaml', 'pod-security.yaml', 'hypershell-controller.yaml'):
            shutil.copyfile(helpers / file, target / file)
        for file in ('cmd/occ/main.go', 'deploy/helm/openclaw-enterprise/Chart.yaml', 'docs/snippets/openshell-quickstart/chat.mts',
                     'apps/controller/src/gateway/native-admin-host.mjs',
                     'docs/snippets/openshell-quickstart/operator-session.sh',
                     'docs/snippets/openshell-quickstart/platform-kubernetes.sh',
                     'docs/snippets/openshell-quickstart/codex-configuration.jq'):
            path = self.oce / file; path.parent.mkdir(parents=True, exist_ok=True); path.touch()
        (self.assets / 'kubernetes/service-policies.py').write_text('print("--openshell-namespace")')
        self.env['OCE_TEST_SOURCE'] = str(self.oce)
        for stage in ('pull-oce', 'prepare-oce', 'gateway-identity', 'install-oce', 'activate-oce', 'browser-access', 'seed-agent', 'access'):
            (target / (stage + '.sh')).write_text('set -eu\n'
                f'echo \'["{stage}"]\' >> "$OCE_TEST_INFRA/calls"\n'
                f'[[ $TEST_FAIL != {stage} ]]\n'
                + ('''echo '{}' > "$OCE_KIND_STATE/images.json"
touch "$OCE_KIND_STATE/occ"
chmod 700 "$OCE_KIND_STATE/occ"
if [[ $OCE_REPO != "$OCE_TEST_SOURCE" ]]; then
  mkdir -p "$OCE_REPO"
  cp -a "$OCE_TEST_SOURCE/." "$OCE_REPO/"
fi
''' if stage == 'pull-oce' else ''))
        return target / 'up.sh'

    def prepare_seed(self):
        (self.root / 'api.py').write_text(API)
        self.env['OCE_TEST_API'] = str(self.root / 'api.py')
        for name, value in {'namespace-id': 'ns_one\n', 'gateway-namespace': 'openshell-0123456789abcdef\n',
                            'installation.json': '{"drivers":{"compute":{"configuration":{"runtime":{}}}}}',
                            'values.json': '{}', 'kubeconfig': 'test'}.items():
            (self.state / name).write_text(value)
        (self.assets / 'operator-session.sh').write_text('''
request() { python3 "$OCE_TEST_API" "$@"; }
kube() { kubectl "$@"; }
upgrade_installation() {
  [[ $TEST_FAIL != provider ]]
  jq -e '.drivers.compute.configuration.runtime.modelProvider.baseUrl=="https://api.enmaas.devshift.net/v1" and
    .sandboxNetworkPolicyCeiling==[{id:"kind-codex-enmaas",binary:"/app/codex/aarch64-unknown-linux-musl/bin/codex",
      host:"api.enmaas.devshift.net",ports:[{from:443,to:443}]}]' "$INSTALLATION_FILE" >/dev/null
  touch "$RUN_DIR/provider-ready"
}
wait_deployment() {
  [[ $OPENSHELL_NAMESPACE == openshell-0123456789abcdef && $TENANT_NAMESPACE == tenant-one ]]
  [[ $agent == agt_one && $1 == rev_one ]]
  echo '["network-and-deployment"]' >> "$OCE_TEST_INFRA/calls"
  [[ $TEST_FAIL != network ]]
}
deploy_and_wait() {
  local revision
  deployment_preflight
  revision=$(request POST "$base/agents/$agent/deploy" | jq -er .data.id)
  printf '%s\n' "$revision" > "$RUN_DIR/requested-revision"
  wait_deployment "$revision"
}
turn() {
  [[ $TEST_FAIL != probe ]]
  echo '{"outcome":{"status":"ok","terminalReply":{"text":"OCE_READY"}}}'
}
''')
        (self.assets / 'platform-kubernetes.sh').write_text('deployment_preflight() { [[ $ENVOY_IMAGE == envoy:pinned ]]; }\n')
        for name in ('kubernetes/service-policies.py', 'kubernetes/trusted-envoy-peers.sh'):
            (self.assets / name).touch()
        (self.assets / 'request.mts').write_text('const namespacePath = /^\\/namespaces(?:\\/|$)/;\n')
        codex = self.oce / 'apps/controller/src/drivers/sandbox/openshell/codex-artifacts.ts'
        codex.parent.mkdir(parents=True, exist_ok=True)
        codex.write_text('export const OPEN_SHELL_CODEX_BINARIES = [\n'
                         '  "/app/codex/x86_64-unknown-linux-musl/bin/codex",\n'
                         '  "/app/codex/aarch64-unknown-linux-musl/bin/codex",\n] as const;\n')
        chat = self.oce / 'docs/snippets/openshell-quickstart/chat.mts'
        chat.parent.mkdir(parents=True, exist_ok=True); chat.touch()
        (self.assets / 'codex-configuration.jq').write_text('{kind:"agent",values:{agents:{defaults:{model:("codex/"+$model)}}}}')

    def test_up_orders_steps_and_resumes_without_reapplying_baseline(self):
        script = self.prepare_up()
        for _ in range(2):
            result = self.run_script(script)
            self.assertEqual(result.returncode, 0, result.stderr)
        calls = self.calls()
        self.assertEqual(sum(c[:2] == ['make', 'kind-up'] for c in calls), 1)
        repairs = [i for i, c in enumerate(calls) if c[:2] == ['make', 'kind-fix-ports']]
        if sys.platform == 'darwin':
            seeds = [i for i, c in enumerate(calls) if c[:2] == ['make', 'kind-seed']]
            self.assertEqual(len(repairs), 1)
            self.assertLess(seeds[0], repairs[0])
            self.assertLess(repairs[0], seeds[1])
        else:
            self.assertEqual(repairs, [])
        self.assertEqual(sum(c == ['pull-oce'] for c in calls), 1)
        self.assertEqual(sum(c[:3] == ['kind', 'create', 'cluster'] for c in calls), 1)
        stages = [c[0] for c in calls if len(c) == 1]
        expected = ['prepare-oce', 'gateway-identity', 'install-oce', 'activate-oce', 'browser-access', 'seed-agent', 'access']
        self.assertEqual(stages, [*expected[:2], 'pull-oce', *expected[2:], *expected])
        self.assertEqual(self.state.stat().st_mode & 0o777, 0o700)
        import yaml
        mounts = yaml.safe_load((self.state / 'kind.yaml').read_text())['nodes'][0]['extraMounts']
        self.assertEqual(mounts[0]['hostPath'], str(self.repo))

    def test_make_without_oce_checkout_fetches_assets_and_resumes(self):
        self.prepare_up()
        for file in ('Makefile', 'OPENSHELL_VERSION'):
            shutil.copyfile(helpers.parents[1] / file, self.repo / file)
        env = dict(self.env)
        env.pop('OCE_REPO')
        for _ in range(2):
            result = subprocess.run([shutil.which('make'), '--no-print-directory', 'kind-up-with-oce'],
                                    cwd=self.repo, env=env, capture_output=True, text=True, timeout=20)
            self.assertEqual(result.returncode, 0, result.stderr)
        self.assertTrue((self.state / 'oce-source/deploy/helm/openclaw-enterprise/Chart.yaml').exists())
        self.assertEqual(self.calls().count(['pull-oce']), 1)

    def test_make_preserves_image_build_settings_and_builds_host_helm(self):
        self.prepare_up()
        for file in ('Makefile', 'OPENSHELL_VERSION'):
            shutil.copyfile(helpers.parents[1] / file, self.repo / file)
        for settings in (
            {},
            {'LOCAL_IMAGES': 'false'},
            {'LOCAL_IMAGES': 'true', 'BUILD_SOURCE': 'baseline', 'KIND_SKIP_BUILD': 'true'},
            {'KIND_COVERAGE': 'true'},
            {'CONTROL_PLANE_IMAGE': 'registry.example.com/controller:custom'},
        ):
            for source in ('environment', 'arguments'):
                with self.subTest(settings=settings, source=source):
                    (self.state / 'hypershell-ready').unlink(missing_ok=True)
                    (self.state / 'bin/helm').unlink(missing_ok=True)
                    (self.infra / 'calls').unlink(missing_ok=True)
                    env = dict(self.env, **{'TEST_EXPECT_' + key: value for key, value in settings.items()})
                    arguments = []
                    if source == 'environment':
                        env.update(settings)
                    else:
                        arguments = [key + '=' + value for key, value in settings.items()]
                    result = subprocess.run([shutil.which('make'), '--no-print-directory',
                                             'kind-up-with-oce', *arguments], cwd=self.repo,
                                            env=env, capture_output=True, text=True, timeout=20)
                    self.assertEqual(result.returncode, 0, result.stderr)
                    builds = [c for c in self.calls() if c[0] == 'go']
                    self.assertEqual(len(builds), 1, builds)
                    self.assertEqual(builds[0][-3:], ['-o', str(self.state / 'bin/helm'), 'helm.sh/helm/v3/cmd/helm'])

    def test_up_stops_if_helm_cannot_be_built(self):
        script = self.prepare_up()
        result = self.run_script(script, TEST_FAIL='helm-build')
        self.assertNotEqual(result.returncode, 0)
        self.assertIn('Helm preparation', result.stderr)
        self.assertNotIn(['install-oce'], self.calls())

    def test_up_rejects_unrecorded_or_replaced_cluster_and_missing_inputs(self):
        script = self.prepare_up()
        (self.infra / 'cluster-exists').touch()
        result = self.run_script(script)
        self.assertNotEqual(result.returncode, 0)
        self.assertIn('unrecorded', result.stderr)
        (self.state / 'kubeconfig').write_text('private kubeconfig')
        (self.state / 'cluster-uid').write_text('old-cluster')
        result = self.run_script(script)
        self.assertNotEqual(result.returncode, 0)
        self.assertIn('identity differs', result.stderr)
        self.assertFalse(any(c[0] == 'make' for c in self.calls()))
        self.key.write_text('\n')
        result = self.run_script(script)
        self.assertNotEqual(result.returncode, 0)
        self.assertIn('nonempty API key', result.stderr)

    def test_up_stops_on_installation_failure(self):
        script = self.prepare_up()
        result = self.run_script(script, TEST_FAIL='install-oce')
        self.assertNotEqual(result.returncode, 0)
        self.assertNotIn(['activate-oce'], self.calls())
        self.assertNotIn(['access'], self.calls())
        self.assertIn('State preserved', result.stderr)

    def test_up_requires_gateway_prerequisites_before_seeding(self):
        script = self.prepare_up()
        result = self.run_script(script, TEST_FAIL='prepare-oce')
        self.assertNotEqual(result.returncode, 0)
        self.assertFalse(any(c[:2] == ['make', 'kind-seed'] for c in self.calls()))
        self.assertNotIn(['install-oce'], self.calls())

    def test_existing_installation_preserves_baseline(self):
        script = self.prepare_up()
        (self.infra / 'cluster-exists').touch()
        (self.state / 'cluster-uid').write_text('cluster-one')
        (self.state / 'kubeconfig').write_text('private kubeconfig')
        (self.state / 'install-receipt').mkdir()
        result = self.run_script(script)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertFalse(any(c[:2] == ['make', 'kind-up'] for c in self.calls()))
        self.assertEqual((self.state_home / 'oce-hypershell-kind-current').resolve(), self.state)
        # An explicit recovery selection is remembered even outside the managed directory.
        result = self.run_script(script, OCE_KIND_STATE='')
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertFalse(any(c[:2] == ['make', 'kind-up'] for c in self.calls()))

    def test_automatic_state_survives_reruns_and_is_replaced_after_cluster_deletion(self):
        script = self.prepare_up()
        current = self.state_home / 'oce-hypershell-kind-current'
        result = self.run_script(script, OCE_KIND_STATE='')
        self.assertEqual(result.returncode, 0, result.stderr)
        first = current.resolve(strict=True)
        self.assertEqual(first.stat().st_mode & 0o777, 0o700)
        (first / 'credentials-to-preserve').write_text('old credentials')
        result = self.run_script(script, OCE_KIND_STATE='')
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(current.resolve(), first)
        (self.infra / 'cluster-exists').unlink()
        result = self.run_script(script, OCE_KIND_STATE='', TEST_CLUSTER_UID='cluster-two')
        self.assertEqual(result.returncode, 0, result.stderr)
        second = current.resolve(strict=True)
        self.assertNotEqual(first, second)
        self.assertEqual((first / 'credentials-to-preserve').read_text(), 'old credentials')
        self.assertFalse((second / 'credentials-to-preserve').exists())
        self.assertEqual((second / 'cluster-uid').read_text().strip(), 'cluster-two')

    def test_stale_state_input_does_not_block_recreation_or_subsequent_runs(self):
        script = self.prepare_up()
        result = self.run_script(script)
        self.assertEqual(result.returncode, 0, result.stderr)
        (self.state / 'secrets').mkdir()
        (self.state / 'secrets/key').write_text('credentials from the deleted cluster')
        (self.infra / 'cluster-exists').unlink()
        # Old README exports or a previously copied make command can retain this path.
        for file in ('Makefile', 'OPENSHELL_VERSION'):
            shutil.copyfile(helpers.parents[1] / file, self.repo / file)
        for arguments in ([], ['OCE_KIND_STATE=' + str(self.state)]):
            result = subprocess.run([shutil.which('make'), '--no-print-directory', 'kind-up-with-oce',
                                     *arguments], cwd=self.repo,
                                    env=dict(self.env, TEST_CLUSTER_UID='cluster-two'),
                                    capture_output=True, text=True, timeout=20)
            self.assertEqual(result.returncode, 0, result.stderr)
        selected = (self.state_home / 'oce-hypershell-kind-current').resolve(strict=True)
        self.assertNotEqual(selected, self.state)
        self.assertEqual((selected / 'cluster-uid').read_text().strip(), 'cluster-two')
        self.assertFalse((selected / 'secrets/key').exists())
        self.assertEqual((self.state / 'secrets/key').read_text(), 'credentials from the deleted cluster')
        self.assertEqual((self.state / 'cluster-uid').read_text().strip(), 'cluster-one')

    def test_automatic_selection_discovers_legacy_state_by_live_identity(self):
        script = self.prepare_up()
        (self.infra / 'cluster-exists').touch()
        for suffix, uid in (('', 'old-cluster'), ('-manual', 'cluster-one')):
            legacy = self.state_home / ('oce-hypershell-kind' + suffix)
            legacy.mkdir()
            (legacy / 'cluster-uid').write_text(uid)
            (legacy / 'kubeconfig').write_text('saved kubeconfig')
        result = self.run_script(script, OCE_KIND_STATE='')
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual((self.state_home / 'oce-hypershell-kind-current').resolve(),
                         self.state_home / 'oce-hypershell-kind-manual')
        self.assertEqual((self.state_home / 'oce-hypershell-kind/cluster-uid').read_text(), 'old-cluster')

    def test_automatic_selection_does_not_guess_or_treat_failed_discovery_as_absence(self):
        script = self.prepare_up()
        (self.infra / 'cluster-exists').touch()
        for count in (0, 2):
            for number in range(count):
                candidate = self.state_home / f'oce-hypershell-kind-copy-{number}'
                candidate.mkdir()
                (candidate / 'cluster-uid').write_text('cluster-one')
                (candidate / 'kubeconfig').write_text('saved kubeconfig')
            result = self.run_script(script, OCE_KIND_STATE='')
            self.assertNotEqual(result.returncode, 0)
            self.assertIn(f'Found {count} saved installations', result.stderr)
        result = self.run_script(script, OCE_KIND_STATE='', TEST_DISCOVERY_FAILURE='true')
        self.assertNotEqual(result.returncode, 0)
        self.assertFalse(any(c[:2] == ['kind', 'create'] or c[0] == 'make' for c in self.calls()))
        self.assertFalse((self.state_home / 'oce-hypershell-kind-current').exists())

    def test_setup_lock_prevents_mutations(self):
        script = self.prepare_up()
        with (self.state_home / 'oce-hypershell-kind.lock').open('w') as lock:
            fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
            result = self.run_script(script)
        self.assertNotEqual(result.returncode, 0)
        self.assertFalse(any(c[0] == 'kind' for c in self.calls()))

    def test_seed_creates_agent_directly_and_reuses_resources(self):
        self.prepare_seed()
        for _ in range(2):
            result = self.run_script(helpers / 'seed-agent.sh')
            self.assertEqual(result.returncode, 0, result.stderr)
            self.assertIn('Codex agent answered OCE_READY', result.stdout)
            self.assertNotIn(self.key.read_text().strip(), result.stdout + result.stderr)
        posts = [c[1] for c in self.calls('api-calls') if c[0] == 'POST']
        self.assertEqual(posts, ['/connection-templates', '/namespaces/ns_one/credential-sources',
                                 '/namespaces/ns_one/configurations', '/namespaces/ns_one/agents',
                                 '/namespaces/ns_one/iam/roles', '/namespaces/ns_one/iam/access-bindings',
                                 '/namespaces/ns_one/agents/agt_one/runtime-credentials',
                                 '/namespaces/ns_one/agents/agt_one/deploy'])
        source = [c for c in self.calls('api-calls') if c[1].endswith('/credential-sources')][0][2]
        self.assertEqual(source['secret'], self.key.read_text().strip())
        self.assertIn('connection-templates', (self.state / 'request.mts').read_text())
        self.assertEqual((self.state / 'codex-agent-id').read_text(), 'agt_one\n')
        self.assertEqual((self.state / 'codex-source.json').stat().st_mode & 0o777, 0o600)
        self.assertEqual(self.calls().count(['network-and-deployment']), 2)

    def test_seed_does_not_replay_uncertain_writes(self):
        for failure in ('lost-source', 'lost-agent'):
            with self.subTest(failure=failure):
                self.setUp(); self.prepare_seed()
                for _ in range(2):
                    result = self.run_script(helpers / 'seed-agent.sh', TEST_FAIL=failure)
                    self.assertNotEqual(result.returncode, 0)
                self.assertIn('Unconfirmed creation', result.stderr)
                kind = '/credential-sources' if failure == 'lost-source' else '/agents'
                self.assertEqual(len([c for c in self.calls('api-calls') if c[0] == 'POST' and c[1].endswith(kind)]), 1)

    def test_seed_rejects_unexpected_request_helper(self):
        self.prepare_seed()
        (self.assets / 'request.mts').write_text('const other = 1;\n')
        result = self.run_script(helpers / 'seed-agent.sh')
        self.assertNotEqual(result.returncode, 0)
        self.assertIn('Unexpected OCE request helper', result.stderr)

    def test_provider_failure_stops_before_credentials(self):
        self.prepare_seed()
        result = self.run_script(helpers / 'seed-agent.sh', TEST_FAIL='provider')
        self.assertNotEqual(result.returncode, 0)
        self.assertFalse(any(c[0] == 'POST' for c in self.calls('api-calls')))
        self.assertNotIn('modelProvider', (self.state / 'installation.json').read_text())

    def test_deployment_network_and_probe_failures_never_report_success(self):
        self.prepare_seed()
        for failure in ('deployment', 'network', 'probe'):
            with self.subTest(failure=failure):
                result = self.run_script(helpers / 'seed-agent.sh', TEST_FAIL=failure)
                self.assertNotEqual(result.returncode, 0)
                self.assertNotIn('Codex agent answered', result.stdout)

    def test_access_reuses_verified_forward_and_prints_urls_not_passwords(self):
        for file, value in {'gateway-namespace': 'openshell-0123456789abcdef',
                            'namespace-id': 'ns_one', 'codex-agent-id': 'agt_one'}.items():
            (self.state / file).write_text(value + '\n')
        result = self.run_script(helpers / 'access.sh')
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn('https://console.hypershell.localhost:32443', result.stdout)
        self.assertIn('https://gw-openshell-0123456789abcdef.hypershell.localhost:32443', result.stdout)
        self.assertIn('/console/agents/agt_one?namespace=ns_one', result.stdout)
        self.assertIn('initial-admin-password', result.stdout)
        self.assertNotIn('port-forward', str(self.calls()))
        self.assertIn((self.state / 'access.txt').read_text(), result.stdout)
        policy = json.loads((self.state / 'kind-gateway-ingress.json').read_text())['spec']
        self.assertEqual(policy['podSelector'], {'matchLabels': {'app': 'gateway'}})
        self.assertEqual(policy['ingress'], [{'from': [{'ipBlock': {'cidr': '172.18.0.3/32'}}],
                                            'ports': [{'protocol': 'TCP', 'port': p} for p in (8080, 8090)]}])
        (self.state / 'access.txt').unlink()
        failed = self.run_script(helpers / 'access.sh', TEST_FAIL='health')
        self.assertNotEqual(failed.returncode, 0)
        self.assertNotIn('HyperShell + OCE are ready', failed.stdout)
        self.assertFalse((self.state / 'access.txt').exists())

    def test_access_colors_terminal_but_never_saved_summary(self):
        for file, value in {'gateway-namespace': 'openshell-0123456789abcdef',
                            'namespace-id': 'ns_one', 'codex-agent-id': 'agt_one',
                            'initial-admin-password': 'private-password-not-for-output'}.items():
            (self.state / file).write_text(value + '\n')
        for no_color in ('', '1'):
            with self.subTest(no_color=no_color):
                master, slave = pty.openpty()
                process = subprocess.Popen(['bash', str(helpers / 'access.sh')],
                                           env=dict(self.env, NO_COLOR=no_color),
                                           stdout=slave, stderr=slave)
                os.close(slave)
                output = bytearray()
                try:
                    while True:
                        self.assertTrue(select.select([master], [], [], 20)[0], 'access output timed out')
                        try:
                            chunk = os.read(master, 65536)
                        except OSError as error:
                            if error.errno != errno.EIO:
                                raise
                            break
                        if not chunk:
                            break
                        output.extend(chunk)
                    self.assertEqual(process.wait(timeout=5), 0, output.decode())
                finally:
                    os.close(master)
                    if process.poll() is None:
                        process.kill()
                        process.wait()
                terminal = output.decode().replace('\r\n', '\n')
                saved = (self.state / 'access.txt').read_text()
                self.assertEqual('\x1b[' in terminal, not no_color)
                self.assertNotIn('\x1b', saved)
                self.assertIn(saved, re.sub(r'\x1b\[[0-9;]*m', '', terminal))
                self.assertNotIn('private-password-not-for-output', terminal)
                for section in ('HyperShell', 'OpenShell gateway', 'OCE and Codex', 'Local access'):
                    self.assertIn('\n==> ' + section + '\n', saved)

    def test_make_exports_paths_with_spaces(self):
        target = self.repo / 'deploy/oce-kind'; target.mkdir(parents=True)
        (target / 'up.sh').write_text('set -eu\nprintf "%s\\n" "$OCE_REPO" "$ENMAAS_API_KEY_FILE" "$OCE_KIND_STATE"')
        shutil.copyfile(helpers.parents[1] / 'Makefile', self.repo / 'Makefile')
        shutil.copyfile(helpers.parents[1] / 'OPENSHELL_VERSION', self.repo / 'OPENSHELL_VERSION')
        result = subprocess.run([shutil.which('make'), '--no-print-directory', 'kind-up-with-oce',
                                 'OCE_REPO=' + str(self.oce), 'ENMAAS_API_KEY_FILE=' + str(self.key),
                                 'OCE_KIND_STATE=' + str(self.state)], cwd=self.repo,
                                capture_output=True, text=True, timeout=20)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(result.stdout.splitlines(), list(map(str, (self.oce, self.key, self.state))))


unittest.main()
PY

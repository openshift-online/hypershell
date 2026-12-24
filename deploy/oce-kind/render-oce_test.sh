#!/usr/bin/env bash
# Exercise OCE rendering for the managed gateway, without a cluster or OCE checkout.
set -euo pipefail
python3 - "$(dirname -- "${BASH_SOURCE[0]}")/render-oce.py" <<'PY'
import json
import os
from pathlib import Path
import runpy
import sys
import tempfile
import unittest
from unittest.mock import patch
# Resolve symlinked temporary directories, such as /var on macOS, so path assertions match.
tempfile.tempdir = os.path.realpath(tempfile.gettempdir())

renderer = Path(sys.argv.pop()).resolve()
gateway = 'openshell-0123456789abcdef'
token_endpoint = 'https://keycloak.hypershell.localhost:32770/realms/hypershell/protocol/openid-connect/token'


class RenderTest(unittest.TestCase):
    def render(self, state, selected_namespace=gateway, discovered=(gateway,), endpoint=token_endpoint,
               nodes=None):
        nodes = nodes if nodes is not None else [{'metadata': {'name': 'node'}, 'spec': {'podCIDRs': ['10.244.0.0/24']},
                                                  'status': {'addresses': [{'type': 'InternalIP', 'address': '172.18.0.6'},
                                                                           {'type': 'Hostname', 'address': 'node'}]}}]
        self.jq_calls = []
        (state / 'images.json').write_text(json.dumps({'runtime': 'example.com/oce@sha256:' + 'a' * 64,
                                                     'controller': 'example.com/controller:test'}))
        (state / 'gateway-service-account.json').write_text(json.dumps({'credential': {
            'client_id': 'sa-oce', 'client_secret': 'never-rendered', 'token_endpoint': endpoint,
            'audience': 'gateway-client'}}))
        resources = {
            ('get', 'deployments', '-A', '--field-selector', 'metadata.name=openshell-gateway'):
                {'items': [{'metadata': {'namespace': namespace}} for namespace in discovered]},
            ('-n', gateway, 'get', 'service', 'openshell-gateway'):
                {'spec': {'clusterIP': '10.96.0.10', 'selector': {'app': 'gateway'}}},
            ('-n', 'hypershell-system', 'get', 'gateway', 'hypershell-gw'):
                {'status': {'addresses': [{'value': '172.18.0.3'}]}},
            ('-n', 'external-cloud-db', 'get', 'service', 'postgres'):
                {'spec': {'clusterIP': '10.96.0.20'}},
            ('-n', 'external-cloud-db', 'get', 'pods', '-l', 'app=postgres'):
                {'items': [{'status': {'podIP': '10.244.0.20'}}]},
            ('-n', 'default', 'get', 'service', 'kubernetes'):
                {'spec': {'clusterIP': '10.96.0.1'}},
            ('-n', 'default', 'get', 'endpointslices', '-l', 'kubernetes.io/service-name=kubernetes'):
                {'items': [{'endpoints': [{'addresses': ['172.18.0.2']}], 'ports': [{'port': 6443}]}]},
            ('get', 'nodes'): {'items': nodes},
            ('get', 'servicecidrs'): {'items': [{'metadata': {'name': 'kubernetes'}, 'spec': {'cidrs': ['10.96.0.0/16']}}]},
        }

        def output(command):
            if command[0] == 'kubectl':
                self.assertEqual(command[1:5], ['--kubeconfig', str(state / 'kubeconfig'),
                                                '--context', 'kind-hypershell-oce'])
                return json.dumps(resources[tuple(command[5:-2])]).encode()
            self.assertEqual(command[0], 'jq')
            self.jq_calls.append(command)
            if Path(command[-1]).name == 'installation.jq':
                return json.dumps({'backend': [{'configuration': {'auth': {'mode': 'mtls'}}}], 'drivers': {
                    'compute': {'configuration': {'network': {'providerHarness': {}}, 'runtime': {}}},
                    'sandbox': {'configuration': {'gateway': {}, 'policy': {
                        'filesystem': {'readWrite': ['/sandbox']}}}}}}).encode()
            self.assertEqual(Path(command[-1]).name, 'values.jq')
            return b'{"cluster": {}, "backend": {"openshell": {"clientSecretName": "openshell-client-tls"}}}'

        with patch.dict(os.environ, {'OCE_KIND_STATE': str(state), 'OCE_REPO': str(state),
                                     'GATEWAY_NAMESPACE': selected_namespace}), \
                patch('subprocess.check_output', side_effect=output):
            runpy.run_path(str(renderer), run_name='__main__')

    def test_installation_excludes_discovered_cluster_ranges(self):
        with tempfile.TemporaryDirectory() as directory:
            self.render(Path(directory))
            call = next(c for c in self.jq_calls if Path(c[-1]).name == 'installation.jq')
            index = call.index('excludedCidrs')
            self.assertEqual(call[index - 1], '--argjson')
            self.assertEqual(json.loads(call[index + 1]), ['10.96.0.0/16', '10.244.0.0/24', '172.18.0.6/32'])

    def test_incomplete_cluster_range_discovery_stops_rendering(self):
        with tempfile.TemporaryDirectory() as directory:
            for nodes in ([], [{'metadata': {'name': 'node'}, 'spec': {}, 'status': {'addresses': []}}]):
                with self.subTest(nodes=nodes), self.assertRaises(SystemExit):
                    self.render(Path(directory), nodes=nodes)
            self.assertFalse((Path(directory) / 'installation.json').exists())

    def test_rediscovers_live_gateway_instead_of_using_stale_saved_namespace(self):
        with tempfile.TemporaryDirectory() as directory:
            state = Path(directory)
            (state / 'gateway-namespace').write_text('openshell-ffffffffffffffff\n')
            self.render(state, selected_namespace='')
            self.assertEqual((state / 'gateway-namespace').read_text(), gateway + '\n')
            installation = json.loads((state / 'installation.json').read_text())
            self.assertEqual(installation['backend'][0]['configuration']['endpoint'],
                             f'https://openshell-gateway.{gateway}.svc:8080')

    def test_discovery_rejects_missing_or_ambiguous_gateways(self):
        for discovered in ((), (gateway, 'openshell-ffffffffffffffff')):
            with self.subTest(discovered=discovered), tempfile.TemporaryDirectory() as directory:
                state = Path(directory)
                with self.assertRaisesRegex(SystemExit, 'Expected exactly one OpenShell gateway'):
                    self.render(state, selected_namespace='', discovered=discovered)
                self.assertFalse((state / 'installation.json').exists())
                self.assertFalse((state / 'gateway-namespace').exists())

    def test_explicit_namespace_is_validated_before_rendering(self):
        with tempfile.TemporaryDirectory() as directory:
            state = Path(directory)
            with self.assertRaisesRegex(SystemExit, 'HyperShell-created'):
                self.render(state, selected_namespace="invalid'namespace")
            self.assertFalse((state / 'installation.json').exists())

    def test_oce_signs_in_as_the_gateway_service_account(self):
        with tempfile.TemporaryDirectory() as directory:
            state = Path(directory)
            self.render(state)
            installation = json.loads((state / 'installation.json').read_text())
            backend = installation['backend'][0]['configuration']
            self.assertEqual(backend['auth'], {
                'mode': 'oidcClientCredentials', 'tokenUrl': token_endpoint, 'clientId': 'sa-oce',
                'audience': 'gateway-client', 'clientSecretPath': '/run/openclaw-development/openshell-client-secret'})
            self.assertEqual(backend['rootCertificatePath'], '/etc/openclaw/openshell/ca.crt')
            # The managed driver accepts no gateway-side settings.
            self.assertEqual(installation['drivers']['sandbox']['configuration']['gateway'], {})
            values = json.loads((state / 'values.json').read_text())
            self.assertEqual(values['backend']['openshell'],
                             {'oidcSecretName': 'occ-openshell-oidc', 'caSecretName': 'occ-openshell-ca'})
            for name in ('installation.json', 'values.json', 'management-policy.json'):
                self.assertNotIn('never-rendered', (state / name).read_text())

    def test_policy_keeps_oce_default_paths(self):
        # The supervisor saves any baseline path the policy lacks as a new
        # policy version, which OCE rejects as a conflict with what it admitted.
        # The runtime also needs to read /app.
        with tempfile.TemporaryDirectory() as directory:
            state = Path(directory)
            self.render(state)
            installation = json.loads((state / 'installation.json').read_text())
            filesystem = installation['drivers']['sandbox']['configuration']['policy']['filesystem']
            self.assertEqual(filesystem, {
                'readOnly': ['/app', '/bin', '/dev/urandom', '/etc', '/lib', '/opt/devtools', '/proc', '/usr',
                             '/var/log'],
                'readWrite': ['/dev/null', '/sandbox', '/tmp']})

    def test_controller_egress_reaches_the_gateway_and_keycloak_only(self):
        with tempfile.TemporaryDirectory() as directory:
            state = Path(directory)
            self.render(state)
            egress = json.loads((state / 'management-policy.json').read_text())['spec']['egress']
            self.assertEqual(egress[0]['ports'], [{'protocol': 'TCP', 'port': 8080}])
            self.assertEqual(egress[1], {'to': [{'ipBlock': {'cidr': '172.18.0.3/32'}}],
                                         'ports': [{'protocol': 'TCP', 'port': 32770}]})
            self.assertEqual(len(egress), 2)

    def test_token_endpoint_must_be_https(self):
        with tempfile.TemporaryDirectory() as directory:
            state = Path(directory)
            with self.assertRaisesRegex(SystemExit, 'https'):
                self.render(state, endpoint='http://keycloak-service.keycloak.svc:8080/token')
            self.assertFalse((state / 'installation.json').exists())


unittest.main()
PY

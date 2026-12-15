#!/usr/bin/env bash
# Exercise the OCE network helper wrapper without a cluster or OCE checkout.
set -euo pipefail
python3 - "$(dirname -- "${BASH_SOURCE[0]}")/service-policies.py" <<'PY'
import json
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import unittest

wrapper = Path(sys.argv.pop()).resolve()
gateway = 'openshell-0123456789abcdef'

# A stand-in for OCE's helper: it prints its arguments and the selectors it
# writes for its own quickstart gateway.
UPSTREAM = '''import json, sys
supervisors = {"namespaceSelector": {"matchLabels": {
    "kubernetes.io/metadata.name": "openshell-openshell-gateway-oce-tenant",
    "openshell.ai/gateway-id": "openshell-gateway",
    "openshell.ai/managed-by": "openshell",
    "openshell.ai/sandbox-workspace": "oce-tenant"}},
  "podSelector": {"matchLabels": {"openshell.ai/boundary-role": "supervisor"}}}
gateway = {"matchLabels": {"app.kubernetes.io/instance": "openshell-gateway", "app.kubernetes.io/name": "openshell"}}
print(json.dumps({"apiVersion": "v1", "kind": "List", "args": sys.argv[1:], "items": [
    {"kind": "NetworkPolicy", "spec": {"podSelector": gateway, "ingress": [{"from": [supervisors]}]}}]}))
'''


class WrapperTest(unittest.TestCase):
    def run_wrapper(self, *args):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        root = Path(directory.name)
        shutil.copyfile(wrapper, root / 'service-policies.py')
        (root / 'oce-service-policies.py').write_text(UPSTREAM)
        return subprocess.run([sys.executable, str(root / 'service-policies.py'), *args],
                              capture_output=True, text=True, timeout=10)

    def test_selects_this_gateways_workspace_namespaces(self):
        result = self.run_wrapper('--tenant', 'oce-tenant', '--openshell-namespace', gateway)
        self.assertEqual(result.returncode, 0, result.stderr)
        document = json.loads(result.stdout)
        self.assertEqual(document['args'], ['--tenant', 'oce-tenant', '--openshell-namespace', gateway])
        rule = document['items'][0]['spec']['ingress'][0]['from'][0]['namespaceSelector']['matchLabels']
        self.assertEqual(rule['kubernetes.io/metadata.name'], 'openshell-0123456789abcdef-oce-tenant')
        self.assertEqual(rule['openshell.ai/gateway-id'], '0123456789abcdef')
        self.assertEqual(rule['openshell.ai/sandbox-workspace'], 'oce-tenant')
        # The gateway Pod keeps its own chart labels.
        self.assertEqual(document['items'][0]['spec']['podSelector']['matchLabels']['app.kubernetes.io/instance'],
                         'openshell-gateway')

    def test_requires_a_hypershell_gateway_namespace(self):
        for args in ((), ('--openshell-namespace', 'oce-system')):
            with self.subTest(args=args):
                result = self.run_wrapper('--tenant', 'oce-tenant', *args)
                self.assertNotEqual(result.returncode, 0)
                self.assertEqual(result.stdout, '')

    def test_upstream_failure_propagates(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        root = Path(directory.name)
        shutil.copyfile(wrapper, root / 'service-policies.py')
        (root / 'oce-service-policies.py').write_text('raise SystemExit(43)\n')
        failed = subprocess.run([sys.executable, str(root / 'service-policies.py'), '--openshell-namespace', gateway],
                                capture_output=True, text=True, timeout=10)
        self.assertEqual(failed.returncode, 43)
        self.assertEqual(failed.stdout, '')


unittest.main()
PY

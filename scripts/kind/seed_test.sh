#!/usr/bin/env bash
# Exercise dev-gateway seeding without a cluster or credentials.
set -euo pipefail
python3 - "$(dirname -- "${BASH_SOURCE[0]}")" <<'PY'
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import unittest

scripts = Path(sys.argv.pop()).resolve()


class SeedTest(unittest.TestCase):
    def run_seed(self, existing=False, failure=''):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        root = Path(temp.name)
        seed = root / 'scripts/kind/seed.sh'
        seed.parent.mkdir(parents=True)
        shutil.copyfile(scripts / 'seed.sh', seed)
        shutil.copyfile(scripts.parents[1] / 'OPENSHELL_VERSION', root / 'OPENSHELL_VERSION')
        (root / 'components/cli').mkdir(parents=True)
        (root / 'tmp').mkdir()
        (seed.parent / 'lib.sh').write_text('''
source "$SEED_TEST_LIB"
require_cluster() { :; }
reconcile_keycloak_seed_users() {
    KEYCLOAK_BASE_URL="http://127.0.0.1:19191"
    touch "$SEED_TEST_ROOT/reconciled"
}
kube() {
    case "$1" in
        rollout)
            [[ "$2" == status && "$3" == deployment/hypershell-api-server ]] || return 1
            [[ "$SEED_TEST_FAIL" != pending ]] || return 1
            touch "$SEED_TEST_ROOT/ready" ;;
        port-forward)
            [[ -e "$SEED_TEST_ROOT/ready" ]] || touch "$SEED_TEST_ROOT/early-forward"
            touch "$SEED_TEST_ROOT/forwarded"
            echo 'Forwarding from 127.0.0.1'
            exec sleep 30 ;;
        *) return 1 ;;
    esac
}
''')
        bins = root / 'bin'
        bins.mkdir()
        stub = bins / 'stub'
        stub.write_text('''#!/usr/bin/env python3
import json, os, shutil, sys
from pathlib import Path
name, args = Path(sys.argv[0]).name, sys.argv[1:]
root = Path(os.environ['SEED_TEST_ROOT'])
with (root / 'calls').open('a') as log: log.write(json.dumps([name, *args]) + '\\n')
failure = os.environ['SEED_TEST_FAIL']
if name == 'go':
    target = Path(args[args.index('-o') + 1])
    shutil.copyfile(__file__, target); target.chmod(0o700)
elif name == 'curl':
    url = next(arg for arg in args if arg.startswith(('http://', 'https://')))
    if 'openid-connect/token' in ' '.join(args):
        print('{"access_token":"fake-access-token"}')
    elif url.endswith('/managed_clusters'):
        print('{"items":[{"id":"cluster-one","name":"local-kind","oidc_subject":"controller"}]}\\n200')
    elif '-w' in args:
        if args[args.index('-X') + 1] == 'POST':
            body = json.loads(args[args.index('-d') + 1])
            assert body == {'name': 'dev-gateway', 'placement': {'selector': ['provider/kind']}}
            print('{"reason":"refused"}\\n400' if failure == 'create' else '{"id":"gw-one"}\\n201')
        else:
            items = [{'id': 'gw-one', 'name': 'dev-gateway'}] if os.environ['SEED_TEST_EXISTING'] == 'true' else []
            print(json.dumps({'items': items}, separators=(',', ':')) + '\\n200')
''')
        stub.chmod(0o700)
        for name in ('go', 'curl'):
            (bins / name).symlink_to(stub)
        env = dict(os.environ, PATH=str(bins) + os.pathsep + os.environ['PATH'],
                   SEED_TEST_LIB=str(scripts / 'lib.sh'), SEED_TEST_ROOT=str(root),
                   SEED_TEST_EXISTING=str(existing).lower(), SEED_TEST_FAIL=failure, SEED_STRICT='true',
                   TMPDIR=str(root / 'tmp'))
        result = subprocess.run(['bash', str(seed)], env=env, capture_output=True, text=True, timeout=10)
        log = root / 'calls'
        calls = [json.loads(line) for line in log.read_text().splitlines()] if log.exists() else []
        self.assertFalse((root / 'early-forward').exists())
        if failure == 'pending':
            self.assertFalse((root / 'forwarded').exists())
            self.assertFalse((root / 'reconciled').exists())
        else:
            self.assertTrue((root / 'ready').exists())
        self.assertEqual(list((root / 'tmp').iterdir()), [], result.stderr)
        self.assertNotIn('fake-access-token', result.stdout + result.stderr)
        return result, calls

    def test_pending_api_stops_strict_seed_before_forward_or_keycloak(self):
        result, calls = self.run_seed(failure='pending')
        self.assertNotEqual(result.returncode, 0)
        self.assertIn('API server', result.stdout + result.stderr)
        self.assertEqual(calls, [])

    def test_seed_creates_a_managed_gateway_over_rest(self):
        result, calls = self.run_seed()
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertTrue(any('http://127.0.0.1:19191/realms/hypershell/protocol/openid-connect/token'
                            in call for call in calls))
        self.assertIn('Gateway created: gw-one', result.stdout)
        self.assertFalse(any(c[0] == 'go' for c in calls))

    def test_existing_gateway_is_reused(self):
        result, calls = self.run_seed(existing=True)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn('dev-gateway already exists: gw-one', result.stdout)
        self.assertFalse(any('-X' in c and c[c.index('-X') + 1] == 'POST' and c[-1].startswith('{"name"') for c in calls))

    def test_refused_create_fails_strict_seeding(self):
        result, calls = self.run_seed(failure='create')
        self.assertNotEqual(result.returncode, 0)
        self.assertIn('Gateway creation failed (HTTP 400)', result.stdout)
        self.assertIn('Automatic seeding incomplete', result.stdout)

unittest.main()
PY

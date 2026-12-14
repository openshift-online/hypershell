"""Tests for the hosted gateway-refreshed GitHub provider (SDLC-HOST-07)."""
import sys
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

ROOT = Path(__file__).resolve().parent.parent
sys.path.insert(0, str(ROOT / '.hypershell' / 'execute-sdlc'))
import github_provider as gp  # noqa: E402


class PrepareTests(unittest.TestCase):
    # Verifies: SDLC-HOST-07.05
    def test_hosted_copy_swaps_builtin_github_and_leaves_canonical_alone(self):
        import yaml
        canonical = (ROOT / '.fullsend/harness/code-implementation.yaml').read_text()
        with tempfile.TemporaryDirectory() as tmp:
            changed = gp.prepare(ROOT / '.fullsend', Path(tmp) / 'fs')
            self.assertIn('code-implementation', changed)
            for path in (Path(tmp) / 'fs/harness').glob('*.yaml'):
                harness = yaml.safe_load(path.read_text())
                self.assertNotIn('github', harness.get('providers') or [], path.name)
                if gp.PROVIDER_FILE in (harness.get('providers') or []):
                    self.assertIn(gp.PROFILE_FILE, harness['openshell']['profiles'])
        self.assertEqual((ROOT / '.fullsend/harness/code-implementation.yaml').read_text(), canonical)


class EnsureTests(unittest.TestCase):
    # Verifies: SDLC-HOST-07.05
    def test_key_goes_only_through_env_and_material_is_scoped(self):
        calls = []

        class Result:
            def __init__(self, rc=0, out=''):
                self.returncode, self.stdout, self.stderr = rc, out, ''

        def runner(argv, **kw):
            calls.append((argv, kw.get('env', {})))
            if argv[-2:] == ['get', gp.PROVIDER] or 'get' in argv[:5] and gp.PROVIDER in argv:
                return Result(1)
            if 'status' in argv:
                return Result(0, 'PROVIDER  CREDENTIAL_KEY  STRATEGY  STATUS\nhypershell-github  GH_TOKEN  github_app_installation  refreshed\n')
            return Result(0)
        with tempfile.NamedTemporaryFile('w', suffix='.pem') as key:
            key.write('-----BEGIN RSA PRIVATE KEY-----\nSECRETPEM\n-----END RSA PRIVATE KEY-----\n'); key.flush()
            material = dict(client_id='Iv1', installation_id='42', repository_ids='[7]', permissions='{"contents": "write"}')
            with patch.object(gp, 'app_material', return_value=(material, key.name, 'ghs_seed')):
                self.assertEqual(gp.ensure('coder', 'o/r', ROOT / '.fullsend', 'gw', runner=runner, sleep=lambda s: None), 'refreshed')
        argv_text = ' '.join(' '.join(a) for a, _ in calls)
        self.assertNotIn('SECRETPEM', argv_text)
        self.assertNotIn('ghs_seed', argv_text)
        configure = next(a for a, _ in calls if 'configure' in a)
        self.assertIn('repository_ids=[7]', configure)
        self.assertIn('private_key=HYPERSHELL_GH_APP_KEY', configure)
        self.assertTrue(any('SECRETPEM' in env.get('HYPERSHELL_GH_APP_KEY', '') for _, env in calls))


if __name__ == '__main__':
    unittest.main()

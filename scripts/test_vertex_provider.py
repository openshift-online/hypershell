# Verifies: SDLC-HOST-09, SDLC-LOC-02
"""Unit tests for .hypershell/execute-sdlc/vertex_provider.py (no network, fake openshell)."""
from pathlib import Path
import json
import subprocess
import sys
import tempfile
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parents[1]/'.hypershell/execute-sdlc'))
import vertex_provider as vp  # noqa: E402

ROOT = Path(__file__).resolve().parents[1]
SA = dict(type='service_account', client_email='sa@p.iam.gserviceaccount.com',
          private_key='-----BEGIN PRIVATE KEY-----\nSECRET-PK\n-----END PRIVATE KEY-----\n')
ADC = dict(type='authorized_user', client_id='cid.apps.googleusercontent.com',
           client_secret='SECRET-CS', refresh_token='SECRET-RT')


class FakeOpenShell:
    """Records argv/env of openshell calls and simulates gateway responses."""
    def __init__(self, exists=False, statuses=('refreshed',)):
        self.calls, self.exists, self.statuses = [], exists, list(statuses)

    def __call__(self, argv, text, capture_output, timeout, env):
        self.calls.append((argv, env))
        args = argv[3:] if argv[1] == '-g' else argv[1:]
        rc, out = 0, ''
        if args[:2] == ['provider', 'get']:
            rc = 0 if self.exists else 1
        elif args[:3] == ['provider', 'refresh', 'status']:
            status = self.statuses.pop(0) if len(self.statuses) > 1 else self.statuses[0]
            key = 'GCP_SA_ACCESS_TOKEN' if any('GCP_SA' in ' '.join(a) for a, _ in self.calls) else 'GCP_ADC_ACCESS_TOKEN'
            # Real 0.1.11 output: a whitespace-aligned table (no JSON option).
            out = ('PROVIDER                  CREDENTIAL_KEY                STRATEGY                      STATUS                    RECOVERY\n'
                   f'hypershell-vertex         {key:<30}google_service_account_jwt    {status:<26}-\n')
        return subprocess.CompletedProcess(argv, rc, out, '')


def write(tmp, data):
    path = Path(tmp)/'creds.json'
    path.write_text(json.dumps(data))
    return path


class VertexProviderTests(unittest.TestCase):
    def run_ensure(self, creds, fake, gateway='gw1'):
        with tempfile.TemporaryDirectory() as tmp:
            return vp.ensure(ROOT/'.fullsend', write(tmp, creds), 'hypershell-976970', 'global', gateway,
                             runner=fake, sleep=lambda _: None, lock_dir=tmp)

    def test_service_account_becomes_gateway_jwt_refresh_material(self):
        fake = FakeOpenShell()
        self.assertEqual(self.run_ensure(SA, fake), 'refreshed')
        argvs = [' '.join(a) for a, _ in fake.calls]
        self.assertTrue(any('provider profile import --file' in a and 'profiles/google-cloud.yaml' in a for a in argvs))
        self.assertTrue(any('provider create --name hypershell-vertex --type google-cloud' in a for a in argvs))
        configure = next(a for a in argvs if 'refresh configure' in a)
        self.assertIn('--strategy google-service-account-jwt', configure)
        self.assertIn('--secret-material-env private_key=HYPERSHELL_VERTEX_PRIVATE_KEY', configure)
        self.assertTrue(all(a[:3] == ['openshell', '-g', 'gw1'] for a, _ in fake.calls))

    def test_adc_becomes_gateway_refresh_token_material(self):
        fake = FakeOpenShell()
        self.run_ensure(ADC, fake)
        configure = next(' '.join(a) for a, _ in fake.calls if 'configure' in a)
        self.assertIn('--credential-key GCP_ADC_ACCESS_TOKEN --strategy oauth2-refresh-token', configure)
        self.assertIn('client_secret=HYPERSHELL_VERTEX_CLIENT_SECRET', configure)
        self.assertIn('refresh_token=HYPERSHELL_VERTEX_REFRESH_TOKEN', configure)

    def test_secrets_never_appear_in_argv(self):
        for creds in (SA, ADC):
            fake = FakeOpenShell()
            self.run_ensure(creds, fake)
            argv_text = ' '.join(' '.join(a) for a, _ in fake.calls)
            self.assertNotIn('SECRET-', argv_text)
            secret_envs = [e for a, e in fake.calls if 'configure' in a]
            self.assertTrue(any('SECRET-' in ''.join(v for k, v in e.items() if k.startswith('HYPERSHELL_VERTEX_'))
                                for e in secret_envs))

    def test_seed_credential_is_named_not_inline(self):
        # SDLC-HOST-09.05 / AGT-EXT-01: the OpenShell v0.1.14 CLI rejects
        # --credential KEY=VALUE; the seed value goes through the environment.
        for creds, key in ((SA, vp.SA_KEY), (ADC, vp.ADC_KEY)):
            with self.subTest(key=key):
                fake = FakeOpenShell()
                self.run_ensure(creds, fake)
                argv, env = next((a, e) for a, e in fake.calls if a[3:5] == ['provider', 'create'])
                index = argv.index('--credential')
                self.assertEqual(argv[index + 1], key)
                self.assertNotIn(vp.SEED_VALUE, ' '.join(argv))
                self.assertFalse(any('=' in a for a in argv if a.startswith(key)))
                self.assertEqual(env[key], vp.SEED_VALUE)

    def test_existing_provider_is_updated_not_recreated(self):
        fake = FakeOpenShell(exists=True)
        self.run_ensure(SA, fake)
        argvs = [' '.join(a) for a, _ in fake.calls]
        self.assertFalse(any('provider create' in a for a in argvs))
        self.assertTrue(any('provider update hypershell-vertex --config project_id=hypershell-976970' in a for a in argvs))

    def test_waits_through_new_key_activation(self):
        fake = FakeOpenShell(statuses=['configuration_required', 'configuration_required', 'refreshed'])
        self.assertEqual(self.run_ensure(SA, fake), 'refreshed')
        self.assertEqual(sum('rotate' in a for a, _ in fake.calls), 3)

    def test_never_refreshing_fails(self):
        fake = FakeOpenShell(statuses=['configuration_required'])
        with self.assertRaisesRegex(vp.ProviderError, 'did not refresh'):
            self.run_ensure(SA, fake)

    def test_skipped_without_provider_definition(self):
        with tempfile.TemporaryDirectory() as tmp:
            self.assertEqual(vp.ensure(tmp, write(tmp, SA), 'p', runner=FakeOpenShell(), lock_dir=tmp), 'skipped')

    def test_rejects_unsupported_or_incomplete_credentials(self):
        with tempfile.TemporaryDirectory() as tmp:
            with self.assertRaisesRegex(vp.ProviderError, 'unsupported'):
                vp.load_credentials(write(tmp, dict(type='external_account')))
            with self.assertRaisesRegex(vp.ProviderError, 'private_key'):
                vp.load_credentials(write(tmp, dict(type='service_account', client_email='x')))


class HarnessCredentialTests(unittest.TestCase):
    """SDLC-HOST-09/10: canonical harnesses deliver no credential into the sandbox."""
    def test_no_google_credentials_or_jira_token_in_harnesses(self):
        for path in sorted((ROOT/'.fullsend/harness').glob('*.yaml')):
            text = path.read_text()
            with self.subTest(harness=path.name):
                self.assertNotIn('GOOGLE_APPLICATION_CREDENTIALS', text)
                self.assertNotIn('GCP_OIDC_TOKEN_FILE', text)
                self.assertNotIn('JIRA_API_TOKEN', text)
                self.assertIn('providers/hypershell-vertex.yaml', text)
                self.assertIn('profiles/google-cloud.yaml', text)

    def test_harnesses_use_scoped_vertex_without_overlapping_builtin(self):
        # The bundled Fullsend profile covers *.googleapis.com, including
        # Vertex and storage.googleapis.com, with incompatible metadata.
        for path in sorted((ROOT/'.fullsend/harness').glob('*.yaml')):
            text = path.read_text()
            with self.subTest(harness=path.name):
                self.assertNotRegex(text, r'(?m)^  - vertex-ai\s*$')
                self.assertIn('  - providers/hypershell-vertex.yaml', text)
                self.assertIn('  - package-registries', text)
        profile = (ROOT/'.fullsend/profiles/google-cloud.yaml').read_text()
        self.assertIn('host: "*-aiplatform.googleapis.com"', profile)
        self.assertIn('host: aiplatform.googleapis.com', profile)
        self.assertNotIn('host: "*.googleapis.com"', profile)
        self.assertNotIn('allow_uninspected_credentials: true', profile)

    def test_jira_provider_only_on_lifecycle_harnesses(self):
        for path in sorted((ROOT/'.fullsend/harness').glob('*.yaml')):
            attached = 'providers/hypershell-jira.yaml' in path.read_text()
            self.assertEqual(attached, path.stem in ('ingest', 'reconcile'), path.name)

    def test_profiles_keep_required_ids_and_placements(self):
        vertex = (ROOT/'.fullsend/profiles/google-cloud.yaml').read_text()
        jira = (ROOT/'.fullsend/profiles/hypershell-jira.yaml').read_text()
        self.assertIn('\nid: google-cloud\n', vertex)  # only this type enables the metadata emulator
        self.assertIn('refresh_before: 300s', vertex)  # gateway canonical key names
        self.assertIn('auth_style: bearer', jira)  # scoped service-account token (Atlassian API gateway)
        self.assertIn('api.atlassian.com', jira)
        self.assertNotIn('credentials:', (ROOT/'.fullsend/providers/hypershell-vertex.yaml').read_text())


if __name__ == '__main__':
    unittest.main()

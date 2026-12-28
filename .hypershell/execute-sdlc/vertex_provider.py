#!/usr/bin/env python3
"""Ensure the gateway's Vertex provider before a Fullsend run.

Implements specs/platform/hosted-sdlc-dispatch.spec.md SDLC-HOST-09 (and the
local equivalent in SDLC-LOC-02). Harnesses attach the OpenShell provider
`hypershell-vertex` (type `google-cloud`, profile
`.fullsend/profiles/google-cloud.yaml`) instead of copying Google credentials
into the sandbox. The supervisor's GCE metadata emulator serves the sandbox only
a placeholder token, and the gateway refreshes the real token itself from
refresh material this helper loads:

  * a service-account key (`"type": "service_account"`), as
    google_service_account_jwt material (hosted dispatch; key from AWS), or
  * a gcloud ADC refresh token (`"type": "authorized_user"`), as
    oauth2_refresh_token material (local `make fullsend`).

The credentials file stays on the host. Secret values reach `openshell` only
through the child environment (`--secret-material-env`), never argv or logs.
The seed credential of a new provider is named the same way: `--credential KEY`
with the value in the environment variable `KEY` (SDLC-HOST-09.05).

Usage:
  vertex_provider.py ensure --fullsend-dir DIR --credentials-file FILE \
      --project PROJECT [--region REGION] [--gateway NAME]
"""
import argparse
import fcntl
import json
import os
from pathlib import Path
import re
import subprocess
import sys
import time

PROVIDER = 'hypershell-vertex'
PROFILE_ID = 'google-cloud'
PROFILE_FILE = 'profiles/google-cloud.yaml'
PROVIDER_FILE = 'providers/hypershell-vertex.yaml'
SA_KEY = 'GCP_SA_ACCESS_TOKEN'
ADC_KEY = 'GCP_ADC_ACCESS_TOKEN'
SEED_VALUE = 'pending-refresh'
HEALTHY = {'refreshed', 'active', 'ok', 'healthy'}


class ProviderError(Exception):
    pass


def log(message):
    print(f'vertex provider: {message}', file=sys.stderr, flush=True)


class OpenShell:
    def __init__(self, gateway='', runner=subprocess.run):
        self.gateway, self.runner = gateway, runner

    def __call__(self, *args, env=None, check=True, timeout=60):
        argv = ['openshell'] + (['-g', self.gateway] if self.gateway else []) + list(args)
        result = self.runner(argv, text=True, capture_output=True, timeout=timeout,
                             env=dict(os.environ, **(env or {})))
        if check and result.returncode:
            # openshell redacts secret material; still show only the last line.
            detail = (result.stderr or result.stdout or '').strip().splitlines()
            raise ProviderError(f'openshell {" ".join(args[:3])} failed: {detail[-1] if detail else result.returncode}')
        return result


def load_credentials(path):
    try:
        data = json.loads(Path(path).read_text())
    except (OSError, ValueError) as exc:
        raise ProviderError(f'cannot read Google credentials file {path}: {exc.__class__.__name__}') from None
    kind = data.get('type')
    if kind == 'service_account':
        missing = [k for k in ('client_email', 'private_key') if not data.get(k)]
        if missing:
            raise ProviderError(f'service-account credentials lack {", ".join(missing)}')
        return dict(key=SA_KEY, strategy='google-service-account-jwt',
                    material={'client_email': data['client_email']},
                    secret={'private_key': data['private_key']})
    if kind == 'authorized_user':
        missing = [k for k in ('client_id', 'client_secret', 'refresh_token') if not data.get(k)]
        if missing:
            raise ProviderError(f'ADC credentials lack {", ".join(missing)}; run gcloud auth application-default login')
        return dict(key=ADC_KEY, strategy='oauth2-refresh-token',
                    material={'client_id': data['client_id']},
                    secret={'client_secret': data['client_secret'], 'refresh_token': data['refresh_token']})
    raise ProviderError(f'unsupported Google credentials type {kind!r}: use a service-account key or '
                        'gcloud application-default (authorized_user) credentials')


def import_profile(openshell, fullsend_dir):
    result = openshell('provider', 'profile', 'import', '--file', str(Path(fullsend_dir)/PROFILE_FILE), check=False)
    text = (result.stdout + result.stderr).lower()
    if result.returncode and 'already exists' not in text:
        raise ProviderError(f'importing {PROFILE_FILE} failed: {text.strip().splitlines()[-1] if text.strip() else result.returncode}')
    # An existing copy is left in place: fullsend's own import verifies that it
    # matches the harness file and fails loudly if it does not.


def ensure_provider(openshell, creds, project, region):
    exists = openshell('provider', 'get', PROVIDER, check=False).returncode == 0
    config = ['--config', f'project_id={project}'] + (['--config', f'region={region}'] if region else [])
    if not exists:
        # Seed a non-secret placeholder; the gateway replaces it on the first refresh.
        # The CLI takes the key by name and reads its value from the environment
        # variable of the same name (SDLC-HOST-09.05, AGT-EXT-01): OpenShell
        # v0.1.14 rejects an inline --credential KEY=VALUE.
        openshell('provider', 'create', '--name', PROVIDER, '--type', PROFILE_ID, *config,
                  '--credential', creds['key'], env={creds['key']: SEED_VALUE})
    else:
        openshell('provider', 'update', PROVIDER, *config)
    args = ['provider', 'refresh', 'configure', PROVIDER, '--credential-key', creds['key'],
            '--strategy', creds['strategy']]
    for name, value in creds['material'].items():
        args += ['--material', f'{name}={value}']
    env = {}
    for name, value in creds['secret'].items():
        variable = f'HYPERSHELL_VERTEX_{name.upper()}'
        env[variable] = value
        args += ['--secret-material-env', f'{name}={variable}']
    openshell(*args, env=env)


def refresh_status(openshell, key):
    """Status of `key` from `openshell provider refresh status` (a table; no JSON form)."""
    result = openshell('provider', 'refresh', 'status', PROVIDER, check=False)
    lines = [line for line in (result.stdout or '').splitlines() if line.strip()]
    if not lines:
        return ''
    header = re.split(r'\s{2,}', lines[0].strip())
    try:
        key_col, status_col = header.index('CREDENTIAL_KEY'), header.index('STATUS')
    except ValueError:
        return ''
    for line in lines[1:]:
        cells = re.split(r'\s{2,}', line.strip())
        if len(cells) > max(key_col, status_col) and cells[key_col] == key:
            return cells[status_col].lower()
    return ''


def wait_refreshed(openshell, key, attempts=12, delay=5, sleep=time.sleep):
    """Rotate until the gateway reports a refreshed token (new SA keys take seconds to activate)."""
    status = ''
    for _ in range(attempts):
        openshell('provider', 'refresh', 'rotate', PROVIDER, '--credential-key', key, check=False)
        status = refresh_status(openshell, key)
        if status in HEALTHY:
            return status
        sleep(delay)
    raise ProviderError(f'gateway did not refresh {PROVIDER} {key} (last status: {status or "unknown"})')


def ensure(fullsend_dir, credentials_file, project, region='', gateway='', runner=subprocess.run,
           sleep=time.sleep, lock_dir=None):
    if not (Path(fullsend_dir)/PROVIDER_FILE).is_file():
        log(f'{PROVIDER_FILE} not used by this harness set; skipping')
        return 'skipped'
    if not project:
        raise ProviderError('a Vertex project is required (ANTHROPIC_VERTEX_PROJECT_ID)')
    creds = load_credentials(credentials_file)
    openshell = OpenShell(gateway, runner)
    lock_root = Path(lock_dir or os.environ.get('XDG_STATE_HOME', str(Path.home()/'.local/state')))/'hypershell'
    lock_root.mkdir(parents=True, exist_ok=True)
    # Concurrent local workers share one gateway provider; serialize its updates.
    with open(lock_root/f'vertex-provider-{gateway or "default"}.lock', 'w') as lock:
        fcntl.flock(lock, fcntl.LOCK_EX)
        import_profile(openshell, fullsend_dir)
        ensure_provider(openshell, creds, project, region)
        status = wait_refreshed(openshell, creds['key'], sleep=sleep)
    log(f'{PROVIDER} ready on {gateway or "the active gateway"} ({creds["strategy"]}, {status})')
    return status


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__.split('\n')[0])
    sub = parser.add_subparsers(dest='command', required=True)
    cmd = sub.add_parser('ensure')
    cmd.add_argument('--fullsend-dir', required=True)
    cmd.add_argument('--credentials-file', default='', help='host Google credentials JSON (service account or gcloud ADC)')
    cmd.add_argument('--project', default=os.environ.get('ANTHROPIC_VERTEX_PROJECT_ID', ''))
    cmd.add_argument('--region', default=os.environ.get('CLOUD_ML_REGION', ''))
    cmd.add_argument('--gateway', default=os.environ.get('OPENSHELL_GATEWAY', ''))
    args = parser.parse_args(argv)
    try:
        if not args.credentials_file and (Path(args.fullsend_dir)/PROVIDER_FILE).is_file():
            raise ProviderError('--credentials-file is required to load the gateway provider')
        ensure(args.fullsend_dir, args.credentials_file, args.project, args.region, args.gateway)
    except (ProviderError, subprocess.TimeoutExpired) as exc:
        log(f'error: {exc}')
        return 1
    return 0


if __name__ == '__main__':
    sys.exit(main())

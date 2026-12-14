#!/usr/bin/env python3
"""Gateway-refreshed GitHub access for hosted Fullsend runs (SDLC-HOST-07).

A GitHub App installation token lives one hour, and a running sandbox does not
pick up a provider credential that the runner overwrites later. Instead, the
run's `hypershell-github` provider uses OpenShell's `github-app-installation`
refresh: the gateway holds the role App's private key as refresh material and
mints repository- and permission-scoped installation tokens itself, rotating
them before expiry. Running sandboxes see the rotated token.

  prepare --fullsend-dir D --out O   copy D to O, with every harness using the
                                     hypershell-github provider instead of the
                                     built-in `github` provider (hosted only;
                                     canonical harnesses and local runs keep it)
  ensure --role R --repo OWNER/NAME  create or update the provider with role R's
          --fullsend-dir D --gateway G   App as refresh material, wait until the
                                         gateway reports a refreshed token

The App private key goes to openshell only through --secret-material-env; it is
never printed and never enters a sandbox.
"""

import argparse
import json
import shutil
import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
from hosted_dispatch import HostedError, app_jwt, github_request, mint, role_credentials  # noqa: E402
from vertex_provider import HEALTHY, OpenShell, ProviderError  # noqa: E402

PROVIDER = 'hypershell-github'
PROFILE_FILE = 'profiles/hypershell-github.yaml'
PROVIDER_FILE = 'providers/hypershell-github.yaml'
KEY = 'GH_TOKEN'
BUILTIN = 'github'


def log(message):
    print(f'github provider: {message}', file=sys.stderr, flush=True)


def yaml_module():
    import yaml
    return yaml


def prepare(fullsend_dir, out):
    """Hosted copy of the fullsend directory that uses the refreshing provider."""
    yaml = yaml_module()
    src, dst = Path(fullsend_dir), Path(out)
    if dst.exists():
        shutil.rmtree(dst)
    shutil.copytree(src, dst)
    changed = []
    for path in sorted((dst/'harness').glob('*.yaml')):
        harness = yaml.safe_load(path.read_text())
        providers = harness.get('providers') or []
        if BUILTIN not in providers:
            continue
        harness['providers'] = [PROVIDER_FILE if p == BUILTIN else p for p in providers]
        profiles = harness.setdefault('openshell', {}).setdefault('profiles', [])
        if PROFILE_FILE not in profiles:
            profiles.append(PROFILE_FILE)
        path.write_text(yaml.safe_dump(harness, sort_keys=False))
        changed.append(path.stem)
    return changed


def app_material(role, repo):
    """Refresh material for role's App: the installation, this repository only, the App's permissions."""
    client_id, key_file = role_credentials(role)
    jwt = app_jwt(client_id, key_file)
    installation = github_request('GET', f'/repos/{repo}/installation', jwt)
    token, _, _ = mint(role, repo)
    repository = github_request('GET', f'/repos/{repo}', token)
    permissions = installation.get('permissions') or {}
    if not permissions:
        raise ProviderError(f'the {role} App installation reports no permissions')
    return dict(client_id=client_id, installation_id=str(installation['id']),
                repository_ids=json.dumps([repository['id']]),
                permissions=json.dumps(permissions, sort_keys=True)), key_file, token


def refresh_status(openshell):
    result = openshell('provider', 'refresh', 'status', PROVIDER, check=False)
    lines = [line for line in (result.stdout or '').splitlines() if line.strip()]
    if not lines:
        return ''
    import re
    header = re.split(r'\s{2,}', lines[0].strip())
    try:
        key_col, status_col = header.index('CREDENTIAL_KEY'), header.index('STATUS')
    except ValueError:
        return ''
    for line in lines[1:]:
        cells = re.split(r'\s{2,}', line.strip())
        if len(cells) > max(key_col, status_col) and cells[key_col] == KEY:
            return cells[status_col].lower()
    return ''


def ensure(role, repo, fullsend_dir, gateway='', runner=None, sleep=None):
    import subprocess
    import time
    sleep = sleep or time.sleep
    openshell = OpenShell(gateway, runner or subprocess.run)
    material, key_file, seed = app_material(role, repo)
    result = openshell('provider', 'profile', 'import', '--file', str(Path(fullsend_dir)/PROFILE_FILE), check=False)
    text = (result.stdout + result.stderr).lower()
    if result.returncode and 'already exists' not in text:
        raise ProviderError(f'importing {PROFILE_FILE} failed: {text.strip().splitlines()[-1] if text.strip() else result.returncode}')
    env = {'HYPERSHELL_GH_APP_KEY': Path(key_file).read_text()}
    if openshell('provider', 'get', PROVIDER, check=False).returncode:
        # Seed with a valid installation token; the gateway refreshes it from here on.
        # The value comes from the environment, never the command line.
        openshell('provider', 'create', '--name', PROVIDER, '--type', PROVIDER,
                  '--credential', KEY, env={KEY: seed})
    args = ['provider', 'refresh', 'configure', PROVIDER, '--credential-key', KEY,
            '--strategy', 'github-app-installation']
    for name, value in material.items():
        args += ['--material', f'{name}={value}']
    args += ['--secret-material-env', 'private_key=HYPERSHELL_GH_APP_KEY']
    openshell(*args, env=env)
    status = ''
    for _ in range(12):
        openshell('provider', 'refresh', 'rotate', PROVIDER, '--credential-key', KEY, check=False)
        status = refresh_status(openshell)
        if status in HEALTHY:
            log(f'{PROVIDER} ready for {role} on {gateway or "the active gateway"} (github-app-installation, {status})')
            return status
        sleep(5)
    raise ProviderError(f'gateway did not refresh {PROVIDER} {KEY} (last status: {status or "unknown"})')


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    sub = parser.add_subparsers(dest='cmd', required=True)
    p = sub.add_parser('prepare')
    p.add_argument('--fullsend-dir', required=True)
    p.add_argument('--out', required=True)
    e = sub.add_parser('ensure')
    e.add_argument('--role', required=True, choices=('triage', 'coder', 'review', 'dispatch'))
    e.add_argument('--repo', required=True)
    e.add_argument('--fullsend-dir', required=True)
    e.add_argument('--gateway', default='')
    args = parser.parse_args(argv)
    try:
        if args.cmd == 'prepare':
            changed = prepare(args.fullsend_dir, args.out)
            log(f'hosted harness copy at {args.out}: {len(changed)} harnesses use {PROVIDER}')
        else:
            ensure(args.role, args.repo, args.fullsend_dir, args.gateway)
    except (ProviderError, HostedError, OSError, KeyError) as exc:
        print(f'github provider: {exc}', file=sys.stderr)
        return 1
    return 0


if __name__ == '__main__':
    sys.exit(main())

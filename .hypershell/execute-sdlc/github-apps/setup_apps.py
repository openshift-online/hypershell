#!/usr/bin/env python3
"""Guided creation of the hosted-Fullsend GitHub Apps (SDLC-HOST-07).

Run from a HyperShell checkout:

    python3 .hypershell/execute-sdlc/github-apps/setup_apps.py

then open http://127.0.0.1:8764/. The page walks through each role App:

  1. Create: posts a prefilled App manifest to the organization's
     "new GitHub App" page (GitHub's manifest flow). You review and confirm on
     github.com.
  2. Store: GitHub redirects back here with a one-time code. This server
     converts it, stores the App's client ID as a repository variable (`gh`),
     and stores {app_id, client_id, private_key} as an AWS Secrets Manager
     secret (`aws`, value on stdin). GitHub Actions later reads the secret
     through keyless OIDC -> STS (SDLC-HOST-07). The key is never shown,
     logged, or written to disk; it is kept in memory only so step 4 can verify
     the installation during this session.
  3. Install: opens the App's installation page; choose "Only select
     repositories" and pick the repository.
  4. Verify: signs an App JWT with the in-memory key, confirms the App is
     installed on the repository with exactly the declared permissions, and
     mints (then discards) an installation token.

The server binds to 127.0.0.1 only and uses your existing `gh` login and AWS
session (`rh-aws-saml-login 451971655738 python3 ...setup_apps.py`).
"""
import argparse
import base64
import json
import os
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
import secrets
import subprocess
import sys
import tempfile
import time
from urllib.error import HTTPError
from urllib.parse import parse_qs, urlsplit
from urllib.request import Request, urlopen

HERE = Path(__file__).resolve().parent
CONFIG = json.loads((HERE/'apps.json').read_text())
ORG, REPO = CONFIG['org'], CONFIG['repository']
ROLES = {entry['role']: entry for entry in CONFIG['roles']}
# Non-secret progress (app id, slug, client id) survives restarts here.
STATE_FILE = Path(os.environ.get('XDG_STATE_HOME', str(Path.home()/'.local/state')))/'hypershell/fullsend-apps.json'

AWS = dict(CONFIG.get('aws') or {})  # region, secret_prefix (overridable by flags)
KEYS = {}      # role -> PEM (memory only)
PENDING = {}   # manifest state nonce -> role


def var_name(role):
    return f'FULLSEND_{role.upper()}_APP_CLIENT_ID'


def secret_name(role):
    return f'{AWS["secret_prefix"]}{role}'


def aws(*args, data=None):
    result = subprocess.run(['aws', *args, '--region', AWS['region'], '--output', 'json'],
                            input=data, text=True, capture_output=True, timeout=60)
    if result.returncode:
        raise RuntimeError(result.stderr.strip() or f'aws {args[0]} failed')
    return json.loads(result.stdout) if result.stdout.strip() else {}


def store_key(role, app, pem):
    """Write a new version of the role's secret; the value goes over stdin.

    hypershell-gitops Terraform owns the secret containers, so a missing secret
    is a setup error rather than something to create here.
    """
    payload = json.dumps(dict(app_id=app['id'], client_id=app['client_id'], slug=app['slug'], private_key=pem))
    try:
        aws('secretsmanager', 'put-secret-value', '--secret-id', secret_name(role),
            '--secret-string', 'file:///dev/stdin', data=payload)
    except RuntimeError as exc:
        if 'ResourceNotFoundException' in str(exc):
            raise RuntimeError(f'secret {secret_name(role)} does not exist: apply hypershell-gitops '
                               'terraform/shared/github-actions first. The App was created; delete it on '
                               'GitHub and create it again from this page.') from None
        raise


def stored_secrets():
    found = aws('secretsmanager', 'list-secrets', '--filters', f'Key=name,Values={AWS["secret_prefix"]}')
    return {entry['Name'] for entry in found.get('SecretList', [])}


def load_state():
    try:
        return json.loads(STATE_FILE.read_text())
    except (OSError, ValueError):
        return {}


def save_state(state):
    STATE_FILE.parent.mkdir(parents=True, exist_ok=True)
    STATE_FILE.write_text(json.dumps(state, indent=2))


def gh(*args, data=None):
    result = subprocess.run(['gh', *args], input=data, text=True, capture_output=True, timeout=60)
    if result.returncode:
        raise RuntimeError(result.stderr.strip() or result.stdout.strip() or f'gh {args[0]} failed')
    return result.stdout


def github(method, path, bearer=None, body=None):
    headers = {'Accept': 'application/vnd.github+json', 'X-GitHub-Api-Version': '2022-11-28',
               'User-Agent': 'hypershell-fullsend-app-setup'}
    if bearer:
        headers['Authorization'] = f'Bearer {bearer}'
    request = Request(f'https://api.github.com{path}', method=method, headers=headers,
                      data=json.dumps(body).encode() if body is not None else None)
    try:
        with urlopen(request, timeout=30) as response:
            return json.loads(response.read() or b'null')
    except HTTPError as exc:
        detail = ''
        try:
            detail = json.loads(exc.read()).get('message', '')
        except ValueError:
            pass
        raise RuntimeError(f'GitHub {method} {path}: HTTP {exc.code} {detail}'.strip()) from None


def app_jwt(app_id, pem):
    b64 = lambda raw: base64.urlsafe_b64encode(raw).rstrip(b'=').decode()  # noqa: E731
    now = int(time.time())
    signing_input = (b64(json.dumps({'alg': 'RS256', 'typ': 'JWT'}).encode()) + '.' +
                     b64(json.dumps({'iat': now - 60, 'exp': now + 540, 'iss': str(app_id)}).encode()))
    with tempfile.NamedTemporaryFile('w', delete=True) as key:
        os.chmod(key.name, 0o600)
        key.write(pem)
        key.flush()
        signed = subprocess.run(['openssl', 'dgst', '-sha256', '-sign', key.name],
                                input=signing_input.encode(), capture_output=True, timeout=30)
    if signed.returncode:
        raise RuntimeError('could not sign the App JWT')
    return f'{signing_input}.{b64(signed.stdout)}'


def manifest(role, name, port):
    entry = ROLES[role]
    return {
        'name': name,
        'url': f'https://github.com/{REPO}',
        'description': f'{entry["summary"]} {CONFIG["description"]}',
        'public': False,
        'hook_attributes': {'url': f'https://github.com/{REPO}', 'active': False},
        'redirect_url': f'http://127.0.0.1:{port}/callback',
        'default_permissions': entry['permissions'],
        'default_events': [],
    }


def preflight():
    checks = []
    def check(name, fn):
        try:
            checks.append(dict(name=name, ok=True, detail=fn()))
        except Exception as exc:  # report every failure on the page
            checks.append(dict(name=name, ok=False, detail=str(exc)))
    login = {}
    def who():
        login['me'] = json.loads(gh('api', 'user'))['login']
        return f'signed in as {login["me"]}'
    check('gh login', who)
    def org_role():
        membership = json.loads(gh('api', f'user/memberships/orgs/{ORG}'))
        if membership.get('role') != 'admin':
            return (f'{ORG} role is "{membership.get("role")}". Creating org Apps needs an org owner or an '
                    'App manager; installing on a repository needs an org owner.')
        return f'{ORG} owner'
    check(f'{ORG} membership', org_role)
    def repo_admin():
        perms = json.loads(gh('api', f'repos/{REPO}')).get('permissions') or {}
        if not perms.get('admin'):
            raise RuntimeError(f'admin on {REPO} is required to set Actions variables')
        return f'admin on {REPO}'
    check('repository admin', repo_admin)
    def aws_identity():
        who = aws('sts', 'get-caller-identity')
        return (f'account {who["Account"]} as {who["Arn"]}; secrets go to '
                f'{AWS["secret_prefix"]}<role> in {AWS["region"]}')
    check('AWS session', aws_identity)
    def containers():
        missing = [secret_name(role) for role in ROLES if secret_name(role) not in stored_secrets()]
        if missing:
            raise RuntimeError('missing ' + ', '.join(missing) + ': apply hypershell-gitops '
                               'terraform/shared/github-actions before creating Apps')
        return 'all role secret containers exist'
    check('AWS secret containers', containers)
    check('openssl', lambda: subprocess.run(['openssl', 'version'], capture_output=True, text=True,
                                            check=True).stdout.strip())
    return checks


def repo_settings():
    variables = {v['name']: v.get('value', '') for v in json.loads(gh('variable', 'list', '--repo', REPO, '--json', 'name,value'))}
    return variables, stored_secrets()


def status():
    state = load_state()
    variables, secret_names, errors = {}, set(), []
    try:
        variables = {v['name']: v.get('value', '') for v in json.loads(
            gh('variable', 'list', '--repo', REPO, '--json', 'name,value'))}
    except RuntimeError as exc:
        errors.append(f'Cannot read repository variables: {exc}')
    try:
        secret_names = stored_secrets()
    except RuntimeError as exc:
        errors.append(f'Cannot read AWS Secrets Manager (start the page under rh-aws-saml-login): {exc}')
    settings_error = ' | '.join(errors)
    roles = []
    for role, entry in ROLES.items():
        saved = state.get(role, {})
        roles.append(dict(
            role=role, summary=entry['summary'], harnesses=entry['harnesses'], permissions=entry['permissions'],
            default_name=f'{CONFIG["name_prefix"]}-{role}', app=saved,
            variable=var_name(role), variable_set=bool(variables.get(var_name(role))),
            variable_matches=bool(saved.get('client_id')) and variables.get(var_name(role)) == saved.get('client_id'),
            secret=secret_name(role), secret_set=secret_name(role) in secret_names,
            key_in_memory=role in KEYS, verified=saved.get('verified')))
    return dict(org=ORG, repository=REPO, roles=roles, settings_error=settings_error)


def complete(code, nonce):
    role = PENDING.pop(nonce, None)
    if role is None:
        raise RuntimeError('unknown or reused manifest state; start again from the page')
    app = github('POST', f'/app-manifests/{code}/conversions')
    pem = app.get('pem') or ''
    if not pem:
        raise RuntimeError('GitHub returned no private key')
    KEYS[role] = pem
    store_key(role, app, pem)
    gh('variable', 'set', var_name(role), '--repo', REPO, '--body', app['client_id'])
    state = load_state()
    state[role] = dict(id=app['id'], slug=app['slug'], name=app['name'], client_id=app['client_id'],
                       html_url=app.get('html_url', f'https://github.com/apps/{app["slug"]}'),
                       created=time.strftime('%Y-%m-%dT%H:%M:%SZ', time.gmtime()))
    save_state(state)
    return role


def verify(role):
    saved = load_state().get(role) or {}
    if not saved:
        raise RuntimeError('create the App first')
    pem = KEYS.get(role)
    if not pem:
        raise RuntimeError('the private key is not in memory (server restarted). Delete and re-create the '
                           'App from this page, or verify by running the Fullsend workflow.')
    jwt = app_jwt(saved['id'], pem)
    found = github('GET', f'/repos/{REPO}/installation', jwt)
    expected = ROLES[role]['permissions']
    granted = found.get('permissions') or {}
    problems = []
    for name, level in expected.items():
        if granted.get(name) != level:
            problems.append(f'{name}: expected {level}, installation has {granted.get(name) or "none"}')
    for name in sorted(set(granted) - set(expected)):
        problems.append(f'{name}: unexpected {granted[name]} (remove it from the App)')
    if found.get('repository_selection') != 'selected':
        problems.append('installation covers all repositories; choose "Only select repositories"')
    if found.get('account', {}).get('login') != ORG:
        problems.append(f'installed on {found.get("account", {}).get("login")}, not {ORG}')
    token = github('POST', f'/app/installations/{found["id"]}/access_tokens', jwt,
                   {'repositories': [REPO.split('/', 1)[1]]})
    if not token.get('token'):
        problems.append('could not mint an installation token')
    variables, secret_names = repo_settings()
    if variables.get(var_name(role)) != saved['client_id']:
        problems.append(f'repository variable {var_name(role)} does not match the App client ID')
    if secret_name(role) not in secret_names:
        problems.append(f'AWS secret {secret_name(role)} is missing')
    else:
        stored = json.loads(aws('secretsmanager', 'get-secret-value', '--secret-id', secret_name(role)).get('SecretString') or '{}')
        if stored.get('client_id') != saved['client_id'] or stored.get('private_key') != pem:
            problems.append(f'AWS secret {secret_name(role)} does not hold this App\'s current client ID and key')
    state = load_state()
    state[role]['verified'] = None if problems else time.strftime('%Y-%m-%dT%H:%M:%SZ', time.gmtime())
    state[role]['installation_id'] = found['id']
    save_state(state)
    return dict(ok=not problems, problems=problems, installation_id=found['id'],
                permissions=granted, token_expires_at=token.get('expires_at'))


class Handler(BaseHTTPRequestHandler):
    server_version = 'fullsend-app-setup'

    def log_message(self, fmt, *args):  # keep codes and paths out of the terminal
        sys.stderr.write(f'{self.command} {urlsplit(self.path).path} -> {args[1] if len(args) > 1 else ""}\n')

    def send(self, status_code, body, content_type='application/json'):
        raw = body if isinstance(body, bytes) else (json.dumps(body) if content_type == 'application/json' else body).encode()
        self.send_response(status_code)
        self.send_header('Content-Type', content_type)
        self.send_header('Cache-Control', 'no-store')
        self.send_header('Content-Security-Policy', "default-src 'self'; form-action https://github.com; frame-ancestors 'none'")
        self.send_header('Referrer-Policy', 'no-referrer')
        self.end_headers()
        self.wfile.write(raw)

    def local_api(self):
        # Browsers cannot send this header cross-origin without a CORS preflight,
        # which this server never grants: blocks drive-by requests from other sites.
        return self.headers.get('X-Fullsend-Setup') == '1' and self.headers.get('Host') == f'127.0.0.1:{self.server.server_port}'

    def do_GET(self):
        url = urlsplit(self.path)
        if url.path == '/':
            return self.send(200, (HERE/'index.html').read_bytes(), 'text/html; charset=utf-8')
        if url.path == '/app.css':
            return self.send(200, (HERE/'app.css').read_bytes(), 'text/css; charset=utf-8')
        if url.path == '/app.js':
            return self.send(200, (HERE/'app.js').read_bytes(), 'text/javascript; charset=utf-8')
        if url.path == '/callback':
            query = parse_qs(url.query)
            try:
                role = complete(query.get('code', [''])[0], query.get('state', [''])[0])
                target = f'/?created={role}'
            except RuntimeError as exc:
                target = '/?error=' + base64.urlsafe_b64encode(str(exc).encode()).decode()
            self.send_response(303)
            self.send_header('Location', target)
            self.end_headers()
            return None
        if not self.local_api():
            return self.send(403, {'error': 'forbidden'})
        if url.path == '/api/status':
            return self.send(200, status())
        if url.path == '/api/preflight':
            return self.send(200, {'checks': preflight()})
        return self.send(404, {'error': 'not found'})

    def do_POST(self):
        if not self.local_api():
            return self.send(403, {'error': 'forbidden'})
        length = int(self.headers.get('Content-Length') or 0)
        try:
            body = json.loads(self.rfile.read(length) or b'{}')
        except ValueError:
            return self.send(400, {'error': 'invalid JSON'})
        role = body.get('role')
        if role not in ROLES:
            return self.send(400, {'error': 'unknown role'})
        path = urlsplit(self.path).path
        try:
            if path == '/api/start':
                name = str(body.get('name') or f'{CONFIG["name_prefix"]}-{role}').strip()[:34]
                nonce = secrets.token_urlsafe(24)
                PENDING[nonce] = role
                return self.send(200, dict(
                    action=f'https://github.com/organizations/{ORG}/settings/apps/new?state={nonce}',
                    manifest=json.dumps(manifest(role, name, self.server.server_port))))
            if path == '/api/verify':
                return self.send(200, verify(role))
        except RuntimeError as exc:
            return self.send(200, {'ok': False, 'problems': [str(exc)]})
        return self.send(404, {'error': 'not found'})


def main():
    parser = argparse.ArgumentParser(description='Guided hosted-Fullsend GitHub App setup')
    parser.add_argument('--port', type=int, default=8764)
    parser.add_argument('--aws-region', default=os.environ.get('AWS_REGION') or AWS.get('region', 'us-east-1'))
    parser.add_argument('--secret-prefix', default=AWS.get('secret_prefix', 'hypershell/fullsend/github-app/'))
    args = parser.parse_args()
    AWS.update(region=args.aws_region, secret_prefix=args.secret_prefix)
    server = ThreadingHTTPServer(('127.0.0.1', args.port), Handler)
    print(f'Open http://127.0.0.1:{args.port}/  (Ctrl-C to stop; private keys are held in memory only)', flush=True)
    try:
        server.serve_forever()
    except KeyboardInterrupt:
        pass
    finally:
        KEYS.clear()


if __name__ == '__main__':
    main()

#!/usr/bin/env python3
"""Push hosted Fullsend agent telemetry to the cluster collector (SDLC-AGT-18).

Hosted agents run on GitHub Actions, not as in-cluster CronJobs, so this emits
the same `sdlc_*` series the in-cluster producer pushes, keyed by the same
`name`/`env` labels, so the fleet dashboard's Agents tab and board strip show
them. The push is keyless: the job's GitHub OIDC token is exchanged at the
cluster Keycloak, and the collector accepts only tokens whose audience is the
telemetry client, which Keycloak grants only to allowed repositories.

Best-effort by contract: any failure prints a warning and exits 0, so telemetry
can never change an agent's outcome. Tokens are never printed.
"""

import argparse
import json
import os
import sys
import time
import urllib.error
import urllib.parse
import urllib.request

DEFAULT_URL = 'https://otlp.hyp0.infra.hypershell.app/v1/metrics'
# The board names the triage phase's agent "triage" (agent-sdlc-view.tsx);
# every other phase uses its harness name.
AGENT_NAMES = {'issue-triage': 'triage'}
TIMEOUT = 10


class TelemetryError(Exception):
    pass


def metric_name(agent):
    return AGENT_NAMES.get(agent, agent)


def metric_env(scope):
    """hyp0 from agent/scope/hyp0, as the in-cluster producer derives it."""
    return scope.rsplit('/', 1)[-1] if scope else ''


def samples(agent, env, status, outcome, now, replica):
    name = metric_name(agent)
    base = {'name': name, 'env': env}
    out = [('sdlc_agent', status, dict(base, replica=replica)),
           ('sdlc_agent_last_report_timestamp_seconds', int(now), base)]
    if outcome:
        out.append(('sdlc_items_processed', 1 if outcome == 'success' else 0, base))
        out.append(('sdlc_items_failed', 0 if outcome == 'success' else 1, base))
    return out


def payload(metrics, scope, now):
    ts = str(int(now * 1e9))
    by_name = {}
    for name, value, labels in metrics:
        by_name.setdefault(name, []).append({
            'asInt': str(int(value)),
            'timeUnixNano': ts,
            'attributes': [{'key': k, 'value': {'stringValue': str(v)}} for k, v in sorted(labels.items())],
        })
    return {'resourceMetrics': [{
        'resource': {'attributes': [
            {'key': 'service.name', 'value': {'stringValue': 'fullsend-hosted'}},
            {'key': 'sdlc.scope', 'value': {'stringValue': scope}}]},
        'scopeMetrics': [{
            'scope': {'name': 'fullsend-hosted'},
            'metrics': [{'name': n, 'gauge': {'dataPoints': points}} for n, points in by_name.items()]}]}]}


def _request(url, data=None, headers=None, method=None):
    req = urllib.request.Request(url, data=data, headers=headers or {}, method=method)
    try:
        with urllib.request.urlopen(req, timeout=TIMEOUT) as resp:  # noqa: S310 (fixed https endpoints)
            return resp.status, resp.read()
    except urllib.error.HTTPError as exc:
        return exc.code, exc.read()
    except (urllib.error.URLError, TimeoutError, OSError) as exc:
        raise TelemetryError(f'{urllib.parse.urlsplit(url).netloc}: {exc.__class__.__name__}') from None


def access_token(env):
    req_url, req_token = env.get('ACTIONS_ID_TOKEN_REQUEST_URL'), env.get('ACTIONS_ID_TOKEN_REQUEST_TOKEN')
    if not req_url or not req_token:
        raise TelemetryError('no GitHub OIDC token available (needs id-token: write)')
    sep = '&' if '?' in req_url else '?'
    status, body = _request(f'{req_url}{sep}audience={urllib.parse.quote(env["FLEET_AUD"])}',
                            headers={'Authorization': f'bearer {req_token}'})
    if status != 200:
        raise TelemetryError(f'GitHub OIDC token request returned {status}')
    subject = json.loads(body).get('value')
    form = urllib.parse.urlencode({
        'grant_type': 'urn:ietf:params:oauth:grant-type:token-exchange',
        'client_id': env['REQUESTER'],
        'subject_token': subject,
        'subject_issuer': env['IDP_ALIAS'],
        'subject_token_type': 'urn:ietf:params:oauth:token-type:jwt',
    }).encode()
    status, body = _request(f'{env["KEYCLOAK_URL"]}/realms/{env["REALM"]}/protocol/openid-connect/token',
                            data=form, headers={'Content-Type': 'application/x-www-form-urlencoded'})
    try:
        doc = json.loads(body)
    except ValueError:
        doc = {}
    if status != 200 or not doc.get('access_token'):
        raise TelemetryError(f'Keycloak exchange returned {status}: {doc.get("error", "")} {doc.get("error_description", "")}'.strip())
    return doc['access_token']


def push(args, env, now=None, token_fn=access_token):
    url = env.get('FULLSEND_TELEMETRY_URL') or DEFAULT_URL
    if url == 'none':
        return 'telemetry disabled'
    now = time.time() if now is None else now
    scope = env.get('FULLSEND_SCOPE', '')
    body = payload(samples(args.agent, metric_env(scope), args.status, args.outcome, now, args.replica), scope, now)
    token = token_fn(env)
    status, _ = _request(url, data=json.dumps(body).encode(), method='POST',
                         headers={'Content-Type': 'application/json', 'Authorization': f'Bearer {token}'})
    if status not in (200, 202):
        raise TelemetryError(f'collector returned {status}')
    return f'pushed {metric_name(args.agent)} status={args.status} outcome={args.outcome or "-"}'


def main(argv=None, env=None):
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    sub = parser.add_subparsers(dest='cmd', required=True)
    p = sub.add_parser('push')
    p.add_argument('--agent', required=True)
    p.add_argument('--status', type=int, choices=(0, 1), required=True)
    p.add_argument('--outcome', choices=('success', 'failure'))
    p.add_argument('--replica', default='1')
    args = parser.parse_args(argv)
    env = os.environ if env is None else env
    try:
        print(f'telemetry: {push(args, env)}')
    except (TelemetryError, KeyError, ValueError) as exc:
        detail = f'missing setting {exc}' if isinstance(exc, KeyError) else str(exc)
        print(f'::warning::telemetry push skipped (non-fatal): {detail}')
    return 0


if __name__ == '__main__':
    sys.exit(main())

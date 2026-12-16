#!/usr/bin/env python3
"""Hosted Fullsend dispatch for GitHub Actions.

Implements specs/platform/hosted-sdlc-dispatch.spec.md (SDLC-HOST). The
workflow .github/workflows/fullsend.yml calls these subcommands:

  plan            Resolve the work items a trigger affects, apply the gate, and
                  emit the per-item job matrix (read-only).
  select          Inside an item's serialized job: re-gate, converge code state,
                  and choose the agents that the item's live labels require.
  gate            Re-check the authorization gate just before an agent starts.
  claim           Record an attempt claim before an agent starts, or report the
                  claim that already holds (SDLC-HOST-13).
  release         Record an attempt's outcome against its claim.
  record-failure  Record a failed agent attempt; block after repeated failures.
  app-token       Mint a role GitHub App installation token into a file.
  refresh-token   Keep a role token (file and gateway provider) current.
  gateway-login   Write the gateway CLI login with a CI token broker gateway
                  token (exit 3 when the broker refuses it); with --loop N,
                  renew it every N seconds from now on, after a plain login.

Phase routing, PR linking and code-state convergence reuse the local
dispatcher's implementation (funnel_dispatch.GitHub), so both schedulers apply
the same rules.
"""
import argparse
import base64
import json
import os
from datetime import datetime, timezone
from pathlib import Path
import re
import subprocess
import sys
import tempfile
import time
from urllib.error import HTTPError
from urllib.request import Request, urlopen

sys.path.insert(0, str(Path(__file__).resolve().parent))
from funnel_dispatch import DispatchError, GitHub as LocalGitHub  # noqa: E402

ALLOWED = 'agent/allowed'
BLOCKED = 'agent/blocked'
NEEDS_INPUT = 'agent/needs-input'
# SDLC-HOST-14: removing one of these labels is how a person unblocks an item.
UNBLOCK_LABELS = (BLOCKED, NEEDS_INPUT)
LIFECYCLE_AGENTS = {'ingest', 'reconcile'}
CODE_LABELS = {'agent/reviewable-code', 'agent/review-code-approved',
               'agent/review-code-rejected', 'agent/code-conflicts'}
# Labels that are not phase state: changing them is not a phase transition.
NON_PHASE = {ALLOWED, BLOCKED, 'agent/execution-record'}
MARKER = 'fullsend-hosted-failure'
MARKER_RE = re.compile(r'<!--\s*' + MARKER + r'\s+(\{.*?\})\s*-->', re.S)
CLAIM = 'fullsend-hosted-claim'
CLAIM_RE = re.compile(r'<!--\s*' + CLAIM + r'\s+(\{.*?\})\s*-->', re.S)
# Claim expiry when a harness declares no timeout_minutes.
DEFAULT_TIMEOUT_MINUTES = 60
SUPERSEDED = 'dispatched after superseded trigger'
SWEEP_SECONDS = 1800
ROLES = ('triage', 'coder', 'review', 'dispatch')
ACTOR_ID = 'hypershell-hosted-dispatch'


class HostedError(Exception):
    pass


class BrokerRefused(HostedError):
    """The CI token broker refused a token request with 403: the account is
    disabled or does not trust this run. Retrying gets the same answer."""


def log(message):
    print(message, file=sys.stderr, flush=True)


def parse_time(value):
    return datetime.fromisoformat(value.replace('Z', '+00:00')).timestamp()


def is_phase_label(name):
    return name.startswith('agent/') and not name.startswith('agent/scope/') and name not in NON_PHASE


def phase_labels(item):
    return sorted(label for label in LocalGitHub.labels(item) if is_phase_label(label))


def iso(timestamp):
    return datetime.fromtimestamp(timestamp, timezone.utc).isoformat()


class Forge(LocalGitHub):
    """The local dispatcher's GitHub adapter plus the reads the gate needs."""
    actor_id = ACTOR_ID

    def api(self, path, method='GET', fields=None):
        args = ['gh', 'api', '--method', method, path]
        for key, value in (fields or {}).items():
            args += ['-f', f'{key}={value}']
        result = subprocess.run(args, text=True, capture_output=True, timeout=60)
        if result.returncode:
            raise HostedError(f'gh api {method} {path}: {result.stderr.strip() or result.stdout.strip()}')
        return json.loads(result.stdout) if result.stdout.strip() else None

    def scoped(self):
        """Every open, authorized, scoped issue (paginated, never truncated)."""
        items = self.pages('issues', state='open', labels=f'{self.scope},{ALLOWED}')
        return [item for item in items if 'pull_request' not in item]

    def events(self, number):
        return self.pages(f'issues/{number}/events')

    def comments(self, number):
        return self.pages(f'issues/{number}/comments')

    def permission(self, login):
        return self.api(f'repos/{self.repo}/collaborators/{login}/permission')

    def pull(self, number):
        return self.api(f'repos/{self.repo}/pulls/{number}')


def gate(forge, item, events=None):
    """SDLC-HOST-02. Returns None when authorized, else the skip reason."""
    if 'pull_request' in item:
        return 'not an issue'
    if item.get('state') != 'open':
        return f'issue is {item.get("state")}'
    labels = set(LocalGitHub.labels(item))
    if forge.scope not in labels:
        return f'not in scope {forge.scope}'
    if ALLOWED not in labels:
        return f'{ALLOWED} is not present'
    events = forge.events(item['number']) if events is None else events
    grants = [event for event in events if event.get('event') == 'labeled'
              and (event.get('label') or {}).get('name') == ALLOWED]
    if not grants:
        return f'{ALLOWED} grant event not found'
    actor = max(grants, key=lambda event: event.get('id') or 0).get('actor') or {}
    login = actor.get('login') or ''
    if actor.get('type') != 'User' or login.endswith('[bot]'):
        return f'{ALLOWED} was applied by a non-human account ({login or "unknown"})'
    permissions = ((forge.permission(login) or {}).get('user') or {}).get('permissions') or {}
    if not (permissions.get('admin') or permissions.get('maintain') or permissions.get('push')):
        return f'{ALLOWED} was applied by {login}, who lacks write permission'
    return None


def failures(item_comments, events, agent, bot_login):
    """Consecutive failure markers for agent since the last reset (SDLC-HOST-06).

    A phase transition or the most recent removal of agent/blocked resets the
    count, the rule SDLC-HOOK-12 uses for review rejections.
    """
    transitions = [parse_time(event['created_at']) for event in events
                   if event.get('created_at') and (
                       (event.get('event') in ('labeled', 'unlabeled')
                        and is_phase_label((event.get('label') or {}).get('name', '')))
                       or (event.get('event') == 'unlabeled'
                           and (event.get('label') or {}).get('name') == BLOCKED))]
    since = max(transitions, default=0)
    found = []
    for comment in item_comments:
        if bot_login and (comment.get('user') or {}).get('login') != bot_login:
            continue
        match = MARKER_RE.search(comment.get('body') or '')
        if not match:
            continue
        try:
            marker = json.loads(match.group(1))
        except ValueError:
            continue
        at = parse_time(comment['created_at'])
        if marker.get('agent') == agent and at > since:
            found.append(at)
    return sorted(found)


def backoff_until(found):
    if not found:
        return 0
    return found[-1] + SWEEP_SECONDS * 2 ** (len(found) - 1)


def harness_sources(fullsend_dir):
    """Agent name -> harness YAML text, read from .fullsend/config.yaml sources."""
    root = Path(fullsend_dir)
    sources, name = {}, None
    for line in (root/'config.yaml').read_text().splitlines():
        if m := re.match(r'\s*-\s*name:\s*(\S+)', line):
            name = m.group(1)
        elif (m := re.match(r'\s*source:\s*(\S+)', line)) and name:
            sources[name] = (root/m.group(1)).read_text()
            name = None
    return sources


def harness_roles(fullsend_dir):
    """Agent name -> harness role."""
    roles = {}
    for name, text in harness_sources(fullsend_dir).items():
        role = re.search(r'^role:\s*(\S+)', text, re.M)
        roles[name] = role.group(1) if role else ''
    return roles


def harness_timeouts(fullsend_dir):
    """Agent name -> harness timeout_minutes (the attempt-claim expiry, SDLC-HOST-13)."""
    timeouts = {}
    for name, text in harness_sources(fullsend_dir).items():
        minutes = re.search(r'^timeout_minutes:\s*(\d+)', text, re.M)
        timeouts[name] = int(minutes.group(1)) if minutes else DEFAULT_TIMEOUT_MINUTES
    return timeouts


def harness_trigger_labels(fullsend_dir):
    """Agent name -> the labels whose addition its harness trigger names."""
    labels = {}
    for name, text in harness_sources(fullsend_dir).items():
        trigger = re.search(r'^trigger:[^\n]*\n((?:[ \t]+[^\n]*\n?)*)', text, re.M)
        block = trigger.group(1) if trigger else ''
        labels[name] = set(re.findall(r'event\.transition\.label\.name\s*==\s*"([^"]+)"', block))
    return labels


def last_applied(item_events, label):
    """When label was most recently added to the item, or None."""
    times = [parse_time(event['created_at']) for event in item_events
             if event.get('event') == 'labeled' and (event.get('label') or {}).get('name') == label
             and event.get('created_at')]
    return max(times, default=None)


# --- Attempt claims (SDLC-HOST-13) -------------------------------------------

def claims(item_comments, agent, bot_login):
    """DISPATCH-authored attempt claims of agent, oldest first: [(comment, claim)]."""
    found = []
    if not bot_login:
        return found  # without the DISPATCH login no record can be trusted as a claim
    for comment in item_comments:
        if (comment.get('user') or {}).get('login') != bot_login:
            continue
        match = CLAIM_RE.search(comment.get('body') or '')
        if not match:
            continue
        try:
            claim = json.loads(match.group(1))
        except ValueError:
            continue
        if isinstance(claim, dict) and claim.get('agent') == agent:
            found.append((comment, claim))
    return found


def holding_claim(item_comments, item, agent, bot_login, timeout_minutes, now):
    """The newest claim of agent that still holds on item, else None."""
    phase = phase_labels(item)
    for comment, claim in reversed(claims(item_comments, agent, bot_login)):
        if claim.get('outcome') or sorted(claim.get('phase') or []) != phase:
            continue
        if now - parse_time(comment['created_at']) >= timeout_minutes * 60:
            continue
        return dict(claim, comment_id=comment.get('id'), created_at=comment['created_at'])
    return None


def claim_body(claim):
    marker = json.dumps(claim, separators=(',', ':'))
    state = f'ended with `{claim["outcome"]}`' if claim.get('outcome') else 'started'
    return f'<!-- {CLAIM} {marker} -->\nHosted Fullsend run of `{claim["agent"]}` {state}: {claim["run"]}'


def dispatch_native(fullsend_dir):
    """Route the triggering native event through fullsend's gha-event driver."""
    result = subprocess.run(['fullsend', 'dispatch', '--config-dir', fullsend_dir,
                             '--input-driver', 'gha-event', '--output-driver', 'json'],
                            text=True, capture_output=True, timeout=120)
    if result.returncode:
        raise HostedError(f'fullsend dispatch: {result.stderr.strip() or result.stdout.strip()}')
    entries = json.loads(result.stdout or '[]') or []
    return sorted({entry['agent'] for entry in entries} - LIFECYCLE_AGENTS)


def linked_pr(forge, item, prs):
    matches = forge.linked_prs(item, prs)
    if len(matches) != 1:
        ids = ', '.join('#' + str(pr['number']) for pr in matches) or 'none'
        raise HostedError(f'needs exactly one linked PR for code-state convergence; found {ids}')
    return matches[0]


def is_unblock_event(event):
    """SDLC-HOST-14: a person removed agent/blocked or agent/needs-input.

    The plan job's `if:` in .github/workflows/fullsend.yml applies the same rule.
    A removal by a GitHub App (sender type Bot) never starts a run.
    """
    return (event.get('action') == 'unlabeled'
            and (event.get('label') or {}).get('name') in UNBLOCK_LABELS
            and (event.get('sender') or {}).get('type') == 'User')


def candidates(forge, event_name, event, issue_input):
    """Return [(number, mode)] for the items a trigger affects."""
    if event_name == 'workflow_dispatch':
        if issue_input:
            return [(int(issue_input), 'state')]
        return [(item['number'], 'state') for item in forge.scoped()]
    if event_name == 'schedule':
        return [(item['number'], 'state') for item in forge.scoped()]
    if event_name == 'issues':
        issue = event.get('issue') or {}
        if 'pull_request' in issue:
            return []
        if event.get('action') == 'unlabeled' and not is_unblock_event(event):
            return []
        # Unblock and reopened events route the live labels by state (SDLC-HOST-03).
        mode = 'event' if event.get('action') == 'labeled' else 'state'
        return [(issue['number'], mode)]
    if event_name == 'push':
        return [(item['number'], 'refresh') for item in forge.scoped()
                if CODE_LABELS & set(LocalGitHub.labels(item))]
    if event_name == 'workflow_run':
        prs = [forge.pull(pr['number']) for pr in (event.get('workflow_run') or {}).get('pull_requests') or []]
        if not prs:
            return []
        return [(item['number'], 'refresh') for item in forge.scoped()
                if CODE_LABELS & set(LocalGitHub.labels(item)) and forge.linked_prs(item, prs)]
    return []


def event_label_of(event_path):
    """The label of the native event at event_path, or '' when there is none."""
    if not event_path or not Path(event_path).is_file():
        return ''
    try:
        event = json.loads(Path(event_path).read_text()) or {}
    except ValueError:
        return ''
    return ((event.get('label') or {}).get('name') or '') if isinstance(event, dict) else ''


def route_mode(mode, labels, event_label):
    """SDLC-HOST-03: a label event whose label is no longer on the item routes by state."""
    if mode == 'event' and event_label not in labels:
        return 'state'
    return mode


def apply_backoff(forge, item, item_events, bot_login, now, selected, item_comments=None):
    """SDLC-HOST-06: split routed agents into (due, held) by failure backoff.

    Every route applies it (SDLC-HOST-03), so a label event queued behind a run
    that already attempted the agent and failed does not start it again at once.
    """
    agents, held = [], []
    if item_comments is None:
        item_comments = forge.comments(item['number']) if selected else []
    for agent in selected:
        until = backoff_until(failures(item_comments, item_events, agent, bot_login))
        (held if until > now else agents).append((agent, until))
    return [agent for agent, _ in agents], held


def state_agents(forge, item, item_events, bot_login, now, item_comments=None):
    """State routing: synthetic label-added events for the live labels, minus backoff."""
    return apply_backoff(forge, item, item_events, bot_login, now, forge.classify(item), item_comments)


def code_stage_pr(forge, item, prs):
    """The single open linked PR of a code-stage item, or (None, reason)."""
    try:
        pr = linked_pr(forge, item, prs)
    except HostedError as exc:
        return None, str(exc)
    if pr.get('state') != 'open':
        return None, f'linked PR #{pr["number"]} is {"merged" if pr.get("merged_at") else "closed"}'
    return pr, ''


def cmd_plan(args, forge):
    event = json.loads(Path(args.event_path).read_text()) if args.event_path else {}
    event_label = (event.get('label') or {}).get('name', '')
    rows, summary, now, prs = [], [], time.time(), None
    for number, mode in candidates(forge, args.event_name, event, args.issue):
        try:
            item = forge.current(number)
            item_events = forge.events(number)
            reason = gate(forge, item, item_events)
            if reason:
                summary.append(dict(item=number, mode=mode, skipped=reason))
                continue
            labels = set(LocalGitHub.labels(item))
            seen = dict(item=number, mode=mode, labels=sorted(labels))
            route = route_mode(mode, labels, event_label)
            if route in ('state', 'refresh') and CODE_LABELS & labels:
                prs = forge.pages('pulls', state='all') if prs is None else prs
                pr, why = code_stage_pr(forge, item, prs)
                if pr is None:
                    summary.append(dict(seen, skipped=why))
                    continue
                # The item job converges code state first, then routes the result.
                agents = []
            elif args.agent:
                agents = [args.agent]
            else:
                if route == 'event':
                    native = dispatch_native(args.fullsend_dir)
                    if not native:
                        summary.append(dict(seen, skipped='no harness matched the event'))
                        continue
                    agents, held = apply_backoff(forge, item, item_events, args.bot_login, now, native)
                else:
                    agents, held = state_agents(forge, item, item_events, args.bot_login, now)
                for agent, until in held:
                    summary.append(dict(seen, held=agent, until=iso(until)))
                if not agents:
                    if not held:
                        summary.append(dict(seen, skipped='no harness matched the current labels'))
                    continue
            rows.append(dict(item=number, mode=mode, agent=args.agent or ''))
            summary.append(dict(seen, planned=True, agents=agents))
        except (HostedError, DispatchError) as exc:
            summary.append(dict(item=number, mode=mode, error=str(exc)))
    return dict(matrix={'include': rows}, summary=summary)


def superseded_notes(fullsend_dir, selected, labels, written, item_events, now):
    """SDLC-HOST-11: a refresh run starts an agent for a phase label it did not write."""
    triggers, notes = harness_trigger_labels(fullsend_dir), []
    for entry in selected:
        # The phase label that made the agent due is its most recently applied trigger label.
        due = [(label in written, last_applied(item_events, label) or 0, label)
               for label in triggers.get(entry['agent'], set()) & set(labels)]
        if not due:
            continue
        mine, at, label = max(due)
        if mine:
            continue  # this run's own code-state write made the agent due
        age = f'{max(0, int(now - at))}s' if at else 'an unknown time'
        notes.append(f'{SUPERSEDED}: {label} applied {age} ago ({entry["agent"]})')
    return notes


def cmd_select(args, forge):
    """SDLC-HOST-03/04: choose every agent that the item's live labels require."""
    now = time.time()
    item = forge.current(args.item)
    item_events = forge.events(args.item)
    result = dict(trigger=args.mode, route='', labels=LocalGitHub.labels(item), agents=[], reason='', notes=[])
    reason = gate(forge, item, item_events)
    if reason:
        return dict(result, reason=f'skipped: {reason}')
    labels = set(LocalGitHub.labels(item))
    event_label = args.event_label if args.event_label is not None else event_label_of(args.event_path)
    mode = route_mode(args.mode, labels, event_label)
    written, converged = set(), False
    if mode in ('refresh', 'state') and CODE_LABELS & labels:
        pr, why = code_stage_pr(forge, item, forge.pages('pulls', state='all'))
        if pr is None:
            return dict(result, reason=f'skipped: {why}')
        state = forge.code_state(item, pr, inspect=args.dry_run)
        converged = bool(state and state.get('changed'))
        item = forge.current(args.item)
        if converged:
            # Route the converged labels in this run: GitHub can replace the
            # pending run that the hook's label event started (SDLC-HOST-04).
            item_events = forge.events(args.item)
            written = set(LocalGitHub.labels(item)) - labels
    result['labels'] = LocalGitHub.labels(item)
    roles = harness_roles(args.fullsend_dir)
    item_comments = forge.comments(args.item)
    held_reasons = []
    if args.agent:
        if args.agent not in roles or args.agent in LIFECYCLE_AGENTS:
            raise HostedError(f'{args.agent} is not a registered phase harness')
        result['route'], agents = 'forced', [args.agent]
    else:
        if mode == 'event':
            result['route'] = 'native'
            native = dispatch_native(args.fullsend_dir)
            agents, held = apply_backoff(forge, item, item_events, args.bot_login, now, native, item_comments)
        else:
            result['route'] = 'state'
            agents, held = state_agents(forge, item, item_events, args.bot_login, now, item_comments)
        held_reasons += [f'{agent}: failure backoff until {iso(until)}' for agent, until in held]
    # SDLC-HOST-13: an in-flight attempt of the same agent holds it. The run
    # step re-checks and records the claim immediately before the agent starts.
    timeouts = harness_timeouts(args.fullsend_dir)
    free = []
    for agent in agents:
        claim = holding_claim(item_comments, item, agent, args.bot_login,
                              timeouts.get(agent, DEFAULT_TIMEOUT_MINUTES), now)
        if claim:
            held_reasons.append(f'{agent}: attempt claimed by {claim.get("run") or "another run"}')
        else:
            free.append(agent)
    # The harnesses read PR_NUMBER/PR_URL (review and implementation phases).
    # Resolve them with the local dispatcher's own rule (GitHub.phase_job), so a
    # hosted run gets the same single linked open PR, or skips an ambiguous item.
    selected, skipped = [], []
    for agent in free:
        try:
            job = forge.phase_job(forge.scope, agent, item, include_review_request=False)
        except DispatchError as exc:
            skipped.append(f'{agent}: {exc}')
            continue
        selected.append(dict(agent=agent, role=roles.get(agent, ''),
                             pr_number=job.get('pr_number', ''), pr_url=job.get('pr_url', '')))
    reasons = held_reasons + skipped
    if not reasons and not selected:
        reasons = ['no harness matched the current labels']
    if converged:
        reasons.insert(0, 'code state converged; routed the new labels in this run')
    # A dry run starts no agent, so it reports no superseded-trigger dispatch.
    if args.mode == 'refresh' and not args.dry_run:
        result['notes'] = superseded_notes(
            args.fullsend_dir, selected, result['labels'], written, item_events, now)
        for note in result['notes']:
            log(note)
    return dict(result, agents=selected, reason='; '.join(reasons))


def cmd_gate(args, forge):
    reason = gate(forge, forge.current(args.item))
    return dict(authorized=reason is None, reason=reason or '')


def cmd_claim(args, forge):
    """SDLC-HOST-13: claim an attempt immediately before the agent starts."""
    item = forge.current(args.item)
    timeout = harness_timeouts(args.fullsend_dir).get(args.agent, DEFAULT_TIMEOUT_MINUTES)
    now = time.time()
    held = holding_claim(forge.comments(args.item), item, args.agent, args.bot_login, timeout, now)
    if held:
        return dict(claimed=False, run=held.get('run') or '',
                    reason=f'attempt claimed by {held.get("run") or "another run"}')
    claim = dict(agent=args.agent, phase=phase_labels(item), run=args.run_url,
                 started=iso(now), outcome=None)
    if args.dry_run:
        return dict(claimed=True, recorded=False, comment_id='')
    created = forge.api(f'repos/{forge.repo}/issues/{args.item}/comments', 'POST', {'body': claim_body(claim)})
    comment_id = (created or {}).get('id')
    if not comment_id:
        raise HostedError(f'recording the {args.agent} attempt claim returned no comment id')
    return dict(claimed=True, recorded=True, comment_id=comment_id)


def cmd_release(args, forge):
    """SDLC-HOST-13: record the attempt's outcome against its claim."""
    comment = forge.api(f'repos/{forge.repo}/issues/comments/{args.comment_id}') or {}
    login = (comment.get('user') or {}).get('login')
    match = CLAIM_RE.search(comment.get('body') or '')
    if not match or (args.bot_login and login != args.bot_login):
        raise HostedError(f'comment {args.comment_id} is not an attempt claim by {args.bot_login or "DISPATCH"}')
    claim = dict(json.loads(match.group(1)), outcome=args.outcome)
    if args.dry_run:
        return dict(released=False)
    forge.api(f'repos/{forge.repo}/issues/comments/{args.comment_id}', 'PATCH', {'body': claim_body(claim)})
    return dict(released=True, agent=claim.get('agent'), outcome=args.outcome)


def cmd_record_failure(args, forge):
    item = forge.current(args.item)
    phase = sorted(label for label in LocalGitHub.labels(item) if is_phase_label(label))
    marker = json.dumps(dict(agent=args.agent, outcome=args.outcome, run=args.run_url, phase=phase),
                        separators=(',', ':'))
    body = (f'<!-- {MARKER} {marker} -->\n'
            f'Hosted Fullsend run of `{args.agent}` ended with `{args.outcome}`: {args.run_url}')
    if args.dry_run:
        return dict(recorded=False, blocked=False)
    forge.api(f'repos/{forge.repo}/issues/{args.item}/comments', 'POST', {'body': body})
    found = failures(forge.comments(args.item), forge.events(args.item), args.agent, args.bot_login)
    blocked = len(found) >= args.max_failures
    if blocked:
        runs = [MARKER_RE.search(c['body']) for c in forge.comments(args.item)
                if (c.get('body') or '').find(MARKER) >= 0]
        links = [json.loads(m.group(1)).get('run') for m in runs if m]
        links = [link for link in links if link][-len(found):]
        forge.api(f'repos/{forge.repo}/issues/{args.item}/labels', 'POST', {'labels[]': BLOCKED})
        forge.api(f'repos/{forge.repo}/issues/{args.item}/comments', 'POST', {'body': (
            f'Hosted Fullsend blocked this item: `{args.agent}` failed {len(found)} consecutive times '
            f'without a phase transition.\n\n' + '\n'.join(f'- {link}' for link in links) +
            f'\n\nRemove `{BLOCKED}` after fixing the cause to resume.')})
    return dict(recorded=True, failures=len(found), blocked=blocked)


# --- GitHub App installation tokens (SDLC-HOST-07) ---------------------------

def b64url(data):
    return base64.urlsafe_b64encode(data).rstrip(b'=').decode()


def app_jwt(client_id, key_file):
    now = int(time.time())
    header = b64url(json.dumps({'alg': 'RS256', 'typ': 'JWT'}).encode())
    claims = b64url(json.dumps({'iat': now - 60, 'exp': now + 540, 'iss': client_id}).encode())
    signing_input = f'{header}.{claims}'.encode()
    signed = subprocess.run(['openssl', 'dgst', '-sha256', '-sign', key_file], input=signing_input,
                            capture_output=True, timeout=30)
    if signed.returncode:
        raise HostedError('signing the GitHub App JWT failed; check the App private key')
    return f'{header}.{claims}.{b64url(signed.stdout)}'


def github_request(method, path, bearer, body=None):
    request = Request(f'https://api.github.com{path}', method=method,
                      data=json.dumps(body).encode() if body is not None else None,
                      headers={'Authorization': f'Bearer {bearer}', 'Accept': 'application/vnd.github+json',
                               'X-GitHub-Api-Version': '2022-11-28', 'User-Agent': 'hypershell-hosted-dispatch'})
    try:
        with urlopen(request, timeout=30) as response:
            return json.loads(response.read() or b'null')
    except HTTPError as exc:
        raise HostedError(f'GitHub {method} {path} failed: HTTP {exc.code}') from None


def role_credentials(role):
    upper = role.upper()
    client_id = os.environ.get(f'FULLSEND_{upper}_APP_CLIENT_ID', '').strip()
    key_file = os.environ.get(f'FULLSEND_{upper}_APP_KEY_FILE', '').strip()
    if not client_id or not key_file or not Path(key_file).is_file() or not Path(key_file).stat().st_size:
        raise HostedError(f'{role} App credentials are not staged (FULLSEND_{upper}_APP_CLIENT_ID / FULLSEND_{upper}_APP_KEY_FILE from the AWS secret)')
    return client_id, key_file


def mint(role, repo):
    client_id, key_file = role_credentials(role)
    jwt = app_jwt(client_id, key_file)
    installation = github_request('GET', f'/repos/{repo}/installation', jwt)
    token = github_request('POST', f'/app/installations/{installation["id"]}/access_tokens', jwt,
                           {'repositories': [repo.split('/', 1)[1]]})
    login = f'{installation["app_slug"]}[bot]'
    return token['token'], token['expires_at'], login


def write_atomic(path, value, mode):
    """Replace a file in one step, so a concurrent reader never sees it partly written."""
    path = Path(path)
    fd, tmp = tempfile.mkstemp(dir=path.parent, prefix='.tok-')
    with os.fdopen(fd, 'w') as handle:
        handle.write(value)
    os.chmod(tmp, mode)
    os.replace(tmp, path)


def write_secret(path, value):
    write_atomic(path, value, 0o600)


def cmd_app_token(args, _forge):
    token, expires, login = mint(args.role, args.repo)
    write_secret(args.out, token)
    if os.environ.get('GITHUB_ACTIONS') == 'true':
        print(f'::add-mask::{token}', flush=True)
    return dict(role=args.role, expires_at=expires, login=login)


def update_gateway_providers(gateway, token):
    listing = subprocess.run(['openshell', '-g', gateway, 'provider', 'list', '-o', 'json'],
                             text=True, capture_output=True, timeout=60)
    if listing.returncode:
        log(f'token refresh: cannot list providers on {gateway}')
        return
    try:
        data = json.loads(listing.stdout or '[]')
    except ValueError:
        log('token refresh: provider list returned invalid JSON')
        return
    entries = data.get('providers', data.get('items', [])) if isinstance(data, dict) else data
    for entry in entries or []:
        name = entry.get('name', '') if isinstance(entry, dict) else str(entry)
        if not name.startswith('github'):
            continue
        result = subprocess.run(['openshell', '-g', gateway, 'provider', 'update', name,
                                 '--credential', 'GH_TOKEN', '--wait'],
                                env=dict(os.environ, GH_TOKEN=token), capture_output=True, timeout=120)
        log(f'token refresh: provider {name} {"updated" if result.returncode == 0 else "update FAILED"}')


def cmd_refresh_token(args, _forge):
    while True:
        time.sleep(args.interval)
        try:
            token, expires, _ = mint(args.role, args.repo)
        except HostedError as exc:
            log(f'token refresh for {args.role} failed: {exc}; retrying in 60s')
            args.interval = 60
            continue
        write_secret(args.file, token)
        if args.gateway:
            update_gateway_providers(args.gateway, token)
        log(f'token refresh: {args.role} token renewed (expires {expires})')
        args.interval = args.refresh_seconds


# --- Gateway login with a broker gateway token (SDLC-HOST-08) -----------------

EXCHANGE_SCRIPT = Path(__file__).with_name('ci-broker-exchange.sh')


def gateway_endpoint(route_address):
    """Return the OpenShell CLI endpoint of a gateway route address."""
    endpoint = (route_address or '').strip()
    if endpoint.startswith('grpcs://'):
        return 'https://' + endpoint[len('grpcs://'):]
    if endpoint.startswith('grpc://'):
        return 'http://' + endpoint[len('grpc://'):]
    return endpoint


def gateway_connection(record):
    """Return (gateway ID, CLI endpoint, OIDC config) of a gateway API record.

    Raises HostedError while the gateway has no route address or OIDC client yet,
    so a caller can wait for it.
    """
    if not isinstance(record, dict) or not record.get('id'):
        raise HostedError('gateway record has no id')
    oidc = record.get('oidc') or {}
    if isinstance(oidc, str):
        try:
            oidc = json.loads(oidc)
        except ValueError:
            raise HostedError('gateway oidc is not valid JSON') from None
    endpoint = gateway_endpoint(record.get('route_address'))
    missing = [key for key in ('issuer', 'client_id', 'audience') if not (isinstance(oidc, dict) and oidc.get(key))]
    if not endpoint:
        missing.insert(0, 'route_address')
    if missing:
        raise HostedError(f'gateway not ready (phase {record.get("phase") or "-"}, status {record.get("status") or "-"}): '
                          f'no {", ".join(missing)}')
    return record['id'], endpoint, oidc


# A renewal must finish while the current token is still valid: it starts
# GATEWAY_RENEW_SECONDS after the last one and the token lives at most 180
# seconds, so a renewal gets two quick attempts and a hard time limit, and the
# renewal loop tries again soon after a failure.
GATEWAY_RENEW_SECONDS = 120
GATEWAY_RENEW_RETRY_SECONDS = 15
RENEWAL_EXCHANGE = dict(attempts=2, delay=2, timeout=45)


def broker_gateway_token(gateway_id, attempts=None, delay=None, timeout=600):
    """Get a gateway token for the hosted account from the CI token broker.

    Runs ci-broker-exchange.sh with the gateway ID as audience and the hosted
    PlatformServiceAccount (PLAT-PSA-25). It mints a new GitHub OIDC token for
    every attempt and masks both tokens in the Actions log. attempts and delay
    override the script's retry budget; timeout bounds the whole request.
    """
    with tempfile.TemporaryDirectory(prefix='gw-token-') as directory:
        out = Path(directory, 'token')
        env = dict(os.environ, BROKER_AUDIENCE=gateway_id,
                   CI_PROVIDER=os.environ.get('FULLSEND_CI_PROVIDER') or 'github-actions',
                   BROKER_SERVICE_ACCOUNT=os.environ.get('FULLSEND_SERVICE_ACCOUNT') or 'fullsend-hosted')
        if attempts is not None:
            env['FULLSEND_EXCHANGE_ATTEMPTS'] = str(attempts)
        if delay is not None:
            env['FULLSEND_EXCHANGE_DELAY'] = str(delay)
        try:
            result = subprocess.run(['bash', str(EXCHANGE_SCRIPT), str(out)], env=env, timeout=timeout)
        except subprocess.TimeoutExpired:
            raise HostedError(f'CI token broker gateway token request timed out after {timeout}s') from None
        if result.returncode == 3:
            raise BrokerRefused('the CI token broker refused the gateway token (HTTP 403): the PlatformServiceAccount '
                                f'{env["BROKER_SERVICE_ACCOUNT"]} is disabled or does not trust this run')
        if result.returncode:
            raise HostedError(f'CI token broker gateway token request failed (exit {result.returncode})')
        access = out.read_text().strip() if out.is_file() else ''
    if not access:
        raise HostedError('CI token broker returned no gateway token')
    return access


def gateway_login(gateway, record, token_fn=broker_gateway_token):
    """Get a broker gateway token and write the OpenShell CLI config.

    The CLI reads the token file on every call, so rewriting it keeps a long run
    authenticated after a short-lived broker token expires.
    """
    gateway_id, endpoint, oidc = gateway_connection(record)
    access = token_fn(gateway_id)
    if os.environ.get('GITHUB_ACTIONS') == 'true':
        print(f'::add-mask::{access}', flush=True)
    directory = Path.home()/'.config/openshell/gateways'/gateway
    directory.mkdir(parents=True, exist_ok=True)
    metadata = dict(name=gateway, gateway_endpoint=endpoint, is_remote=True, gateway_port=0,
                    auth_mode='oidc', oidc_issuer=oidc['issuer'], oidc_client_id=oidc['client_id'],
                    oidc_audience=oidc['audience'])
    # Atomic writes: a renewal loop rewrites these while openshell reads them.
    write_atomic(directory/'metadata.json', json.dumps(metadata), 0o644)
    write_secret(directory/'oidc_token.json', json.dumps(dict(
        access_token=access, issuer=oidc['issuer'], client_id=oidc['client_id'])))
    write_atomic(directory.parent.parent/'active_gateway', gateway, 0o644)
    return gateway_id


def read_gateway_record(path):
    try:
        return json.loads(Path(path).read_text())
    except (OSError, ValueError) as exc:
        raise HostedError(f'cannot read the gateway record {path}: {exc.__class__.__name__}') from None


def renewal_token(gateway_id):
    return broker_gateway_token(gateway_id, **RENEWAL_EXCHANGE)


def cmd_gateway_login(args, _forge, sleep=time.sleep, login=gateway_login):
    record = read_gateway_record(args.gateway_file)
    if not args.loop:
        return dict(gateway=args.gateway, gateway_id=login(args.gateway, record))
    # Renewal mode runs in the background after a plain gateway-login, which
    # reports a refusal or an outage at once. A broker token lives at most 180
    # seconds and has no refresh token, so renew it every --loop seconds, and
    # sooner after a failed renewal. A failure never ends the loop: the next
    # renewal may succeed, and nothing would restart a loop that exited.
    wait = args.loop
    while True:
        sleep(wait)
        try:
            login(args.gateway, record, token_fn=renewal_token)
            wait = args.loop
        except HostedError as exc:
            log(f'gateway token renewal failed: {exc}; retrying in {GATEWAY_RENEW_RETRY_SECONDS}s')
            wait = GATEWAY_RENEW_RETRY_SECONDS


def parse_args(argv=None):
    parser = argparse.ArgumentParser(description=__doc__.split('\n')[0])
    parser.add_argument('--repo', default=os.environ.get('GITHUB_REPOSITORY', 'openshift-online/hypershell'))
    parser.add_argument('--scope', default=os.environ.get('FULLSEND_SCOPE') or 'agent/scope/hyp0')
    parser.add_argument('--fullsend-dir', default='.fullsend')
    parser.add_argument('--bot-login', default=os.environ.get('FULLSEND_DISPATCH_LOGIN', ''),
                        help='login of the DISPATCH App; only its failure markers count')
    parser.add_argument('--dry-run', action='store_true',
                        default=os.environ.get('FULLSEND_DRY_RUN', '').lower() == 'true')
    sub = parser.add_subparsers(dest='command', required=True)
    plan = sub.add_parser('plan')
    plan.add_argument('--event-name', default=os.environ.get('GITHUB_EVENT_NAME', ''))
    plan.add_argument('--event-path', default=os.environ.get('GITHUB_EVENT_PATH', ''))
    plan.add_argument('--issue', default='')
    plan.add_argument('--agent', default='')
    select = sub.add_parser('select')
    select.add_argument('--item', type=int, required=True)
    select.add_argument('--mode', choices=('event', 'state', 'refresh'), required=True)
    select.add_argument('--agent', default='')
    select.add_argument('--event-label', default=None,
                        help='label of the issues.labeled event that started the run '
                             '(default: read from GITHUB_EVENT_PATH)')
    select.add_argument('--event-path', default=os.environ.get('GITHUB_EVENT_PATH', ''))
    gate_cmd = sub.add_parser('gate')
    gate_cmd.add_argument('--item', type=int, required=True)
    claim = sub.add_parser('claim')
    claim.add_argument('--item', type=int, required=True)
    claim.add_argument('--agent', required=True)
    claim.add_argument('--run-url', required=True)
    release = sub.add_parser('release')
    release.add_argument('--comment-id', required=True)
    release.add_argument('--outcome', required=True)
    failure = sub.add_parser('record-failure')
    failure.add_argument('--item', type=int, required=True)
    failure.add_argument('--agent', required=True)
    failure.add_argument('--outcome', default='failure')
    failure.add_argument('--run-url', required=True)
    failure.add_argument('--max-failures', type=int,
                         default=int(os.environ.get('FULLSEND_MAX_FAILURES') or 3))
    token = sub.add_parser('app-token')
    token.add_argument('--role', choices=ROLES, required=True)
    token.add_argument('--out', required=True)
    refresh = sub.add_parser('refresh-token')
    refresh.add_argument('--role', choices=ROLES, required=True)
    refresh.add_argument('--file', required=True)
    refresh.add_argument('--gateway', default='')
    refresh.add_argument('--refresh-seconds', type=int, default=2700)
    login = sub.add_parser('gateway-login')
    login.add_argument('--gateway', required=True, help='OpenShell CLI gateway name')
    login.add_argument('--gateway-file', required=True, help='the gateway record from `hsctl get gateway ID`')
    login.add_argument('--loop', type=int, default=0,
                       help='renew every N seconds, starting N seconds from now (run a plain gateway-login first)')
    args = parser.parse_args(argv)
    if args.command == 'refresh-token':
        args.interval = args.refresh_seconds
    return args


COMMANDS = {'plan': cmd_plan, 'select': cmd_select, 'gate': cmd_gate,
            'claim': cmd_claim, 'release': cmd_release, 'record-failure': cmd_record_failure, 'app-token': cmd_app_token,
            'refresh-token': cmd_refresh_token, 'gateway-login': cmd_gateway_login}


def main(argv=None):
    args = parse_args(argv)
    forge = Forge(args.repo, args.scope, args.fullsend_dir)
    try:
        result = COMMANDS[args.command](args, forge)
    except BrokerRefused as exc:
        log(f'error: {exc}')
        return 3
    except (HostedError, DispatchError) as exc:
        log(f'error: {exc}')
        return 1
    print(json.dumps(result))
    return 0


if __name__ == '__main__':
    sys.exit(main())

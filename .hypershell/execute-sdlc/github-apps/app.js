// Guided GitHub App setup page. Builds all markup with DOM APIs (no HTML injection).
'use strict';

const HEADERS = { 'X-Fullsend-Setup': '1', 'Content-Type': 'application/json' };

function el(tag, props = {}, ...children) {
  const node = document.createElement(tag);
  for (const [key, value] of Object.entries(props)) {
    if (key === 'class') node.className = value;
    else if (key.startsWith('on')) node.addEventListener(key.slice(2), value);
    else if (value !== undefined && value !== null && value !== false) node.setAttribute(key, value === true ? '' : value);
  }
  for (const child of children.flat()) {
    if (child !== null && child !== undefined && child !== false) node.append(child instanceof Node ? child : String(child));
  }
  return node;
}

async function api(path, body) {
  const response = await fetch(path, body === undefined
    ? { headers: HEADERS }
    : { method: 'POST', headers: HEADERS, body: JSON.stringify(body) });
  return response.json();
}

function mark(ok, yes, no) {
  return el('span', { class: ok ? 'ok' : 'muted' }, ok ? `✓ ${yes}` : `○ ${no}`);
}

function showBanner() {
  const params = new URLSearchParams(location.search);
  const banner = document.getElementById('banner');
  if (params.get('created')) {
    banner.append(el('strong', { class: 'ok' }, `Created the ${params.get('created')} App`),
      ' and stored its client ID (variable) and private key (secret). Next: install it on the repository.');
  } else if (params.get('error')) {
    let text = 'unknown error';
    try { text = atob(params.get('error').replace(/-/g, '+').replace(/_/g, '/')); } catch (_) { /* keep default */ }
    banner.append(el('strong', { class: 'bad' }, 'App creation did not complete: '), text);
  }
  if (params.size) history.replaceState(null, '', '/');
}

async function renderPreflight() {
  const box = document.getElementById('preflight');
  const { checks } = await api('/api/preflight');
  box.replaceChildren(el('table', {}, checks.map((c) =>
    el('tr', {}, el('td', { class: c.ok ? 'ok' : 'bad' }, c.ok ? '✓' : '✗'), el('td', {}, c.name), el('td', { class: 'muted' }, c.detail)))));
  box.classList.remove('muted');
}

function permissionsTable(permissions) {
  return el('table', {}, Object.entries(permissions).map(([name, level]) =>
    el('tr', {}, el('td', {}, el('code', {}, name)), el('td', { class: level === 'write' ? 'warn' : 'muted' }, level))));
}

async function create(role, name) {
  const start = await api('/api/start', { role: role.role, name });
  if (start.error) { alert(start.error); return; }
  // GitHub's manifest flow: POST the manifest to the org's new-App page.
  const form = el('form', { method: 'post', action: start.action },
    el('input', { type: 'hidden', name: 'manifest', value: start.manifest }));
  document.body.append(form);
  form.submit();
}

async function verify(role, output, button) {
  button.disabled = true;
  output.replaceChildren(el('span', { class: 'muted' }, 'Verifying...'));
  const result = await api('/api/verify', { role: role.role });
  button.disabled = false;
  if (result.ok) {
    output.replaceChildren(el('span', { class: 'ok' },
      `✓ Installed on the repository (installation ${result.installation_id}) with exactly the declared permissions; installation token minted and discarded.`));
  } else {
    output.replaceChildren(el('span', { class: 'bad' }, 'Not yet:'), el('ul', {}, (result.problems || []).map((p) => el('li', {}, p))));
  }
  refresh();
}

function roleCard(role, org, repository) {
  const app = role.app || {};
  const created = Boolean(app.slug);
  const stored = role.variable_matches && role.secret_set;
  const nameInput = el('input', { value: app.name || role.default_name, maxlength: '34', disabled: created });
  const verifyOut = el('div', { class: 'msg' });
  const verifyButton = el('button', { class: created ? 'primary' : '', disabled: !created, onclick: () => verify(role, verifyOut, verifyButton) }, 'Verify installation');
  const status = role.verified
    ? el('span', { class: 'badge ok' }, 'verified')
    : created ? el('span', { class: 'badge warn' }, 'created, not verified') : el('span', { class: 'badge muted' }, 'not created');
  const installUrl = created ? `https://github.com/apps/${app.slug}/installations/new` : null;
  return el('section', { class: 'role' },
    el('h2', {}, `${role.role}`, status),
    el('p', { class: 'muted' }, role.summary, role.harnesses.length ? ` Harnesses: ${role.harnesses.join(', ')}.` : ''),
    permissionsTable(role.permissions),
    el('ol', { class: 'steps' },
      el('li', {}, el('strong', {}, 'Create the App. '),
        created
          ? el('span', {}, mark(true, `created `), el('a', { href: `https://github.com/organizations/${org}/settings/apps/${app.slug}`, target: '_blank', rel: 'noopener' }, app.name), el('span', { class: 'muted' }, ` (client ID ${app.client_id})`))
          : el('span', {}, 'App name (must be unique on GitHub): ', nameInput, ' ',
            el('button', { class: 'primary', onclick: () => create(role, nameInput.value) }, `Create on GitHub →`),
            el('div', { class: 'muted' }, `Opens github.com/organizations/${org}/settings/apps/new prefilled (private, no webhook, permissions above). Review and click "Create GitHub App".`))),
      el('li', {}, el('strong', {}, 'Store credentials. '),
        mark(role.variable_matches, `variable ${role.variable}`, `variable ${role.variable}${role.variable_set ? ' (set, but not from this App)' : ''}`), ' ',
        mark(role.secret_set, `AWS secret ${role.secret}`, `AWS secret ${role.secret}`),
        el('div', { class: 'muted' }, created && !stored ? 'Incomplete: delete the App on GitHub and create it again from this page.' : 'Done automatically on return from GitHub: client ID as a repository variable, key in AWS Secrets Manager. The key is never displayed or saved to disk.')),
      el('li', {}, el('strong', {}, 'Install on the repository. '),
        created
          ? el('span', {}, el('a', { class: 'button', href: installUrl, target: '_blank', rel: 'noopener' }, `Install ${app.slug} →`),
            el('div', { class: 'muted' }, `Choose "${org}", then "Only select repositories" and pick ${repository.split('/')[1]}. Return here and verify.`))
          : el('span', { class: 'muted' }, 'After step 1.')),
      el('li', {}, el('strong', {}, 'Verify. '), verifyButton,
        role.key_in_memory || !created ? '' : el('span', { class: 'warn' }, ' (key not in memory: server restarted since creation)'),
        verifyOut)));
}

async function refresh() {
  const data = await api('/api/status');
  document.getElementById('repo').textContent = data.repository;
  const roles = document.getElementById('roles');
  roles.replaceChildren(...data.roles.map((r) => roleCard(r, data.org, data.repository)));
  if (data.settings_error) roles.prepend(el('section', { class: 'bad' }, data.settings_error));
  const done = data.roles.filter((r) => r.verified).length;
  document.getElementById('summary').replaceChildren(el('p', { class: done === data.roles.length ? 'ok' : 'muted' }, `${done} of ${data.roles.length} Apps verified.`));
}

showBanner();
renderPreflight();
refresh();

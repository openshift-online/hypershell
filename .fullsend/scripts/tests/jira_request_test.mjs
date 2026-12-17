// Verifies: SDLC-HOST-10
import { requestOptions, loadCredentials } from '../jira-request.mjs';
const ok = (c, m) => { if (!c) { console.error('FAIL', m); process.exit(1); } };
const base = 'https://api.atlassian.com/ex/jira/0123abcd-4567-89ef-0123-456789abcdef';
const sa = await loadCredentials({ JIRA_API_BASE_URL: base, JIRA_API_TOKEN: 'openshell:resolve:env:abc' });
ok(sa.mode === 'service-account' && sa.authorization === 'Bearer openshell:resolve:env:abc', 'service-account creds');
const r = requestOptions(sa, 'GET', '/rest/api/3/myself');
ok(r.url === base + '/rest/api/3/myself' && r.options.headers.Authorization.startsWith('Bearer '), 'service-account request');
let threw = false; try { requestOptions({ ...sa, api_base_url: 'https://evil.example.com' }, 'GET', '/rest/api/3/myself'); } catch { threw = true; }
ok(threw, 'rejects non-Atlassian base');
threw = false; try { requestOptions({ ...sa, authorization: 'Basic x' }, 'GET', '/rest/api/3/myself'); } catch { threw = true; }
ok(threw, 'rejects Basic in service-account mode');
const basic = await loadCredentials({ JIRA_EMAIL: 'a@b', JIRA_API_TOKEN: 't', JIRA_BASE_URL: 'https://redhat.atlassian.net' });
ok(basic.mode === 'api-token' && basic.authorization.startsWith('Basic '), 'legacy api-token mode unchanged');
console.log('jira-request modes: ok');

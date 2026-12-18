// Run only as a child of TestManagedServiceMatrix, using its private stdout pipe.
// The browser signs in interactively. No persisted browser state or tracing.
const { chromium } = require('@playwright/test');
const fs = require('node:fs');

async function main() {
  if (!fs.fstatSync(1).isFIFO() || !process.stdin.readable) throw Error();
  const hosts = JSON.parse(fs.readFileSync(0, 'utf8'));
  if (hosts.length !== 2 || hosts.some(h => !/^[a-z2-7]{16}\.apps\.hyp0(-spoke[012])?\.infra\.hypershell\.app$/.test(h))) throw Error();
  const browser = await chromium.launch({ headless: false, channel: 'chrome' });
  try {
    const context = await browser.newContext();
    const sessions = [];
    for (const host of hosts) {
      const origin = 'https://' + host;
      const page = await context.newPage();
      const url = origin + '/signin';
      const response = page.waitForResponse(r => r.url() === url && r.status() === 200, { timeout: 100000 });
      await page.goto(url, { waitUntil: 'commit' });
      const report = await (await response).json();
      if (!report.identity || report.authorization !== 'none' || report.spoof) throw Error();
      const cookies = (await context.cookies(origin)).filter(c => c.name.startsWith('__Host-hs-') && !c.name.includes('csrf'));
      if (!cookies.length || cookies.some(c => c.domain !== host || !c.secure || !c.httpOnly ||
          c.path !== '/' || !['Lax', 'None'].includes(c.sameSite))) throw Error();
      sessions.push({ host, session: cookies.map(c => c.name + '=' + c.value).join('; ') });
      await page.close();
    }
    process.stdout.write(JSON.stringify(sessions));
  } finally {
    await browser.close();
  }
}

main().catch(() => { process.exitCode = 1; });

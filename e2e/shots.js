// Screenshots für docs/screenshots: frische Seed-DB, 1280x800 @2x.
const { chromium } = require('playwright');

(async () => {
  const browser = await chromium.launch({
    executablePath: process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE || '/tmp/chromroot/usr/lib/chromium/chrome',
    args: ['--no-sandbox', '--disable-gpu'],
  });
  const ctx = await browser.newContext({ viewport: { width: 1280, height: 800 }, deviceScaleFactor: 2 });
  const page = await ctx.newPage();
  const base = 'http://127.0.0.1:8125';
  const out = (p) => '../docs/screenshots/' + p;

  // Dashboard DE
  await page.goto(base + '/', { waitUntil: 'domcontentloaded' });
  await page.locator('[data-testid^="project-card-"]').first().waitFor();
  await page.screenshot({ path: out('dashboard.png') });
  console.log('dashboard.png ok');

  // Dashboard EN (Switch POSTet + reloadt)
  await page.selectOption('#lang-switch', 'en');
  await page.waitForLoadState('domcontentloaded');
  await page.screenshot({ path: out('dashboard-en.png') });
  console.log('dashboard-en.png ok');
  await page.selectOption('#lang-switch', 'de');
  await page.waitForLoadState('domcontentloaded');

  // Board: erstes Projekt
  await page.locator('[data-testid^="project-card-"]').first().click();
  await page.locator('[data-testid="board"]').waitFor();
  await page.waitForLoadState('domcontentloaded');
  await page.screenshot({ path: out('board.png') });
  console.log('board.png ok');

  // Task-Modal: erste Karte (Edit-Button aussperren)
  const card = page.locator('[data-testid^="task-edit-"]').first();
  await card.click();
  await page.locator('[data-testid="task-dialog"]').waitFor({ state: 'visible' });
  await page.screenshot({ path: out('task-modal.png') });
  console.log('task-modal.png ok');

  // Projekteinstellungen
  const m = page.url().match(/\/projects\/(\d+)/);
  await page.goto(`${base}/projects/${m[1]}/settings`, { waitUntil: 'domcontentloaded' });
  await page.screenshot({ path: out('settings.png') });
  console.log('settings.png ok');

  await browser.close();
})().catch((e) => { console.error(e); process.exit(1); });

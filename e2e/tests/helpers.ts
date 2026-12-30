import { test as base, expect, type Page, type ConsoleMessage } from '@playwright/test';

// Fixture: jeder Test schlägt bei Konsolenfehlern oder unerwarteten 5xx fehl.
export const test = base.extend<{ cleanPage: Page }>({
  cleanPage: async ({ page }, use) => {
    const errors: string[] = [];
    page.on('console', (msg: ConsoleMessage) => {
      if (msg.type() === 'error') errors.push(msg.text());
    });
    page.on('pageerror', (err) => errors.push(String(err)));
    page.on('response', (res) => {
      if (res.status() >= 500) errors.push(`5xx: ${res.request().method()} ${res.url()} -> ${res.status()}`);
    });
    await use(page);
    // Expected 4xx in Negativtests sind erlaubt, 5xx und Konsolenfehler nicht.
    if (errors.length > 0) {
      throw new Error('Konsolen-/Serverfehler:\n' + errors.join('\n'));
    }
  },
});

export { expect };

// Projekt über die UI anlegen und zum Board navigieren.
export async function createProject(page: Page, name: string) {
  await page.goto('/');
  await page.getByTestId('new-project-open').click();
  await page.getByTestId('project-name').fill(name);
  await page.getByTestId('project-description').fill('E2E: ' + name);
  await page.getByTestId('project-create').click();
  await expect(page.locator('[data-testid^="project-card-"]').first()).toBeVisible();
  // zum Board des neuen Projekts (letztes Projekt)
  const card = page.locator('[data-testid^="project-card-"]').last();
  await card.locator('a[href^="/projects/"]').first().click();
  await expect(page.getByTestId('board')).toBeVisible();
}

export function projectIdFromUrl(page: Page): string {
  const m = page.url().match(/\/projects\/(\d+)/);
  if (!m) throw new Error('keine Projekt-ID in URL: ' + page.url());
  return m[1];
}

// Drag & Drop mit page.mouse in mehreren Schritten (SortableJS-Fallback-Modus).
export async function dragCard(page: Page, cardTestId: string, targetLaneListTestId: string, dropY = 30) {
  const card = page.getByTestId(cardTestId);
  const target = page.getByTestId(targetLaneListTestId);
  const cardBox = await card.boundingBox();
  const targetBox = await target.boundingBox();
  if (!cardBox || !targetBox) throw new Error('boundingBox fehlt');
  const startX = cardBox.x + cardBox.width / 2;
  const startY = cardBox.y + Math.min(20, cardBox.height / 2);
  const endX = targetBox.x + targetBox.width / 2;
  const endY = targetBox.y + dropY;

  await page.mouse.move(startX, startY);
  await page.mouse.down();
  // mehrere Zwischenschritte, damit SortableJS den Drag startet
  await page.mouse.move(startX + 15, startY + 10, { steps: 5 });
  await page.mouse.move(endX, endY, { steps: 15 });
  const respPromise = page.waitForResponse((r) => r.url().includes('/move'), { timeout: 10_000 });
  await page.mouse.up();
  const resp = await respPromise;
  if (!resp.ok()) throw new Error('move fehlgeschlagen: ' + resp.status());
  return resp;
}
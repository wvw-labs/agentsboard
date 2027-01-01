import { test, expect, createProject, projectIdFromUrl } from './helpers';

// Klick mit Retry: Hx-Refresh-Renders verschlucken gelegentlich Klicks.
async function clickUntil(page: import('@playwright/test').Page, testid: string, check: () => Promise<boolean>, attempts = 4) {
  for (let i = 0; i < attempts; i++) {
    await page.getByTestId(testid).click();
    for (let j = 0; j < 20; j++) {
      if (await check()) return true;
      await page.waitForTimeout(150);
    }
  }
  return false;
}

test('Projekt anlegen und Defaults sehen', async ({ cleanPage: page }) => {
  await page.goto('/');
  await page.getByTestId('new-project-open').click();
  await page.getByTestId('project-name').fill('Defaults Checker');
  await page.getByTestId('project-create').click();
  await expect(page.locator('[data-testid^="project-card-"]').first()).toBeVisible();

  const card = page.locator('[data-testid^="project-card-"]').last();
  await card.click();
  await expect(page.getByTestId('board')).toBeVisible();

  // Lanes-Defaults: Backlog + 4 Workflow-Lanes
  for (const name of ['Backlog', 'Offen', 'In Arbeit', 'Review', 'Abgeschlossen']) {
    await expect(page.locator('.lane', { has: page.getByRole('heading', { name: new RegExp('^' + name) }) }).first()).toBeVisible();
  }
  // Einstellungen: keine Lane-Sektion mehr (Lanes sind fix)
  await page.getByTestId('open-settings').click();
  await expect(page.getByTestId('settings-lanes')).toHaveCount(0);
  await expect(page.locator('[data-testid="settings-labels"] li')).toHaveCount(4);
  await expect(page.locator('[data-testid="settings-modules"] li')).toHaveCount(3);
  await expect(page.locator('[data-testid="settings-priorities"] li')).toHaveCount(5);
});

test('Task erstellen, bearbeiten, löschen', async ({ cleanPage: page }) => {
  await createProject(page, 'Task Crud');
  const pid = projectIdFromUrl(page);

  // Task in Backlog anlegen
  await page.getByTestId('lane-add-1').or(page.locator('[data-testid^="lane-add-"]').first()).first().click();
  await expect(page.getByTestId('task-dialog')).toBeVisible();
  await page.getByTestId('task-description').fill('Erster E2E-Task');
  await page.getByTestId('task-owner').selectOption('alice');
  await page.getByTestId('task-save').click();
  await expect(page.locator('.card', { hasText: 'Erster E2E-Task' })).toBeVisible();

  // Key sichtbar (PROJ-n Format)
  await expect(page.locator('.card', { hasText: 'Erster E2E-Task' }).locator('.card-key')).toHaveText(/^.+-1$/);

  // Bearbeiten
  await page.locator('.card', { hasText: 'Erster E2E-Task' }).getByTestId(/task-edit-/).click();
  await expect(page.getByTestId('task-dialog')).toBeVisible();
  await page.getByTestId('task-description').fill('Erster E2E-Task bearbeitet');
  await page.getByTestId('task-save').click();
  await expect(page.locator('.card', { hasText: 'Erster E2E-Task bearbeitet' })).toBeVisible();

  // Löschen (hx-confirm => Browser-Dialog bestätigen)
  await page.locator('.card', { hasText: 'Erster E2E-Task bearbeitet' }).getByTestId(/task-edit-/).click();
  page.once('dialog', (d) => d.accept());
  await page.getByTestId('task-delete').click();
  await expect(page.locator('.card', { hasText: 'Erster E2E-Task bearbeitet' })).toHaveCount(0);
  void pid;
});

test('255-Zeichen-Grenze mit Zeichenzähler', async ({ cleanPage: page }) => {
  await createProject(page, 'Limit Test');

  await page.locator('[data-testid^="lane-add-"]').first().click();
  await expect(page.getByTestId('task-dialog')).toBeVisible();
  const desc = page.getByTestId('task-description');
  const counter = page.getByTestId('char-count');

  const text255 = 'ü'.repeat(255); // Umlaute: Runes != Bytes
  await desc.fill(text255);
  await expect(counter).toHaveText('255');
  await page.getByTestId('task-save').click();
  await expect(page.locator('.card-desc', { hasText: text255 })).toBeVisible();

  // 1025 Zeichen: Fehler im Modal, Eingabe bleibt erhalten (Limit 1024)
  await page.locator('[data-testid^="lane-add-"]').first().click();
  await page.getByTestId('task-description').fill('x'.repeat(1025));
  await expect(counter).toHaveText('1025');
  await page.getByTestId('task-save').click();
  await expect(page.getByTestId('task-form-error')).toBeVisible();
  await expect(page.getByTestId('task-description')).toHaveValue('x'.repeat(1025));

  // Emoji-Zählung: Codepoints
  await page.getByTestId('task-description').fill('😀'.repeat(255));
  await expect(counter).toHaveText('255');
  await page.getByTestId('task-save').click();
  await expect(page.locator('.card-desc', { hasText: '😀'.repeat(10) }).first()).toBeVisible();
});

test('Drag & Drop zwischen und innerhalb von Lanes, Reload-Check', async ({ cleanPage: page }) => {
  await createProject(page, 'Drag Drop');

  // zwei Tasks in Backlog (Lane 1)
  for (const text of ['Task A', 'Task B']) {
    await page.locator('[data-testid^="lane-add-"]').first().click();
    await page.getByTestId('task-description').fill(text);
    await page.getByTestId('task-save').click();
    await expect(page.locator('.card', { hasText: text })).toBeVisible();
  }

  // Lane-IDs aus DOM lesen
  const laneIds = await page.locator('.lane').evaluateAll((els) =>
    els.map((e) => (e as HTMLElement).dataset.laneId!)
  );
  const [backlog, offen] = laneIds;

  // Task A von Backlog nach Offen
  const cardA = page.locator('[data-testid^="task-"]', { hasText: 'Task A' });
  const idA = await cardA.getAttribute('data-task-id');
  await (await import('./helpers')).dragCard(page, `task-${idA}`, `lane-list-${offen}`);
  await expect(page.locator(`[data-lane-id="${offen}"] [data-task-id="${idA}"]`)).toBeVisible();

  // Reload: Position persistiert
  await page.reload();
  await expect(page.locator(`[data-lane-id="${offen}"] [data-task-id="${idA}"]`)).toBeVisible();

  // Task B innerhalb von Backlog nach A... A ist weg; stattdessen Task C anlegen und innerhalb der Lane sortieren
  await page.locator(`[data-lane-id="${backlog}"] [data-testid^="lane-add-"]`).click();
  await page.getByTestId('task-description').fill('Task C');
  await page.getByTestId('task-save').click();
  await expect(page.locator('.card', { hasText: 'Task C' })).toBeVisible();

  await page.locator(`[data-lane-id="${backlog}"] [data-testid^="lane-add-"]`).click();
  await page.getByTestId('task-description').fill('Task D');
  await page.getByTestId('task-save').click();
  await expect(page.locator('.card', { hasText: 'Task D' })).toBeVisible();

  // C und D in Backlog sind die einzigen -> D auf C oben ziehen (Innen-Sortierung)
  const cardC = page.locator(`[data-lane-id="${backlog}"] [data-task-id]`, { hasText: 'Task C' });
  const cardD = page.locator(`[data-lane-id="${backlog}"] [data-task-id]`, { hasText: 'Task D' });
  const idC = await cardC.getAttribute('data-task-id');
  const idD = await cardD.getAttribute('data-task-id');

  const cBox = await cardC.boundingBox();
  const dBox = await cardD.boundingBox();
  if (!cBox || !dBox) throw new Error('boxen fehlen');
  await page.mouse.move(dBox.x + dBox.width / 2, dBox.y + 15);
  await page.mouse.down();
  await page.mouse.move(cBox.x + cBox.width / 2 + 5, cBox.y + 5, { steps: 15 });
  const respP = page.waitForResponse((r) => r.url().includes('/move'));
  await page.mouse.up();
  await respP;

  await page.reload();
  const order = await page.locator(`[data-lane-id="${backlog}"] [data-task-id]`).evaluateAll((els) =>
    els.map((e) => (e as HTMLElement).dataset.taskId)
  );
  expect(order.indexOf(idD!)).toBeLessThan(order.indexOf(idC!));
});

test('Filter: jeder Filter einzeln', async ({ cleanPage: page }) => {
  await createProject(page, 'Filter Test');

  // Tasks mit Unterschieden anlegen
  async function addTask(text: string, owner: string, label: string, priority: string) {
    await page.locator('[data-testid^="lane-add-"]').first().click();
    await page.getByTestId('task-description').fill(text);
    if (owner) await page.getByTestId('task-owner').selectOption(owner);
    if (label) await page.getByTestId('task-label').selectOption({ label });
    if (priority) await page.getByTestId('task-priority').selectOption({ label: priority });
    await page.getByTestId('task-save').click();
    await expect(page.locator('.card', { hasText: text })).toBeVisible();
  }
  await addTask('Alpha Task', 'alice', 'bug', 'urgent');
  await addTask('Beta Task', 'bob', 'feature', 'low');

  // Owner-Filter
  await page.getByTestId('filter-owner').selectOption('alice');
  await page.waitForTimeout(400); // Live-Filter: change löst Reload aus
  await expect(page.locator('.card', { hasText: 'Alpha Task' })).toBeVisible();
  await expect(page.locator('.card', { hasText: 'Beta Task' })).toHaveCount(0);
  await expect(page).toHaveURL(/owner=alice/);

  // Label-Filter kombinieren
  await page.getByTestId('filter-owner').selectOption('bob');
  await page.getByTestId('filter-label').selectOption('feature');
  await page.waitForTimeout(400); // Live-Filter: change löst Reload aus
  await expect(page.locator('.card', { hasText: 'Beta Task' })).toBeVisible();
  await expect(page.locator('.card', { hasText: 'Alpha Task' })).toHaveCount(0);

  // Modul-Filter
  await page.getByTestId('filter-module').selectOption('frontend');
  await page.waitForTimeout(400); // Live-Filter: change löst Reload aus
  await expect(page.locator('.card')).toHaveCount(0); // keiner hat frontend

  // Priorität (alle Filter zurücksetzen)
  await page.getByTestId('filter-reset').click();
  await page.getByTestId('filter-priority').selectOption('urgent');
  await page.waitForTimeout(400); // Live-Filter: change löst Reload aus
  await expect(page.locator('.card', { hasText: 'Alpha Task' })).toBeVisible();

  // Text
  await page.getByTestId('filter-reset').click();
  await page.getByTestId('filter-text').fill('Beta');
  await page.waitForTimeout(400); // Live-Filter: change löst Reload aus
  await expect(page.locator('.card', { hasText: 'Beta Task' })).toBeVisible();
  await expect(page.locator('.card', { hasText: 'Alpha Task' })).toHaveCount(0);

  // Zurücksetzen
  await page.getByTestId('filter-reset').click();
  await expect(page.locator('.card', { hasText: 'Alpha Task' })).toBeVisible();
  await expect(page.locator('.card', { hasText: 'Beta Task' })).toBeVisible();
});

test('Einstellungen: alles bearbeiten', async ({ cleanPage: page }) => {
  await createProject(page, 'Settings E2E');

  await page.getByTestId('open-settings').click();

  // Projekt umbenennen
  await page.getByTestId('settings-project-name').fill('Settings E2E Umbenannt');
  await page.getByTestId('settings-project-save').click();
  await expect(page.getByRole('heading', { name: /Settings E2E Umbenannt/ })).toBeVisible();

  // Lane-Sektion gibt es in den Settings nicht mehr (Lanes sind fix)
  await expect(page.getByTestId('settings-lanes')).toHaveCount(0);

  // Label hinzufügen + umbenennen + löschen
  await page.getByTestId('label-new-name').fill('security');
  await page.getByTestId('label-add').click();
  await expect(page.locator('[data-testid="settings-labels"] li')).toHaveCount(5);
  await page.locator('[data-testid^="label-delete-"]').last().click();
  await expect(page.locator('[data-testid="settings-labels"] li')).toHaveCount(4);

  // Modul hinzufügen
  await page.getByTestId('module-new-name').fill('infra');
  await page.getByTestId('module-add').click();
  await expect(page.locator('[data-testid="settings-modules"] li')).toHaveCount(4);

  // Priorität hinzufügen
  await page.getByTestId('priority-new-name').fill('critical');
  await page.getByTestId('priority-add').click();
  await expect(page.locator('[data-testid="settings-priorities"] li')).toHaveCount(6);
});

test('Task per Modal-Select zwischen Lanes verschieben', async ({ cleanPage: page }) => {
  await createProject(page, 'Lane Wechsel');
  const pid = projectIdFromUrl(page);

  // Task deterministisch via MCP in den Backlog legen
  const mi = await fetch('http://127.0.0.1:8123/mcp', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', Accept: 'application/json, text/event-stream' },
    body: JSON.stringify({ jsonrpc: '2.0', id: 0, method: 'initialize', params: { protocolVersion: '2025-06-18', capabilities: {}, clientInfo: { name: 'e2e-lane', version: '1' } } }),
  });
  const msid = mi.headers.get('mcp-session-id');
  const mh = { 'Content-Type': 'application/json', Accept: 'application/json, text/event-stream', ...(msid ? { 'mcp-session-id': msid } : {}) };
  await fetch('http://127.0.0.1:8123/mcp', { method: 'POST', headers: mh, body: JSON.stringify({ jsonrpc: '2.0', id: 1, method: 'tools/call', params: { name: 'create_task', arguments: { project: pid, description: 'Wohin mit dem Task?', lane: 'Backlog' } } }) });

  await page.goto(`/projects/${pid}`);
  await expect(page.locator('.lane', { hasText: 'Backlog' }).locator('.card', { hasText: 'Wohin mit dem Task?' })).toBeVisible();

  // Modal öffnen, Lane-Select auf Offen, speichern
  await page.locator('.card', { hasText: 'Wohin mit dem Task?' }).locator('[data-testid^="task-edit-"]').click();
  await expect(page.getByTestId('task-dialog')).toBeVisible();
  await page.getByTestId('task-lane').selectOption({ label: 'Offen' });
  await page.getByTestId('task-save').click();

  // Task ist jetzt in Offen, Backlog leer
  await expect(page.locator('.lane', { hasText: 'Offen' }).locator('.card', { hasText: 'Wohin mit dem Task?' })).toBeVisible();
  await expect(page.locator('.lane', { hasText: 'Backlog' }).locator('.card', { hasText: 'Wohin mit dem Task?' })).toHaveCount(0);
});

test('Dashboard-Zahlen', async ({ cleanPage: page }) => {
  await createProject(page, 'Zahlen Projekt');
  const pid = projectIdFromUrl(page);
  const boardUrl = page.url();
  await page.goto('/');
  const projectKey = await page.locator('[data-testid^="project-card-"]').first().locator('.project-key').innerText();
  await page.goto(boardUrl);

  // 2 Tasks, einer erledigt (Abgeschlossen), einer in Offen; Backlog zählt nicht mit
  await page.locator('[data-testid^="lane-add-"]').nth(1).click(); // Lane 2 (Offen)
  await page.getByTestId('task-description').fill('Offener Task');
  await page.getByTestId('task-save').click();
  await expect(page.locator('.card', { hasText: 'Offener Task' })).toBeVisible();

  await page.locator('[data-testid^="lane-add-"]').nth(2).click(); // Lane 3 (In Arbeit)
  await page.getByTestId('task-description').fill('Erledigter Task');
  await page.getByTestId('task-save').click();
  await expect(page.locator('.card', { hasText: 'Erledigter Task' })).toBeVisible();
  // in Lane 4 verschieben über Drag wäre umständlich; direkt über Edit -> Lane-Wechsel nicht im UI.
  // Stattdessen: Task via MCP in erledigte Lane verschieben
  const mcpInit = await fetch('http://127.0.0.1:8123/mcp', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', Accept: 'application/json, text/event-stream' },
    body: JSON.stringify({
      jsonrpc: '2.0', id: 0, method: 'initialize',
      params: { protocolVersion: '2025-06-18', capabilities: {}, clientInfo: { name: 'e2e-dash', version: '1' } },
    }),
  });
  expect(mcpInit.ok).toBe(true);
  const mcpSid = mcpInit.headers.get('mcp-session-id');
  const mcpRes = await fetch('http://127.0.0.1:8123/mcp', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', Accept: 'application/json, text/event-stream', ...(mcpSid ? { 'mcp-session-id': mcpSid } : {}) },
    body: JSON.stringify({
      jsonrpc: '2.0', id: 1, method: 'tools/call',
      params: { name: 'move_task', arguments: { task: `${projectKey}-2`, lane: 'Abgeschlossen' } },
    }),
  });
  expect(mcpRes.ok).toBe(true);
  expect(await mcpRes.text()).toContain('Abgeschlossen');

  for (let i = 0; i < 3; i++) {
    try { await page.goto('/'); break; } catch (e) { /* Hx-Refresh-Reload läuft noch */ }
  }
  await expect(page.getByTestId(`project-total-${pid}`)).toHaveText('2 Tasks');
  await expect(page.getByTestId(`project-open-${pid}`)).toHaveText('1 offen');
  await expect(page.getByTestId(`project-overdue-${pid}`)).toHaveText('0 überfällig');
  // Fortschrittsbalken bei 50%
  const bar = page.locator(`[data-testid="project-card-${pid}"] .progress-bar`);
  await expect(bar).toHaveAttribute('style', /width: 50%/);
});

test('Theme-Umschalter persistiert nach Reload', async ({ cleanPage: page }) => {
  await page.goto('/');
  const html = page.locator('html');
  // Standard: kein data-theme (folgt prefers-color-scheme = light im Test)
  await expect(html).not.toHaveAttribute('data-theme', 'dark');
  await page.getByTestId('theme-toggle').click();
  await expect(html).toHaveAttribute('data-theme', 'dark');
  await page.reload();
  await expect(html).toHaveAttribute('data-theme', 'dark');
  await page.getByTestId('theme-toggle').click();
  await page.reload();
  await expect(html).toHaveAttribute('data-theme', 'light');
});

test('Ansicht bei 375px', async ({ cleanPage: page }) => {
  await page.setViewportSize({ width: 375, height: 812 });
  await createProject(page, 'Mobile Test');
  await page.locator('[data-testid^="lane-add-"]').first().click();
  await page.getByTestId('task-description').fill('Mobile Task');
  await page.getByTestId('task-save').click();
  await expect(page.locator('.card', { hasText: 'Mobile Task' })).toBeVisible();
  // Board ist stapelbar, kein horizontales Überlaufen des Dokuments
  const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
  expect(overflow).toBeLessThanOrEqual(1);
  // Task-Modal passiert den Viewport
  await page.locator('.card', { hasText: 'Mobile Task' }).getByTestId(/task-edit-/).click();
  await expect(page.getByTestId('task-dialog')).toBeVisible();
  const dlgBox = await page.getByTestId('task-dialog').boundingBox();
  expect(dlgBox!.width).toBeLessThanOrEqual(375);
});

test('per MCP erstellter Task erscheint im Board', async ({ cleanPage: page }) => {
  // mcp-bot zuerst als globalen Agenten anlegen, damit das Projekt ihn
  // als konfigurierten Owner übernimmt (sonst lehnt create_task ab).
  const init = await fetch('http://127.0.0.1:8123/mcp', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', Accept: 'application/json, text/event-stream' },
    body: JSON.stringify({
      jsonrpc: '2.0', id: 1, method: 'initialize',
      params: { protocolVersion: '2025-06-18', capabilities: {}, clientInfo: { name: 'e2e', version: '1' } },
    }),
  });
  expect(init.ok).toBe(true);
  const sessionId = init.headers.get('mcp-session-id');

  const headers: Record<string, string> = {
    'Content-Type': 'application/json',
    Accept: 'application/json, text/event-stream',
  };
  if (sessionId) headers['mcp-session-id'] = sessionId;

  const addOwner = await fetch('http://127.0.0.1:8123/mcp', {
    method: 'POST',
    headers,
    body: JSON.stringify({
      jsonrpc: '2.0', id: 9, method: 'tools/call',
      params: { name: 'update_global_settings', arguments: { section: 'owners', action: 'add', name: 'mcp-bot' } },
    }),
  });
  expect(addOwner.ok).toBe(true);

  await createProject(page, 'MCP Erscheint');
  const boardUrl = page.url();
  await page.goto('/');
  const mcpKey = await page.locator('[data-testid^="project-card-"]').first().locator('.project-key').innerText();
  await page.goto(boardUrl);

  const call = await fetch('http://127.0.0.1:8123/mcp', {
    method: 'POST',
    headers,
    body: JSON.stringify({
      jsonrpc: '2.0', id: 2, method: 'tools/call',
      params: { name: 'create_task', arguments: { project: mcpKey, description: 'Via MCP angelegt', owner: 'mcp-bot' } },
    }),
  });
  expect(call.ok).toBe(true);
  const body = await call.text();
  expect(body).toContain('Via MCP angelegt');

  await page.reload();
  await expect(page.locator('.card', { hasText: 'Via MCP angelegt' })).toBeVisible();
  await expect(page.locator('.card', { hasText: 'Via MCP angelegt' }).locator('.owner')).toHaveText('mcp-bot');
});
test('Projekt löschen über Bestätigungs-Modal', async ({ cleanPage: page }) => {
  await createProject(page, 'Delete Me');
  const pid = projectIdFromUrl(page);
  await page.getByTestId('open-settings').click();
  await page.getByTestId('delete-project-open').click();
  await expect(page.getByTestId('delete-project-dialog')).toBeVisible();
  // Bestätigung erst nach exaktem Namen
  const confirm = page.getByTestId('delete-project-confirm');
  await expect(confirm).toBeDisabled();
  await page.getByTestId('delete-project-name').fill('Delete');
  await expect(confirm).toBeDisabled();
  await page.getByTestId('delete-project-name').fill('Delete Me');
  await expect(confirm).toBeEnabled();
  await confirm.click();
  await expect(page).toHaveURL(/\/$/);
  await expect(page.locator(`[data-testid="project-card-${pid}"]`)).toHaveCount(0);
});

test('Globale Einstellungen: Owner und Defaults', async ({ cleanPage: page }) => {
  await page.goto('/settings');
  // Owner global hinzufügen
  await page.getByTestId('global-owner-new').fill('zed');
  await page.getByTestId('global-owner-add').click();
  await expect(page.getByTestId('global-owner-row-zed')).toBeVisible();
  // Neues Projekt erbt die fixen Lanes: Backlog + 4 Workflow
  await page.goto('/');
  await page.getByTestId('new-project-open').click();
  await page.getByTestId('project-name').fill('Global Erbt');
  await page.getByTestId('project-create').click();
  await page.locator('[data-testid^="project-card-"]').first().click();
  await expect(page.locator('.lane')).toHaveCount(5);
  await expect(page.locator('.lane').first()).toContainText('Backlog');

  // Owner-Datalist im Task-Modal enthält den globalen Owner
  await page.locator('[data-testid^="lane-add-"]').first().click();
  await expect(page.getByTestId('task-dialog')).toBeVisible();
  const options = await page.getByTestId('task-owner').locator('option').evaluateAll(els => els.map(e => (e as HTMLOptionElement).value));
  expect(options).toContain('zed');
});

test('Dashboard: Sortierung und Archivierung', async ({ cleanPage: page }) => {
  await createProject(page, 'Zebra Projekt');
  await page.goto('/');
  await page.getByTestId('new-project-open').click();
  await page.getByTestId('project-name').fill('Alpha Projekt');
  await page.getByTestId('project-create').click();
  await expect(page.locator('.project-card', { hasText: 'Alpha Projekt' })).toBeVisible(); // auf Reload warten
  await expect(page.locator('[data-testid^="project-card-"]')).not.toHaveCount(0);

  // Sortierung nach Name: Alpha steht ganz vorne
  await page.getByTestId('dashboard-sort').selectOption('name');
  await expect(page.locator('[data-testid^="project-card-"]').first()).toContainText('Alpha Projekt');

  // Archivieren nur in den Einstellungen: Karte öffnen, dort archivieren
  const firstId = await page.locator('[data-testid^="project-card-"]').first().getAttribute('data-testid').then(t => t.split('-')[2]);
  await page.locator(`[data-testid="project-card-${firstId}"]`).click();
  await page.getByTestId('open-settings').click();
  await page.getByTestId('archive-project-toggle').click();
  for (let i = 0; i < 3; i++) {
    try { await page.goto('/'); break; } catch { /* Hx-Refresh-Reload läuft noch */ }
  }
  await expect(page.getByTestId(`project-card-${firstId}`)).toHaveCount(0);

  // Im Status-Select 'Archivierte Projekte' wieder sichtbar
  await page.getByTestId('dashboard-archived-mode').selectOption('archived');
  await expect(page.getByTestId(`project-card-${firstId}`)).toBeVisible();
});

test('Umhängen auf Agenten mit Bindestrich (qa-bot)', async ({ cleanPage: page }) => {
  // qa-bot als globalen Agenten anlegen
  await page.goto('/settings');
  await page.getByTestId('global-owner-new').fill('qa-bot');
  await page.getByTestId('global-owner-add').click();
  await expect(page.getByTestId('global-owner-row-qa-bot')).toBeVisible();

  await createProject(page, 'Reassign Bot');
  // Task mit Owner alice
  await page.locator('[data-testid^="lane-add-"]').first().click();
  await page.getByTestId('task-description').fill('Bot Task');
  await page.getByTestId('task-owner').selectOption('alice');
  await page.getByTestId('task-save').click();
  await expect(page.locator('.card', { hasText: 'Bot Task' })).toBeVisible();

  // alice im Projekt entfernen und auf qa-bot umhängen
  await page.getByTestId('open-settings').click();
  await page.getByTestId('project-agent-delete-alice').click();
  await expect(page.getByTestId('owner-delete-dialog')).toBeVisible();
  await page.getByTestId('od-reassign').selectOption('qa-bot');
  await page.getByTestId('od-confirm').click();
  // htmx refresh lädt die Settings-Seite neu; alice ist nicht mehr gelistet
  await expect(page.getByTestId('project-agent-row-alice')).toHaveCount(0);

  await page.goto(page.url().replace(/\/settings$/, ''));
  await expect(page.locator('.card', { hasText: 'Bot Task' }).locator('.owner')).toHaveText('qa-bot');
});

test('Web-Import landet auf dem neuen Board; Fehler zeigen Toast', async ({ cleanPage: page }) => {
  // Markdown-Datei für den Import
  const md = ['# Import lands', '', 'Beschreibung aus dem Import.', '', '## Backlog', '', '- [-] IMPLA-1 §  § @alice §  §  §  § Importierter Task', ''].join('\n');
  await page.goto('/');
  await page.getByTestId('new-project-open').click();
  await page.getByTestId('project-import-file').setInputFiles({ name: 'import.md', mimeType: 'text/markdown', buffer: Buffer.from(md) });
  await page.getByTestId('project-create').click();
  // HX-Redirect: Browser landet auf dem neuen Board
  await page.waitForURL(/\/projects\/\d+$/);
  await expect(page.getByTestId('board')).toBeVisible();
  await expect(page.locator('.card', { hasText: 'Importierter Task' })).toBeVisible();

  // Ungültiger Label-Name: 422 => Toast statt stummem Verwerfen
  await page.getByTestId('open-settings').click();
  await page.getByTestId('label-new-name').fill('bad§label');
  await page.getByTestId('label-add').click();
  await expect(page.getByTestId('toast')).toBeVisible();
});

test('Live-Update aktualisiert die Karte ohne Vollreload', async ({ cleanPage: page }) => {
  await createProject(page, 'Live Update');
  const pid = projectIdFromUrl(page);
  // Task anlegen
  await page.locator('[data-testid^="lane-add-"]').first().click();
  await page.getByTestId('task-description').fill('Ursprünglich');
  await page.getByTestId('task-save').click();
  const card = page.locator('.card', { hasText: 'Ursprünglich' });
  await expect(card).toBeVisible();
  const taskId = await card.getAttribute('data-task-id');
  // Marker setzen: überlebt keinen Vollreload
  await page.evaluate(() => { (window as any).__noReload = true; });
  const cardById = page.locator('[data-testid="task-' + taskId + '"]');

  // Zweiter Client (direkte API) ändert den Task
  await page.evaluate(async (id) => {
    const fd = new FormData();
    fd.set('description', 'Geändert');
    fd.set('result', '');
    fd.set('owner', '');
    fd.set('label_id', '0');
    fd.set('module_id', '0');
    fd.set('priority_id', '0');
    const res = await fetch('/projects/' + location.pathname.split('/')[2] + '/tasks/' + id, { method: 'POST', body: fd });
    if (!res.ok) throw new Error('update ' + res.status);
  }, taskId);

  // Karte aktualisiert sich in place — kein Reload (Marker überlebt)
  await expect(cardById).toContainText('Geändert');
  expect(await page.evaluate(() => (window as any).__noReload)).toBe(true);
  expect(pid).toBeTruthy();
});

test('Subtask-Schritte: Klick zyklert den Status', async ({ cleanPage: page }) => {
  await createProject(page, 'Sub Steps E2E');
  await page.locator('[data-testid^="lane-add-"]').first().click();
  await page.getByTestId('task-description').fill('Setup\n- [-] Repo klonen\n- [ ] Bauen');
  await page.getByTestId('task-save').click();
  const first = page.locator('[data-testid^="task-sub-"]').first();
  await expect(first).toHaveText('[-]');
  // Klick: [-] Backlog -> [ ] Offen
  await first.click();
  await expect(page.locator('[data-testid^="task-sub-"]').first()).toHaveText('[ ]');
  // Nochmal: [ ] -> [+]
  await page.locator('[data-testid^="task-sub-"]').first().click();
  await expect(page.locator('[data-testid^="task-sub-"]').first()).toHaveText('[+]');
  // Zweiter Schritt bleibt unangetastet
  await expect(page.locator('[data-testid^="task-sub-"]').nth(1)).toHaveText('[ ]');
});

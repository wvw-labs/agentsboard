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

  // Lanes-Defaults
  for (const name of ['Offen', 'In Bearbeitung', 'Review', 'Abgeschlossen']) {
    await expect(page.locator('.lane', { has: page.getByRole('heading', { name: new RegExp('^' + name) }) }).first()).toBeVisible();
  }
  // Einstellungen zeigen alle Defaults
  await page.getByTestId('open-settings').click();
  await expect(page.getByTestId('settings-lanes')).toBeVisible();
  const laneRows = page.locator('[data-testid="settings-lanes"] li');
  await expect(laneRows).toHaveCount(4);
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

  // 256 Zeichen: Fehler im Modal, Eingabe bleibt erhalten
  await page.locator('[data-testid^="lane-add-"]').first().click();
  await page.getByTestId('task-description').fill('x'.repeat(256));
  await expect(counter).toHaveText('256');
  await page.getByTestId('task-save').click();
  await expect(page.getByTestId('task-form-error')).toBeVisible();
  await expect(page.getByTestId('task-description')).toHaveValue('x'.repeat(256));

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
  await page.getByTestId('filter-apply').click();
  await expect(page.locator('.card', { hasText: 'Alpha Task' })).toBeVisible();
  await expect(page.locator('.card', { hasText: 'Beta Task' })).toHaveCount(0);
  await expect(page).toHaveURL(/owner=alice/);

  // Label-Filter kombinieren
  await page.getByTestId('filter-owner').selectOption('bob');
  await page.getByTestId('filter-label').selectOption('feature');
  await page.getByTestId('filter-apply').click();
  await expect(page.locator('.card', { hasText: 'Beta Task' })).toBeVisible();
  await expect(page.locator('.card', { hasText: 'Alpha Task' })).toHaveCount(0);

  // Modul-Filter
  await page.getByTestId('filter-module').selectOption('frontend');
  await page.getByTestId('filter-apply').click();
  await expect(page.locator('.card')).toHaveCount(0); // keiner hat frontend

  // Priorität (alle Filter zurücksetzen)
  await page.getByText('Zurücksetzen').click();
  await page.getByTestId('filter-priority').selectOption('urgent');
  await page.getByTestId('filter-apply').click();
  await expect(page.locator('.card', { hasText: 'Alpha Task' })).toBeVisible();

  // Text
  await page.getByText('Zurücksetzen').click();
  await page.getByTestId('filter-text').fill('Beta');
  await page.getByTestId('filter-apply').click();
  await expect(page.locator('.card', { hasText: 'Beta Task' })).toBeVisible();
  await expect(page.locator('.card', { hasText: 'Alpha Task' })).toHaveCount(0);

  // Zurücksetzen
  await page.getByText('Zurücksetzen').click();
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

  // Lane hinzufügen
  await page.getByTestId('lane-new-name').fill('QA');
  await page.getByTestId('lane-add').click();
  await expect(page.locator('[data-testid="settings-lanes"] li')).toHaveCount(5);

  // Lane umbenennen (die neu angelegte QA-Lane; fixe Lanes sind readonly),
  // mit Retry falls ein Reload dazwischenfunkt
  let renamed = false;
  for (let attempt = 0; attempt < 3 && !renamed; attempt++) {
    const rows = page.locator('[data-testid="settings-lanes"] li');
    const count = await rows.count();
    let targetId = '';
    for (let i = 0; i < count; i++) {
      const rowId = (await rows.nth(i).getAttribute('data-testid')).split('-')[2];
      const val = await page.getByTestId(`lane-name-${rowId}`).inputValue();
      if (val === 'QA' || val === 'Eingang') { targetId = rowId; break; }
    }
    await page.getByTestId(`lane-name-${targetId}`).fill('Eingang');
    await page.getByTestId(`lane-update-${targetId}`).click();
    renamed = await expect
      .poll(async () => {
        try { return await page.getByTestId(`lane-name-${targetId}`).inputValue(); } catch { return null; }
      }, { timeout: 4000 })
      .toBe('Eingang')
      .then(() => true)
      .catch(() => false);
  }
  expect(renamed).toBe(true);

  // Letzte Lane (Review) ganz nach oben sortieren
  const lastRowId = await page.locator('[data-testid="settings-lanes"] li').last().getAttribute('data-testid').then(t => t.split('-')[2]);
  const movedUp = await clickUntil(page, `lane-up-${lastRowId}`, async () => {
    try {
      const names = await page
        .locator('[data-testid="settings-lanes"] li input[name="name"]:not([type="hidden"])')
        .evaluateAll((els) => els.map((e) => (e as HTMLInputElement).value));
      return names[3] === 'Eingang'; // QA/Eingang von Index 4 per ↑ auf Index 3 gerutscht
    } catch {
      return false;
    }
  });
  expect(movedUp).toBe(true);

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

test('Lane mit Tasks löschen', async ({ cleanPage: page }) => {
  await createProject(page, 'Lane Löschen');
  const pid = projectIdFromUrl(page);

  // QA-Lane + Task deterministisch via MCP
  const mi = await fetch('http://127.0.0.1:8123/mcp', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', Accept: 'application/json, text/event-stream' },
    body: JSON.stringify({ jsonrpc: '2.0', id: 0, method: 'initialize', params: { protocolVersion: '2025-06-18', capabilities: {}, clientInfo: { name: 'e2e-lane', version: '1' } } }),
  });
  const msid = mi.headers.get('mcp-session-id');
  const mh = { 'Content-Type': 'application/json', Accept: 'application/json, text/event-stream', ...(msid ? { 'mcp-session-id': msid } : {}) };
  await fetch('http://127.0.0.1:8123/mcp', { method: 'POST', headers: mh, body: JSON.stringify({ jsonrpc: '2.0', id: 1, method: 'tools/call', params: { name: 'configure_project_metadata', arguments: { project: pid, kind: 'lane', action: 'add', name: 'QA' } } }) });
  await fetch('http://127.0.0.1:8123/mcp', { method: 'POST', headers: mh, body: JSON.stringify({ jsonrpc: '2.0', id: 2, method: 'tools/call', params: { name: 'create_task', arguments: { project: pid, description: 'Wohin mit dem Task?', lane: 'QA' } } }) });

  // UI: QA-Lane löschen, Ziel = Offen (Retry, falls ein Klick einen Reload verschluckt)
  for (let i = 0; i < 3; i++) {
    await page.goto(`/projects/${pid}/settings`);
    const rows = page.locator('[data-testid="settings-lanes"] li:has(input[name="name"][value="QA"])');
    if (await rows.count() === 0) break;
    const qaId = (await rows.first().getAttribute('data-testid')).split('-')[2];
    await rows.first().locator('select[name="target"]').selectOption({ label: 'Offen' });
    await page.getByTestId(`lane-delete-${qaId}`).click();
    await page.waitForLoadState('load');
  }
  await page.getByTestId('back-to-board').click();

  // Task ist jetzt in Offen, QA-Lane weg
  await expect(page.locator('.lane', { hasText: 'Offen' }).locator('.card', { hasText: 'Wohin mit dem Task?' })).toBeVisible();
  await expect(page.locator('.lane', { hasText: 'QA' })).toHaveCount(0);
});

test('Dashboard-Zahlen', async ({ cleanPage: page }) => {
  await createProject(page, 'Zahlen Projekt');
  const pid = projectIdFromUrl(page);
  const boardUrl = page.url();
  await page.goto('/');
  const projectKey = await page.locator('[data-testid^="project-card-"]').first().locator('.project-key').innerText();
  await page.goto(boardUrl);

  // 2 Tasks, einer erledigt (Lane 4), einer überfällig
  await page.locator('[data-testid^="lane-add-"]').first().click();
  await page.getByTestId('task-description').fill('Offener Task');
  await page.getByTestId('task-save').click();
  await expect(page.locator('.card', { hasText: 'Offener Task' })).toBeVisible();

  await page.locator('[data-testid^="lane-add-"]').nth(1).click(); // Lane 2 (Offen)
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
  await createProject(page, 'MCP Erscheint');
  const boardUrl = page.url();
  await page.goto('/');
  const mcpKey = await page.locator('[data-testid^="project-card-"]').first().locator('.project-key').innerText();
  await page.goto(boardUrl);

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
  // Lane-Default hinzufügen
  await page.getByTestId('global-lane-new').fill('QA');
  await page.getByTestId('settings-global-lanes').getByRole('button', { name: 'Hinzufügen' }).click();
  await expect(page.locator('[data-testid="settings-global-lanes"] li', { hasText: 'QA' })).toBeVisible();

  // Neues Projekt erbt die Defaults
  await page.goto('/');
  await page.getByTestId('new-project-open').click();
  await page.getByTestId('project-name').fill('Global Erbt');
  await page.getByTestId('project-create').click();
  await page.locator('[data-testid^="project-card-"]').first().click();
  await expect(page.locator('.lane', { hasText: 'QA' })).toBeVisible();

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

  // Mit Checkbox wieder sichtbar
  await page.getByTestId('dashboard-show-archived').check();
  await expect(page.getByTestId(`project-card-${firstId}`)).toBeVisible();
});

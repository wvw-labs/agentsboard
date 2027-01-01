import { defineConfig } from '@playwright/test';

const PORT = 8123;

export default defineConfig({
  testDir: './tests',
  timeout: 60_000,
  expect: { timeout: 10_000 },
  workers: 1,
  use: {
    baseURL: `http://127.0.0.1:${PORT}`,
    viewport: { width: 1280, height: 800 },
    // Auf Alpine/musl: Alpine-Chromium via executablePath (siehe verify.sh)
    executablePath: process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE || undefined,
    launchOptions: { args: ['--no-sandbox', '--disable-gpu', '--disable-dev-shm-usage'] },
  },
  webServer: {
    // App mit temporärer DB und fester Zeitzone starten
    command: `cd .. && CGO_ENABLED=0 go build -o /tmp/agentsboard-e2e-bin ./cmd/server && TZ=Europe/Zurich /tmp/agentsboard-e2e-bin --addr 127.0.0.1:${PORT} --db /tmp/agentsboard-e2e-$(date +%s%N).db`,
    url: `http://127.0.0.1:${PORT}/`,
    timeout: 120_000,
    reuseExistingServer: true,
    env: { TZ: 'Europe/Zurich' },
  },
});
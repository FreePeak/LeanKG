import { defineConfig } from '@playwright/test';

const port = Number(process.env.E2E_PORT) || 19501;

// Runs against the production build; every API answer comes from the contract fixtures.
export default defineConfig({
  testDir: 'e2e',
  outputDir: 'node_modules/.playwright-results',
  reporter: 'line',
  workers: 2,
  use: { baseURL: `http://127.0.0.1:${port}`, channel: 'chrome', viewport: { width: 1440, height: 900 } },
  webServer: { command: `npx vite preview --host 127.0.0.1 --port ${port} --strictPort`, url: `http://127.0.0.1:${port}`, reuseExistingServer: false },
});

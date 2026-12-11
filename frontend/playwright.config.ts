import { defineConfig } from '@playwright/test';

// The system Chromium: no browser is downloaded. Needs `npm run build` first.
export default defineConfig({
  testDir: 'tests/browser',
  fullyParallel: true,
  workers: 4,
  timeout: 45_000,
  reporter: [['list']],
  // What measures timings (performance.spec.ts) runs after everything else, with no other tests alongside. On its own: npx playwright test performance.spec.ts --no-deps.
  projects: [{ name: 'screens', testIgnore: /performance\.spec\.ts/ }, { name: 'performance', testMatch: /performance\.spec\.ts/, dependencies: ['screens'] }],
  use: { launchOptions: { executablePath: process.env.CHROMIUM ?? '/usr/bin/chromium-browser' }, viewport: { width: 1366, height: 1024 }, locale: 'es', timezoneId: 'UTC' },
});

import { defineConfig } from '@playwright/test';

// Chromium del sistema: no se baja ningún navegador. Pide `npm run build` antes.
export default defineConfig({
  testDir: 'tests/browser',
  fullyParallel: true,
  workers: 4,
  timeout: 45_000,
  reporter: [['list']],
  // Lo que mide tiempos (performance.spec.ts) va después de todo lo demás, sin otras pruebas a la vez. Sola: npx playwright test performance.spec.ts --no-deps.
  projects: [{ name: 'screens', testIgnore: /performance\.spec\.ts/ }, { name: 'performance', testMatch: /performance\.spec\.ts/, dependencies: ['screens'] }],
  use: { launchOptions: { executablePath: process.env.CHROMIUM ?? '/usr/bin/chromium-browser' }, viewport: { width: 1366, height: 1024 }, locale: 'es', timezoneId: 'UTC' },
});
